package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hellohirusha/ownstall/pkg/telemetry"
)

const (
	groqBaseURL = "https://api.groq.com/openai/v1"

	defaultGroqModel       = "openai/gpt-oss-120b"
	defaultGroqVisionModel = "qwen/qwen3.8-27b"

	defaultCostLimitUSD = 10.0

	maxAttempts = 3
)

var (
	ErrDisabled = errors.New(
		"ai: disabled; configure GROQ_API_KEY",
	)
	ErrCostLimit = errors.New(
		"ai: estimated usage limit reached",
	)
	ErrRateLimited = errors.New(
		"ai: quota unavailable; try again later",
	)
	ErrLimiterUnavailable = errors.New(
		"ai: quota coordination unavailable",
	)
	ErrInvalidResponse = errors.New(
		"ai: provider returned an unusable response",
	)
)

var httpClient = &http.Client{Timeout: 25 * time.Second}

var pricing = map[string]struct{ input, output float64 }{
	"openai/gpt-oss-120b": {0.15, 0.60},
	"openai/gpt-oss-20b":  {0.075, 0.30},
	"qwen/qwen3.8-27b":    {0.80, 4.00},
}

var fallbackPricing = struct{ input, output float64 }{1.00, 4.00}

type Client struct {
	db      *pgxpool.Pool
	apiKey  string
	baseURL string
	model   string

	visionModel  string
	costLimitUSD float64

	limiter   Limiter
	configErr error

	costMicro atomic.Int64
	requests  atomic.Int64

	mu     sync.Mutex
	period string
}

func NewClient(db *pgxpool.Pool, limiters ...Limiter) *Client {
	c := &Client{
		db:           db,
		baseURL:      groqBaseURL,
		apiKey:       strings.TrimSpace(os.Getenv("GROQ_API_KEY")),
		model:        envOr("GROQ_MODEL", defaultGroqModel),
		visionModel:  envOr("GROQ_VISION_MODEL", defaultGroqVisionModel),
		costLimitUSD: defaultCostLimitUSD,
	}

	if len(limiters) > 0 {
		c.limiter = limiters[0]
	}

	if raw := strings.TrimSpace(os.Getenv("AI_MONTHLY_COST_LIMIT_USD")); raw != "" {
		limit, err := strconv.ParseFloat(raw, 64)
		if err != nil || math.IsNaN(limit) || math.IsInf(limit, 0) || limit < 0 {
			c.configErr = errors.New(
				"ai: AI_MONTHLY_COST_LIMIT_USD must be a finite number >= 0",
			)
			c.costLimitUSD = 0
			return c
		}
		c.costLimitUSD = limit
	}

	switch c.model {
	case defaultGroqModel, "openai/gpt-oss-20b":
	default:
		c.configErr = fmt.Errorf("ai: unsupported text model %q", c.model)
	}

	if c.visionModel != defaultGroqVisionModel {
		c.configErr = fmt.Errorf(
			"ai: unsupported vision model %q",
			c.visionModel,
		)
	}

	return c
}

func (c *Client) Enabled() bool {
	return c.apiKey != "" && c.configErr == nil && c.limiter != nil
}

func (c *Client) ConfigurationError() error {
	return c.configErr
}

func (c *Client) Model() string { return c.model }

func (c *Client) VisionModel() string { return c.visionModel }

func (c *Client) modelFor(override string) string {
	if override != "" {
		return override
	}
	return c.model
}

type Image struct {
	DataURI string
}

type Request struct {
	Feature     string
	TenantID    string
	ReferenceID string

	Schema *JSONSchema

	Validate func(string) error

	System string
	User   string
	Images []Image

	Model string

	ReasoningEffort string

	MaxTokens   int
	Temperature float64
}

type JSONSchema struct {
	Name   string         `json:"name"`
	Strict bool           `json:"strict"`
	Schema map[string]any `json:"schema"`
}

type responseFormat struct {
	Type       string      `json:"type"`
	JSONSchema *JSONSchema `json:"json_schema"`
}

type attemptResult struct {
	content string
	usage   usage
	status  int
	headers http.Header
	retry   bool
	wait    time.Duration
	err     error
}

func (c *Client) Complete(ctx context.Context, req Request) (string, error) {
	if c.configErr != nil {
		return "", c.configErr
	}
	if c.apiKey == "" {
		return "", ErrDisabled
	}
	if c.limiter == nil {
		return "", ErrLimiterUnavailable
	}
	if err := c.checkBudget(ctx); err != nil {
		return "", err
	}

	model := c.modelFor(req.Model)

	start := time.Now()
	body, used, err := c.post(ctx, req, model)
	latency := time.Since(start)

	cost := priceOf(model, used)
	c.costMicro.Add(int64(math.Round(cost * 1_000_000)))
	c.requests.Add(1)

	c.log(req, model, used, cost, latency, err)
	telemetry.ObserveAICall(req.Feature, err == nil, cost, latency)

	if err != nil {
		return "", err
	}
	return body, nil
}

