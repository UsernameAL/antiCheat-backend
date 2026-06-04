-- name: CreateFile :one
INSERT INTO files (
  id, purpose, owner_user_id, institution_id, filename, content_type,
  size_bytes, sha256, storage_key, scan_status, status
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING *;

-- name: CreateUploadSession :one
INSERT INTO upload_sessions (
  id, file_id, purpose, scope_type, scope_id, max_size_bytes,
  allowed_content_types, expires_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: GetUploadSession :one
SELECT * FROM upload_sessions WHERE id = $1;

-- name: CompleteUploadSession :one
UPDATE upload_sessions
SET status = 'ready'
WHERE id = $1
RETURNING *;

-- name: GetFile :one
SELECT * FROM files WHERE id = $1;

-- name: MarkFileReady :one
UPDATE files
SET status = 'ready', scan_status = 'clean', size_bytes = $2, sha256 = $3, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: CreateNotification :one
INSERT INTO notifications (id, user_id, type, title, body, metadata)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: ListNotifications :many
SELECT * FROM notifications
WHERE user_id = $1 AND ($2::boolean = false OR read_at IS NULL)
ORDER BY created_at DESC
LIMIT $3;

-- name: CreateAuditLog :one
INSERT INTO audit_logs (id, institution_id, actor_user_id, action, resource_type, resource_id, metadata)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: ListAuditLogs :many
SELECT * FROM audit_logs
WHERE ($1::text = '' OR actor_user_id = $1)
  AND ($2::text = '' OR resource_type = $2)
ORDER BY created_at DESC
LIMIT $3;
