package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type testLimiter struct {
	reservations atomic.Int32
	used         atomic.Int64
	err          error
}
type testReservation struct{ limiter *testLimiter }

func (l *testLimiter) Reserve(context.Context, string, int) (Reservation, error) {
	l.reservations.Add(1)
	return &testReservation{l}, l.err
}
func (l *testLimiter) Observe(context.Context, string, int, http.Header) error { return l.err }
func (r *testReservation) Reconcile(_ context.Context, used int) error {
	r.limiter.used.Add(int64(used))
	return nil
}

func configureTestEnvironment(t *testing.T) {
	t.Helper()
	t.Setenv("GROQ_API_KEY", "test-key")
	t.Setenv("GROQ_MODEL", "")
	t.Setenv("GROQ_VISION_MODEL", "")
	t.Setenv("AI_MONTHLY_COST_LIMIT_USD", "")
}

func TestConfigurationFailsClosed(t *testing.T) {
	configureTestEnvironment(t)
	for _, value := range []string{"NaN", "+Inf", "-Inf", "-1", "invalid"} {
		t.Run(value, func(t *testing.T) {
			t.Setenv("AI_MONTHLY_COST_LIMIT_USD", value)
			c := NewClient(nil, &testLimiter{})
			if c.Enabled() || c.ConfigurationError() == nil {
				t.Fatal("invalid limit enabled AI")
			}
		})
	}
	t.Setenv("AI_MONTHLY_COST_LIMIT_USD", "0")
	c := NewClient(nil, &testLimiter{})
	if _, err := c.Complete(context.Background(), Request{}); !errors.Is(err, ErrCostLimit) {
		t.Fatalf("zero guard: %v", err)
	}
	t.Setenv("AI_MONTHLY_COST_LIMIT_USD", "12.50")
	if c := NewClient(nil, &testLimiter{}); c.costLimitUSD != 12.50 {
		t.Fatal("valid limit ignored")
	}
	t.Setenv("GROQ_MODEL", "groq/compound-mini")
	if c := NewClient(nil, &testLimiter{}); c.Enabled() || c.ConfigurationError() == nil {
		t.Fatal("retired model enabled")
	}
}

