package users

import (
	"mime/multipart"
	"time"
)

type UserResponse struct {
	ID           int64      `json:"id"`
	Email        string     `json:"email"`
	Name         string     `json:"name"`
	Username     string     `json:"username"`
	RoleID       int64      `json:"role_id"`
	TwoFAEnabled bool       `json:"two_fa_enabled"`
	VerifiedAt   *time.Time `json:"verified_at,omitempty"`
	CreatedAt    *time.Time `json:"created_at,omitempty"`
	AvatarURL    string     `json:"avatar_url,omitempty"`
}

type UpdateAvatarInput struct {
	File *multipart.FileHeader `form:"file" validate:"-"`
}

type AvatarResponse struct {
	AvatarURL string `json:"avatar_url"`
}

type AuthResponse struct {
	AccessToken    string       `json:"access_token,omitempty"`
	RefreshToken   string       `json:"refresh_token,omitempty"`
	TokenType      string       `json:"token_type"`
	MFARequired    bool         `json:"mfa_required"`
	ChallengeToken string       `json:"challenge_token,omitempty"`
	User           UserResponse `json:"user"`
}

type RegisterInput struct {
	Email    string `json:"email" validate:"required,email" format:"email"`
	Name     string `json:"name" validate:"required,min=2,max=100" minLength:"2" maxLength:"100"`
	Username string `json:"username" validate:"required,min=3,max=32" minLength:"3" maxLength:"32"`
	Password string `json:"password" validate:"required,min=8,max=128" minLength:"8" maxLength:"128"`
	UserType string `json:"user_type" validate:"required,oneof=driver customer"`
}

type LoginInput struct {
	Email    string `json:"email" validate:"required,email" format:"email"`
	Password string `json:"password" validate:"required" minLength:"1"`
}

type MFASetupResponse struct {
	Secret     string `json:"secret"`
	OTPAuthURL string `json:"otpauth_url"`
}

type MFAEnableInput struct {
	Code string `json:"code" validate:"required,len=6,numeric" minLength:"6" maxLength:"6" pattern:"^[0-9]{6}$"`
}

type MFAEnableResponse struct {
	Enabled bool `json:"enabled"`
}

type MFAVerifyInput struct {
	ChallengeToken string `json:"challenge_token" validate:"required" minLength:"1"`
	Code           string `json:"code" validate:"required,len=6,numeric" minLength:"6" maxLength:"6" pattern:"^[0-9]{6}$"`
}
type RefreshInput struct {
	Token string `json:"token"`
}

type RefreshResponse struct {
	Token string `json:"access_token"`
}

type VerifyEmailInput struct {
	Token string `query:"t" validate:"required"`
}

type PasswordResetRequestInput struct {
	Email string `json:"email" validate:"required,email" format:"email"`
}

type PasswordResetInput struct {
	Token    string `json:"token" validate:"required"`
	Password string `json:"password" validate:"required,min=8,max=128" minLength:"8" maxLength:"128"`
}
