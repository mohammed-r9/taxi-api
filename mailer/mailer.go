package mailer

import (
	"bytes"
	"context"
	"embed"
	"fmt"
	"html/template"
	"net/url"
	"os"
	"strings"

	"github.com/mohammed-r9/taxi-api/internal/apperrors"
	"github.com/resend/resend-go/v3"
)

//go:embed templates/email.html
var templateFS embed.FS

type Config struct {
	APIKey   string
	From     string
	FromName string
}

type TemplateData struct {
	Title  string
	Body   string
	Footer string
}

type Message struct {
	To      []string
	Subject string
	Data    TemplateData
}

type Mailer interface {
	Send(ctx context.Context, msg Message) error
}

type Client struct {
	client *resend.Client
	from   string
	tmpl   *template.Template
}

var _ Mailer = (*Client)(nil)

func Init(cfg Config) (*Client, error) {
	if cfg.APIKey == "" {
		return nil, apperrors.Here(fmt.Errorf("mailer: api key is required"))
	}
	if cfg.From == "" {
		return nil, apperrors.Here(fmt.Errorf("mailer: from address is required"))
	}

	tmpl, err := template.ParseFS(templateFS, "templates/email.html")
	if err != nil {
		return nil, apperrors.Here(fmt.Errorf("parse email template: %w", err))
	}

	from := cfg.From
	if cfg.FromName != "" {
		from = fmt.Sprintf("%s <%s>", cfg.FromName, cfg.From)
	}

	return &Client{
		client: resend.NewClient(cfg.APIKey),
		from:   from,
		tmpl:   tmpl,
	}, nil
}

func (c *Client) Send(ctx context.Context, msg Message) error {
	if os.Getenv("LOCAL") == "true" {
		return nil
	}
	if len(msg.To) == 0 {
		return apperrors.Here(fmt.Errorf("mailer: at least one recipient is required"))
	}
	if msg.Subject == "" {
		return apperrors.Here(fmt.Errorf("mailer: subject is required"))
	}

	body, err := c.render(msg.Data)
	if err != nil {
		return err
	}

	_, err = c.client.Emails.SendWithContext(ctx, &resend.SendEmailRequest{
		From:    c.from,
		To:      msg.To,
		Subject: msg.Subject,
		Html:    string(body),
	})
	if err != nil {
		return apperrors.Here(fmt.Errorf("send email: %w", err))
	}
	return nil
}

func SendVerification(ctx context.Context, m Mailer, baseURL, to, name, token string) error {
	return sendLinkEmail(ctx, m, linkEmail{
		baseURL: baseURL,
		path:    "/users/verify?t=",
		to:      to,
		name:    name,
		token:   token,
		subject: "Verify your email",
		action:  "verify your email",
		intro:   "Verify your email by opening this link: ",
		footer:  "If you did not request this email, you can ignore it.",
	})
}

func SendPasswordReset(ctx context.Context, m Mailer, baseURL, to, name, token string) error {
	return sendLinkEmail(ctx, m, linkEmail{
		baseURL: baseURL,
		path:    "/password-reset?t=",
		to:      to,
		name:    name,
		token:   token,
		subject: "Reset your password",
		action:  "reset your password",
		intro:   "Reset your password by opening this link: ",
		footer:  "If you did not request a password reset, you can ignore this email.",
	})
}

type linkEmail struct {
	baseURL string
	path    string
	to      string
	name    string
	token   string
	subject string
	action  string
	intro   string
	footer  string
}

func sendLinkEmail(ctx context.Context, m Mailer, e linkEmail) error {
	link := strings.TrimRight(e.baseURL, "/") + e.path + url.QueryEscape(e.token)
	title := e.subject
	if e.name != "" {
		title = fmt.Sprintf("Hi %s, %s", e.name, e.action)
	}

	return m.Send(ctx, Message{
		To:      []string{e.to},
		Subject: e.subject,
		Data: TemplateData{
			Title:  title,
			Body:   e.intro + link,
			Footer: e.footer,
		},
	})
}

func (c *Client) render(data TemplateData) ([]byte, error) {
	var buf bytes.Buffer
	if err := c.tmpl.Execute(&buf, data); err != nil {
		return nil, apperrors.Here(fmt.Errorf("render email template: %w", err))
	}
	return buf.Bytes(), nil
}
