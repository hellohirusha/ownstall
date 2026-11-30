package middleware

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

const testResendSecret = "whsec_c2VjcmV0LXRlc3Qta2V5"

func signResendRequest(req *http.Request, body, secret string, timestamp time.Time) {
	key, _ := resendWebhookKey(secret)
	id := "msg_test"
	stamp := strconv.FormatInt(timestamp.Unix(), 10)
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(id + "." + stamp + "." + body))
	req.Header.Set("svix-id", id)
	req.Header.Set("svix-timestamp", stamp)
	req.Header.Set("svix-signature", "v1,"+base64.StdEncoding.EncodeToString(mac.Sum(nil)))
}

func TestVerifyResendWebhookPublishedVector(t *testing.T) {
	key, err := resendWebhookKey("whsec_plJ3nmyCDGBKInavdOK15jsl")
	if err != nil {
		t.Fatal(err)
	}
	headers := http.Header{}
	headers.Set("svix-id", "msg_loFOjxBNrRLzqYUf")
	headers.Set("svix-timestamp", "1731705121")
	headers.Set("svix-signature", "v1,rAvfW3dJ/X/qxhsaXPOyyCGmRKsaKWcsNccKXlIktD0=")
	if !verifyResendWebhook(key, headers, []byte(`{"event_type":"ping","data":{"success":true}}`), time.Unix(1731705121, 0)) {
		t.Fatal("published Svix signature vector was rejected")
	}
}

func TestResendWebhookValidation(t *testing.T) {
	const body = `{"type":"email.delivered","data":{"email_id":"email-test"}}`
	cases := []struct {
		name       string
		secret     string
		body       string
		modify     func(*http.Request)
		wantStatus int
	}{
		{name: "valid", secret: testResendSecret, body: body, wantStatus: http.StatusNoContent},
		{name: "multiple signatures", secret: testResendSecret, body: body, modify: func(r *http.Request) {
			r.Header.Set("svix-signature", "v2,aW52YWxpZA== v1,aW52YWxpZA== "+r.Header.Get("svix-signature"))
		}, wantStatus: http.StatusNoContent},
		{name: "tampered body", secret: testResendSecret, body: body + " ", wantStatus: http.StatusUnauthorized},
		{name: "missing headers", secret: testResendSecret, body: body, modify: func(r *http.Request) {
			r.Header = http.Header{}
		}, wantStatus: http.StatusUnauthorized},
		{name: "missing id", secret: testResendSecret, body: body, modify: func(r *http.Request) {
			r.Header.Del("svix-id")
		}, wantStatus: http.StatusUnauthorized},
		{name: "malformed timestamp", secret: testResendSecret, body: body, modify: func(r *http.Request) {
			r.Header.Set("svix-timestamp", "not-a-time")
		}, wantStatus: http.StatusUnauthorized},
		{name: "old timestamp", secret: testResendSecret, body: body, modify: func(r *http.Request) {
			signResendRequest(r, body, testResendSecret, time.Now().Add(-6*time.Minute))
		}, wantStatus: http.StatusUnauthorized},
		{name: "future timestamp", secret: testResendSecret, body: body, modify: func(r *http.Request) {
			signResendRequest(r, body, testResendSecret, time.Now().Add(6*time.Minute))
		}, wantStatus: http.StatusUnauthorized},
		{name: "wrong secret", secret: "whsec_b3RoZXIta2V5", body: body, wantStatus: http.StatusUnauthorized},
		{name: "missing configuration", body: body, wantStatus: http.StatusServiceUnavailable},
		{name: "invalid configuration", secret: "not-a-secret", body: body, wantStatus: http.StatusServiceUnavailable},
		{name: "empty key", secret: "whsec_", body: body, wantStatus: http.StatusServiceUnavailable},
		{name: "oversized body", secret: testResendSecret, body: strings.Repeat("x", resendWebhookBodyLimit+1), wantStatus: http.StatusRequestEntityTooLarge},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/webhooks/resend", strings.NewReader(tc.body))
			signResendRequest(req, body, testResendSecret, time.Now())
			if tc.modify != nil {
				tc.modify(req)
			}
			called := false
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				got, err := io.ReadAll(r.Body)
				if err != nil || string(got) != tc.body {
					t.Fatalf("downstream body = %q, error = %v", got, err)
				}
				w.WriteHeader(http.StatusNoContent)
			})
			rec := httptest.NewRecorder()
			ResendWebhook(tc.secret)(next).ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if called != (tc.wantStatus == http.StatusNoContent) {
				t.Fatalf("downstream called = %v", called)
			}
		})
	}
}
