package email

import "testing"

func TestOpenTrackingPixel(t *testing.T) {
	cases := []struct {
		name   string
		apiURL string
		logID  string
		want   string
	}{
		{name: "production", apiURL: "https://ownstall.up.railway.app/", logID: "log-123", want: `<img src="https://ownstall.up.railway.app/webhooks/email/open?log_id=log-123" width="1" height="1" style="display:none" />`},
		{name: "local", apiURL: "http://localhost:8080", logID: "log-123", want: `<img src="http://localhost:8080/webhooks/email/open?log_id=log-123" width="1" height="1" style="display:none" />`},
		{name: "base path and escaped id", apiURL: "https://example.com/api?old=value#fragment", logID: `log"&<`, want: `<img src="https://example.com/api/webhooks/email/open?log_id=log%22%26%3C" width="1" height="1" style="display:none" />`},
		{name: "missing API URL", logID: "log-123"},
		{name: "relative URL", apiURL: "/api", logID: "log-123"},
		{name: "missing hostname", apiURL: "https://", logID: "log-123"},
		{name: "invalid URL", apiURL: "https://example.com/%zz", logID: "log-123"},
		{name: "unsupported protocol", apiURL: "javascript:alert(1)", logID: "log-123"},
		{name: "credentials", apiURL: "https://user:password@example.com", logID: "log-123"},
		{name: "missing log ID", apiURL: "https://example.com"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := OpenTrackingPixel(tc.apiURL, tc.logID); got != tc.want {
				t.Fatalf("expected %q, got %q", tc.want, got)
			}
		})
	}
}
