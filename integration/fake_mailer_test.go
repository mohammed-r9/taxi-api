//go:build integration

package integration_test

import (
	"context"
	"sync"

	"github.com/mohammed-r9/taxi-api/mailer"
)

type fakeMailer struct {
	mu       sync.Mutex
	messages []mailer.Message
}

func (m *fakeMailer) Send(_ context.Context, msg mailer.Message) error {
	m.mu.Lock()
	m.messages = append(m.messages, msg)
	m.mu.Unlock()
	return nil
}
