# DraftTrace Backend Implementation Decisions

These defaults resolve the open implementation decisions from `api-contract.md` for the first backend build.

## Confirmed By User

- Backend stack: Go + Gin + sqlc.
- Infrastructure: Dockerized PostgreSQL and Redis.
- Scope target: full PRD route surface, not only Phase 1.

## Defaults Chosen For Implementation

- Realtime uses WebSocket at `/api/v1/realtime/assignments/{assignment_id}` with Redis pub/sub fanout.
- Rich text content uses `prosemirror_json`.
- MVP auth supports email/password and passwordless email contracts. Google, Microsoft, OIDC, and SAML are represented in the identity model for later provider integration.
- Upload sessions return backend-hosted PUT URLs for local storage under `var/uploads`; this preserves the direct-upload flow and can later switch to S3 or MinIO signed URLs.
- File scanning is represented by `scan_status`; local MVP completes files as `clean` after upload completion.
- Report exports are queued records first; concrete PDF/CSV workers can attach generated files through `export_jobs.file_id`.
- OCR/text extraction for uploaded PDFs/images is deferred behind file-processing jobs.
- AI-use policy starts with `disclose_if_used`, matching the contract examples.
- Student-visible writing history is not exposed by default; the backend stores data for educator/reviewer evidence views.
- Default retention is 365 days at the institution policy level.

## Production Notes

- The schema separates observed raw events, derived signals, generated report sections, reviewer-authored notes, and audit logs.
- The API does not emit binary misconduct verdicts. Reports may contain review priority and explainable signals only.
- Access control is enforced through bearer-token principals and role permissions; deeper per-resource policy checks should be expanded as endpoints move from scaffold to hardened release.
