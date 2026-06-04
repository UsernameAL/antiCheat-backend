package api

import (
	"net/http"
	"time"

	"github.com/UsernameAL/antiCheat-backend/internal/httpx"
	"github.com/UsernameAL/antiCheat-backend/internal/store"
	"github.com/gin-gonic/gin"
)

func (s Server) listStudentAssignments(c *gin.Context) {
	p, ok := principal(c)
	if !ok {
		return
	}
	items, err := s.app.Store.QueryMany(c.Request.Context(), `
		SELECT a AS assignment,
		       COALESCE(d.status, 'not_started') AS state,
		       d.id AS draft_id,
		       d.version AS draft_version,
		       d.word_count,
		       d.last_saved_at,
		       u.id AS teacher_id,
		       u.display_name AS teacher_display_name
		FROM enrollments e
		JOIN assignments a ON a.id = e.assignment_id
		JOIN users u ON u.id = a.educator_id
		LEFT JOIN drafts d ON d.assignment_id = a.id AND d.student_id = e.student_id
		WHERE e.student_id = $1
		  AND ($2 = '' OR COALESCE(d.status, 'not_started') = $2)
		ORDER BY a.deadline_at NULLS LAST, a.created_at DESC
	`, p.UserID, c.Query("state"))
	if err != nil {
		s.failDB(c, err, "student_assignments_not_found")
		return
	}
	httpx.OK(c, 200, page(items))
}

func (s Server) getStudentAssignment(c *gin.Context) {
	p, ok := principal(c)
	if !ok {
		return
	}
	assignment, err := s.app.Store.QueryOne(c.Request.Context(), `
		SELECT a.*, u.id AS teacher_id, u.display_name AS teacher_display_name
		FROM assignments a
		JOIN users u ON u.id = a.educator_id
		WHERE a.id = $1
	`, c.Param("assignment_id"))
	if err != nil {
		s.failDB(c, err, "assignment_not_found")
		return
	}
	draft, _ := s.app.Store.QueryOne(c.Request.Context(), `
		SELECT id, version, word_count, last_saved_at, status
		FROM drafts
		WHERE assignment_id = $1 AND student_id = $2
	`, c.Param("assignment_id"), p.UserID)
	attachments, _ := s.app.Store.QueryMany(c.Request.Context(), `
		SELECT aa.id, aa.label, f.*
		FROM assignment_attachments aa
		JOIN files f ON f.id = aa.file_id
		WHERE aa.assignment_id = $1
	`, c.Param("assignment_id"))
	state := "not_started"
	if draft != nil {
		state = asString(draft["status"])
	}
	httpx.OK(c, 200, gin.H{
		"student_assignment": gin.H{
			"assignment": assignment,
			"state":      state,
			"teacher": gin.H{
				"id":           assignment["teacher_id"],
				"display_name": assignment["teacher_display_name"],
			},
			"draft": draft,
		},
		"attachments":       attachments,
		"available_actions": gin.H{"can_start": true, "can_edit": true, "can_submit": true, "can_download": true},
	})
}

func (s Server) getOrCreateDraft(c *gin.Context) {
	p, ok := principal(c)
	if !ok {
		return
	}
	id := store.NewID("drf")
	draft, err := s.app.Store.QueryOne(c.Request.Context(), `
		INSERT INTO drafts (id, assignment_id, student_id)
		VALUES ($1, $2, $3)
		ON CONFLICT (assignment_id, student_id) DO UPDATE
		SET updated_at = drafts.updated_at
		RETURNING *
	`, id, c.Param("assignment_id"), p.UserID)
	if err != nil {
		s.failDB(c, err, "draft_not_created")
		return
	}
	created := asString(draft["id"]) == id
	httpx.OK(c, 200, gin.H{"draft": draft, "created": created})
}

func (s Server) getDraft(c *gin.Context) {
	draft, err := s.app.Store.QueryOne(c.Request.Context(), `SELECT * FROM drafts WHERE id = $1`, c.Param("draft_id"))
	if err != nil {
		s.failDB(c, err, "draft_not_found")
		return
	}
	session, _ := s.app.Store.QueryOne(c.Request.Context(), `
		SELECT * FROM writing_sessions
		WHERE draft_id = $1 AND state IN ('active','idle','paused','reconnecting')
		ORDER BY started_at DESC
		LIMIT 1
	`, c.Param("draft_id"))
	httpx.OK(c, 200, gin.H{"draft": draft, "active_session": session})
}

