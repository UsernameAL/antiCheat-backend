-- name: CreateAssignment :one
INSERT INTO assignments (
  id, institution_id, educator_id, title, subject, requirements,
  teacher_contact, deadline_at, policy
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: GetAssignment :one
SELECT * FROM assignments WHERE id = $1;

-- name: ListEducatorAssignments :many
SELECT
  a.*,
  count(s.id) FILTER (WHERE s.state = 'submitted')::int AS received_count,
  count(d.id) FILTER (WHERE d.id IS NULL)::int AS unreceived_count,
  count(er.id) FILTER (WHERE er.status IN ('ready','generating'))::int AS review_queue_count
FROM assignments a
LEFT JOIN drafts d ON d.assignment_id = a.id
LEFT JOIN submissions s ON s.assignment_id = a.id AND s.student_id = d.student_id
LEFT JOIN evidence_reports er ON er.submission_id = s.id
WHERE a.educator_id = $1
  AND ($2::text = '' OR a.state = $2)
  AND ($3::text = '' OR a.title ILIKE '%' || $3 || '%' OR a.subject ILIKE '%' || $3 || '%')
GROUP BY a.id
ORDER BY a.deadline_at NULLS LAST, a.created_at DESC
LIMIT $4;

-- name: UpdateAssignment :one
UPDATE assignments
SET
  title = COALESCE(sqlc.narg(title), title),
  subject = COALESCE(sqlc.narg(subject), subject),
  requirements = COALESCE(sqlc.narg(requirements), requirements),
  teacher_contact = COALESCE(sqlc.narg(teacher_contact), teacher_contact),
  deadline_at = COALESCE(sqlc.narg(deadline_at), deadline_at),
  policy = COALESCE(sqlc.narg(policy), policy),
  updated_at = now()
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: SetAssignmentState :one
UPDATE assignments
SET state = $2,
    published_at = CASE WHEN $2 IN ('published','active') AND published_at IS NULL THEN now() ELSE published_at END,
    updated_at = now()
WHERE id = $1
RETURNING *;

-- name: CreateAssignmentAttachment :one
INSERT INTO assignment_attachments (id, assignment_id, file_id, label)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: ListAssignmentAttachments :many
SELECT aa.*, f.filename, f.content_type, f.size_bytes, f.scan_status, f.status
FROM assignment_attachments aa
JOIN files f ON f.id = aa.file_id
WHERE aa.assignment_id = $1
ORDER BY aa.created_at;

-- name: DeleteAssignmentAttachment :exec
DELETE FROM assignment_attachments
WHERE assignment_id = $1 AND id = $2;

-- name: CreateAssignmentInvite :one
INSERT INTO assignment_invites (id, assignment_id, email, token_hash, expires_at)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: ListAssignmentRosterSummary :many
SELECT
  u.id AS student_id,
  u.display_name,
  u.email,
  COALESCE(d.status, 'not_started') AS state,
  COALESCE(d.word_count, 0)::int AS word_count,
  d.last_saved_at AS last_activity_at,
  COALESCE(sum(EXTRACT(EPOCH FROM (COALESCE(ws.closed_at, now()) - ws.started_at))), 0)::int AS editing_time_seconds,
  s.id IS NOT NULL AS review_available,
  d.id IS NOT NULL AS progress_available
FROM enrollments e
JOIN users u ON u.id = e.student_id
LEFT JOIN drafts d ON d.assignment_id = e.assignment_id AND d.student_id = e.student_id
LEFT JOIN writing_sessions ws ON ws.draft_id = d.id
LEFT JOIN submissions s ON s.draft_id = d.id
WHERE e.assignment_id = $1
GROUP BY u.id, d.id, s.id
ORDER BY u.display_name;
