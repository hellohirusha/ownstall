package services

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestCopyScoresValidateEveryVariant(t *testing.T) {
	valid := `{"variant":1,"accuracy":0.9,"conversion":0.8,"clarity":0.7,"length":0.6,"reason":"supported"}`
	values, err := parseCopyScores(`{"scores":[`+valid+`]}`, 1)
	if err != nil || len(values) != 1 || values[0] < 0.779 || values[0] > 0.781 {
		t.Fatalf("values=%v err=%v", values, err)
	}
	for _, raw := range []string{
		`{"scores":[` + valid + `,` + valid + `]}`,
		`{"scores":[]}`,
		`{"scores":[{"variant":1}]}`,
		`{"scores":[` + strings.Replace(valid, `"accuracy":0.9`, `"accuracy":1.1`, 1) + `]}`,
		`{"scores":[` + strings.Replace(valid, `"accuracy":0.9`, `"accuracy":null`, 1) + `]}`,
	} {
		if _, err := parseCopyScores(raw, 1); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	if _, err := parseCopyScores(`{"scores":[`+valid+`,`+valid+`]}`, 2); err == nil {
		t.Fatal("duplicate index accepted")
	}
}

func TestSupportDraftRequiresExplicitEscalation(t *testing.T) {
	valid := `{"reply":"Please contact support.","confidence":0.99,"reasoning":"Needs order details","should_escalate":true}`
	draft, err := parseSupportDraft(valid)
	if err != nil || !draft.ShouldEscalate {
		t.Fatal(draft, err)
	}
	for _, raw := range []string{
		`{"reply":"Hello","confidence":0.99,"reasoning":"Known"}`,
		strings.Replace(valid, `true`, `null`, 1),
		strings.Replace(valid, `0.99`, `-0.1`, 1),
		strings.Replace(valid, `Please contact support.`, strings.Repeat("word ", 151), 1),
	} {
		if _, err := parseSupportDraft(raw); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	draft.ShouldEscalate = false
	if shouldSendDraft(draft, DefaultAutoReplyConfig) {
		t.Fatal("default sent a draft")
	}
	if !shouldSendDraft(draft, AutoReplyConfig{AutoSendAboveThreshold: 0.9}) {
		t.Fatal("explicit send threshold ignored")
	}
	draft.ShouldEscalate = true
	if shouldSendDraft(draft, AutoReplyConfig{AutoSendAboveThreshold: 0.9}) {
		t.Fatal("escalated draft sent")
	}
}

func TestImageAssessmentRejectsIncompleteOrUnknownVerdicts(t *testing.T) {
	for _, raw := range []string{
		`{"issues":[],"suggestion":"Fine"}`,
		`{"score":1.1,"issues":[],"suggestion":"Fine"}`,
		`{"score":0.8,"issues":["invented"],"suggestion":"Fine"}`,
		`{"score":0.8,"issues":["blurry","blurry"],"suggestion":"Fine"}`,
		`{"score":0.8,"issues":null,"suggestion":"Fine"}`,
		`{"score":0.8,"issues":[],"suggestion":"Fine","extra":true}`,
	} {
		if _, err := parseImageAssessment(raw); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	if _, err := parseImageAssessment(`{"score":0.8,"issues":[],"suggestion":"Keep this image"}`); err != nil {
		t.Fatal(err)
	}
}

func TestImageBatchReportsAllFailuresAndKeepsPartialSuccess(t *testing.T) {
	failure := errors.New("quota unavailable")
	results, err := collectImageResults(context.Background(), []string{"a", "b"}, func(context.Context, string) (*ImageQAResult, error) { return nil, failure })
	if len(results) != 0 || !errors.Is(err, failure) {
		t.Fatalf("results=%v err=%v", results, err)
	}
	results, err = collectImageResults(context.Background(), []string{"a", "b"}, func(_ context.Context, url string) (*ImageQAResult, error) {
		if url == "a" {
			return nil, failure
		}
		return &ImageQAResult{ImageURL: url}, nil
	})
	if err != nil || len(results) != 1 || results[0].ImageURL != "b" {
		t.Fatalf("results=%v err=%v", results, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = collectImageResults(ctx, []string{"a"}, func(context.Context, string) (*ImageQAResult, error) {
		t.Error("called after cancellation")
		return nil, nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