func (s Server) autosaveDraft(c *gin.Context) {
	body, ok := bindMap(c)
	if !ok {
		return
	}
	content := body["content"]
	if content == nil {
		content = gin.H{"format": "prosemirror_json", "body": gin.H{}}
	}
	baseVersion := intField(body, "base_version")
	draft, err := s.app.Store.QueryOne(c.Request.Context(), `
		UPDATE drafts
		SET content = $3,
		    version = version + 1,
		    word_count = $4,
		    last_saved_at = now(),
		    updated_at = now()
		WHERE id = $1 AND version = $2 AND status IN ('in_progress','reopened')
		RETURNING *
	`, c.Param("draft_id"), baseVersion, store.JSON(content), intField(body, "word_count"))
	if err != nil {
		serverDraft, _ := s.app.Store.QueryOne(c.Request.Context(), `SELECT version FROM drafts WHERE id = $1`, c.Param("draft_id"))
		httpx.Fail(c, 409, "draft_version_conflict", "Draft version conflict.", gin.H{"server_version": serverDraft["version"]})
		return
	}
	_, _ = s.app.Store.QueryOne(c.Request.Context(), `
		INSERT INTO draft_versions (id, draft_id, version, content, word_count)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id
	`, store.NewID("drv"), c.Param("draft_id"), draft["version"], store.JSON(content), intField(body, "word_count"))
	httpx.OK(c, 200, gin.H{"draft_id": draft["id"], "version": draft["version"], "saved_at": draft["last_saved_at"], "conflict": false})
}

func (s Server) createReflectionCheckin(c *gin.Context) {
	body, ok := bindMap(c)
	if !ok {
		return
	}
	checkin, err := s.app.Store.QueryOne(c.Request.Context(), `
		INSERT INTO reflection_checkins (id, draft_id, session_id, prompt_id, response)
		VALUES ($1, $2, NULLIF($3, ''), $4, $5)
		RETURNING *
	`, store.NewID("rfl"), c.Param("draft_id"), stringField(body, "session_id"), stringField(body, "prompt_id"), store.JSON(body["response"]))
	if err != nil {
		s.failDB(c, err, "reflection_not_created")
		return
	}
	reflectionExcerpt := stringField(body, "prompt_id")
	if response, ok := body["response"].(map[string]any); ok && stringField(response, "free_text") != "" {
		reflectionExcerpt = stringField(response, "free_text")
	}
	s.recordStudentReportedEvent(c, c.Param("draft_id"), stringField(body, "session_id"), "reflection_checkin", asString(checkin["id"]), reflectionExcerpt)
	httpx.OK(c, 201, gin.H{"reflection_checkin": checkin})
}

func (s Server) createToolUseDisclosure(c *gin.Context) {
	body, ok := bindMap(c)
	if !ok {
		return
	}
	disclosure, err := s.app.Store.QueryOne(c.Request.Context(), `
		INSERT INTO tool_use_disclosures (id, draft_id, session_id, tool_type, tool_name, used_for, free_text)
		VALUES ($1, $2, NULLIF($3, ''), $4, $5, $6, $7)
		RETURNING *
	`, store.NewID("tud"), c.Param("draft_id"), stringField(body, "session_id"), stringField(body, "tool_type"), stringField(body, "tool_name"), stringSliceField(body, "used_for"), stringField(body, "free_text"))
	if err != nil {
		s.failDB(c, err, "tool_use_disclosure_not_created")
		return
	}
	s.recordStudentReportedEvent(c, c.Param("draft_id"), stringField(body, "session_id"), "tool_use_disclosure", asString(disclosure["id"]), stringField(body, "free_text"))
	httpx.OK(c, 201, gin.H{"tool_use_disclosure": disclosure})
}

