package services

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hellohirusha/ownstall/pkg/ai"
)

type AutoReplyService struct {
	DB            *pgxpool.Pool
	AI            *ai.Client
	TicketService *TicketService
}

type AutoReplyConfig struct {
	AutoSendAboveThreshold float64

	MaxDraftsPerDay int

	BatchSize int
}

var DefaultAutoReplyConfig = AutoReplyConfig{
	AutoSendAboveThreshold: 0,
	MaxDraftsPerDay:        200,
	BatchSize:              5,
}

func (s *AutoReplyService) GenerateDraft(
	ctx context.Context, tenantID, ticketID string, config AutoReplyConfig,
) error {
	if !s.AI.Enabled() {
		return ai.ErrDisabled
	}

	ticket, err := s.TicketService.GetTicketWithMessages(ctx, tenantID, ticketID)
	if err != nil {
		return fmt.Errorf("ticket not found: %w", err)
	}
	if len(ticket.Messages) == 0 {
		return fmt.Errorf("ticket %s has no messages to reply to", ticketID)
	}

	systemPrompt, err := s.buildSystemPrompt(ctx, tenantID)
	if err != nil {
		return err
	}

	var conversation strings.Builder
	for _, msg := range ticket.Messages {
		if msg.IsInternal {
			continue
		}
		speaker := "Customer"
		if msg.AuthorType != "customer" {
			speaker = "Support"
		}
		fmt.Fprintf(&conversation, "%s: %s\n\n", speaker, msg.Body)
	}

	userPrompt := fmt.Sprintf(`Customer email: %s
Subject: %s

Conversation so far:
%s
Write a reply to the customer's most recent message, then rate your own
confidence that it is accurate and complete.

Set should_escalate to true if the reply needs order-specific data, a
refund decision, or anything the knowledge base does not cover.

Respond with JSON only:
{"reply": "...", "confidence": 0.87, "reasoning": "brief", "should_escalate": false}`,
		ticket.CustomerEmail, ticket.Subject, conversation.String())

	response, err := s.AI.CompleteJSON(ctx, ai.Request{
		Feature:         "auto_reply",
		TenantID:        tenantID,
		ReferenceID:     ticketID,
		System:          systemPrompt,
		User:            userPrompt,
		Temperature:     0.3,
		MaxTokens:       1536,
		ReasoningEffort: "low",
		Schema:          supportDraftSchema,
		Validate: func(raw string) error {
			_, err := parseSupportDraft(raw)
			return err
		},
	})
	if err != nil {
		return fmt.Errorf("draft generation failed: %w", err)
	}

	draft, err := parseSupportDraft(response)
	if err != nil {
		return fmt.Errorf("failed to parse draft: %w", err)
	}

	if _, err := s.DB.Exec(ctx, `
        UPDATE tickets
        SET ai_draft_body = $1, ai_draft_confidence = $2, ai_draft_generated_at = NOW()
        WHERE id = $3 AND tenant_id = $4
    `, draft.Reply, draft.Confidence, ticketID, tenantID); err != nil {
		return fmt.Errorf("failed to store draft: %w", err)
	}

	fmt.Printf("auto_reply: drafted ticket %s (confidence %.2f, escalate=%v)\n",
		ticketID, draft.Confidence, draft.ShouldEscalate)

	if !shouldSendDraft(draft, config) {
		return nil
	}

	if err := s.sendAIReply(ctx, tenantID, ticketID, draft.Reply, draft.Confidence); err != nil {
		return fmt.Errorf("auto-send failed: %w", err)
	}

	if err := s.TicketService.UpdateTicketStatus(ctx, tenantID, ticketID, "", "resolved"); err != nil {
		fmt.Printf("auto_reply: failed to resolve ticket %s: %v\n", ticketID, err)
	}

	fmt.Printf("auto_reply: auto-sent reply on ticket %s (confidence %.2f)\n",
		ticketID, draft.Confidence)

	return nil
}

func (s *AutoReplyService) buildSystemPrompt(ctx context.Context, tenantID string) (string, error) {
	var storeName string
	if err := s.DB.QueryRow(ctx,
		"SELECT name FROM tenants WHERE id = $1", tenantID,
	).Scan(&storeName); err != nil {
		return "", fmt.Errorf("tenant %s not found: %w", tenantID, err)
	}

	rows, err := s.DB.Query(ctx, `
        SELECT name, body FROM canned_responses
        WHERE tenant_id = $1
        ORDER BY created_at LIMIT 20
    `, tenantID)
	if err != nil {
		return "", fmt.Errorf("failed to load canned responses: %w", err)
	}
	defer rows.Close()

	var knowledge strings.Builder
	for rows.Next() {
		var name, body string
		if err := rows.Scan(&name, &body); err != nil {
			continue
		}
		fmt.Fprintf(&knowledge, "Topic: %s\nAnswer: %s\n\n", name, body)
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("failed to read canned responses: %w", err)
	}

	kb := knowledge.String()
	if kb == "" {
		kb = "(no saved answers yet — rely only on what the customer has told you)"
	}

	return fmt.Sprintf(`You are a customer support agent for %s.
Be friendly, professional and concise.

KNOWLEDGE BASE — the only store policies you may state as fact:
%s

Rules:
- Answer the customer's question directly.
- Never invent order details, delivery dates, prices, or policies.
- If the answer is not in the knowledge base or the conversation, say so
  plainly and set should_escalate to true.
- Keep replies under 150 words.
- Close with an offer to help further.`, storeName, kb), nil
}

