package middleware

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const resendWebhookBodyLimit = 1 << 20

func ResendWebhook(secret string) func(http.Handler) http.Handler {
	key, err := resendWebhookKey(secret)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err != nil {
				http.Error(w, "email webhook is not configured", http.StatusServiceUnavailable)
				return
			}

			body, readErr := io.ReadAll(http.MaxBytesReader(w, r.Body, resendWebhookBodyLimit))
			if readErr != nil {
				status := http.StatusBadRequest
				var sizeErr *http.MaxBytesError
				if errors.As(readErr, &sizeErr) {
					status = http.StatusRequestEntityTooLarge
				}
				http.Error(w, "invalid webhook body", status)
				return
			}
			if !verifyResendWebhook(key, r.Header, body, time.Now()) {
				http.Error(w, "invalid webhook signature", http.StatusUnauthorized)
				return
			}

			r.Body = io.NopCloser(bytes.NewReader(body))
			next.ServeHTTP(w, r)
		})
	}
}

func resendWebhookKey(secret string) ([]byte, error) {
	secret = strings.TrimSpace(secret)
	if !strings.HasPrefix(secret, "whsec_") {
		return nil, errors.New("invalid webhook secret")
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, "whsec_"))
	if err == nil && len(key) == 0 {
		err = errors.New("empty webhook secret")
	}
	return key, err
}

func verifyResendWebhook(key []byte, headers http.Header, body []byte, now time.Time) bool {
	id := headers.Get("svix-id")
	timestamp := headers.Get("svix-timestamp")
	seconds, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil || id == "" || seconds < now.Unix()-300 || seconds > now.Unix()+300 {
		return false
	}

	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(id + "." + timestamp + "."))
	_, _ = mac.Write(body)
	expected := mac.Sum(nil)
	for _, signature := range strings.Fields(strings.Join(headers.Values("svix-signature"), " ")) {
		version, encoded, found := strings.Cut(signature, ",")
		if !found || version != "v1" {
			continue
		}
		candidate, err := base64.StdEncoding.DecodeString(encoded)
		if err == nil && hmac.Equal(candidate, expected) {
			return true
		}
	}
	return false
}