func (s Server) recordStudentReportedEvent(c *gin.Context, draftID string, requestedSessionID string, eventType string, sourceID string, excerpt string) {
	sessionID := requestedSessionID
	if sessionID == "" {
		session, err := s.app.Store.QueryOne(c.Request.Context(), `
			SELECT id
			FROM writing_sessions
			WHERE draft_id = $1
			ORDER BY started_at DESC
			LIMIT 1
		`, draftID)
		if err != nil {
			return
		}
		sessionID = asString(session["id"])
	}
	if sessionID == "" {
		return
	}
	if len(excerpt) > 180 {
		excerpt = excerpt[:180]
	}
	_, _ = s.app.Store.QueryOne(c.Request.Context(), `
		WITH next_seq AS (
		  SELECT COALESCE(max(seq_no), 0) + 1 AS value
		  FROM session_events
		  WHERE session_id = $2
		)
		INSERT INTO session_events (
		  id, session_id, draft_id, client_event_id, event_type, client_ts, seq_no,
		  position_start, position_end, char_count, content_excerpt, source, metadata
		)
		SELECT $1, $2, $3, $4, $5, now(), next_seq.value,
		       0, 0, 0, $6, 'student_reported', $7
		FROM next_seq
		RETURNING id
	`, store.NewID("evt"), sessionID, draftID, store.NewID("evt_client"), eventType, excerpt, store.JSON(gin.H{"source_id": sourceID}))
}

func (s Server) addDraftSupportingFile(c *gin.Context) {
	body, ok := bindMap(c)
	if !ok {
		return
	}
	supportingFile, err := s.app.Store.QueryOne(c.Request.Context(), `
		INSERT INTO draft_supporting_files (id, draft_id, file_id, label, declared_purpose)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING *
	`, store.NewID("dsf"), c.Param("draft_id"), stringField(body, "file_id"), stringField(body, "label"), stringField(body, "declared_purpose"))
	if err != nil {
		s.failDB(c, err, "supporting_file_not_created")
		return
	}
	httpx.OK(c, 201, gin.H{"supporting_file": supportingFile})
}

func (s Server) listDraftSupportingFiles(c *gin.Context) {
	items, err := s.app.Store.QueryMany(c.Request.Context(), `
		SELECT dsf.id, dsf.label, dsf.declared_purpose, f.*
		FROM draft_supporting_files dsf
		JOIN files f ON f.id = dsf.file_id
		WHERE dsf.draft_id = $1
		ORDER BY dsf.created_at
	`, c.Param("draft_id"))
	if err != nil {
		s.failDB(c, err, "supporting_files_not_found")
		return
	}
	httpx.OK(c, 200, gin.H{"items": items})
}

func (s Server) removeDraftSupportingFile(c *gin.Context) {
	err := s.app.Store.Exec(c.Request.Context(), `
		DELETE FROM draft_supporting_files WHERE draft_id = $1 AND id = $2
	`, c.Param("draft_id"), c.Param("supporting_file_id"))
	if err != nil {
		s.failDB(c, err, "supporting_file_not_removed")
		return
	}
	httpx.NoContent(c)
}

func (s Server) startWritingSession(c *gin.Context) {
	body, ok := bindMap(c)
	if !ok {
		return
	}
	existing, err := s.app.Store.QueryOne(c.Request.Context(), `
		SELECT ws.*
		FROM writing_sessions ws
		WHERE ws.draft_id = $1 AND ws.state IN ('active','idle','paused','reconnecting')
		ORDER BY ws.started_at DESC
		LIMIT 1
	`, c.Param("draft_id"))
	if err == nil {
		httpx.OK(c, 200, gin.H{"session": existing, "event_ingest": gin.H{"batch_max_events": 100, "batch_max_interval_seconds": 5, "next_seq_no": existing["client_sequence_next"]}})
		return
	}
	session, err := s.app.Store.QueryOne(c.Request.Context(), `
		INSERT INTO writing_sessions (id, draft_id, assignment_id, student_id, client_instance_id, editor_version, timezone, last_event_at)
		SELECT $1, d.id, d.assignment_id, d.student_id, $2, $3, $4, now()
		FROM drafts d
		WHERE d.id = $5
		RETURNING *
	`, store.NewID("ses"), stringField(body, "client_instance_id"), stringField(body, "editor_version"), stringField(body, "timezone"), c.Param("draft_id"))
	if err != nil {
		s.failDB(c, err, "session_not_started")
		return
	}
	httpx.OK(c, 201, gin.H{"session": session, "event_ingest": gin.H{"batch_max_events": 100, "batch_max_interval_seconds": 5, "next_seq_no": session["client_sequence_next"]}})
}

