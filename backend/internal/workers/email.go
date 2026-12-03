package workers

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/hellohirusha/ownstall/pkg/email"
	"github.com/hellohirusha/ownstall/pkg/queue"
	"github.com/hellohirusha/ownstall/pkg/telemetry"
)

type EmailStore interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

type EmailSender interface {
	Send(context.Context, email.SendEmailRequest) (*email.SendEmailResponse, error)
}

type EmailWorker struct {
	DB     EmailStore
	Sender EmailSender
	APIURL string
}

func (w *EmailWorker) Process(ctx context.Context, job *queue.Job) error {
	if w == nil || w.DB == nil || w.Sender == nil {
		return fmt.Errorf("email worker is not configured")
	}
	if job == nil {
		return fmt.Errorf("invalid email job")
	}

	var payload queue.EmailJobPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return fmt.Errorf("invalid job payload: %w", err)
	}

	var suppressedCount int
	if err := w.DB.QueryRow(ctx, `
        SELECT COUNT(*) FROM email_suppressions
        WHERE tenant_id = $1 AND email = $2
    `, payload.TenantID, payload.ToEmail).Scan(&suppressedCount); err != nil {
		return fmt.Errorf("suppression check failed: %w", err)
	}

	if suppressedCount > 0 {
		if payload.LogID != "" {
			if _, err := w.DB.Exec(ctx, `
                UPDATE email_logs SET status = 'failed', error_message = 'suppressed'
                WHERE id = $1 AND tenant_id = $2
            `, payload.LogID, payload.TenantID); err != nil {
				log.Printf("failed to mark log %s suppressed: %v", payload.LogID, err)
			}
		}
		log.Printf("Suppressed email to %s", payload.ToEmail)
		return nil
	}

	var slug, subject, htmlBody string
	if err := w.DB.QueryRow(ctx, `
        SELECT slug, subject, html_body FROM email_templates
        WHERE id = $1 AND tenant_id = $2
	`, payload.TemplateID, payload.TenantID).Scan(&slug, &subject, &htmlBody); err != nil {
		return fmt.Errorf("template %s not found: %w", payload.TemplateID, err)
	}

	renderedSubject, err := email.RenderTemplate(subject, payload.Variables)
	if err != nil {
		return fmt.Errorf("subject render error: %w", err)
	}
	renderedBody, err := email.RenderTemplate(htmlBody, payload.Variables)
	if err != nil {
		return fmt.Errorf("body render error: %w", err)
	}
	if slug == "order_confirmation" {
		// Older tenants keep their seeded template in the database. Normalize the
		// empty-name greeting at send time so those templates render without a gap.
		renderedBody = strings.ReplaceAll(renderedBody, "Hi ,", "Hi,")
	}
	renderedBody += email.OpenTrackingPixel(w.APIURL, payload.LogID)
	if slug == "order_confirmation" {
		renderedBody = email.WrapOrderConfirmation(renderedBody, payload.Variables)
	}

	to := payload.ToEmail
	if payload.ToName != "" {
		to = fmt.Sprintf("%s <%s>", payload.ToName, payload.ToEmail)
	}
	result, err := w.Sender.Send(ctx, email.SendEmailRequest{
		To:      []string{to},
		Subject: renderedSubject,
		HTML:    renderedBody,
		Tags: []email.Tag{
			{Name: "tenant_id", Value: payload.TenantID},
			{Name: "template_id", Value: payload.TemplateID},
		},
	})
	if err != nil {
		if payload.LogID != "" {
			if _, execErr := w.DB.Exec(ctx, `
                UPDATE email_logs
                SET status = 'failed', error_message = $1
                WHERE id = $2 AND tenant_id = $3
            `, err.Error(), payload.LogID, payload.TenantID); execErr != nil {
				log.Printf("failed to mark log %s failed: %v", payload.LogID, execErr)
			}
		}
		telemetry.EmailsSentTotal.WithLabelValues("failed").Inc()
		return fmt.Errorf("resend send failed: %w", err)
	}

	telemetry.EmailsSentTotal.WithLabelValues("sent").Inc()
	if payload.LogID != "" {
		if _, err := w.DB.Exec(ctx, `
            UPDATE email_logs
            SET status = 'sent', resend_message_id = $1, sent_at = NOW()
            WHERE id = $2 AND tenant_id = $3
        `, result.ID, payload.LogID, payload.TenantID); err != nil {
			log.Printf("email sent but failed to update log %s: %v", payload.LogID, err)
		}
	}
	if payload.CampaignID != "" {
		if _, err := w.DB.Exec(ctx, `
            UPDATE email_campaigns SET sent_count = sent_count + 1
            WHERE id = $1 AND tenant_id = $2
        `, payload.CampaignID, payload.TenantID); err != nil {
			log.Printf("failed to update campaign %s sent count: %v", payload.CampaignID, err)
		}
	}
	log.Printf("Email sent to %s (resend id: %s)", payload.ToEmail, result.ID)
	return nil
}