func TestNoPaidFallbackAndMissingLimiter(t *testing.T) {
	configureTestEnvironment(t)
	t.Setenv("GROQ_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "must-not-be-used")
	c := NewClient(nil, &testLimiter{})
	if c.Enabled() || c.apiKey != "" || c.baseURL != groqBaseURL {
		t.Fatal("paid fallback enabled")
	}
	t.Setenv("GROQ_API_KEY", "test-key")
	c = NewClient(nil)
	if c.Enabled() {
		t.Fatal("AI enabled without quota coordination")
	}
	if _, err := c.Complete(context.Background(), Request{}); !errors.Is(err, ErrLimiterUnavailable) {
		t.Fatalf("missing limiter: %v", err)
	}
}

func TestWirePayload(t *testing.T) {
	for _, vision := range []bool{false, true} {
		t.Run(fmt.Sprint(vision), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var payload map[string]json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Error(err)
					return
				}
				if string(payload["max_completion_tokens"]) != "1536" || payload["max_tokens"] != nil {
					t.Error("wrong token limit field")
				}
				if string(payload["include_reasoning"]) != "false" {
					t.Error("reasoning leaked into response")
				}
				wantEffort, wantModel := `"low"`, `"openai/gpt-oss-120b"`
				if vision {
					wantEffort, wantModel = `"none"`, `"qwen/qwen3.8-27b"`
				}
				if string(payload["reasoning_effort"]) != wantEffort || string(payload["model"]) != wantModel {
					t.Error("wrong model/reasoning effort")
				}
				var format responseFormat
				if err := json.Unmarshal(payload["response_format"], &format); err != nil || format.Type != "json_schema" || format.JSONSchema == nil || !format.JSONSchema.Strict {
					t.Error("strict schema missing")
				}
				_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"{\"ok\":true}"}}],"usage":{"prompt_tokens":100,"completion_tokens":50}}`))
			}))
			defer srv.Close()
			req := Request{User: "test", MaxTokens: 1536, Schema: &JSONSchema{Name: "test", Strict: true, Schema: map[string]any{"type": "object"}}}
			if vision {
				req.Model = defaultGroqVisionModel
				req.Images = []Image{{DataURI: "data:image/png;base64,dGVzdA=="}}
			}
			if _, err := newTestClient(srv.URL).CompleteJSON(context.Background(), req); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestInvalidOutputsAreChargedButNeverRetried(t *testing.T) {
	cases := []struct{ name, finish, message string }{
		{"truncated", "length", `{"content":"partial"}`},
		{"refused", "stop", `{"content":"no", "refusal":"policy"}`},
		{"tool", "stop", `{"content":"text", "tool_calls":[{}]}`},
		{"empty", "stop", `{"content":""}`},
		{"missing", "stop", `{}`},
		{"invalid json", "stop", `{"content":"not JSON"}`},
		{"fenced json", "stop", `{"content":"\u0060\u0060\u0060json\n{}\n\u0060\u0060\u0060"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var attempts atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				attempts.Add(1)
				_, _ = fmt.Fprintf(w, `{"choices":[{"finish_reason":%q,"message":%s}],"usage":{"prompt_tokens":100,"completion_tokens":50}}`, tc.finish, tc.message)
			}))
			defer srv.Close()
			c := newTestClient(srv.URL)
			_, err := c.CompleteJSON(context.Background(), Request{Schema: &JSONSchema{Strict: true}})
			if !errors.Is(err, ErrInvalidResponse) || attempts.Load() != 1 || c.costMicro.Load() == 0 {
				t.Fatalf("err=%v attempts=%d cost=%d", err, attempts.Load(), c.costMicro.Load())
			}
			if used := c.limiter.(*testLimiter).used.Load(); used != 150 {
				t.Fatalf("reconciled usage=%d", used)
			}
		})
	}
}

