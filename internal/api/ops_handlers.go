package api

import (
	"encoding/json"
	"time"

	"github.com/UsernameAL/antiCheat-backend/internal/httpx"
	"github.com/UsernameAL/antiCheat-backend/internal/store"
	"github.com/gin-gonic/gin"
)

func (s Server) liveSessions(c *gin.Context) {
	items, err := s.app.Store.QueryMany(c.Request.Context(), `
		SELECT *
		FROM (
		  SELECT DISTINCT ON (ws.draft_id)
		         ws.id AS session_id, ws.state, ws.started_at, COALESCE(ws.last_event_at, ws.started_at) AS last_event_at,
		         d.word_count,
		         EXTRACT(EPOCH FROM (COALESCE(ws.closed_at, now()) - ws.started_at))::int AS editing_time_seconds,
		         jsonb_build_object('id', u.id, 'display_name', u.display_name, 'email', u.email) AS student,
		         '[]'::jsonb AS alert_markers
		  FROM writing_sessions ws
		  JOIN drafts d ON d.id = ws.draft_id
		  JOIN users u ON u.id = ws.student_id
		  WHERE ws.assignment_id = $1 AND ws.state IN ('active','idle','paused','reconnecting')
		  ORDER BY ws.draft_id, COALESCE(ws.last_event_at, ws.started_at) DESC, ws.started_at DESC
		) live
		ORDER BY last_event_at DESC
	`, c.Param("assignment_id"))
	if err != nil {
		s.failDB(c, err, "live_sessions_not_found")
		return
	}
	httpx.OK(c, 200, gin.H{"items": items})
}

func (s Server) assignmentRealtime(c *gin.Context) {
	conn, err := s.upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	channel := "assignment:" + c.Param("assignment_id")
	sub := s.app.Redis.Subscribe(c.Request.Context(), channel)
	defer sub.Close()

	for msg := range sub.Channel() {
		if err := conn.WriteMessage(1, []byte(msg.Payload)); err != nil {
			return
		}
	}
}

func (s Server) publishAssignmentUpdate(c *gin.Context, assignmentID, eventType string, payload gin.H) {
	if assignmentID == "" {
		return
	}
	body, _ := json.Marshal(gin.H{"type": eventType, "assignment_id": assignmentID, "payload": payload})
	_ = s.app.Redis.Publish(c.Request.Context(), "assignment:"+assignmentID, body).Err()
}

func (s Server) listNotifications(c *gin.Context) {
	p, ok := principal(c)
	if !ok {
		return
	}
	unread := c.Query("unread") == "true"
	items, err := s.app.Store.QueryMany(c.Request.Context(), `
		SELECT id, type, title, body, created_at, read_at
		FROM notifications
		WHERE user_id = $1 AND ($2 = false OR read_at IS NULL)
		ORDER BY created_at DESC
		LIMIT $3
	`, p.UserID, unread, limitQuery(c, 100))
	if err != nil {
		s.failDB(c, err, "notifications_not_found")
		return
	}
	httpx.OK(c, 200, gin.H{"items": items})
}

func (s Server) sendAssignmentReminder(c *gin.Context) {
	body, ok := bindMap(c)
	if !ok {
		return
	}
	target := stringField(body, "target")
	message := stringField(body, "message")
	if message == "" {
		message = "Reminder: this assignment is due soon."
	}
	students, err := s.app.Store.QueryMany(c.Request.Context(), `
		SELECT e.student_id
		FROM enrollments e
		LEFT JOIN submissions s ON s.assignment_id = e.assignment_id AND s.student_id = e.student_id
		WHERE e.assignment_id = $1
		  AND ($2 <> 'non_submitters' OR s.id IS NULL)
	`, c.Param("assignment_id"), target)
	if err != nil {
		s.failDB(c, err, "reminder_not_sent")
		return
	}
	for _, student := range students {
		_, _ = s.app.Store.QueryOne(c.Request.Context(), `
			INSERT INTO notifications (id, user_id, type, title, body, metadata)
			VALUES ($1, $2, 'assignment_reminder', 'Assignment reminder', $3, $4)
			RETURNING id
		`, store.NewID("ntf"), student["student_id"], message, store.JSON(gin.H{"assignment_id": c.Param("assignment_id")}))
	}
	httpx.OK(c, 200, gin.H{"sent_count": len(students)})
}

