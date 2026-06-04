# Backend PRD

# Product Name

DraftTrace

## Document Purpose

Define the backend product and platform requirements for an original writing-process review system that supports the frontend described in the frontend PRD.

This backend PRD is aligned to the same shared capability IDs `CAP-01` through `CAP-10`.

## Product Intent

The backend exists to make writing-process evidence trustworthy, reviewable, and operationally safe. It must support human review rather than pretend to deliver infallible automated misconduct judgments.

## Core Principles

- evidence integrity before analytics sophistication
- explicit separation between observed data and inferred risk
- institution-safe security and privacy posture
- explainable outputs
- complete traceability from raw events to review artifact

## Shared Capabilities

- `CAP-01` Assignment authoring and distribution
- `CAP-02` Student writing workspace and draft persistence
- `CAP-03` Trusted writing-session capture
- `CAP-04` Live monitoring and session awareness
- `CAP-05` Evidence review and replay
- `CAP-06` Risk signals and reviewer guidance
- `CAP-07` Submission, locking, and report generation
- `CAP-08` Notifications and collaboration
- `CAP-09` Accessibility, localization, and settings
- `CAP-10` Audit history, exports, and admin oversight

## Service Boundaries

## 1. Identity And Access Service

Responsibilities:

- authentication
- role and permission checks
- institution and class scoping
- access tokens for active writing sessions
- login session lifecycle
- invite acceptance and account linking
- authorization policy evaluation

## 2. Assignment Service

Responsibilities:

- assignment CRUD
- roster distribution
- assignment states
- accommodation overrides

## 3. Draft And Session Service

Responsibilities:

- draft persistence
- writing session lifecycle
- event ingest
- lock and submission state

## 4. Analysis Service

Responsibilities:

- event normalization
- metric computation
- anomaly and pattern detection
- summary generation inputs

## 5. Review And Report Service

Responsibilities:

- evidence assembly
- report snapshots
- reviewer notes
- exports

## 6. Notification Service

Responsibilities:

- assignment notifications
- submission notifications
- review workflow notices

## 7. Audit And Compliance Service

Responsibilities:

- audit logs
- retention enforcement
- policy change history
- export access logs

## Domain Entities

- Institution
- User
- Identity
- IdentityProvider
- AuthSession
- RefreshToken
- RoleAssignment
- PermissionGrant
- Class
- Enrollment
- Assignment
- AssignmentInvite
- AssignmentAccessToken
- AssignmentPolicy
- AccommodationOverride
- Draft
- WritingSession
- SessionEvent
- Submission
- ReflectionCheckIn
- ToolUseDisclosure
- AnalysisRun
- RiskSignal
- EvidenceReport
- ReviewerNote
- ReviewDecision
- AuditLog
- Notification

## Authentication And Authorization Model

Authentication and authorization are cross-cutting backend requirements.

### Identity model

The backend must separate user identity from application role.

Minimum entities:

- `User`: person-level account used across the product
- `Identity`: login credential or external identity linked to a user
- `IdentityProvider`: source such as email/password, passwordless email, Google Workspace, Microsoft, OIDC, or SAML
- `AuthSession`: active login session with device and expiry metadata
- `RoleAssignment`: role granted to a user in a scope
- `PermissionGrant`: derived or explicit permission used for access checks

### Roles

The backend must support:

- student
- educator
- admin

A user may hold multiple roles across different scopes.

### Authorization scopes

Permissions must be evaluated against explicit scopes:

- institution
- class
- assignment
- draft
- submission
- report

### Permission examples

The backend must expose frontend-usable permissions such as:

- `can_create_assignment`
- `can_edit_assignment`
- `can_publish_assignment`
- `can_write_assignment`
- `can_submit_draft`
- `can_view_live_session`
- `can_view_report`
- `can_export_report`
- `can_manage_policy`

### Session model

The backend must support:

- access tokens for short-lived API access
- refresh tokens or equivalent secure session renewal
- session revocation
- logout from current device
- logout from all devices
- audit logging for sensitive auth events

### Invite and account linking model

Assignment invites and access links must:

- resolve to a specific assignment and institution scope
- support account creation or sign-in
- prevent access when expired, revoked, or already invalid
- link accepted invites to the authenticated user
- avoid exposing assignment content until access is verified

## Functional Requirements

## Auth Functional Requirements

### BE-AUTH.1 Sign-in and session lifecycle

The backend must support:

- sign-in
- token refresh
- current-user lookup
- logout
- active session listing
- session revocation

### BE-AUTH.2 Provider support

The MVP may start with email-based authentication, but the model must support future institutional providers:

- passwordless email
- email and password
- Google Workspace
- Microsoft
- OIDC
- SAML

### BE-AUTH.3 Role-aware current user response

The backend must return the user's active roles, scopes, and frontend permissions in the current-user endpoint.

### BE-AUTH.4 Invite acceptance

The backend must support invite acceptance for:

- direct email invite
- share link
- QR-backed assignment link

Invite acceptance must create or update enrollment and assignment access records.

### BE-AUTH.5 Authorization enforcement

Every endpoint that touches assignment, draft, session, submission, report, export, or admin data must enforce scoped authorization server-side.