func TestFeatureValidatorAndUnsupportedRequests(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"{}"}}]}`))
	}))
	defer srv.Close()
	c := newTestClient(srv.URL)
	_, err := c.CompleteJSON(context.Background(), Request{Schema: &JSONSchema{Strict: true}, Validate: func(string) error { return errors.New("missing score") }})
	if !errors.Is(err, ErrInvalidResponse) {
		t.Fatalf("feature validation: %v", err)
	}
	for _, req := range []Request{{Model: "gpt-4o"}, {ReasoningEffort: "none"}, {Images: []Image{{DataURI: "test"}}}, {MaxTokens: -1}} {
		before := c.limiter.(*testLimiter).reservations.Load()
		if _, err := c.Complete(context.Background(), req); err == nil {
			t.Error("unsupported request accepted")
		}
		if before != c.limiter.(*testLimiter).reservations.Load() {
			t.Error("invalid request consumed quota")
		}
	}
	if _, err := c.CompleteJSON(context.Background(), Request{}); err == nil {
		t.Fatal("missing schema accepted")
	}
}

func TestLongRetryHintRespectsDeadline(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.Header().Set("Retry-After", "600")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, err := newTestClient(srv.URL).Complete(ctx, Request{})
	if !errors.Is(err, ErrRateLimited) || attempts.Load() != 1 {
		t.Fatalf("err=%v attempts=%d", err, attempts.Load())
	}
}

// ── response parsing ─────────────────────────────────────────

// Small models routinely ignore "JSON only" and wrap the object in
// fences or a sentence, which is the most common cause of parse
// failures in the scoring path.
func TestExtractJSON(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"bare object", `{"a":1}`, `{"a":1}`},
		{"surrounding whitespace", "  \n{\"a\":1}\n ", `{"a":1}`},
		{
			"markdown fenced",
			"```json\n{\"scores\":[{\"variant\":1}]}\n```",
			`{"scores":[{"variant":1}]}`,
		},
		{
			"prose before and after",
			`Sure! Here is the result: {"a":1} - let me know if you need more.`,
			`{"a":1}`,
		},
		{"nested objects", `{"a":{"b":{"c":2}}}`, `{"a":{"b":{"c":2}}}`},
		{
			// A brace inside a string literal must not close the object.
			"braces inside a string",
			`{"reason":"use } and { carefully"}`,
			`{"reason":"use } and { carefully"}`,
		},
		{
			"escaped quote inside a string",
			`{"reason":"he said \"} \" and stopped"}`,
			`{"reason":"he said \"} \" and stopped"}`,
		},
		{"first of several objects", `{"a":1} {"b":2}`, `{"a":1}`},
		{"unbalanced", `{"a":1`, ""},
		{"no object at all", `just prose`, ""},
		{"empty", ``, ""},
		// Wrapped in an array, the first balanced object is still what
		// comes back - the callers unmarshal an object, not the array.
		{"object inside an array", `[{"a":1}]`, `{"a":1}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ExtractJSON(tc.in); got != tc.want {
				t.Errorf("ExtractJSON(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// Left in place, a reasoning trace becomes part of a published product
// description and its braces defeat JSON extraction.
func TestStripReasoning(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"no trace", "A clean description.", "A clean description."},
		{"single block", "<think>hmm, maybe</think>The answer.", "The answer."},
		{"block after content", "The answer.<think>second guess</think>", "The answer."},
		{"two blocks", "<think>a</think>Middle<think>b</think>End", "MiddleEnd"},
		{
			// Hit the token ceiling mid-thought: everything from the
			// opening tag on is reasoning, not answer.
			"truncated, never closed",
			"Partial answer<think>reasoning that never finishes",
			"Partial answer",
		},
		{"whole response is reasoning", "<think>only thinking</think>", ""},
		{"whitespace trimmed", "  <think>x</think>  Answer  ", "Answer"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := stripReasoning(tc.in); got != tc.want {
				t.Errorf("stripReasoning(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// ── cost accounting ──────────────────────────────────────────

func TestPriceOf(t *testing.T) {
	const million = 1_000_000

	cases := []struct {
		name  string
		model string
		usage usage
		want  float64
	}{
		{
			"known chat model",
			"openai/gpt-oss-120b",
			usage{PromptTokens: million, CompletionTokens: 0},
			0.15,
		},
		{
			"known chat model, output tokens",
			"openai/gpt-oss-120b",
			usage{PromptTokens: 0, CompletionTokens: million},
			0.60,
		},
		{
			// Groq prefixes vision models with the vendor, so matching
			// must be on substring rather than on a prefix.
			"vendor-prefixed model still matches",
			"qwen/qwen3.8-27b",
			usage{PromptTokens: million, CompletionTokens: 0},
			0.80,
		},
		{
			// Deliberately expensive so an unknown model trips the
			// breaker early rather than late.
			"unknown model uses fallback pricing",
			"some-model-we-have-never-seen",
			usage{PromptTokens: million, CompletionTokens: million},
			5.00,
		},
		{"zero usage costs nothing", "openai/gpt-oss-120b", usage{}, 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := priceOf(tc.model, tc.usage)
			if diff := got - tc.want; diff > 1e-9 || diff < -1e-9 {
				t.Errorf("priceOf(%q, %+v) = %v, want %v", tc.model, tc.usage, got, tc.want)
			}
		})
	}
}

func TestParseRetryAfter(t *testing.T) {
	cases := []struct {
		name  string
		value string
		want  time.Duration
	}{
		{"absent", "", 0},
		{"whole seconds", "5", 5 * time.Second},
		{"fractional seconds", "2.5", 2500 * time.Millisecond},
		{"padded", "  3  ", 3 * time.Second},
		{"zero", "0", 0},
		{"negative", "-5", 0},
		{"unparseable", "later", 0},
		// A long limit window must not pin one request open for minutes.
		{"long provider hint", "600", 600 * time.Second},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := http.Header{}
			if tc.value != "" {
				h.Set("Retry-After", tc.value)
			}
			if got := parseRetryAfter(h); got != tc.want {
				t.Errorf("parseRetryAfter(%q) = %v, want %v", tc.value, got, tc.want)
			}
		})
	}
}

// The estimated usage guard must reject calls before contacting the provider.
func TestComplete_CircuitBreakerOpenAtLimit(t *testing.T) {
	var called atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := &Client{apiKey: "test-key", baseURL: srv.URL, model: defaultGroqModel, limiter: &testLimiter{}}
	c.costLimitUSD = 1.0
	c.costMicro.Store(1_000_000) // exactly at the limit

	_, err := c.Complete(context.Background(), Request{Feature: "copy_gen", User: "hi"})
	if !errors.Is(err, ErrCostLimit) {
		t.Errorf("error = %v, want ErrCostLimit", err)
	}
	if n := called.Load(); n != 0 {
		t.Errorf("provider was called %d times with the breaker open, want 0", n)
	}
}

func TestStats_ReportsBreakerState(t *testing.T) {
	c := &Client{apiKey: "test-key", model: defaultGroqModel, limiter: &testLimiter{}}
	c.costLimitUSD = 10.0

	c.costMicro.Store(4_000_000) // $4 of $10
	stats := c.Stats(context.Background())
	if stats.CircuitBreakerOpen {
		t.Error("breaker open at $4 of $10, want closed")
	}
	if diff := stats.CostRemainingUSD - 6.0; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("CostRemainingUSD = %v, want 6", stats.CostRemainingUSD)
	}

	c.costMicro.Store(12_000_000) // over budget
	stats = c.Stats(context.Background())
	if !stats.CircuitBreakerOpen {
		t.Error("breaker closed at $12 of $10, want open")
	}
	// Remaining budget must never read negative on a dashboard.
	if stats.CostRemainingUSD != 0 {
		t.Errorf("CostRemainingUSD = %v, want 0", stats.CostRemainingUSD)
	}
}

// A client with no API key must fail fast rather than take the process
// down: AI features degrade to no-ops.
func TestComplete_DisabledClient(t *testing.T) {
	c := &Client{}

	if c.Enabled() {
		t.Error("Enabled() = true on a client with no API key")
	}
	if _, err := c.Complete(context.Background(), Request{User: "hi"}); !errors.Is(err, ErrDisabled) {
		t.Errorf("error = %v, want ErrDisabled", err)
	}
}

// ── provider transport ───────────────────────────────────────

func newTestClient(baseURL string) *Client {
	c := &Client{apiKey: "test-key", baseURL: baseURL, model: defaultGroqModel, limiter: &testLimiter{}}
	c.costLimitUSD = defaultCostLimitUSD
	return c
}

func TestComplete_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Errorf("Authorization = %q, want %q", got, "Bearer test-key")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"choices":[{"finish_reason":"stop","message":{"content":"<think>weighing it up</think>A tidy description."}}],
			"usage":{"prompt_tokens":100,"completion_tokens":50}
		}`))
	}))
	defer srv.Close()

	c := newTestClient(srv.URL)
	got, err := c.Complete(context.Background(), Request{Feature: "copy_gen", User: "describe this"})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if got != "A tidy description." {
		t.Errorf("content = %q, want %q", got, "A tidy description.")
	}

	// A successful call must be metered.
	if n := c.requests.Load(); n != 1 {
		t.Errorf("requests = %d, want 1", n)
	}
	if c.costMicro.Load() == 0 {
		t.Error("cost accumulator did not move after a billed call")
	}
}

