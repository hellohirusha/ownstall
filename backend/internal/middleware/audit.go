package middleware

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hellohirusha/ownstall/pkg/telemetry"
)

type AuditLogger struct {
	DB *pgxpool.Pool
}

const maxAuditBodyBytes = 64 << 10

type graphQLRequest struct {
	OperationName string `json:"operationName"`
	Query         string `json:"query"`
}

func (al *AuditLogger) AuditMutations(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			next.ServeHTTP(w, r)
			return
		}

		body, err := io.ReadAll(io.LimitReader(r.Body, maxAuditBodyBytes))
		if err != nil {
			next.ServeHTTP(w, r)
			return
		}

		r.Body = io.NopCloser(bytes.NewReader(body))

		var parsed graphQLRequest
		if err := json.Unmarshal(body, &parsed); err != nil {
			next.ServeHTTP(w, r)
			return
		}

		operation, isMutation := mutationName(parsed)
		if !isMutation {
			next.ServeHTTP(w, r)
			return
		}

		wrapped := &auditWriter{ResponseWriter: w, statusCode: http.StatusOK}
		next.ServeHTTP(wrapped, r)

		al.record(r, operation, wrapped.statusCode < 400)
	})
}

func mutationName(req graphQLRequest) (string, bool) {
	query := strings.TrimSpace(req.Query)

	for strings.HasPrefix(query, "#") {
		_, rest, found := strings.Cut(query, "\n")
		if !found {
			return "", false
		}
		query = strings.TrimSpace(rest)
	}

	if !strings.HasPrefix(query, "mutation") {
		return "", false
	}

	if req.OperationName != "" {
		return req.OperationName, true
	}
	return firstSelection(query), true
}

func firstSelection(query string) string {
	open := strings.Index(query, "{")
	if open < 0 {
		return "mutation"
	}

	rest := strings.TrimSpace(query[open+1:])
	end := strings.IndexAny(rest, "({ \n\t\r")
	if end <= 0 {
		return "mutation"
	}
	return rest[:end]
}

func (al *AuditLogger) record(r *http.Request, action string, success bool) {
	tenantID := GetTenantID(r.Context())
	userID := GetUserID(r.Context())
	ip := telemetry.ClientIP(r)
	userAgent := r.UserAgent()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		_, err := al.DB.Exec(ctx, `
            INSERT INTO audit_logs
                (tenant_id, user_id, action, ip_address, user_agent, success)
            VALUES ($1, $2, $3, $4, $5, $6)
        `, nullable(tenantID), nullable(userID), action, ip, userAgent, success)
		if err != nil {
			telemetry.Log.Warn("failed to write audit log: " + err.Error())
		}
	}()
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

type auditWriter struct {
	http.ResponseWriter
	statusCode  int
	wroteHeader bool
}

func (aw *auditWriter) WriteHeader(code int) {
	if aw.wroteHeader {
		return
	}
	aw.statusCode = code
	aw.wroteHeader = true
	aw.ResponseWriter.WriteHeader(code)
}

func (aw *auditWriter) Write(b []byte) (int, error) {
	aw.wroteHeader = true
	return aw.ResponseWriter.Write(b)
}
