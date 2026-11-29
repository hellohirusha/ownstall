package telemetry

import (
	"context"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/getsentry/sentry-go"
	sentryhttp "github.com/getsentry/sentry-go/http"
)

var sentryEnabled bool

func InitSentry() error {
	dsn := os.Getenv("SENTRY_DSN")
	if dsn == "" {
		return nil
	}

	err := sentry.Init(sentry.ClientOptions{
		Dsn:              dsn,
		Environment:      envOr("ENVIRONMENT", "development"),
		Release:          os.Getenv("APP_VERSION"),
		TracesSampleRate: floatEnv("SENTRY_TRACES_SAMPLE_RATE", 0.05),
		SampleRate:       floatEnv("SENTRY_SAMPLE_RATE", 1.0),
		BeforeSend:       scrub,
	})
	if err != nil {
		return err
	}

	sentryEnabled = true
	return nil
}

func SentryEnabled() bool { return sentryEnabled }

func scrub(event *sentry.Event, _ *sentry.EventHint) *sentry.Event {
	if event.Request != nil {
		for _, header := range []string{"Authorization", "Cookie", "X-Metrics-Token", "Stripe-Signature"} {
			delete(event.Request.Headers, header)
		}

		event.Request.QueryString = ""

		event.Request.Data = ""
	}
	return event
}

func SentryMiddleware(next http.Handler) http.Handler {
	if !sentryEnabled {
		return next
	}

	handler := sentryhttp.New(sentryhttp.Options{

		Repanic: true,
		Timeout: 2 * time.Second,
	})
	return handler.Handle(next)
}

func CaptureError(ctx context.Context, err error, tags map[string]string) {
	if err == nil || !sentryEnabled {
		return
	}

	hub := sentry.GetHubFromContext(ctx)
	if hub == nil {
		hub = sentry.CurrentHub().Clone()
	}

	hub.WithScope(func(scope *sentry.Scope) {
		for k, v := range tags {
			scope.SetTag(k, v)
		}
		if traceID := TraceIDFromContext(ctx); traceID != "" {
			scope.SetTag("trace_id", traceID)
		}
		hub.CaptureException(err)
	})
}

func FlushSentry() {
	if sentryEnabled {
		sentry.Flush(2 * time.Second)
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func floatEnv(key string, fallback float64) float64 {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || value < 0 || value > 1 {
		return fallback
	}
	return value
}