// Groq's free tier allows ~30 requests/minute and a copy generation
// burst is six calls, so 429s are routine rather than exceptional.
func TestComplete_RetriesOnRateLimit(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if attempts.Add(1) == 1 {
			w.Header().Set("Retry-After", "0.001")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"message":"rate limit reached"}}`))
			return
		}
		_, _ = w.Write([]byte(`{
			"choices":[{"finish_reason":"stop","message":{"content":"second time lucky"}}],
			"usage":{"prompt_tokens":10,"completion_tokens":5}
		}`))
	}))
	defer srv.Close()

	got, err := newTestClient(srv.URL).
		Complete(context.Background(), Request{Feature: "copy_gen", User: "hi"})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if got != "second time lucky" {
		t.Errorf("content = %q, want %q", got, "second time lucky")
	}
	if n := attempts.Load(); n != 2 {
		t.Errorf("provider attempts = %d, want 2", n)
	}
}

// A 400 is the provider telling us the request is wrong. Retrying it
// burns rate-limit budget for a call that cannot succeed.
func TestComplete_DoesNotRetryClientError(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"model not found"}}`))
	}))
	defer srv.Close()

	_, err := newTestClient(srv.URL).
		Complete(context.Background(), Request{Feature: "copy_gen", User: "hi"})
	if err == nil {
		t.Fatal("Complete: got nil error, want failure")
	}
	if !strings.Contains(err.Error(), "model not found") {
		t.Errorf("error = %v, want it to carry the provider message", err)
	}
	if n := attempts.Load(); n != 1 {
		t.Errorf("provider attempts = %d, want 1 (no retry on 4xx)", n)
	}
}

