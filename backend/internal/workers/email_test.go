package workers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/hellohirusha/ownstall/pkg/email"
	"github.com/hellohirusha/ownstall/pkg/queue"
)

type workerRow struct {
	values []any
	err    error
}

func (r workerRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	for i, value := range r.values {
		switch out := dest[i].(type) {
		case *int:
			*out = value.(int)
		case *string:
			*out = value.(string)
		default:
			return fmt.Errorf("unexpected scan destination %T", out)
		}
	}
	return nil
}

type workerQuery struct {
	sql  string
	args []any
}

type workerStore struct {
	suppressed     int
	suppressionErr error
	templateErr    error
	slug           string
	subject        string
	body           string
	queries        []workerQuery
	updates        []workerQuery
}

func (s *workerStore) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	s.queries = append(s.queries, workerQuery{sql: sql, args: args})
	if strings.Contains(sql, "email_suppressions") {
		return workerRow{values: []any{s.suppressed}, err: s.suppressionErr}
	}
	return workerRow{values: []any{s.slug, s.subject, s.body}, err: s.templateErr}
}

func (s *workerStore) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	s.updates = append(s.updates, workerQuery{sql: sql, args: args})
	return pgconn.NewCommandTag("UPDATE 1"), nil
}

type workerSender struct {
	requests []email.SendEmailRequest
	err      error
}

func (s *workerSender) Send(_ context.Context, req email.SendEmailRequest) (*email.SendEmailResponse, error) {
	s.requests = append(s.requests, req)
	if s.err != nil {
		return nil, s.err
	}
	return &email.SendEmailResponse{ID: "resend-1"}, nil
}

