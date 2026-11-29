package services

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/hellohirusha/ownstall/pkg/ai"
)

func schemaObject(properties map[string]any) map[string]any {
	required := make([]string, 0, len(properties))
	for name := range properties {
		required = append(required, name)
	}
	sort.Strings(required)

	return map[string]any{
		"type":                 "object",
		"properties":           properties,
		"required":             required,
		"additionalProperties": false,
	}
}

func schemaFor(name string, properties map[string]any) *ai.JSONSchema {
	return &ai.JSONSchema{
		Name:   name,
		Strict: true,
		Schema: schemaObject(properties),
	}
}

var copyScoresSchema = schemaFor("copy_scores", map[string]any{
	"scores": map[string]any{
		"type": "array",
		"items": schemaObject(map[string]any{
			"variant":    map[string]any{"type": "integer"},
			"accuracy":   map[string]any{"type": "number"},
			"conversion": map[string]any{"type": "number"},
			"clarity":    map[string]any{"type": "number"},
			"length":     map[string]any{"type": "number"},
			"reason":     map[string]any{"type": "string"},
		}),
	},
})

var supportDraftSchema = schemaFor("support_draft", map[string]any{
	"reply":           map[string]any{"type": "string"},
	"confidence":      map[string]any{"type": "number"},
	"reasoning":       map[string]any{"type": "string"},
	"should_escalate": map[string]any{"type": "boolean"},
})

var imageIssueCodes = []string{
	"blurry",
	"low_resolution",
	"poor_lighting",
	"cluttered_background",
	"bad_cropping",
	"watermark",
	"text_overlay",
	"not_a_product_photo",
}

var imageAssessmentSchema = schemaFor("image_assessment", map[string]any{
	"score": map[string]any{"type": "number"},
	"issues": map[string]any{
		"type": "array",
		"items": map[string]any{
			"type": "string",
			"enum": imageIssueCodes,
		},
	},
	"suggestion": map[string]any{"type": "string"},
})

func decodeRequired(raw string, target any, required ...string) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		return err
	}
	if fields == nil {
		return fmt.Errorf("expected a JSON object")
	}

	for _, name := range required {
		value, exists := fields[name]
		if !exists || strings.TrimSpace(string(value)) == "null" {
			return fmt.Errorf("missing required field %q", name)
		}
	}

	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}

func validScore(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) &&
		value >= 0 && value <= 1
}

func parseCopyScores(raw string, count int) ([]float64, error) {
	var envelope struct {
		Scores []json.RawMessage `json:"scores"`
	}
	if err := decodeRequired(raw, &envelope, "scores"); err != nil {
		return nil, err
	}
	if len(envelope.Scores) != count {
		return nil, fmt.Errorf("expected %d scores", count)
	}

	values := make([]float64, count)
	seen := make([]bool, count)

	for _, item := range envelope.Scores {
		var score struct {
			Variant    int     `json:"variant"`
			Accuracy   float64 `json:"accuracy"`
			Conversion float64 `json:"conversion"`
			Clarity    float64 `json:"clarity"`
			Length     float64 `json:"length"`
			Reason     string  `json:"reason"`
		}

		if err := decodeRequired(
			string(item),
			&score,
			"variant", "accuracy", "conversion", "clarity", "length", "reason",
		); err != nil {
			return nil, err
		}

		index := score.Variant - 1
		if index < 0 || index >= count || seen[index] {
			return nil, fmt.Errorf("invalid or duplicate variant index")
		}
		if !validScore(score.Accuracy) || !validScore(score.Conversion) ||
			!validScore(score.Clarity) || !validScore(score.Length) ||
			strings.TrimSpace(score.Reason) == "" {
			return nil, fmt.Errorf("invalid evaluation score")
		}

		seen[index] = true
		values[index] = (2*score.Accuracy + score.Conversion +
			score.Clarity + score.Length) / 5
	}

	return values, nil
}

type supportDraft struct {
	Reply          string  `json:"reply"`
	Confidence     float64 `json:"confidence"`
	Reasoning      string  `json:"reasoning"`
	ShouldEscalate bool    `json:"should_escalate"`
}

func parseSupportDraft(raw string) (supportDraft, error) {
	var draft supportDraft
	err := decodeRequired(
		raw,
		&draft,
		"reply", "confidence", "reasoning", "should_escalate",
	)
	if err != nil {
		return draft, err
	}

	draft.Reply = strings.TrimSpace(draft.Reply)
	if draft.Reply == "" || len(strings.Fields(draft.Reply)) > 150 ||
		strings.TrimSpace(draft.Reasoning) == "" ||
		!validScore(draft.Confidence) {
		return draft, fmt.Errorf("invalid support draft")
	}
	return draft, nil
}

func parseImageAssessment(raw string) (ImageQAResult, error) {
	var result ImageQAResult
	if err := decodeRequired(
		raw, &result, "score", "issues", "suggestion",
	); err != nil {
		return result, err
	}

	if !validScore(result.QualityScore) ||
		strings.TrimSpace(result.Suggestion) == "" {
		return result, fmt.Errorf("invalid image assessment")
	}

	allowed := make(map[string]bool, len(imageIssueCodes))
	for _, code := range imageIssueCodes {
		allowed[code] = true
	}
	seen := make(map[string]bool)

	for _, issue := range result.Issues {
		if !allowed[issue] || seen[issue] {
			return result, fmt.Errorf("invalid or duplicate image issue")
		}
		seen[issue] = true
	}

	return result, nil
}