func TestComplete_NoChoicesReturned(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[],"usage":{}}`))
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, err := newTestClient(srv.URL).Complete(ctx, Request{User: "hi"}); err == nil {
		t.Error("Complete: got nil error on an empty choices array, want failure")
	}
}

// ── small helpers ────────────────────────────────────────────

func TestEnvOr(t *testing.T) {
	t.Setenv("OWNSTALL_TEST_MODEL", "  configured-model  ")
	if got := envOr("OWNSTALL_TEST_MODEL", "fallback"); got != "configured-model" {
		t.Errorf("envOr = %q, want %q", got, "configured-model")
	}

	t.Setenv("OWNSTALL_TEST_MODEL", "   ")
	if got := envOr("OWNSTALL_TEST_MODEL", "fallback"); got != "fallback" {
		t.Errorf("envOr on a whitespace-only value = %q, want %q", got, "fallback")
	}

	if got := envOr("OWNSTALL_TEST_UNSET", "fallback"); got != "fallback" {
		t.Errorf("envOr on an unset key = %q, want %q", got, "fallback")
	}
}

// Empty identifiers must reach Postgres as NULL: "" is not a valid uuid
// and would fail the insert.
func TestNullableColumns(t *testing.T) {
	if got := nullableUUID(""); got != nil {
		t.Errorf("nullableUUID(\"\") = %v, want nil", got)
	}
	if got := nullableUUID("abc"); got != "abc" {
		t.Errorf("nullableUUID(%q) = %v, want %q", "abc", got, "abc")
	}
	if got := nullableText(""); got != nil {
		t.Errorf("nullableText(\"\") = %v, want nil", got)
	}
	if got := nullableText("ref"); got != "ref" {
		t.Errorf("nullableText(%q) = %v, want %q", "ref", got, "ref")
	}
}

func TestMath0(t *testing.T) {
	if got := math0(-1.5); got != 0 {
		t.Errorf("math0(-1.5) = %v, want 0", got)
	}
	if got := math0(2.5); got != 2.5 {
		t.Errorf("math0(2.5) = %v, want 2.5", got)
	}
}

func TestNewClient_DisabledWithoutKeys(t *testing.T) {
	t.Setenv("GROQ_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")

	c := NewClient(nil)
	if c == nil {
		t.Fatal("NewClient returned nil; it must never panic or return nil")
	}
	if c.Enabled() {
		t.Error("Enabled() = true with no provider keys set")
	}
	// The budget must still be sane so the breaker is not wedged open at $0.
	if c.costLimitUSD != defaultCostLimitUSD {
		t.Errorf("costLimitUSD = %v, want %v", c.costLimitUSD, defaultCostLimitUSD)
	}
}
