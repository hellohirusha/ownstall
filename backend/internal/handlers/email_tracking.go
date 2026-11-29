package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"
)

type EmailTrackingHandler struct {
	DB *pgxpool.Pool
}

var trackingPixel = []byte{
	0x47, 0x49, 0x46, 0x38, 0x39, 0x61,
	0x01, 0x00, 0x01, 0x00, 0x80, 0x00, 0x00,
	0x00, 0x00, 0x00, 0xff, 0xff, 0xff,
	0x21, 0xf9, 0x04, 0x01, 0x00, 0x00, 0x00, 0x00,
	0x2c, 0x00, 0x00, 0x00, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00,
	0x02, 0x02, 0x44, 0x01, 0x00,
	0x3b,
}

func (h *EmailTrackingHandler) HandleOpen(w http.ResponseWriter, r *http.Request) {
	logID := r.URL.Query().Get("log_id")
	if logID != "" {

		if _, err := h.DB.Exec(r.Context(), `
            UPDATE email_logs
            SET status = 'opened', opened_at = COALESCE(opened_at, NOW())
            WHERE id = $1 AND status IN ('queued', 'sent', 'delivered')
        `, logID); err != nil {
			fmt.Printf("ERROR: failed to record open for log %s: %v\n", logID, err)
		}
	}

	w.Header().Set("Content-Type", "image/gif")
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(trackingPixel)
}

type resendWebhookEvent struct {
	Type string `json:"type"`
	Data struct {
		EmailID string `json:"email_id"`
		Click   struct {
			Link string `json:"link"`
		} `json:"click"`
	} `json:"data"`
}

func (h *EmailTrackingHandler) HandleResendWebhook(w http.ResponseWriter, r *http.Request) {
	var event resendWebhookEvent
	if err := json.NewDecoder(r.Body).Decode(&event); err != nil {
		http.Error(w, `{"error":"invalid payload"}`, http.StatusBadRequest)
		return
	}

	if event.Data.EmailID == "" {
		w.WriteHeader(http.StatusOK)
		return
	}

	ctx := r.Context()

	switch event.Type {
	case "email.delivered":
		if _, err := h.DB.Exec(ctx, `
            UPDATE email_logs
            SET status = 'delivered'
            WHERE resend_message_id = $1 AND status IN ('queued', 'sent')
        `, event.Data.EmailID); err != nil {
			fmt.Printf("ERROR: resend webhook (delivered) for %s: %v\n", event.Data.EmailID, err)
		}

	case "email.opened":
		if _, err := h.DB.Exec(ctx, `
            UPDATE email_logs
            SET status = 'opened', opened_at = COALESCE(opened_at, NOW())
            WHERE resend_message_id = $1 AND status IN ('queued', 'sent', 'delivered')
        `, event.Data.EmailID); err != nil {
			fmt.Printf("ERROR: resend webhook (opened) for %s: %v\n", event.Data.EmailID, err)
		}

	case "email.clicked":
		if _, err := h.DB.Exec(ctx, `
            UPDATE email_logs
            SET status = 'clicked',
                clicked_at = COALESCE(clicked_at, NOW()),
                clicked_url = $2
            WHERE resend_message_id = $1
        `, event.Data.EmailID, event.Data.Click.Link); err != nil {
			fmt.Printf("ERROR: resend webhook (clicked) for %s: %v\n", event.Data.EmailID, err)
		}

	case "email.bounced":
		if _, err := h.DB.Exec(ctx, `
            UPDATE email_logs
            SET status = 'bounced', bounced_at = NOW()
            WHERE resend_message_id = $1
        `, event.Data.EmailID); err != nil {
			fmt.Printf("ERROR: resend webhook (bounced) for %s: %v\n", event.Data.EmailID, err)
		}
		h.suppress(ctx, event.Data.EmailID, "bounce")

	case "email.complained":
		if _, err := h.DB.Exec(ctx, `
            UPDATE email_logs
            SET status = 'complained', complained_at = NOW()
            WHERE resend_message_id = $1
        `, event.Data.EmailID); err != nil {
			fmt.Printf("ERROR: resend webhook (complained) for %s: %v\n", event.Data.EmailID, err)
		}
		h.suppress(ctx, event.Data.EmailID, "complaint")

	default:

	}

	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"received":true}`))
}

func (h *EmailTrackingHandler) suppress(ctx context.Context, resendID, reason string) {
	if _, err := h.DB.Exec(ctx, `
        INSERT INTO email_suppressions (tenant_id, email, reason)
        SELECT tenant_id, to_email, $2
        FROM email_logs
        WHERE resend_message_id = $1
        ON CONFLICT (tenant_id, email) DO NOTHING
    `, resendID, reason); err != nil {
		fmt.Printf("ERROR: failed to suppress recipient of %s (%s): %v\n", resendID, reason, err)
	}
}
