package users

import (
	"net/http"
	"time"

	"github.com/mohammed-r9/taxi-api/internal/network"
)

const (
	mfaRateLimitWindow           = 15 * time.Minute
	avatarRateLimitWindow        = 15 * time.Minute
	verificationRateLimitWindow  = 15 * time.Minute
	passwordResetRateLimitWindow = 15 * time.Minute
)

func Register(api *network.Api, deps Deps) {
	h := New(deps)
	mw := deps.Middleware

	api.Handle(http.MethodPost, "/api/v1/users/register", network.Route{
		ID:      "registerUser",
		Summary: "Register a user",
		Tag:     "Users",
		Status:  http.StatusCreated,
	}, h.Register)

	api.Handle(http.MethodPost, "/api/v1/users/login", network.Route{
		ID:      "loginUser",
		Summary: "Log in",
		Tag:     "Users",
		Status:  http.StatusOK,
	}, h.Login)

	api.Handle(http.MethodGet, "/api/v1/users/verify", network.Route{
		ID:      "verifyEmail",
		Summary: "Verify an email address",
		Tag:     "Users",
		Status:  http.StatusOK,
	}, h.VerifyUserEmail,
		mw.RateLimit(network.Policy{
			Attempts: 10,
			Window:   verificationRateLimitWindow,
		}, network.RateLimitByIP),
	)

	api.Handle(http.MethodPost, "/api/v1/users/password-reset/request", network.Route{
		ID:      "requestPasswordReset",
		Summary: "Request a password reset",
		Tag:     "Users",
		Status:  http.StatusOK,
	}, h.RequestPasswordReset,
		mw.RateLimit(network.Policy{
			Attempts: 5,
			Window:   passwordResetRateLimitWindow,
		}, network.RateLimitByIP),
	)

	api.Handle(http.MethodPost, "/api/v1/users/password-reset", network.Route{
		ID:      "resetPassword",
		Summary: "Reset the password using a token",
		Tag:     "Users",
		Status:  http.StatusOK,
	}, h.ResetPassword,
		mw.RateLimit(network.Policy{
			Attempts: 10,
			Window:   passwordResetRateLimitWindow,
		}, network.RateLimitByIP),
	)

	api.HandleAuthed(http.MethodPost, "/api/v1/users/verify/resend", network.Route{
		ID:      "resendVerificationEmail",
		Summary: "Resend the verification email",
		Tag:     "Users",
		Status:  http.StatusOK,
	}, h.ResendVerificationEmail,
		mw.Auth(false),
		mw.RateLimit(network.Policy{
			Attempts: 5,
			Window:   verificationRateLimitWindow,
		}, network.RateLimitByUserID),
	)

	api.HandleAuthed(http.MethodGet, "/api/v1/users/me", network.Route{
		ID:      "getCurrentUser",
		Summary: "Get the authenticated user",
		Tag:     "Users",
		Status:  http.StatusOK,
	}, h.Me, mw.Auth(false))

	api.HandleAuthed(http.MethodPut, "/api/v1/users/me/avatar", network.Route{
		ID:      "updateAvatar",
		Summary: "Update the authenticated user's avatar",
		Tag:     "Users",
		Status:  http.StatusOK,
	}, h.UpdateAvatar,
		mw.Auth(false),
		mw.RateLimit(network.Policy{
			Attempts: 5,
			Window:   avatarRateLimitWindow,
		}, network.RateLimitByUserID),
		network.BodyLimit(avatarMaxBytes),
	)

	api.HandleAuthed(http.MethodDelete, "/api/v1/users/me/avatar", network.Route{
		ID:      "removeAvatar",
		Summary: "Remove the authenticated user's avatar",
		Tag:     "Users",
		Status:  http.StatusOK,
	}, h.RemoveAvatar,
		mw.Auth(false),
		mw.RateLimit(network.Policy{
			Attempts: 5,
			Window:   avatarRateLimitWindow,
		}, network.RateLimitByUserID),
	)

	api.HandleAuthed(http.MethodPost, "/api/v1/users/mfa/setup", network.Route{
		ID:      "setupMFA",
		Summary: "Start MFA setup",
		Tag:     "Users",
		Status:  http.StatusOK,
	}, h.SetupMFA,
		mw.Auth(false),
		mw.RateLimit(network.Policy{
			Attempts: 5,
			Window:   mfaRateLimitWindow,
		}, network.RateLimitByUserID),
	)

	api.HandleAuthed(http.MethodPost, "/api/v1/users/mfa/enable", network.Route{
		ID:      "enableMFA",
		Summary: "Enable MFA with a TOTP code",
		Tag:     "Users",
		Status:  http.StatusOK,
	}, h.EnableMFA,
		mw.Auth(false),
		mw.RateLimit(network.Policy{
			Attempts: 5,
			Window:   mfaRateLimitWindow,
		}, network.RateLimitByUserID),
	)

	api.Handle(http.MethodPost, "/api/v1/users/mfa/verify", network.Route{
		ID:      "verifyMFA",
		Summary: "Verify an MFA challenge",
		Tag:     "Users",
		Status:  http.StatusOK,
	}, h.VerifyMFA,
		mw.RateLimit(network.Policy{
			Attempts: 10,
			Window:   mfaRateLimitWindow,
		}, network.RateLimitByIP),
	)

	api.Handle(http.MethodPost, "/api/v1/users/refresh", network.Route{
		ID:      "refreshToken",
		Summary: "Refresh access token",
		Tag:     "Users",
		Status:  http.StatusOK,
	}, h.RefreshToken)
}
