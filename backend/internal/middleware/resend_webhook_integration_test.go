package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hellohirusha/ownstall/internal/handlers"
	"github.com/hellohirusha/ownstall/internal/middleware"
)

func TestResendWebhookRejectsUnsignedDeliveryEvent(t *testing.T) {
	handler := &handlers.EmailTrackingHandler{}
	req := httptest.NewRequest(http.MethodPost, "/webhooks/resend", strings.NewReader(`{"type":"email.test","data":{"email_id":"email-test"}}`))
	rec := httptest.NewRecorder()
	middleware.ResendWebhook("whsec_c2VjcmV0LXRlc3Qta2V5")(http.HandlerFunc(handler.HandleResendWebhook)).ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unsigned webhook status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
}