func (s Server) heartbeatSession(c *gin.Context) {
	session, err := s.app.Store.QueryOne(c.Request.Context(), `
		UPDATE writing_sessions
		SET state = CASE WHEN state = 'closed' THEN state ELSE 'active' END,
		    last_event_at = now()
		WHERE id = $1
		RETURNING *
	`, c.Param("session_id"))
	if err != nil {
		s.failDB(c, err, "session_not_found")
		return
	}
	httpx.OK(c, 200, gin.H{"session": session})
}

func (s Server) ingestEvents(c *gin.Context) {
	body, ok := bindMap(c)
	if !ok {
		return
	}
	session, err := s.app.Store.QueryOne(c.Request.Context(), `SELECT * FROM writing_sessions WHERE id = $1`, c.Param("session_id"))
	if err != nil {
		s.failDB(c, err, "session_not_found")
		return
	}
	events, _ := body["events"].([]any)
	accepted := []gin.H{}
	rejected := []gin.H{}
	nextSeq := intFromAny(session["client_sequence_next"])
	for _, raw := range events {
		event, _ := raw.(map[string]any)
		seq := intField(event, "seq_no")
		clientID := stringField(event, "client_event_id")
		if seq != nextSeq {
			rejected = append(rejected, gin.H{"client_event_id": clientID, "reason": "non_monotonic_sequence", "expected_seq_no": nextSeq})
			continue
		}
		clientTS, err := time.Parse(time.RFC3339Nano, stringField(event, "client_ts"))
		if err != nil {
			clientTS = time.Now().UTC()
		}
		inserted, err := s.app.Store.QueryOne(c.Request.Context(), `
			INSERT INTO session_events (
			  id, session_id, draft_id, client_event_id, event_type, client_ts, seq_no,
			  position_start, position_end, char_count, content_excerpt, source, metadata
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
			ON CONFLICT (session_id, client_event_id) DO UPDATE SET accepted = session_events.accepted
			RETURNING id, server_ts
		`, store.NewID("evt"), c.Param("session_id"), session["draft_id"], clientID, stringField(event, "event_type"), clientTS, seq, intField(event, "position_start"), intField(event, "position_end"), intField(event, "char_count"), stringField(event, "content_excerpt"), stringField(event, "source"), store.JSON(event["metadata"]))
		if err != nil {
			rejected = append(rejected, gin.H{"client_event_id": clientID, "reason": err.Error()})
			continue
		}
		nextSeq++
		accepted = append(accepted, gin.H{"client_event_id": clientID, "event_id": inserted["id"], "server_ts": inserted["server_ts"]})
	}
	_, _ = s.app.Store.QueryOne(c.Request.Context(), `
		UPDATE writing_sessions
		SET client_sequence_next = $2, last_event_at = now()
		WHERE id = $1
		RETURNING id
	`, c.Param("session_id"), nextSeq)
	s.publishAssignmentUpdate(c, asString(session["assignment_id"]), "session.updated", gin.H{"session_id": c.Param("session_id"), "next_seq_no": nextSeq})
	httpx.OK(c, 200, gin.H{"accepted": accepted, "rejected": rejected, "next_seq_no": nextSeq})
}

func (s Server) pauseSession(c *gin.Context) {
	s.updateSessionState(c, "paused")
}

func (s Server) resumeSession(c *gin.Context) {
	s.updateSessionState(c, "active")
}

func (s Server) closeSession(c *gin.Context) {
	s.updateSessionState(c, "closed")
}

func (s Server) updateSessionState(c *gin.Context, state string) {
	session, err := s.app.Store.QueryOne(c.Request.Context(), `
		UPDATE writing_sessions
		SET state = $2,
		    closed_at = CASE WHEN $2 = 'closed' THEN now() ELSE closed_at END,
		    last_event_at = now()
		WHERE id = $1
		RETURNING *
	`, c.Param("session_id"), state)
	if err != nil {
		s.failDB(c, err, "session_not_found")
		return
	}
	httpx.OK(c, 200, gin.H{"session": session})
}

func intFromAny(value any) int {
	switch typed := value.(type) {
	case int:
		return typed
	case int32:
		return int(typed)
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	default:
		return 0
	}
}

var _ = http.StatusOK