## `CAP-01` Assignment Authoring And Distribution

### BE-01.1 Assignment management

The backend must support:

- create, update, archive, duplicate, reopen assignment
- assign to classes, sections, or individuals
- policy inheritance from institution and class defaults
- controlled assignment distribution through invites, links, or institution-approved access flows

### BE-01.2 Assignment state model

Assignments must support at least:

- draft
- published
- active
- closed
- archived

### BE-01.3 Roster mapping

The backend must persist roster membership and assignment targeting in a way that supports:

- teacher dashboards
- live session filtering
- review queues

### BE-01.4 Assignment distribution artifacts

The backend must support generation and management of:

- student email invites
- shareable assignment links
- downloadable QR-backed access artifacts where needed

These artifacts must be revocable, scoped, and auditable.

### BE-01.5 Assignment list and summary aggregates

The backend must provide list-ready aggregates for educators, including:

- received count
- unreceived count
- publish date
- deadline
- completion state filters

## `CAP-02` Student Writing Workspace And Draft Persistence

### BE-02.1 Draft persistence

The backend must store:

- current draft content
- version checkpoints
- editor metadata needed for recovery

### BE-02.2 Autosave API

Provide autosave endpoints with:

- optimistic versioning
- conflict-safe write semantics
- partial recovery support

### BE-02.3 Reflection and disclosure capture

The backend must support policy-controlled capture of:

- student reflection check-ins
- self-reported writing difficulties
- tool-use disclosures, including AI tools when used

These records must be linked to assignment, draft, and session context where applicable.

### BE-02.4 Submission receipt

On submission, the backend must generate:

- immutable submission record
- submission timestamp
- content hash or equivalent integrity marker
- status returned to frontend

### BE-02.5 Student assignment state contract

The backend must provide a normalized state contract for student assignment detail views, including:

- new
- not started
- in progress
- submitted
- reopened

The frontend should derive view behavior from this state contract rather than from ad hoc per-page logic.

## `CAP-03` Trusted Writing-Session Capture

### BE-03.1 Session lifecycle

The backend must support:

- session start
- heartbeat
- pause/resume
- reconnect
- submission close

### BE-03.2 Event ingest

The backend must accept normalized writing events such as:

- insert
- delete
- replace
- paste
- cut
- cursor move
- focus blur/focus restore
- save
- submit

### BE-03.3 Trusted timestamps and ordering

The system must preserve:

- server-received timestamp
- client event timestamp
- event sequence number
- session identifier

### BE-03.4 Tamper-resistance

The backend must implement reasonable tamper controls such as:

- signed session tokens
- monotonic sequence validation
- suspicious gap detection
- immutable raw-event storage after submission

## `CAP-04` Live Monitoring And Session Awareness

### BE-04.1 Session summary aggregation

The backend must compute live session summaries including:

- active/idle state
- last event time
- current word count
- session duration
- high-level alert markers

### BE-04.2 Live query APIs

Provide educator-facing APIs and/or websocket channels for:

- active writers by assignment
- idle students
- submission updates
- session anomaly markers

### BE-04.3 Assignment detail roster summaries

The backend must provide educator assignment-detail rosters with per-student summary fields such as:

- status
- editing time
- word count
- editing cycle length
- review availability

## `CAP-05` Evidence Review And Replay

### BE-05.1 Replay-ready event model

The backend must store events in a form that supports:

- timeline scrubbing
- event filtering
- reconstruction of major document states

### BE-05.2 Derived evidence artifacts

The backend must produce:

- version milestones
- paste-event summaries
- editing-time summaries
- revision density windows
- inactivity windows
- word-introduction timeline
- struggle-pattern markers such as repeated rewrites or prolonged stalls in a section

The backend must also support report sections aligned to the frontend review workspace, including:

- overview metrics
- event logs
- playback data
- paste-event summaries
- activity summaries
- vocabulary timelines
- version comparison artifacts

### BE-05.3 Evidence provenance model

Every report artifact must indicate whether it is:

- raw observed event data
- derived metric
- generated narrative summary

## `CAP-06` Risk Signals And Reviewer Guidance

### BE-06.1 Signal engine

The backend must compute review signals such as:

- oversized paste events
- abrupt content growth
- low revision density across large word additions
- inconsistent writing tempo
- suspicious session discontinuities
- possible struggle indicators that suggest difficulty rather than misconduct

### BE-06.2 Signal governance

Each signal must include:

- rule or model source
- threshold used
- confidence or reliability band where applicable
- explanation text for reviewers

### BE-06.3 No silent verdicts

The backend must not emit a hidden yes/no misconduct verdict as the primary system output. It may emit a review priority category, but only with explainable supporting signals.

### BE-06.4 AI-use exploration support

The backend must support evidence assembly for AI-use exploration by correlating:

- student tool-use disclosures
- relevant session windows
- paste or revision segments
- assignment policy regarding allowed or disallowed AI use

This capability must support contextual review rather than binary automated judgment.

## `CAP-07` Submission, Locking, And Report Generation

### BE-07.1 Submission locking

On final submission, the backend must:

