-- name: GetUserByEmail :one
SELECT * FROM users WHERE email = $1;

-- name: GetUserByID :one
SELECT * FROM users WHERE id = $1;

-- name: GetIdentityByProviderSubject :one
SELECT * FROM identities WHERE provider = $1 AND provider_subject = $2;

-- name: CreateAuthSession :one
INSERT INTO auth_sessions (id, user_id, device, refresh_token_hash, expires_at)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetAuthSession :one
SELECT * FROM auth_sessions WHERE id = $1;

-- name: TouchAuthSession :exec
UPDATE auth_sessions
SET last_seen_at = now()
WHERE id = $1 AND state = 'active';

-- name: RevokeAuthSession :exec
UPDATE auth_sessions
SET state = 'revoked', last_seen_at = now()
WHERE id = $1;

-- name: ListAuthSessionsByUser :many
SELECT * FROM auth_sessions
WHERE user_id = $1
ORDER BY last_seen_at DESC;

-- name: ListRoleAssignmentsByUser :many
SELECT * FROM role_assignments
WHERE user_id = $1
ORDER BY scope_type, scope_id, role;

-- name: CreateRoleAssignment :one
INSERT INTO role_assignments (id, user_id, role, scope_type, scope_id, institution_id)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (user_id, role, scope_type, scope_id) DO UPDATE
SET institution_id = EXCLUDED.institution_id
RETURNING *;
