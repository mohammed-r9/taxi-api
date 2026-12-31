//go:build integration

package integration_test

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type avatarData struct {
	AvatarURL string `json:"avatar_url"`
}

type userProfileData struct {
	ID        int64  `json:"id"`
	AvatarURL string `json:"avatar_url"`
}

func uploadAvatar(t *testing.T, app *testApp, token, filename string, content []byte) apiResponse[avatarData] {
	t.Helper()

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if filename != "" {
		part, err := writer.CreateFormFile("file", filename)
		require.NoError(t, err)
		_, err = part.Write(content)
		require.NoError(t, err)
	}
	require.NoError(t, writer.Close())

	req, err := http.NewRequest(http.MethodPut, app.baseURL+"/api/v1/users/me/avatar", &body)
	require.NoError(t, err)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	var envelope apiResponse[avatarData]
	require.NoError(t, json.Unmarshal(raw, &envelope), string(raw))
	envelope.StatusCode = resp.StatusCode
	return envelope
}

func testPNG() []byte {
	return append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, bytes.Repeat([]byte("pngdata"), 20)...)
}

func TestAvatarUpload(t *testing.T) {
	app := newTestApp(t)
	_, token := app.register(t, "customer")

	first := uploadAvatar(t, app, token, "avatar.png", testPNG())
	require.Equal(t, http.StatusOK, first.StatusCode, first.Message)
	require.NotEmpty(t, first.Data.AvatarURL)

	firstKey := strings.TrimPrefix(first.Data.AvatarURL, "https://storage.test/")
	require.True(t, strings.HasPrefix(firstKey, "avatars/"))
	require.Len(t, strings.TrimPrefix(firstKey, "avatars/"), 36)

	me := doJSON[userProfileData](t, http.MethodGet, app.baseURL+"/api/v1/users/me", token, nil)
	require.Equal(t, http.StatusOK, me.StatusCode, me.Message)
	require.Equal(t, first.Data.AvatarURL, me.Data.AvatarURL)

	second := uploadAvatar(t, app, token, "avatar.png", testPNG())
	require.Equal(t, http.StatusOK, second.StatusCode, second.Message)
	secondKey := strings.TrimPrefix(second.Data.AvatarURL, "https://storage.test/")
	require.NotEqual(t, firstKey, secondKey)

	app.storage.mu.Lock()
	_, oldExists := app.storage.objects[firstKey]
	app.storage.mu.Unlock()
	require.False(t, oldExists)

	invalid := uploadAvatar(t, app, token, "avatar.png", []byte("not an image"))
	require.Equal(t, http.StatusUnprocessableEntity, invalid.StatusCode)
	require.Equal(t, "INVALID_FILE_TYPE", invalid.Code)

	missing := uploadAvatar(t, app, token, "", nil)
	require.Equal(t, http.StatusBadRequest, missing.StatusCode)
	require.Equal(t, "MISSING_FILE", missing.Code)

	removed := doJSON[struct{}](t, http.MethodDelete, app.baseURL+"/api/v1/users/me/avatar", token, nil)
	require.Equal(t, http.StatusOK, removed.StatusCode, removed.Message)

	app.storage.mu.Lock()
	_, currentExists := app.storage.objects[secondKey]
	app.storage.mu.Unlock()
	require.False(t, currentExists)

	meAfterRemove := doJSON[userProfileData](t, http.MethodGet, app.baseURL+"/api/v1/users/me", token, nil)
	require.Equal(t, http.StatusOK, meAfterRemove.StatusCode, meAfterRemove.Message)
	require.Empty(t, meAfterRemove.Data.AvatarURL)

	removedAgain := doJSON[struct{}](t, http.MethodDelete, app.baseURL+"/api/v1/users/me/avatar", token, nil)
	require.Equal(t, http.StatusOK, removedAgain.StatusCode, removedAgain.Message)
}

func TestAvatarRateLimit(t *testing.T) {
	app := newTestApp(t)
	_, token := app.register(t, "customer")

	for i := 0; i < 5; i++ {
		res := uploadAvatar(t, app, token, "avatar.png", testPNG())
		require.Equal(t, http.StatusOK, res.StatusCode, res.Message)
	}

	limited := uploadAvatar(t, app, token, "avatar.png", testPNG())
	require.Equal(t, http.StatusTooManyRequests, limited.StatusCode)
	require.Equal(t, "RATE_LIMIT_EXCEEDED", limited.Code)
}