func (s Server) listReviewerNotes(c *gin.Context) {
	items, err := s.app.Store.QueryMany(c.Request.Context(), `
		SELECT rn.*, u.display_name AS author_display_name
		FROM reviewer_notes rn
		JOIN users u ON u.id = rn.author_user_id
		WHERE rn.report_id = $1
		ORDER BY rn.created_at DESC
	`, c.Param("report_id"))
	if err != nil {
		s.failDB(c, err, "reviewer_notes_not_found")
		return
	}
	httpx.OK(c, 200, gin.H{"items": items})
}

func (s Server) createReviewerNote(c *gin.Context) {
	p, ok := principal(c)
	if !ok {
		return
	}
	body, ok := bindMap(c)
	if !ok {
		return
	}
	note, err := s.app.Store.QueryOne(c.Request.Context(), `
		INSERT INTO reviewer_notes (id, report_id, author_user_id, body, visibility, evidence_refs)
		VALUES ($1, $2, $3, $4, COALESCE(NULLIF($5, ''), 'private_reviewers'), $6)
		RETURNING *
	`, store.NewID("rnote"), c.Param("report_id"), p.UserID, stringField(body, "body"), stringField(body, "visibility"), store.JSONArray(body["evidence_refs"]))
	if err != nil {
		s.failDB(c, err, "reviewer_note_not_created")
		return
	}
	httpx.OK(c, 201, gin.H{"reviewer_note": note})
}

func (s Server) assignSecondReview(c *gin.Context) {
	body, ok := bindMap(c)
	if !ok {
		return
	}
	assignment, err := s.app.Store.QueryOne(c.Request.Context(), `
		INSERT INTO review_assignments (id, report_id, reviewer_id, reason)
		VALUES ($1, $2, $3, $4)
		RETURNING *
	`, store.NewID("rasg"), c.Param("report_id"), stringField(body, "reviewer_id"), stringField(body, "reason"))
	if err != nil {
		s.failDB(c, err, "review_assignment_not_created")
		return
	}
	httpx.OK(c, 201, gin.H{"review_assignment": assignment})
}

func (s Server) resolveReportReview(c *gin.Context) {
	p, ok := principal(c)
	if !ok {
		return
	}
	body, ok := bindMap(c)
	if !ok {
		return
	}
	decision, err := s.app.Store.QueryOne(c.Request.Context(), `
		INSERT INTO review_decisions (id, report_id, reviewer_id, resolution, rationale)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING *
	`, store.NewID("rdec"), c.Param("report_id"), p.UserID, stringField(body, "resolution"), stringField(body, "rationale"))
	if err != nil {
		s.failDB(c, err, "review_not_resolved")
		return
	}
	s.audit(c, p, "report.resolved", "report", c.Param("report_id"), body)
	httpx.OK(c, 201, gin.H{"review_decision": decision})
}

func (s Server) getInstitutionPolicy(c *gin.Context) {
	policy, err := s.app.Store.QueryOne(c.Request.Context(), `
		SELECT jsonb_build_object(
			'default_locale', default_locale,
			'allowed_locales', allowed_locales,
			'default_ai_use_policy', default_ai_use_policy,
			'retention_days', retention_days,
			'student_reflection_enabled', student_reflection_enabled
		) AS policy
		FROM institutions
		WHERE id = $1
	`, c.Param("institution_id"))
	if err != nil {
		s.failDB(c, err, "institution_not_found")
		return
	}
	httpx.OK(c, 200, policy)
}

