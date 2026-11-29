package services

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hellohirusha/ownstall/pkg/ai"
)

type ImageQAService struct {
	DB *pgxpool.Pool
	AI *ai.Client
}

const imagePassThreshold = 0.6

const maxImageBytes = 4 << 20

var imageClient = &http.Client{Timeout: 30 * time.Second}

type ImageQAResult struct {
	QualityScore float64  `json:"score"`
	Issues       []string `json:"issues"`
	Suggestion   string   `json:"suggestion"`
	ImageURL     string   `json:"-"`
	Passed       bool     `json:"-"`
}

const imageQAPrompt = `Analyse this product photo for e-commerce use.

Judge it on:
- Resolution: enough detail to show the product?
- Lighting: well lit, no harsh shadows or blown highlights?
- Background: clean (white, neutral) or a deliberate lifestyle setting?
- Sharpness: is the product in focus?
- Framing: centred and well cropped?
- Presentation: does it look professional?

Use only these issue codes: blurry, low_resolution, poor_lighting,
cluttered_background, bad_cropping, watermark, text_overlay,
not_a_product_photo

Respond with JSON only:
{"score": 0.85, "issues": ["poor_lighting"], "suggestion": "one specific fix"}`

func (s *ImageQAService) AnalyzeProductImage(
	ctx context.Context, tenantID, productID, imageURL string,
) (*ImageQAResult, error) {
	if !s.AI.Enabled() {
		return nil, ai.ErrDisabled
	}

	data, contentType, err := downloadImage(ctx, downscale(imageURL))
	if err != nil {
		return nil, fmt.Errorf("failed to download image: %w", err)
	}

	dataURI := fmt.Sprintf("data:%s;base64,%s", contentType,
		base64.StdEncoding.EncodeToString(data))

	response, err := s.AI.CompleteJSON(ctx, ai.Request{
		Feature:     "image_qa",
		TenantID:    tenantID,
		ReferenceID: productID,
		Model:       s.AI.VisionModel(),
		User:        imageQAPrompt,
		Images:      []ai.Image{{DataURI: dataURI}},
		Temperature: 0.2,

		ReasoningEffort: "none",
		MaxTokens:       400,
		Schema:          imageAssessmentSchema,
		Validate: func(raw string) error {
			_, err := parseImageAssessment(raw)
			return err
		},
	})
	if err != nil {
		return nil, fmt.Errorf("image analysis failed: %w", err)
	}

	result, err := parseImageAssessment(response)
	if err != nil {
		return nil, fmt.Errorf("failed to parse image QA response: %w", err)
	}

	result.Passed = result.QualityScore >= imagePassThreshold
	result.ImageURL = imageURL
	if result.Issues == nil {
		result.Issues = []string{}
	}

	if err := s.store(ctx, tenantID, productID, imageURL, &result); err != nil {

		fmt.Printf("image_qa: failed to store result for product %s: %v\n", productID, err)
	}

	return &result, nil
}

func (s *ImageQAService) AnalyzeProductImages(
	ctx context.Context, tenantID, productID string,
) ([]*ImageQAResult, error) {
	rows, err := s.DB.Query(ctx, `
        SELECT pi.url
        FROM product_images pi
        JOIN products p ON p.id = pi.product_id
        WHERE pi.product_id = $1 AND p.tenant_id = $2
        ORDER BY pi.position ASC
    `, productID, tenantID)
	if err != nil {
		return nil, fmt.Errorf("failed to list product images: %w", err)
	}

	var urls []string
	for rows.Next() {
		var url string
		if err := rows.Scan(&url); err != nil {
			rows.Close()
			return nil, fmt.Errorf("failed to scan image url: %w", err)
		}
		urls = append(urls, url)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read product images: %w", err)
	}

	return collectImageResults(ctx, urls, func(ctx context.Context, url string) (*ImageQAResult, error) {
		return s.AnalyzeProductImage(ctx, tenantID, productID, url)
	})
}

func collectImageResults(ctx context.Context, urls []string, analyze func(context.Context, string) (*ImageQAResult, error)) ([]*ImageQAResult, error) {
	results := make([]*ImageQAResult, 0, len(urls))
	var firstFailure error
	for _, url := range urls {
		if err := ctx.Err(); err != nil {
			return results, err
		}
		result, err := analyze(ctx, url)
		if err != nil {
			if firstFailure == nil {
				firstFailure = err
			}
			fmt.Printf("image_qa: %s failed: %v\n", url, err)
			continue
		}
		results = append(results, result)
	}

	if len(results) == 0 && firstFailure != nil {
		return nil, firstFailure
	}
	return results, nil
}

func (s *ImageQAService) store(
	ctx context.Context, tenantID, productID, imageURL string, result *ImageQAResult,
) error {
	_, err := s.DB.Exec(ctx, `
        INSERT INTO image_qa_results
            (tenant_id, product_id, image_url, quality_score, issues, suggestion, passed)
        VALUES ($1, $2, $3, $4, $5, $6, $7)
        ON CONFLICT (product_id, image_url) DO UPDATE
        SET quality_score = EXCLUDED.quality_score,
            issues        = EXCLUDED.issues,
            suggestion    = EXCLUDED.suggestion,
            passed        = EXCLUDED.passed,
            created_at    = NOW()
    `, tenantID, productID, imageURL, result.QualityScore,
		result.Issues,
		result.Suggestion, result.Passed)
	if err != nil {
		return fmt.Errorf("failed to store image QA result: %w", err)
	}
	return nil
}

func downscale(rawURL string) string {
	const marker = "/image/upload/"
	if !strings.Contains(rawURL, "res.cloudinary.com") {
		return rawURL
	}
	idx := strings.Index(rawURL, marker)
	if idx < 0 {
		return rawURL
	}

	return rawURL[:idx+len(marker)] + "w_768,c_limit,q_auto/" + rawURL[idx+len(marker):]
}

func downloadImage(ctx context.Context, url string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", err
	}

	resp, err := imageClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("HTTP %d downloading image", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > maxImageBytes {
		return nil, "", fmt.Errorf("image exceeds %d byte limit", maxImageBytes)
	}

	contentType := strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0])
	if !strings.HasPrefix(contentType, "image/") {
		return nil, "", fmt.Errorf("URL is not an image (content type %q)", contentType)
	}

	return data, contentType, nil
}
