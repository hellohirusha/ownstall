package email

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"html/template"
	"net/http"
	"net/mail"
	"os"
	"strings"
	"time"
)

type ResendClient struct {
	apiKey     string
	httpClient *http.Client
	fromEmail  string
	fromName   string
	replyTo    string
}

func NewResendClient() *ResendClient {
	return &ResendClient{
		apiKey: strings.TrimSpace(os.Getenv("RESEND_API_KEY")),
		httpClient: &http.Client{
			Timeout: 15 * time.Second,
		},
		fromEmail: os.Getenv("EMAIL_FROM"),
		fromName:  os.Getenv("EMAIL_FROM_NAME"),
		replyTo:   os.Getenv("EMAIL_REPLY_TO"),
	}
}

type SendEmailRequest struct {
	From    string   `json:"from"`
	To      []string `json:"to"`
	Subject string   `json:"subject"`
	HTML    string   `json:"html"`
	Text    string   `json:"text,omitempty"`
	ReplyTo string   `json:"reply_to,omitempty"`
	Tags    []Tag    `json:"tags,omitempty"`
}

type Tag struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type SendEmailResponse struct {
	ID    string `json:"id"`
	Error string `json:"message,omitempty"`
}

func (c *ResendClient) ValidateConfiguration() error {
	if c == nil || strings.TrimSpace(c.apiKey) == "" {
		return fmt.Errorf("RESEND_API_KEY is not set")
	}
	if _, err := parseIdentity(c.fromEmail, "EMAIL_FROM"); err != nil {
		return err
	}
	if strings.TrimSpace(c.replyTo) != "" {
		if _, err := parseIdentity(c.replyTo, "EMAIL_REPLY_TO"); err != nil {
			return err
		}
	}
	return nil
}

func parseIdentity(raw, label string) (*mail.Address, error) {
	address, err := mail.ParseAddress(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("%s must contain a valid email address: %w", label, err)
	}
	return address, nil
}

func (c *ResendClient) Send(ctx context.Context, req SendEmailRequest) (*SendEmailResponse, error) {
	if strings.TrimSpace(c.apiKey) == "" {
		return nil, fmt.Errorf("RESEND_API_KEY is not set")
	}

	if req.From == "" {
		address, err := parseIdentity(c.fromEmail, "EMAIL_FROM")
		if err != nil {
			return nil, err
		}
		if c.fromName != "" {
			address.Name = c.fromName
		}
		req.From = address.String()
	} else if _, err := parseIdentity(req.From, "email sender"); err != nil {
		return nil, err
	}

	if req.ReplyTo == "" && strings.TrimSpace(c.replyTo) != "" {
		address, err := parseIdentity(c.replyTo, "EMAIL_REPLY_TO")
		if err != nil {
			return nil, err
		}
		req.ReplyTo = address.String()
	} else if req.ReplyTo != "" {
		if _, err := parseIdentity(req.ReplyTo, "reply-to"); err != nil {
			return nil, err
		}
	}

	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, "POST",
		"https://api.resend.com/emails", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("resend API request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	var result SendEmailResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("failed to decode resend response: %w", err)
	}

	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("resend API error %d: %s", resp.StatusCode, result.Error)
	}

	return &result, nil
}

func RenderTemplate(templateStr string, data map[string]string) (string, error) {

	tmpl, err := template.New("email").
		Option("missingkey=zero").
		Parse(templateStr)
	if err != nil {
		return "", fmt.Errorf("template parse error: %w", err)
	}

	tmplData := make(map[string]interface{})
	for k, v := range data {
		if k == "OrderItems" {
			tmplData[k] = template.HTML(v)
			continue
		}
		tmplData[k] = v
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, tmplData); err != nil {
		return "", fmt.Errorf("template render error: %w", err)
	}

	return buf.String(), nil
}