func stripReasoning(s string) string {
	for {
		start := strings.Index(s, "<think>")
		if start < 0 {
			break
		}
		end := strings.Index(s[start:], "</think>")
		if end < 0 {

			return strings.TrimSpace(s[:start])
		}
		s = s[:start] + s[start+end+len("</think>"):]
	}
	return strings.TrimSpace(s)
}

func (c *Client) CompleteJSON(ctx context.Context, req Request) (string, error) {
	if req.Schema == nil || !req.Schema.Strict {
		return "", errors.New("ai: CompleteJSON requires a strict JSON schema")
	}

	req.System = strings.TrimSpace(req.System) +
		"\nReturn exactly one JSON object matching the supplied schema."

	return c.Complete(ctx, req)
}

func ExtractJSON(s string) string {
	depth, start, inString, escaped := 0, -1, false, false

	for i, r := range s {
		switch {
		case escaped:
			escaped = false
		case r == '\\' && inString:
			escaped = true
		case r == '"':
			inString = !inString
		case inString:

		case r == '{':
			if depth == 0 {
				start = i
			}
			depth++
		case r == '}':
			depth--
			if depth == 0 && start >= 0 {
				return s[start : i+1]
			}
		}
	}
	return ""
}

type Stats struct {
	TotalRequests      int64
	TotalCostUSD       float64
	CostLimitUSD       float64
	CostRemainingUSD   float64
	Model              string
	Enabled            bool
	CircuitBreakerOpen bool
}

func (c *Client) Stats(ctx context.Context) Stats {
	if err := c.reseed(ctx, time.Now().UTC().Format("2006-01")); err != nil {

		_ = err
	}

	spent := float64(c.costMicro.Load()) / 1_000_000
	return Stats{
		TotalRequests:      c.requests.Load(),
		TotalCostUSD:       spent,
		CostLimitUSD:       c.costLimitUSD,
		CostRemainingUSD:   math0(c.costLimitUSD - spent),
		Model:              c.model,
		Enabled:            c.Enabled(),
		CircuitBreakerOpen: c.Enabled() && spent >= c.costLimitUSD,
	}
}

type chatRequest struct {
	Model            string          `json:"model"`
	Messages         []chatMessage   `json:"messages"`
	MaxTokens        int             `json:"max_completion_tokens"`
	Temperature      float64         `json:"temperature"`
	ReasoningEffort  string          `json:"reasoning_effort"`
	IncludeReasoning bool            `json:"include_reasoning"`
	ResponseFormat   *responseFormat `json:"response_format,omitempty"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type contentPart struct {
	Type     string        `json:"type"`
	Text     string        `json:"text,omitempty"`
	ImageURL *imageURLPart `json:"image_url,omitempty"`
}

type imageURLPart struct {
	URL string `json:"url"`
}

type chatResponse struct {
	Choices []struct {
		FinishReason string `json:"finish_reason"`
		Message      struct {
			Content   *string           `json:"content"`
			Refusal   *string           `json:"refusal"`
			ToolCalls []json.RawMessage `json:"tool_calls"`
		} `json:"message"`
	} `json:"choices"`

	Usage usage `json:"usage"`

	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error"`
}

type usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
}

