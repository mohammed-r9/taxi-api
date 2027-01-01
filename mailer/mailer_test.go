package mailer

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/resend/resend-go/v3"
)

func TestInitRequiresAPIKeyAndFrom(t *testing.T) {
	if _, err := Init(Config{From: "no-reply@example.com"}); err == nil {
		t.Fatal("expected error when api key is missing")
	}
	if _, err := Init(Config{APIKey: "re_test"}); err == nil {
		t.Fatal("expected error when from is missing")
	}
}

func TestRender(t *testing.T) {
	c, err := Init(Config{APIKey: "re_test", From: "no-reply@example.com"})
	if err != nil {
		t.Fatalf("init: %v", err)
	}

	body, err := c.render(TemplateData{
		Title:  "Welcome",
		Body:   "Thanks for signing up.",
		Footer: "Taxi API",
	})
	if err != nil {
		t.Fatalf("render: %v", err)
	}

	html := string(body)
	for _, want := range []string{">Welcome</h1>", "Thanks for signing up.", "Taxi API"} {
		if !strings.Contains(html, want) {
			t.Fatalf("rendered template missing %q", want)
		}
	}
}

func TestSendVerification(t *testing.T) {
	var got resend.SendEmailRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"email_123"}`))
	}))
	defer srv.Close()

	c, err := Init(Config{APIKey: "re_test", From: "no-reply@example.com", FromName: "Taxi API"})
	if err != nil {
		t.Fatalf("init: %v", err)
	}
	baseURL, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	c.client.BaseURL = baseURL

	if err := SendVerification(context.Background(), c, "http://localhost:8080/", "user@example.com", "Sara", "123456"); err != nil {
		t.Fatalf("send verification: %v", err)
	}

	if len(got.To) != 1 || got.To[0] != "user@example.com" {
		t.Fatalf("unexpected recipients: %v", got.To)
	}
	if got.From != "Taxi API <no-reply@example.com>" {
		t.Fatalf("unexpected from: %q", got.From)
	}
	if got.Subject != "Verify your email" {
		t.Fatalf("unexpected subject: %q", got.Subject)
	}
	for _, want := range []string{"Hi Sara", "http://localhost:8080/users/verify?t=123456"} {
		if !strings.Contains(got.Html, want) {
			t.Fatalf("email html missing %q", want)
		}
	}
}

func TestSendValidatesMessage(t *testing.T) {
	c, err := Init(Config{APIKey: "re_test", From: "no-reply@example.com"})
	if err != nil {
		t.Fatalf("init: %v", err)
	}

	if err := c.Send(context.Background(), Message{Subject: "Hello"}); err == nil {
		t.Fatal("expected error when recipients are missing")
	}
	if err := c.Send(context.Background(), Message{To: []string{"user@example.com"}}); err == nil {
		t.Fatal("expected error when subject is missing")
	}
}