func (s Server) updateInstitutionPolicy(c *gin.Context) {
	p, ok := principal(c)
	if !ok {
		return
	}
	if !hasRole(p, "admin") {
		httpx.Fail(c, 403, "unauthorized", "Admin permission is required.", nil)
		return
	}
	body, ok := bindMap(c)
	if !ok {
		return
	}
	policy, err := s.app.Store.QueryOne(c.Request.Context(), `
		UPDATE institutions
		SET default_locale = COALESCE(NULLIF($2, ''), default_locale),
		    default_ai_use_policy = COALESCE(NULLIF($3, ''), default_ai_use_policy),
		    retention_days = CASE WHEN $4 > 0 THEN $4 ELSE retention_days END,
		    updated_at = now()
		WHERE id = $1
		RETURNING jsonb_build_object(
			'default_locale', default_locale,
			'allowed_locales', allowed_locales,
			'default_ai_use_policy', default_ai_use_policy,
			'retention_days', retention_days,
			'student_reflection_enabled', student_reflection_enabled
		) AS policy
	`, c.Param("institution_id"), stringField(body, "default_locale"), stringField(body, "default_ai_use_policy"), intField(body, "retention_days"))
	if err != nil {
		s.failDB(c, err, "policy_not_updated")
		return
	}
	s.audit(c, p, "policy.updated", "institution", c.Param("institution_id"), body)
	httpx.OK(c, 200, policy)
}

func (s Server) getStudentAccommodation(c *gin.Context) {
	studentID := c.Query("student_id")
	item, err := s.app.Store.QueryOne(c.Request.Context(), `
		SELECT * FROM accommodation_overrides WHERE assignment_id = $1 AND student_id = $2
	`, c.Param("assignment_id"), studentID)
	if err != nil {
		httpx.OK(c, 200, gin.H{"accommodation": nil})
		return
	}
	httpx.OK(c, 200, gin.H{"accommodation": item})
}

func (s Server) updateStudentAccommodation(c *gin.Context) {
	p, _ := principal(c)
	body, ok := bindMap(c)
	if !ok {
		return
	}
	accommodation, err := s.app.Store.QueryOne(c.Request.Context(), `
		INSERT INTO accommodation_overrides (id, assignment_id, student_id, extended_deadline_at, reduced_alert_policies, notes)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (assignment_id, student_id) DO UPDATE
		SET extended_deadline_at = EXCLUDED.extended_deadline_at,
		    reduced_alert_policies = EXCLUDED.reduced_alert_policies,
		    notes = EXCLUDED.notes,
		    updated_at = now()
		RETURNING *
	`, store.NewID("acc"), c.Param("assignment_id"), c.Param("student_id"), deadlineField(body, "extended_deadline_at"), stringSliceField(body, "reduced_alert_policies"), stringField(body, "notes"))
	if err != nil {
		s.failDB(c, err, "accommodation_not_updated")
		return
	}
	s.audit(c, p, "accommodation.updated", "assignment", c.Param("assignment_id"), body)
	httpx.OK(c, 200, gin.H{"accommodation": accommodation})
}

func (s Server) listAuditLogs(c *gin.Context) {
	items, err := s.app.Store.QueryMany(c.Request.Context(), `
		SELECT al.*, u.display_name AS actor_display_name
		FROM audit_logs al
		LEFT JOIN users u ON u.id = al.actor_user_id
		WHERE ($1 = '' OR al.actor_user_id = $1)
		  AND ($2 = '' OR al.resource_type = $2)
		ORDER BY al.created_at DESC
		LIMIT $3
	`, c.Query("actor_id"), c.Query("resource_type"), limitQuery(c, 100))
	if err != nil {
		s.failDB(c, err, "audit_logs_not_found")
		return
	}
	httpx.OK(c, 200, page(items))
}

func (s Server) analysisJobHealth(c *gin.Context) {
	health, err := s.app.Store.QueryOne(c.Request.Context(), `
		SELECT count(*) FILTER (WHERE status = 'queued')::int AS queued,
		       count(*) FILTER (WHERE status = 'running')::int AS running,
		       count(*) FILTER (WHERE status = 'failed' AND created_at > now() - interval '24 hours')::int AS failed_last_24h,
		       0::int AS p95_duration_seconds
		FROM analysis_runs
	`)
	if err != nil {
		s.failDB(c, err, "analysis_health_unavailable")
		return
	}
	httpx.OK(c, 200, health)
}

func (s Server) audit(c *gin.Context, p httpx.Principal, action, resourceType, resourceID string, metadata any) {
	if p.UserID == "" {
		return
	}
	_, _ = s.app.Store.QueryOne(c.Request.Context(), `
		INSERT INTO audit_logs (id, institution_id, actor_user_id, action, resource_type, resource_id, metadata)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id
	`, store.NewID("aud"), p.InstitutionID, p.UserID, action, resourceType, resourceID, store.JSON(metadata))
}

var _ = time.Now
