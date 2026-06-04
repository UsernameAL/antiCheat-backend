-- name: CreateSubmission :one
INSERT INTO submissions (
  id, draft_id, assignment_id, student_id, draft_version, content_hash, supporting_file_count
)
SELECT $1, d.id, d.assignment_id, d.student_id, d.version, $2, $3
FROM drafts d
WHERE d.id = $4 AND d.version = $5
RETURNING *;

-- name: LockDraftOnSubmit :exec
UPDATE drafts SET status = 'submitted', updated_at = now()
WHERE id = $1;

-- name: CreateAnalysisRun :one
INSERT INTO analysis_runs (id, submission_id, analysis_version, status)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: CreateEvidenceReport :one
INSERT INTO evidence_reports (
  id, submission_id, assignment_id, student_id, analysis_run_id, status, analysis_version
)
SELECT $1, s.id, s.assignment_id, s.student_id, $2, $3, $4
FROM submissions s
WHERE s.id = $5
RETURNING *;

-- name: GetEvidenceReport :one
SELECT * FROM evidence_reports WHERE id = $1;

-- name: GetEvidenceReportBySubmission :one
SELECT * FROM evidence_reports WHERE submission_id = $1 ORDER BY created_at DESC LIMIT 1;

-- name: UpsertReportSection :one
INSERT INTO report_sections (
  id, report_id, section_key, title, provenance, summary, data, evidence_refs
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (report_id, section_key) DO UPDATE
SET title = EXCLUDED.title,
    provenance = EXCLUDED.provenance,
    summary = EXCLUDED.summary,
    data = EXCLUDED.data,
    evidence_refs = EXCLUDED.evidence_refs
RETURNING *;

-- name: ListReportSections :many
SELECT * FROM report_sections WHERE report_id = $1 ORDER BY created_at, section_key;

-- name: CreateRiskSignal :one
INSERT INTO risk_signals (
  id, report_id, type, severity, provenance, title, explanation,
  rule_source, threshold, reliability, evidence_refs, review_guidance
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
RETURNING *;

-- name: ListRiskSignals :many
SELECT * FROM risk_signals WHERE report_id = $1 ORDER BY created_at;

-- name: CreateReviewerNote :one
INSERT INTO reviewer_notes (id, report_id, author_user_id, body, visibility, evidence_refs)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: ListReviewerNotes :many
SELECT * FROM reviewer_notes WHERE report_id = $1 ORDER BY created_at DESC;

-- name: CreateExportJob :one
INSERT INTO export_jobs (id, report_id, type, status)
VALUES ($1, $2, $3, 'queued')
RETURNING *;

-- name: GetExportJob :one
SELECT * FROM export_jobs WHERE id = $1;
