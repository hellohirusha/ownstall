package email

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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
