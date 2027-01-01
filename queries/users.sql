-- name: CreateUser :one
INSERT INTO users (email, name, username, password, role_id)
SELECT @email, @name, @username, @password, r.id
FROM roles r
WHERE r.name = @role_name
  AND r.deleted_at IS NULL
RETURNING id, email, name, username, role_id, two_fa_enabled, verified_at, created_at, updated_at;

-- name: GetUserByEmail :one
SELECT id,
       email,
       name,
       username,
       password,
       role_id,
       two_fa_secret,
       two_fa_enabled,
       two_fa_encryption_version,
       verified_at,
       created_at,
       updated_at
FROM users
WHERE email = @email
  AND deleted_at IS NULL;

-- name: GetUserByID :one
SELECT id,
       email,
       name,
       username,
       password,
       role_id,
       two_fa_secret,
       two_fa_enabled,
       two_fa_encryption_version,
       verified_at,
       created_at,
       updated_at
FROM users
WHERE id = @id
  AND deleted_at IS NULL;

-- name: GetUserProfile :one
SELECT id,
       email,
       name,
       username,
       role_id,
       two_fa_enabled,
       verified_at,
       created_at,
       avatar_key
FROM users
WHERE id = @id
  AND deleted_at IS NULL;

-- name: UpdateUserAvatar :one
WITH previous AS (
    SELECT users.id, users.avatar_key
    FROM users
    WHERE users.id = @id
      AND users.deleted_at IS NULL
)
UPDATE users AS u
SET avatar_key = @avatar_key
FROM previous
WHERE u.id = previous.id
  AND u.deleted_at IS NULL
RETURNING previous.avatar_key AS previous_avatar_key;

-- name: SetUserTOTPSecret :exec
UPDATE users
SET two_fa_secret             = @two_fa_secret,
    two_fa_encryption_version = @two_fa_encryption_version,
    two_fa_enabled            = FALSE
WHERE id = @id;

-- name: EnableUserTOTP :exec
UPDATE users
SET two_fa_enabled = TRUE
WHERE id = @id;

-- name: CreateSession :exec
INSERT INTO sessions (user_id, refresh_token, device_name, expires_at)
VALUES (@user_id, @refresh_token, @device_name, @expires_at);

-- name: GetUserSession :one
SELECT
   	s.user_id,
	s.refresh_token,
	s.device_name,
	s.expires_at,
   	u.role_id
FROM sessions s
JOIN users u ON s.user_id = u.id
WHERE refresh_token = @refresh_token
  AND s.revoked_at IS NULL;

-- name: VerifyUserEmail :execrows
UPDATE users
	SET verified_at = NOW()
WHERE id = @id;

-- name: UpdateUserPassword :execrows
UPDATE users
	SET password = @password
WHERE id = @id
  AND deleted_at IS NULL;

-- name: RevokeUserSessions :exec
UPDATE sessions
	SET revoked_at = NOW()
WHERE user_id = @user_id;

-- name: CleanupSessions :execrows
DELETE FROM sessions
WHERE expires_at < NOW()
   OR revoked_at < NOW() - INTERVAL '1 month';