func queuedEmail(t *testing.T) *queue.Job {
	t.Helper()
	payload, err := json.Marshal(queue.EmailJobPayload{
		TenantID: "tenant-1", TemplateID: "template-1", ToEmail: "buyer@example.com",
		ToName: "Alice", LogID: "log-1", CampaignID: "campaign-1",
		Variables: map[string]string{"CustomerName": "Alice & Bob", "OrderNumber": "123"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return &queue.Job{ID: "job-1", Payload: payload}
}

func TestEmailWorkerProcessesQueuedEmail(t *testing.T) {
	store := &workerStore{subject: "Order {{.OrderNumber}}", body: "<p>Hello {{.CustomerName}}</p>"}
	sender := &workerSender{}
	worker := &EmailWorker{DB: store, Sender: sender, APIURL: "https://api.example.com"}
	if err := worker.Process(context.Background(), queuedEmail(t)); err != nil {
		t.Fatal(err)
	}
	if len(sender.requests) != 1 {
		t.Fatalf("sent %d emails, want one", len(sender.requests))
	}
	request := sender.requests[0]
	if len(request.To) != 1 || request.To[0] != "Alice <buyer@example.com>" || request.Subject != "Order 123" {
		t.Fatalf("unexpected email: %+v", request)
	}
	if !strings.Contains(request.HTML, "Hello Alice &amp; Bob") || !strings.Contains(request.HTML, "https://api.example.com/webhooks/email/open?log_id=log-1") {
		t.Fatalf("unexpected email body: %s", request.HTML)
	}
	if len(request.Tags) != 2 || request.Tags[0].Value != "tenant-1" || request.Tags[1].Value != "template-1" {
		t.Fatalf("unexpected tags: %+v", request.Tags)
	}
	if len(store.queries) != 2 || len(store.updates) != 2 {
		t.Fatalf("queries=%d updates=%d", len(store.queries), len(store.updates))
	}
	if query := store.queries[1]; !strings.Contains(query.sql, "tenant_id = $2") || query.args[1] != "tenant-1" {
		t.Fatalf("template lookup is not tenant scoped: %+v", query)
	}
	for _, update := range store.updates {
		if !strings.Contains(update.sql, "tenant_id =") || update.args[len(update.args)-1] != "tenant-1" {
			t.Fatalf("email update is not tenant scoped: %+v", update)
		}
	}
	if store.updates[0].args[0] != "resend-1" || !strings.Contains(store.updates[0].sql, "status = 'sent'") {
		t.Fatalf("missing delivery log: %+v", store.updates[0])
	}
}

func TestEmailWorkerWrapsOrderConfirmationAndFixesEmptyGreeting(t *testing.T) {
	store := &workerStore{
		slug:    "order_confirmation",
		subject: "Your order is confirmed",
		body:    `<p>Hi {{.CustomerName}}, thanks for your order from {{.StoreName}}.</p>`,
	}
	sender := &workerSender{}
	worker := &EmailWorker{DB: store, Sender: sender}
	payload, err := json.Marshal(queue.EmailJobPayload{
		TenantID: "tenant-1", TemplateID: "template-1", ToEmail: "buyer@example.com",
		Variables: map[string]string{
			"CustomerName": "",
			"StoreName":    "Coffee Mugs",
			"StoreURL":     "https://ownstall.example/store/coffee-mugs",
			"PlatformURL":  "https://ownstall.example",
			"SupportEmail": "help@ownstall.example",
			"TrackingURL":  "https://ownstall.example/order/track?order_number=12345678",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.Process(context.Background(), &queue.Job{ID: "order-job", Payload: payload}); err != nil {
		t.Fatal(err)
	}

	if len(sender.requests) != 1 {
		t.Fatalf("sent %d emails, want one", len(sender.requests))
	}
	body := sender.requests[0].HTML
	for _, expected := range []string{
		"<!DOCTYPE html>",
		"Hi, thanks for your order from Coffee Mugs.",
		"ORDER UPDATE",
		"https://ownstall.example/order/track?order_number=12345678",
		"Ownstall marketplace support",
	} {
		if !strings.Contains(body, expected) {
			t.Errorf("order confirmation email missing %q: %s", expected, body)
		}
	}
	if strings.Contains(body, "Hi ,") {
		t.Fatalf("empty customer name left a gap before the comma: %s", body)
	}
}

func TestEmailWorkerSkipsSuppressedRecipient(t *testing.T) {
	store := &workerStore{suppressed: 1}
	sender := &workerSender{}
	worker := &EmailWorker{DB: store, Sender: sender}
	if err := worker.Process(context.Background(), queuedEmail(t)); err != nil {
		t.Fatal(err)
	}
	if len(sender.requests) != 0 || len(store.queries) != 1 || len(store.updates) != 1 {
		t.Fatalf("requests=%d queries=%d updates=%d", len(sender.requests), len(store.queries), len(store.updates))
	}
	if !strings.Contains(store.updates[0].sql, "error_message = 'suppressed'") || store.updates[0].args[1] != "tenant-1" {
		t.Fatalf("suppression log missing tenant scope: %+v", store.updates[0])
	}
}

func TestEmailWorkerRejectsInvalidJobsBeforeSending(t *testing.T) {
	cases := []struct {
		name  string
		store *workerStore
		job   func(*testing.T) *queue.Job
		want  string
	}{
		{name: "invalid payload", store: &workerStore{}, job: func(*testing.T) *queue.Job {
			return &queue.Job{Payload: json.RawMessage(`{`)}
		}, want: "invalid job payload"},
		{name: "suppression check", store: &workerStore{suppressionErr: errors.New("database unavailable")}, job: queuedEmail, want: "suppression check failed"},
		{name: "missing template", store: &workerStore{templateErr: pgx.ErrNoRows}, job: queuedEmail, want: "template template-1 not found"},
		{name: "invalid template", store: &workerStore{subject: "Order", body: "{{"}, job: queuedEmail, want: "body render error"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sender := &workerSender{}
			worker := &EmailWorker{DB: tc.store, Sender: sender}
			err := worker.Process(context.Background(), tc.job(t))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error=%v, want %q", err, tc.want)
			}
			if len(sender.requests) != 0 {
				t.Fatal("sent an invalid job")
			}
		})
	}
}

func TestEmailWorkerReturnsProviderFailureForRetry(t *testing.T) {
	store := &workerStore{subject: "Order", body: "Confirmed"}
	sendErr := errors.New("provider unavailable")
	sender := &workerSender{err: sendErr}
	worker := &EmailWorker{DB: store, Sender: sender}
	err := worker.Process(context.Background(), queuedEmail(t))
	if !errors.Is(err, sendErr) {
		t.Fatalf("error=%v, want provider error", err)
	}
	if len(store.updates) != 1 || !strings.Contains(store.updates[0].sql, "status = 'failed'") {
		t.Fatalf("unexpected log updates: %+v", store.updates)
	}
	if store.updates[0].args[0] != sendErr.Error() || store.updates[0].args[2] != "tenant-1" {
		t.Fatalf("unexpected failure log: %+v", store.updates[0])
	}
}