func (c *Client) post(
	ctx context.Context,
	req Request,
	model string,
) (string, usage, error) {
	if req.MaxTokens == 0 {
		req.MaxTokens = 1024
	}
	if req.MaxTokens < 1 {
		return "", usage{}, errors.New("ai: MaxTokens must be positive")
	}

	switch model {
	case "openai/gpt-oss-120b", "openai/gpt-oss-20b":
		if len(req.Images) != 0 {
			return "", usage{}, errors.New("ai: selected text model cannot accept images")
		}
		if req.ReasoningEffort == "" {
			req.ReasoningEffort = "low"
		}
		if req.ReasoningEffort != "low" &&
			req.ReasoningEffort != "medium" &&
			req.ReasoningEffort != "high" {
			return "", usage{}, errors.New("ai: invalid GPT-OSS reasoning effort")
		}

	case "qwen/qwen3.8-27b":
		if req.ReasoningEffort == "" {
			req.ReasoningEffort = "none"
		}
		switch req.ReasoningEffort {
		case "none", "default", "low", "medium", "high":
		default:
			return "", usage{}, errors.New("ai: invalid Qwen reasoning effort")
		}

	default:
		return "", usage{}, fmt.Errorf("ai: unsupported model %q", model)
	}

	payload := chatRequest{
		Model:            model,
		MaxTokens:        req.MaxTokens,
		Temperature:      req.Temperature,
		ReasoningEffort:  req.ReasoningEffort,
		IncludeReasoning: false,
	}

	if req.Schema != nil {
		payload.ResponseFormat = &responseFormat{
			Type:       "json_schema",
			JSONSchema: req.Schema,
		}
	}

	if req.System != "" {
		payload.Messages = append(payload.Messages, chatMessage{
			Role: "system", Content: req.System,
		})
	}

	if len(req.Images) == 0 {
		payload.Messages = append(payload.Messages, chatMessage{
			Role: "user", Content: req.User,
		})
	} else {
		parts := []contentPart{{Type: "text", Text: req.User}}
		for _, img := range req.Images {
			parts = append(parts, contentPart{
				Type:     "image_url",
				ImageURL: &imageURLPart{URL: img.DataURI},
			})
		}
		payload.Messages = append(payload.Messages, chatMessage{
			Role: "user", Content: parts,
		})
	}

	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", usage{}, fmt.Errorf("ai: encode request: %w", err)
	}

	schemaBytes := 0
	if req.Schema != nil {
		b, err := json.Marshal(req.Schema)
		if err != nil {
			return "", usage{}, fmt.Errorf("ai: encode schema: %w", err)
		}
		schemaBytes = len(b)
	}

	reservedTokens := (len(req.System)+len(req.User)+schemaBytes+2)/3 +
		req.MaxTokens + 256 + len(req.Images)*2048

	var total usage
	var lastErr error
	var retryDelay time.Duration

	for attempt := 0; attempt < maxAttempts; attempt++ {
		if retryDelay > 0 {
			if err := waitForQuota(ctx, retryDelay); err != nil {
				return "", total, err
			}
		}

		reservation, err := c.limiter.Reserve(ctx, model, reservedTokens)
		if err != nil {
			return "", total, err
		}

		result := c.attempt(ctx, encoded)

		total.PromptTokens += result.usage.PromptTokens
		total.CompletionTokens += result.usage.CompletionTokens

		accountCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		reconcileErr := reservation.Reconcile(
			accountCtx,
			result.usage.PromptTokens+result.usage.CompletionTokens,
		)
		observeErr := c.limiter.Observe(
			accountCtx,
			model,
			result.status,
			result.headers,
		)
		cancel()

		if reconcileErr != nil || observeErr != nil {
			return "", total, fmt.Errorf(
				"%w: %v",
				ErrLimiterUnavailable,
				errors.Join(reconcileErr, observeErr),
			)
		}

		if result.err == nil {
			body := strings.TrimSpace(stripReasoning(result.content))
			if body == "" {
				result.err = fmt.Errorf("%w: empty content", ErrInvalidResponse)
			} else if req.Schema != nil &&
				(!json.Valid([]byte(body)) || !strings.HasPrefix(body, "{")) {
				result.err = fmt.Errorf("%w: invalid JSON object", ErrInvalidResponse)
			} else if req.Validate != nil {
				if err := req.Validate(body); err != nil {
					result.err = fmt.Errorf("%w: %v", ErrInvalidResponse, err)
				}
			}

			if result.err == nil {
				return body, total, nil
			}

			result.retry = false
		}

		lastErr = result.err
		if !result.retry {
			break
		}

		retryDelay = result.wait
		if retryDelay <= 0 {
			retryDelay = time.Duration(1<<attempt) * time.Second
		}
	}

	return "", total, lastErr
}

func parseRetryAfter(h http.Header) time.Duration {
	raw := strings.TrimSpace(h.Get("Retry-After"))
	if raw == "" {
		return 0
	}

	if seconds, err := strconv.ParseFloat(raw, 64); err == nil &&
		!math.IsNaN(seconds) && !math.IsInf(seconds, 0) && seconds > 0 {

		maxSeconds := float64(math.MaxInt64) / float64(time.Second)
		if seconds >= maxSeconds {
			return time.Duration(math.MaxInt64)
		}
		return time.Duration(seconds * float64(time.Second))
	}

	if when, err := http.ParseTime(raw); err == nil {
		if delay := time.Until(when); delay > 0 {
			return delay
		}
	}
	return 0
}