- close the active session
- prevent unapproved modification
- freeze the report input set

### BE-07.2 Report generation

The backend must create a report snapshot that includes:

- assignment context
- student context
- session metrics
- signals
- event log excerpt references
- version comparison artifacts
- editing-time summaries
- reflection and tool-use disclosure summaries where available

The report model must support distinct downloadable outputs for:

- student paper PDF
- evidence report PDF
- combined export bundle when enabled

### BE-07.3 Reopen flow

If a teacher reopens an assignment:

- a new session must be created or clearly segmented
- prior submission evidence must remain preserved
- the frontend must receive a coherent merged status

## `CAP-08` Notifications And Collaboration

### BE-08.1 Notification triggers

The backend must emit notifications for:

- assignment published
- due date changed
- submission completed
- review requested
- review completed
- assignment reopened

The backend must also support outbound educator-triggered reminders for:

- non-submitters
- invited but inactive students
- assignment redistributions

### BE-08.2 Reviewer collaboration model

The backend must support:

- reviewer notes
- second-review assignment
- report status changes
- resolution state

## `CAP-09` Accessibility, Localization, And Settings

### BE-09.1 Settings persistence

The backend must persist:

- language preference
- time zone
- accommodation settings
- institution policy variants

### BE-09.2 Localization support

APIs must return localization-ready enums and codes rather than hard-coded English-only values.

## `CAP-10` Audit History, Exports, And Admin Oversight

### BE-10.1 Audit logging

The backend must log:

- report view access
- export generation
- reviewer decision edits
- policy changes
- assignment reopen actions
- assignment-link generation and access
- report viewed/unviewed transitions where tracked by workflow

### BE-10.2 Export generation

The backend must support generation of:

- report PDF
- event log CSV
- reviewer note history export

### BE-10.3 Admin oversight

Admins must be able to inspect:

- access history
- policy history
- retention jobs
- system health for analysis jobs

## API Contract Requirements

The exact API shape may evolve, but the backend must expose frontend-usable contracts for:

- authentication and logout
- session refresh and session revocation
- invite acceptance
- current-user roles and permissions
- assignment CRUD
- roster lookup
- draft autosave
- reflection and tool-use disclosure submission
- session start and heartbeat
- event batch ingest
- live session summaries
- report retrieval
- reviewer note CRUD
- export request and export retrieval
- notification feeds

## Event Schema Requirements

Each session event must minimally contain:

- `event_id`
- `session_id`
- `draft_id`
- `event_type`
- `client_ts`
- `server_ts`
- `seq_no`
- `position_start`
- `position_end` where relevant
- `char_count`
- `content_excerpt` where policy allows
- `source` such as typing, paste, system

The system must support redaction rules for sensitive content excerpts.

## Analysis Output Contract

For each report, the backend must return:

- summary metrics
- signal list
- chart-ready time series
- event table rows
- version milestones
- narrative summary blocks
- provenance labels per section
- reflection and tool-use disclosure sections where available

This is required so the frontend can render a coherent evidence workspace without re-deriving analytics client-side.

## Data Integrity Requirements

- raw submitted-session events must be immutable
- analysis runs must be versioned
- regenerated reports must retain lineage to source events and analysis version
- exported reports must reference report snapshot ID and generation timestamp

## Security And Privacy Requirements

- role-based access control at institution, class, assignment, and report levels
- scoped authorization checks on every protected endpoint
- short-lived access tokens with revocable refresh sessions
- audit logging for sign-in, logout, invite acceptance, and permission-sensitive actions
- encryption in transit and at rest
- least-privilege access for reviewer notes and exports
- institution-configurable retention periods
- documented handling for student data privacy obligations

## Non-Functional Requirements

### Reliability

- autosave and event ingest must tolerate brief connection interruptions
- live monitoring should degrade gracefully rather than fail hard

### Performance

- autosave acknowledgement should feel near-real-time
- educator live monitor updates should remain responsive for typical class sizes
- report retrieval should be fast enough for active review sessions

### Scalability

The system should handle:

- many concurrent student sessions during class windows
- event-heavy submissions without blocking report generation

### Observability

The backend must expose telemetry for:

- ingest success/failure
- autosave latency
- analysis job duration
- export job duration
- websocket or live-update health

## Frontend-Backend Correspondence

The backend must directly power these frontend surfaces:

- Assignment Studio maps to `CAP-01`
- Student Writing Workspace maps to `CAP-02` and `CAP-03`
- Live Monitor maps to `CAP-04`
- Review Workspace maps to `CAP-05` and `CAP-06`
- Submission and report pages map to `CAP-07`
- Notifications and reviewer collaboration map to `CAP-08`
- settings and localization map to `CAP-09`
- admin and exports map to `CAP-10`

No frontend capability in the paired frontend PRD should depend on unstated backend behavior.

## Release Priorities

## Phase 1

- identity, sign-in, current-user, and scoped authorization
- assignment service
- draft persistence
- session start and event ingest
- basic report generation

## Phase 2

- live monitoring
- replay-ready evidence APIs
- reviewer notes and exports

## Phase 3

- second-review workflow
- advanced signal governance
- admin oversight and retention tooling
