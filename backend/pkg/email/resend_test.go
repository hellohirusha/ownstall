package email

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/mail"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestResendValidateConfiguration(t *testing.T) {
	cases := []struct {
		name   string
		client *ResendClient
		want   string
	}{
		{name: "nil client", want: "RESEND_API_KEY"},
		{name: "missing key", client: &ResendClient{}, want: "RESEND_API_KEY"},
		{name: "blank key", client: &ResendClient{apiKey: "  "}, want: "RESEND_API_KEY"},
		{name: "missing sender", client: &ResendClient{apiKey: "key"}, want: "EMAIL_FROM"},
		{name: "invalid sender", client: &ResendClient{apiKey: "key", fromEmail: "invalid"}, want: "EMAIL_FROM"},
		{name: "invalid reply-to", client: &ResendClient{apiKey: "key", fromEmail: "sender@example.com", replyTo: "invalid"}, want: "EMAIL_REPLY_TO"},
		{name: "valid", client: &ResendClient{apiKey: "key", fromEmail: "sender@example.com"}},
		{name: "valid reply-to", client: &ResendClient{apiKey: "key", fromEmail: "sender@example.com", replyTo: "Support <support@example.com>"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.client.ValidateConfiguration()
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %s configuration error, got %v", tc.want, err)
			}
		})
	}
}

func TestResendSendUsesConfiguredIdentity(t *testing.T) {
	t.Setenv("RESEND_API_KEY", "test-key")
	t.Setenv("EMAIL_FROM", "noreply@ownstall.hirusha.space")
	t.Setenv("EMAIL_FROM_NAME", "Ownstall, Marketplace")
	t.Setenv("EMAIL_REPLY_TO", "Support <support@ownstall.hirusha.space>")

	client := NewResendClient()
	var received SendEmailRequest
	client.httpClient = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != "https://api.resend.com/emails" || req.Method != http.MethodPost {
			t.Fatalf("unexpected request: %s %s", req.Method, req.URL)
		}
		if req.Header.Get("Authorization") != "Bearer test-key" {
			t.Fatal("missing provider authorization")
		}
		if err := json.NewDecoder(req.Body).Decode(&received); err != nil {
			t.Fatal(err)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"id":"email-123"}`))}, nil
	})}

	result, err := client.Send(context.Background(), SendEmailRequest{
		To: []string{"buyer@example.com"}, Subject: "Order confirmation", HTML: "<p>Confirmed</p>",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.ID != "email-123" {
		t.Fatalf("unexpected message ID: %q", result.ID)
	}
	from, err := mail.ParseAddress(received.From)
	if err != nil || from.Address != "noreply@ownstall.hirusha.space" || from.Name != "Ownstall, Marketplace" {
		t.Fatalf("unexpected sender %q: %v", received.From, err)
	}
	replyTo, err := mail.ParseAddress(received.ReplyTo)
	if err != nil || replyTo.Address != "support@ownstall.hirusha.space" {
		t.Fatalf("unexpected reply-to %q: %v", received.ReplyTo, err)
	}
	if len(received.To) != 1 || received.To[0] != "buyer@example.com" {
		t.Fatalf("unexpected recipients: %v", received.To)
	}
}

func TestResendSendPreservesExplicitIdentity(t *testing.T) {
	client := &ResendClient{apiKey: "test-key", fromEmail: "invalid", replyTo: "invalid"}
	client.httpClient = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		var received SendEmailRequest
		if err := json.NewDecoder(req.Body).Decode(&received); err != nil {
			t.Fatal(err)
		}
		if received.From != "Seller <seller@example.com>" || received.ReplyTo != "help@example.com" {
			t.Fatalf("explicit identity changed: from=%q reply-to=%q", received.From, received.ReplyTo)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"id":"email-123"}`))}, nil
	})}
	_, err := client.Send(context.Background(), SendEmailRequest{
		From: "Seller <seller@example.com>", ReplyTo: "help@example.com", To: []string{"buyer@example.com"},
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestResendSendRejectsInvalidIdentityBeforeProviderCall(t *testing.T) {
	cases := []struct {
		name    string
		from    string
		replyTo string
		request SendEmailRequest
		want    string
	}{
		{name: "missing sender", want: "EMAIL_FROM"},
		{name: "invalid sender", from: "Ownstall", want: "EMAIL_FROM"},
		{name: "invalid default reply-to", from: "noreply@example.com", replyTo: "bad", want: "EMAIL_REPLY_TO"},
		{name: "invalid explicit sender", from: "noreply@example.com", request: SendEmailRequest{From: "bad"}, want: "email sender"},
		{name: "invalid explicit reply-to", from: "noreply@example.com", request: SendEmailRequest{ReplyTo: "bad"}, want: "reply-to"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := &ResendClient{apiKey: "test-key", fromEmail: tc.from, replyTo: tc.replyTo}
			client.httpClient = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				t.Fatal("provider called despite invalid configuration")
				return nil, nil
			})}
			_, err := client.Send(context.Background(), tc.request)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %q configuration error, got %v", tc.want, err)
			}
		})
	}
}

func TestResendSendOmitsUnsetReplyTo(t *testing.T) {
	client := &ResendClient{apiKey: "test-key", fromEmail: "noreply@example.com"}
	client.httpClient = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		var received map[string]any
		if err := json.NewDecoder(req.Body).Decode(&received); err != nil {
			t.Fatal(err)
		}
		if _, present := received["reply_to"]; present {
			t.Fatal("unset reply-to included in provider payload")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"id":"email-123"}`))}, nil
	})}
	if _, err := client.Send(context.Background(), SendEmailRequest{To: []string{"buyer@example.com"}}); err != nil {
		t.Fatal(err)
	}
}