func WrapWithLayout(content, storeName, previewText string) string {
	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="en">
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>%s</title>
    <span style="display:none;max-height:0;overflow:hidden;">%s</span>
</head>
<body style="margin:0;padding:0;background-color:#f5f5f5;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',sans-serif;">
    <table width="100%%" cellpadding="0" cellspacing="0" style="background:#f5f5f5;padding:40px 20px;">
        <tr>
            <td align="center">
                <table width="600" cellpadding="0" cellspacing="0"
                       style="background:#ffffff;border-radius:12px;overflow:hidden;
                              box-shadow:0 2px 8px rgba(0,0,0,0.06);">

                    <tr>
                        <td style="background:#111111;padding:24px 40px;">
                            <p style="margin:0;color:#ffffff;font-size:20px;font-weight:700;">
                                %s
                            </p>
                        </td>
                    </tr>

                    <tr>
                        <td style="padding:40px;">
                            %s
                        </td>
                    </tr>

                    <tr>
                        <td style="background:#f9f9f9;padding:24px 40px;
                                   border-top:1px solid #eeeeee;">
                            <p style="margin:0;font-size:12px;color:#999999;text-align:center;">
                                You received this email from %s.<br>
                                <a href="{{.UnsubscribeURL}}" style="color:#999999;">Unsubscribe</a>
                            </p>
                        </td>
                    </tr>
                </table>
            </td>
        </tr>
    </table>
</body>
</html>`,
		storeName,
		previewText,
		storeName,
		content,
		storeName,
	)
}

func WrapOrderConfirmation(content string, variables map[string]string) string {
	plainStoreName := strings.TrimSpace(variables["StoreName"])
	if plainStoreName == "" {
		plainStoreName = "your store"
	}
	storeURL := strings.TrimSpace(variables["StoreURL"])
	platformURL := strings.TrimSpace(variables["PlatformURL"])
	if platformURL == "" {
		platformURL = "https://ownstall.hirusha.space"
	}
	if storeURL == "" {
		storeURL = platformURL
	}
	supportEmail := strings.TrimSpace(variables["SupportEmail"])
	if supportEmail == "" {
		supportEmail = "hello@ownstall.hirusha.space"
	}
	trackingURL := strings.TrimSpace(variables["TrackingURL"])
	if trackingURL != "" {
		trackingURL = html.EscapeString(trackingURL)
		content += fmt.Sprintf(`<p style="margin:24px 0 0;"><a href="%s" style="display:inline-block;padding:12px 18px;background:#171717;border-radius:6px;color:#ffffff;font-size:14px;font-weight:600;text-decoration:none;">Track your order</a></p>`, trackingURL)
	}

	storeName := html.EscapeString(plainStoreName)
	storeURL = html.EscapeString(storeURL)
	platformURL = html.EscapeString(platformURL)
	supportEmail = html.EscapeString(supportEmail)
	previewText := html.EscapeString("Thanks for your order from " + plainStoreName + ". We are getting it ready.")

	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="en">
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>Order confirmed from %s</title>
</head>
<body style="margin:0;padding:0;background:#f4f5f7;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',sans-serif;color:#171717;">
    <div style="display:none;max-height:0;overflow:hidden;opacity:0;">%s</div>
    <table role="presentation" width="100%%" cellpadding="0" cellspacing="0" style="background:#f4f5f7;padding:32px 16px;">
        <tr><td align="center">
            <table role="presentation" width="600" cellpadding="0" cellspacing="0" style="width:100%%;max-width:600px;background:#ffffff;border:1px solid #e8e9ec;border-radius:12px;overflow:hidden;">
                <tr>
                    <td style="padding:22px 32px;border-bottom:1px solid #eeeeef;">
                        <table role="presentation" width="100%%" cellpadding="0" cellspacing="0"><tr>
                            <td><a href="%s" style="color:#171717;text-decoration:none;font-size:20px;font-weight:700;letter-spacing:-.4px;">Ownstall</a></td>
                            <td align="right" style="color:#777;font-size:11px;font-weight:700;letter-spacing:1px;">ORDER UPDATE</td>
                        </tr></table>
                        <p style="margin:8px 0 0;color:#666;font-size:13px;">An order from <a href="%s" style="color:#333;font-weight:600;text-decoration:none;">%s</a></p>
                    </td>
                </tr>
                <tr><td style="padding:32px;">%s</td></tr>
                <tr>
                    <td style="padding:24px 32px;background:#fafafa;border-top:1px solid #eeeeef;">
                        <p style="margin:0 0 8px;color:#333;font-size:13px;font-weight:600;">Thank you for shopping with %s.</p>
                        <p style="margin:0 0 12px;color:#666;font-size:12px;line-height:1.6;">For order details, visit <a href="%s" style="color:#333;text-decoration:underline;">%s</a>. Ownstall marketplace support: <a href="mailto:%s" style="color:#333;text-decoration:underline;">%s</a>.</p>
                        <p style="margin:0;color:#999;font-size:11px;line-height:1.6;">This order update was sent through <a href="%s" style="color:#777;text-decoration:none;">Ownstall</a>, a marketplace for independent stalls.</p>
                    </td>
                </tr>
            </table>
        </td></tr>
    </table>
</body>
</html>`, storeName, previewText, platformURL, storeURL, storeName, content, storeName, storeURL, storeName, supportEmail, supportEmail, platformURL)
}