func (c *Client) attempt(ctx context.Context, encoded []byte) attemptResult {
	var result attemptResult

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		c.baseURL+"/chat/completions",
		bytes.NewReader(encoded),
	)
	if err != nil {
		result.err = fmt.Errorf("ai: build request: %w", err)
		return result
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.apiKey)

	resp, err := httpClient.Do(req)
	if err != nil {
		result.err = fmt.Errorf("ai: request failed: %w", err)
		result.retry = ctx.Err() == nil
		return result
	}
	defer func() { _ = resp.Body.Close() }()

	result.status = resp.StatusCode
	result.headers = resp.Header.Clone()
	result.wait = parseRetryAfter(resp.Header)

	if resp.StatusCode == http.StatusTooManyRequests && result.wait == 0 {
		result.wait = time.Minute
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if err != nil {
		result.err = fmt.Errorf("ai: read response: %w", err)
		return result
	}
	if len(raw) > 1<<20 {
		result.err = fmt.Errorf("%w: response too large", ErrInvalidResponse)
		return result
	}

	var parsed chatResponse
	decodeErr := json.Unmarshal(raw, &parsed)
	result.usage = parsed.Usage

	if resp.StatusCode != http.StatusOK {
		result.retry = resp.StatusCode == http.StatusTooManyRequests ||
			resp.StatusCode >= 500

		if resp.StatusCode == http.StatusTooManyRequests {
			result.err = ErrRateLimited
			return result
		}

		message := http.StatusText(resp.StatusCode)
		if parsed.Error != nil {
			message = parsed.Error.Message
		}
		result.err = fmt.Errorf(
			"ai: provider error (HTTP %d): %.240s",
			resp.StatusCode,
			message,
		)
		return result
	}

	if decodeErr != nil {
		result.err = fmt.Errorf("%w: malformed provider envelope", ErrInvalidResponse)
		return result
	}
	if len(parsed.Choices) != 1 {
		result.err = fmt.Errorf("%w: expected one choice", ErrInvalidResponse)
		return result
	}

	choice := parsed.Choices[0]
	if choice.FinishReason != "stop" {
		result.err = fmt.Errorf(
			"%w: generation finished with %q",
			ErrInvalidResponse,
			choice.FinishReason,
		)
		return result
	}
	if choice.Message.Refusal != nil && *choice.Message.Refusal != "" {
		result.err = fmt.Errorf("%w: model refused the request", ErrInvalidResponse)
		return result
	}
	if len(choice.Message.ToolCalls) != 0 {
		result.err = fmt.Errorf("%w: unexpected tool call", ErrInvalidResponse)
		return result
	}
	if choice.Message.Content == nil {
		result.err = fmt.Errorf("%w: missing content", ErrInvalidResponse)
		return result
	}

	result.content = *choice.Message.Content
	return result
}

func priceOf(model string, u usage) float64 {
	price, ok := pricing[model]
	if !ok {
		price = fallbackPricing
	}
	return (float64(u.PromptTokens)*price.input +
		float64(u.CompletionTokens)*price.output) / 1_000_000
}

func (c *Client) checkBudget(ctx context.Context) error {
	if err := c.reseed(ctx, time.Now().UTC().Format("2006-01")); err != nil {
		return fmt.Errorf("ai: usage guard unavailable: %w", err)
	}

	spent := float64(c.costMicro.Load()) / 1_000_000
	if spent >= c.costLimitUSD {
		return fmt.Errorf(
			"%w ($%.4f / $%.2f estimated)",
			ErrCostLimit,
			spent,
			c.costLimitUSD,
		)
	}
	return nil
}

func (c *Client) reseed(ctx context.Context, period string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.period == period {
		return nil
	}
	if c.db == nil {
		c.period = period
		return nil
	}

	var costUSD float64
	var count int64
	err := c.db.QueryRow(ctx, `
        SELECT COALESCE(SUM(cost_usd), 0), COUNT(*)
        FROM ai_logs
        WHERE created_at >= date_trunc('month', NOW())
    `).Scan(&costUSD, &count)
	if err != nil {
		return fmt.Errorf("ai: load month-to-date estimated usage value: %w", err)
	}

	c.costMicro.Store(int64(costUSD * 1_000_000))
	c.requests.Store(count)
	c.period = period
	return nil
}

func (c *Client) log(req Request, model string, u usage, cost float64, latency time.Duration, callErr error) {
	if c.db == nil {
		return
	}

	var errMsg *string
	if callErr != nil {
		msg := callErr.Error()
		if len(msg) > 500 {
			msg = msg[:500]
		}
		errMsg = &msg
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := c.db.Exec(ctx, `
        INSERT INTO ai_logs
            (tenant_id, feature, model, input_tokens, output_tokens,
             cost_usd, latency_ms, success, error_message, reference_id)
        VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
    `,
		nullableUUID(req.TenantID),
		req.Feature,
		model,
		u.PromptTokens,
		u.CompletionTokens,
		cost,
		latency.Milliseconds(),
		callErr == nil,
		errMsg,
		nullableText(req.ReferenceID),
	)
	if err != nil {
		fmt.Printf("ai: failed to write ai_logs row (feature=%s): %v\n", req.Feature, err)
	}
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func nullableUUID(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullableText(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func math0(v float64) float64 {
	if v < 0 {
		return 0
	}
	return v
}