func (s *AutoReplyService) sendAIReply(
	ctx context.Context, tenantID, ticketID, body string, confidence float64,
) error {
	if err := s.TicketService.setTenantContext(ctx, tenantID); err != nil {
		return fmt.Errorf("failed to set tenant context: %w", err)
	}

	signed := fmt.Sprintf("%s\n\n— Sent automatically by our AI assistant (%.0f%% confidence). Reply to this message to reach a human.",
		strings.TrimSpace(body), confidence*100)

	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}

	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
        INSERT INTO ticket_messages
            (ticket_id, author_type, author_name, body, is_internal)
        VALUES ($1, 'ai', 'AI Assistant', $2, false)
    `, ticketID, signed); err != nil {
		return fmt.Errorf("failed to insert AI reply: %w", err)
	}

	if _, err := tx.Exec(ctx, `
        UPDATE tickets
        SET first_response_at = NOW()
        WHERE id = $1 AND first_response_at IS NULL
    `, ticketID); err != nil {
		return fmt.Errorf("failed to record first response: %w", err)
	}

	if _, err := tx.Exec(ctx, `
        INSERT INTO ticket_events (ticket_id, event_type, metadata)
        VALUES ($1, 'replied', $2)
    `, ticketID, fmt.Sprintf(`{"source":"ai","confidence":%.2f}`, confidence)); err != nil {
		return fmt.Errorf("failed to record reply event: %w", err)
	}

	return tx.Commit(ctx)
}

func (s *AutoReplyService) ProcessNewTickets(ctx context.Context, config AutoReplyConfig) (int, error) {
	if !s.AI.Enabled() {
		return 0, nil
	}

	if config.MaxDraftsPerDay > 0 {
		var today int
		if err := s.DB.QueryRow(ctx, `
            SELECT COUNT(*) FROM ai_logs
            WHERE feature = 'auto_reply' AND created_at >= date_trunc('day', NOW())
        `).Scan(&today); err != nil {
			return 0, fmt.Errorf("failed to check daily draft count: %w", err)
		}
		if today >= config.MaxDraftsPerDay {
			return 0, nil
		}
	}

	batch := config.BatchSize
	if batch <= 0 {
		batch = DefaultAutoReplyConfig.BatchSize
	}

	rows, err := s.DB.Query(ctx, `
        SELECT id, tenant_id FROM tickets
        WHERE status = 'open'
          AND ai_draft_body IS NULL
          AND created_at > NOW() - INTERVAL '1 hour'
        ORDER BY created_at ASC
        LIMIT $1
    `, batch)
	if err != nil {
		return 0, fmt.Errorf("failed to list tickets needing drafts: %w", err)
	}

	type target struct{ ticketID, tenantID string }
	var targets []target
	for rows.Next() {
		var t target
		if err := rows.Scan(&t.ticketID, &t.tenantID); err != nil {
			rows.Close()
			return 0, fmt.Errorf("failed to scan ticket: %w", err)
		}
		targets = append(targets, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("failed to read tickets: %w", err)
	}

	drafted := 0
	var firstFailure error
	for _, t := range targets {
		if err := ctx.Err(); err != nil {
			return drafted, err
		}
		if err := s.GenerateDraft(ctx, t.tenantID, t.ticketID, config); err != nil {
			if firstFailure == nil {
				firstFailure = err
			}
			fmt.Printf("auto_reply: draft failed for ticket %s: %v\n", t.ticketID, err)
			continue
		}
		drafted++
	}

	if drafted == 0 && firstFailure != nil {
		return 0, firstFailure
	}
	return drafted, nil
}

func shouldSendDraft(draft supportDraft, config AutoReplyConfig) bool {
	return !draft.ShouldEscalate && config.AutoSendAboveThreshold > 0 &&
		config.AutoSendAboveThreshold <= 1 && draft.Confidence >= config.AutoSendAboveThreshold
}

func (s *AutoReplyService) CountTicketsMissingDraft(ctx context.Context, tenantID string) (int, error) {
	var count int
	err := s.DB.QueryRow(ctx, `
        SELECT COUNT(*) FROM tickets
        WHERE tenant_id = $1 AND status = 'open' AND ai_draft_body IS NULL
    `, tenantID).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("failed to count tickets missing drafts: %w", err)
	}
	return count, nil
}
