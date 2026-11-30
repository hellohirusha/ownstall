package email

import (
	"fmt"
	"html"
	"net/url"
	"strings"
)

func OpenTrackingPixel(apiURL, logID string) string {
	if logID == "" {
		return ""
	}

	base, err := url.Parse(strings.TrimSpace(apiURL))
	if err != nil || base.Hostname() == "" || base.User != nil ||
		(base.Scheme != "http" && base.Scheme != "https") {
		return ""
	}

	base.Path = strings.TrimRight(base.Path, "/") + "/webhooks/email/open"
	base.RawPath = ""
	base.RawQuery = url.Values{"log_id": {logID}}.Encode()
	base.Fragment = ""
	base.RawFragment = ""
	return fmt.Sprintf(
		`<img src="%s" width="1" height="1" style="display:none" />`,
		html.EscapeString(base.String()),
	)
}
