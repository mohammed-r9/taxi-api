//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"sync"
	"time"

	"github.com/gabriel-vasile/mimetype"
	"github.com/mohammed-r9/taxi-api/internal/apperrors"
	"github.com/mohammed-r9/taxi-api/storage"
)

type fakeObject struct {
	data        []byte
	contentType string
}

type fakeStorage struct {
	mu      sync.Mutex
	objects map[string]fakeObject
}

func newFakeStorage() *fakeStorage {
	return &fakeStorage{objects: make(map[string]fakeObject)}
}

func (s *fakeStorage) PutObject(_ context.Context, key string, body io.Reader, allowedMIMETypes ...string) (string, error) {
	data, err := io.ReadAll(body)
	if err != nil {
		return "", apperrors.Here(err)
	}
	if len(data) == 0 {
		return "", apperrors.Here(apperrors.MissingFile)
	}

	detected, err := mimetype.DetectReader(bytes.NewReader(data))
	if err != nil {
		return "", apperrors.Here(err)
	}
	mediaType, _, err := mime.ParseMediaType(detected.String())
	if err != nil {
		return "", apperrors.Here(err)
	}

	allowed := false
	for _, candidate := range allowedMIMETypes {
		parsed, _, err := mime.ParseMediaType(candidate)
		if err == nil && parsed == mediaType {
			allowed = true
			break
		}
	}
	if !allowed {
		return "", apperrors.Here(apperrors.InvalidMime)
	}

	s.mu.Lock()
	s.objects[key] = fakeObject{data: data, contentType: mediaType}
	s.mu.Unlock()
	return mediaType, nil
}

func (s *fakeStorage) GetObject(_ context.Context, key string) (*storage.Object, error) {
	s.mu.Lock()
	object, ok := s.objects[key]
	s.mu.Unlock()
	if !ok {
		return nil, errors.New("object not found")
	}
	return &storage.Object{
		Body:        io.NopCloser(bytes.NewReader(object.data)),
		ContentType: object.contentType,
		Size:        int64(len(object.data)),
	}, nil
}

func (s *fakeStorage) DeleteObject(_ context.Context, key string) error {
	s.mu.Lock()
	delete(s.objects, key)
	s.mu.Unlock()
	return nil
}

func (s *fakeStorage) PresignedURL(_ context.Context, key string, _ time.Duration) (string, error) {
	return "https://storage.test/" + key, nil
}
