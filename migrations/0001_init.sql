-- +goose Up
CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE institutions (
  id text PRIMARY KEY,
  name text NOT NULL,
  default_locale text NOT NULL DEFAULT 'en',
  allowed_locales text[] NOT NULL DEFAULT ARRAY['en','zh-CN','es','ja','ko'],
  default_ai_use_policy text NOT NULL DEFAULT 'disclose_if_used',
  retention_days integer NOT NULL DEFAULT 365,
  student_reflection_enabled boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE users (
  id text PRIMARY KEY,
  institution_id text REFERENCES institutions(id),
  display_name text NOT NULL,
  email text NOT NULL UNIQUE,
  primary_role text NOT NULL CHECK (primary_role IN ('student','educator','admin')),
  locale text NOT NULL DEFAULT 'en',
  timezone text NOT NULL DEFAULT 'UTC',
  accessibility jsonb NOT NULL DEFAULT '{}'::jsonb,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE identities (
  id text PRIMARY KEY,
  user_id text NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  provider text NOT NULL,
  provider_subject text NOT NULL,
  password_hash text,
  metadata jsonb NOT NULL DEFAULT '{}'::jsonb,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE(provider, provider_subject)
);

CREATE TABLE auth_sessions (
  id text PRIMARY KEY,
  user_id text NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  state text NOT NULL DEFAULT 'active' CHECK (state IN ('active','expired','revoked')),
  device jsonb NOT NULL DEFAULT '{}'::jsonb,
  refresh_token_hash text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  last_seen_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL
);

CREATE TABLE role_assignments (
  id text PRIMARY KEY,
  user_id text NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  role text NOT NULL CHECK (role IN ('student','educator','admin')),
  scope_type text NOT NULL CHECK (scope_type IN ('institution','class','assignment','draft','submission','report')),
  scope_id text NOT NULL,
  institution_id text NOT NULL REFERENCES institutions(id),
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE(user_id, role, scope_type, scope_id)
);

CREATE TABLE classes (
  id text PRIMARY KEY,
  institution_id text NOT NULL REFERENCES institutions(id),
  name text NOT NULL,
  created_by text REFERENCES users(id),
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE enrollments (
  id text PRIMARY KEY,
  class_id text REFERENCES classes(id) ON DELETE CASCADE,
  assignment_id text,
  student_id text NOT NULL REFERENCES users(id),
  state text NOT NULL DEFAULT 'active',
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE(class_id, student_id),
  UNIQUE(assignment_id, student_id)
);

CREATE TABLE assignments (
  id text PRIMARY KEY,
  institution_id text NOT NULL REFERENCES institutions(id),
  educator_id text NOT NULL REFERENCES users(id),
  title text NOT NULL,
  subject text NOT NULL DEFAULT '',
  requirements text NOT NULL DEFAULT '',
  teacher_contact text NOT NULL DEFAULT '',
  state text NOT NULL DEFAULT 'draft' CHECK (state IN ('draft','published','active','closed','archived')),
  deadline_at timestamptz,
  published_at timestamptz,
  policy jsonb NOT NULL DEFAULT '{}'::jsonb,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

ALTER TABLE enrollments
  ADD CONSTRAINT enrollments_assignment_fk FOREIGN KEY (assignment_id) REFERENCES assignments(id) ON DELETE CASCADE;

CREATE TABLE files (
  id text PRIMARY KEY,
  purpose text NOT NULL,
  owner_user_id text NOT NULL REFERENCES users(id),
  institution_id text NOT NULL REFERENCES institutions(id),
  filename text NOT NULL,
  content_type text NOT NULL,
  size_bytes bigint NOT NULL,
  sha256 text NOT NULL,
  storage_key text NOT NULL,
  scan_status text NOT NULL DEFAULT 'pending' CHECK (scan_status IN ('pending','clean','blocked','failed')),
  status text NOT NULL DEFAULT 'created' CHECK (status IN ('created','uploaded','processing','ready','failed','canceled')),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE upload_sessions (
  id text PRIMARY KEY,
  file_id text NOT NULL REFERENCES files(id) ON DELETE CASCADE,
  purpose text NOT NULL,
  scope_type text NOT NULL,
  scope_id text NOT NULL,
  status text NOT NULL DEFAULT 'created' CHECK (status IN ('created','uploaded','processing','ready','failed','canceled')),
  max_size_bytes bigint NOT NULL,
  allowed_content_types text[] NOT NULL,
  expires_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE assignment_attachments (
  id text PRIMARY KEY,
  assignment_id text NOT NULL REFERENCES assignments(id) ON DELETE CASCADE,
  file_id text NOT NULL REFERENCES files(id),
  label text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE(assignment_id, file_id)
);

CREATE TABLE assignment_invites (
  id text PRIMARY KEY,
  assignment_id text NOT NULL REFERENCES assignments(id) ON DELETE CASCADE,
  email text NOT NULL,
  token_hash text NOT NULL UNIQUE,
  state text NOT NULL DEFAULT 'valid',
  expires_at timestamptz NOT NULL,
  accepted_user_id text REFERENCES users(id),
  accepted_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE assignment_access_tokens (
  id text PRIMARY KEY,
  assignment_id text NOT NULL REFERENCES assignments(id) ON DELETE CASCADE,
  token_hash text NOT NULL UNIQUE,
  restricted_to_domain text,
  state text NOT NULL DEFAULT 'valid',
  expires_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE accommodation_overrides (
  id text PRIMARY KEY,
  assignment_id text NOT NULL REFERENCES assignments(id) ON DELETE CASCADE,
  student_id text NOT NULL REFERENCES users(id),
  extended_deadline_at timestamptz,
  reduced_alert_policies text[] NOT NULL DEFAULT ARRAY[]::text[],
  notes text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE(assignment_id, student_id)
);

CREATE TABLE drafts (
  id text PRIMARY KEY,
  assignment_id text NOT NULL REFERENCES assignments(id) ON DELETE CASCADE,
  student_id text NOT NULL REFERENCES users(id),
  content jsonb NOT NULL DEFAULT '{"format":"prosemirror_json","body":{}}'::jsonb,
  version integer NOT NULL DEFAULT 1,
  status text NOT NULL DEFAULT 'in_progress',
  word_count integer NOT NULL DEFAULT 0,
  last_saved_at timestamptz NOT NULL DEFAULT now(),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE(assignment_id, student_id)
);

CREATE TABLE draft_versions (
  id text PRIMARY KEY,
  draft_id text NOT NULL REFERENCES drafts(id) ON DELETE CASCADE,
  version integer NOT NULL,
  content jsonb NOT NULL,
  word_count integer NOT NULL,
  saved_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE(draft_id, version)
);

CREATE TABLE writing_sessions (
  id text PRIMARY KEY,
  draft_id text NOT NULL REFERENCES drafts(id) ON DELETE CASCADE,
  assignment_id text NOT NULL REFERENCES assignments(id),
  student_id text NOT NULL REFERENCES users(id),
  state text NOT NULL DEFAULT 'active' CHECK (state IN ('active','idle','paused','reconnecting','closed')),
  client_instance_id text NOT NULL,
  editor_version text NOT NULL,
  timezone text NOT NULL,
  started_at timestamptz NOT NULL DEFAULT now(),
  last_event_at timestamptz,
  client_sequence_next integer NOT NULL DEFAULT 1,
  closed_at timestamptz
);

CREATE TABLE session_events (
  id text PRIMARY KEY,
  session_id text NOT NULL REFERENCES writing_sessions(id) ON DELETE CASCADE,
  draft_id text NOT NULL REFERENCES drafts(id) ON DELETE CASCADE,
  client_event_id text NOT NULL,
  event_type text NOT NULL,
  client_ts timestamptz NOT NULL,
  server_ts timestamptz NOT NULL DEFAULT now(),
  seq_no integer NOT NULL,
  position_start integer,
  position_end integer,
  char_count integer NOT NULL DEFAULT 0,
  content_excerpt text,
  source text NOT NULL DEFAULT 'unknown',
  metadata jsonb NOT NULL DEFAULT '{}'::jsonb,
  accepted boolean NOT NULL DEFAULT true,
  UNIQUE(session_id, client_event_id),
  UNIQUE(session_id, seq_no)
);

CREATE TABLE reflection_checkins (
  id text PRIMARY KEY,
  draft_id text NOT NULL REFERENCES drafts(id) ON DELETE CASCADE,
  session_id text REFERENCES writing_sessions(id),
  prompt_id text NOT NULL,
  response jsonb NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE tool_use_disclosures (
  id text PRIMARY KEY,
  draft_id text NOT NULL REFERENCES drafts(id) ON DELETE CASCADE,
  session_id text REFERENCES writing_sessions(id),
  tool_type text NOT NULL,
  tool_name text NOT NULL,
  used_for text[] NOT NULL,
  free_text text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE draft_supporting_files (
  id text PRIMARY KEY,
  draft_id text NOT NULL REFERENCES drafts(id) ON DELETE CASCADE,
  file_id text NOT NULL REFERENCES files(id),
  label text NOT NULL DEFAULT '',
  declared_purpose text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE(draft_id, file_id)
);

CREATE TABLE submissions (
  id text PRIMARY KEY,
  draft_id text NOT NULL REFERENCES drafts(id),
  assignment_id text NOT NULL REFERENCES assignments(id),
  student_id text NOT NULL REFERENCES users(id),
  draft_version integer NOT NULL,
  content_hash text NOT NULL,
  supporting_file_count integer NOT NULL DEFAULT 0,
  state text NOT NULL DEFAULT 'submitted',
  submitted_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE analysis_runs (
  id text PRIMARY KEY,
  submission_id text NOT NULL REFERENCES submissions(id) ON DELETE CASCADE,
  analysis_version text NOT NULL,
  status text NOT NULL DEFAULT 'queued',
  metrics jsonb NOT NULL DEFAULT '{}'::jsonb,
  started_at timestamptz,
  completed_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE evidence_reports (
  id text PRIMARY KEY,
  submission_id text NOT NULL REFERENCES submissions(id) ON DELETE CASCADE,
  assignment_id text NOT NULL REFERENCES assignments(id),
  student_id text NOT NULL REFERENCES users(id),
  analysis_run_id text REFERENCES analysis_runs(id),
  status text NOT NULL DEFAULT 'generating',
  analysis_version text NOT NULL,
  review_priority text NOT NULL DEFAULT 'normal',
  snapshot jsonb NOT NULL DEFAULT '{}'::jsonb,
  generated_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE report_sections (
  id text PRIMARY KEY,
  report_id text NOT NULL REFERENCES evidence_reports(id) ON DELETE CASCADE,
  section_key text NOT NULL,
  title text NOT NULL,
  provenance text NOT NULL,
  summary text NOT NULL DEFAULT '',
  data jsonb NOT NULL DEFAULT '{}'::jsonb,
  evidence_refs jsonb NOT NULL DEFAULT '[]'::jsonb,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE(report_id, section_key)
);

CREATE TABLE risk_signals (
  id text PRIMARY KEY,
  report_id text NOT NULL REFERENCES evidence_reports(id) ON DELETE CASCADE,
  type text NOT NULL,
  severity text NOT NULL,
  provenance text NOT NULL DEFAULT 'derived',
  title text NOT NULL,
  explanation text NOT NULL,
  rule_source text NOT NULL,
  threshold jsonb NOT NULL DEFAULT '{}'::jsonb,
  reliability text NOT NULL DEFAULT 'medium',
  evidence_refs jsonb NOT NULL DEFAULT '[]'::jsonb,
  review_guidance text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE reviewer_notes (
  id text PRIMARY KEY,
  report_id text NOT NULL REFERENCES evidence_reports(id) ON DELETE CASCADE,
  author_user_id text NOT NULL REFERENCES users(id),
  body text NOT NULL,
  visibility text NOT NULL DEFAULT 'private_reviewers',
  evidence_refs jsonb NOT NULL DEFAULT '[]'::jsonb,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE review_assignments (
  id text PRIMARY KEY,
  report_id text NOT NULL REFERENCES evidence_reports(id) ON DELETE CASCADE,
  reviewer_id text NOT NULL REFERENCES users(id),
  reason text NOT NULL DEFAULT '',
  state text NOT NULL DEFAULT 'assigned',
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE review_decisions (
  id text PRIMARY KEY,
  report_id text NOT NULL REFERENCES evidence_reports(id) ON DELETE CASCADE,
  reviewer_id text NOT NULL REFERENCES users(id),
  resolution text NOT NULL,
  rationale text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE notifications (
  id text PRIMARY KEY,
  user_id text NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  type text NOT NULL,
  title text NOT NULL,
  body text NOT NULL,
  metadata jsonb NOT NULL DEFAULT '{}'::jsonb,
  created_at timestamptz NOT NULL DEFAULT now(),
  read_at timestamptz
);

CREATE TABLE export_jobs (
  id text PRIMARY KEY,
  report_id text NOT NULL REFERENCES evidence_reports(id) ON DELETE CASCADE,
  type text NOT NULL,
  status text NOT NULL DEFAULT 'queued',
  file_id text REFERENCES files(id),
  download_url text,
  expires_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE audit_logs (
  id text PRIMARY KEY,
  institution_id text REFERENCES institutions(id),
  actor_user_id text REFERENCES users(id),
  action text NOT NULL,
  resource_type text NOT NULL,
  resource_id text NOT NULL,
  metadata jsonb NOT NULL DEFAULT '{}'::jsonb,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_assignments_educator ON assignments(educator_id, state, deadline_at);
CREATE INDEX idx_drafts_student_assignment ON drafts(student_id, assignment_id);
CREATE INDEX idx_sessions_assignment_state ON writing_sessions(assignment_id, state, last_event_at DESC);
CREATE INDEX idx_events_session_seq ON session_events(session_id, seq_no);
CREATE INDEX idx_events_draft_type ON session_events(draft_id, event_type, server_ts);
CREATE INDEX idx_reports_assignment ON evidence_reports(assignment_id, status);
CREATE INDEX idx_notifications_user_unread ON notifications(user_id, read_at, created_at DESC);
CREATE INDEX idx_audit_resource ON audit_logs(resource_type, resource_id, created_at DESC);

-- +goose Down
DROP TABLE IF EXISTS audit_logs;
DROP TABLE IF EXISTS export_jobs;
DROP TABLE IF EXISTS notifications;
DROP TABLE IF EXISTS review_decisions;
DROP TABLE IF EXISTS review_assignments;
DROP TABLE IF EXISTS reviewer_notes;
DROP TABLE IF EXISTS risk_signals;
DROP TABLE IF EXISTS report_sections;
DROP TABLE IF EXISTS evidence_reports;
DROP TABLE IF EXISTS analysis_runs;
DROP TABLE IF EXISTS submissions;
DROP TABLE IF EXISTS draft_supporting_files;
DROP TABLE IF EXISTS tool_use_disclosures;
DROP TABLE IF EXISTS reflection_checkins;
DROP TABLE IF EXISTS session_events;
DROP TABLE IF EXISTS writing_sessions;
DROP TABLE IF EXISTS draft_versions;
DROP TABLE IF EXISTS drafts;
DROP TABLE IF EXISTS accommodation_overrides;
DROP TABLE IF EXISTS assignment_access_tokens;
DROP TABLE IF EXISTS assignment_invites;
DROP TABLE IF EXISTS assignment_attachments;
DROP TABLE IF EXISTS upload_sessions;
DROP TABLE IF EXISTS files;
DROP TABLE IF EXISTS enrollments;
DROP TABLE IF EXISTS classes;
DROP TABLE IF EXISTS assignments;
DROP TABLE IF EXISTS role_assignments;
DROP TABLE IF EXISTS auth_sessions;
DROP TABLE IF EXISTS identities;
DROP TABLE IF EXISTS users;
DROP TABLE IF EXISTS institutions;
