-- name: GetOrCreateDraft :one
INSERT INTO drafts (id, assignment_id, student_id)
VALUES ($1, $2, $3)
ON CONFLICT (assignment_id, student_id) DO UPDATE
SET updated_at = drafts.updated_at
RETURNING *;

-- name: GetDraft :one
SELECT * FROM drafts WHERE id = $1;

-- name: AutosaveDraft :one
UPDATE drafts
SET content = $3,
    version = version + 1,
    word_count = $4,
    last_saved_at = now(),
    updated_at = now()
WHERE id = $1 AND version = $2 AND status IN ('in_progress','reopened')
RETURNING *;

-- name: CreateDraftVersion :one
INSERT INTO draft_versions (id, draft_id, version, content, word_count)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: StartWritingSession :one
INSERT INTO writing_sessions (
  id, draft_id, assignment_id, student_id, client_instance_id, editor_version, timezone
)
SELECT $1, d.id, d.assignment_id, d.student_id, $2, $3, $4
FROM drafts d
WHERE d.id = $5
RETURNING *;

-- name: UpdateWritingSessionState :one
UPDATE writing_sessions
SET state = $2,
    closed_at = CASE WHEN $2 = 'closed' THEN now() ELSE closed_at END,
    last_event_at = COALESCE(last_event_at, now())
WHERE id = $1
RETURNING *;

-- name: HeartbeatSession :one
UPDATE writing_sessions
SET last_event_at = now(),
    state = CASE WHEN state = 'closed' THEN state ELSE 'active' END
WHERE id = $1
RETURNING *;

-- name: GetWritingSession :one
SELECT * FROM writing_sessions WHERE id = $1;

-- name: CreateSessionEvent :one
INSERT INTO session_events (
  id, session_id, draft_id, client_event_id, event_type, client_ts, seq_no,
  position_start, position_end, char_count, content_excerpt, source, metadata
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
ON CONFLICT (session_id, client_event_id) DO UPDATE
SET accepted = session_events.accepted
RETURNING *;

-- name: AdvanceSessionSequence :one
UPDATE writing_sessions
SET client_sequence_next = $2,
    last_event_at = now()
WHERE id = $1
RETURNING *;

-- name: ListLiveSessionsForAssignment :many
SELECT ws.*, d.word_count, u.display_name, u.email
FROM writing_sessions ws
JOIN drafts d ON d.id = ws.draft_id
JOIN users u ON u.id = ws.student_id
WHERE ws.assignment_id = $1 AND ws.state IN ('active','idle','paused','reconnecting')
ORDER BY ws.last_event_at DESC NULLS LAST;

-- name: ListEventsForReport :many
SELECT se.*
FROM session_events se
JOIN submissions s ON s.draft_id = se.draft_id
JOIN evidence_reports er ON er.submission_id = s.id
WHERE er.id = $1
  AND ($2::text = '' OR se.event_type = $2)
  AND se.seq_no > $3
ORDER BY se.seq_no
LIMIT $4;
