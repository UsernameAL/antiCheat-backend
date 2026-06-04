package api

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/UsernameAL/antiCheat-backend/internal/httpx"
	"github.com/UsernameAL/antiCheat-backend/internal/store"
	"github.com/gin-gonic/gin"
)

func (s Server) listEducatorAssignments(c *gin.Context) {
	p, ok := principal(c)
	if !ok {
		return
	}
	items, err := s.app.Store.QueryMany(c.Request.Context(), `
		SELECT a.*,
		  count(sub.id) FILTER (WHERE sub.state = 'submitted')::int AS received_count,
		  greatest(count(e.id) - count(sub.id), 0)::int AS unreceived_count,
		  count(er.id) FILTER (WHERE er.status IN ('ready','generating'))::int AS review_queue_count
		FROM assignments a
		LEFT JOIN enrollments e ON e.assignment_id = a.id
		LEFT JOIN submissions sub ON sub.assignment_id = a.id AND sub.student_id = e.student_id
		LEFT JOIN evidence_reports er ON er.submission_id = sub.id
		WHERE a.educator_id = $1
		  AND ($2 = '' OR a.state = $2)
		  AND ($3 = '' OR a.title ILIKE '%' || $3 || '%' OR a.subject ILIKE '%' || $3 || '%')
		GROUP BY a.id
		ORDER BY a.deadline_at NULLS LAST, a.created_at DESC
		LIMIT $4
	`, p.UserID, c.Query("state"), c.Query("q"), limitQuery(c, 100))
	if err != nil {
		s.failDB(c, err, "assignments_not_found")
		return
	}
	httpx.OK(c, 200, page(items))
}

func (s Server) createAssignment(c *gin.Context) {
	p, ok := principal(c)
	if !ok {
		return
	}
	if !hasRole(p, "educator") && !hasRole(p, "admin") {
		httpx.Fail(c, 403, "unauthorized", "Educator permission is required.", nil)
		return
	}
	body, ok := bindMap(c)
	if !ok {
		return
	}
	if stringField(body, "title") == "" {
		httpx.Fail(c, 422, "validation_failed", "Assignment title is required.", nil)
		return
	}
	policy := body["policy"]
	if policy == nil {
		policy = defaultAssignmentPolicy()
	}
	assignment, err := s.app.Store.QueryOne(c.Request.Context(), `
		INSERT INTO assignments (id, institution_id, educator_id, title, subject, requirements, teacher_contact, deadline_at, policy)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING *
	`, store.NewID("asg"), p.InstitutionID, p.UserID, stringField(body, "title"), stringField(body, "subject"), stringField(body, "requirements"), stringField(body, "teacher_contact"), deadlineField(body, "deadline_at"), store.JSON(policy))
	if err != nil {
		s.failDB(c, err, "assignment_not_created")
		return
	}
	s.audit(c, p, "assignment.created", "assignment", asString(assignment["id"]), nil)
	httpx.OK(c, http.StatusCreated, gin.H{"assignment": assignment})
}

func (s Server) getAssignment(c *gin.Context) {
	assignment, err := s.app.Store.QueryOne(c.Request.Context(), `SELECT * FROM assignments WHERE id = $1`, c.Param("assignment_id"))
	if err != nil {
		s.failDB(c, err, "assignment_not_found")
		return
	}
	attachments, _ := s.app.Store.QueryMany(c.Request.Context(), `
		SELECT aa.id, aa.assignment_id, aa.label, f.*
		FROM assignment_attachments aa
		JOIN files f ON f.id = aa.file_id
		WHERE aa.assignment_id = $1
		ORDER BY aa.created_at
	`, c.Param("assignment_id"))
	httpx.OK(c, 200, gin.H{
		"assignment":  assignment,
		"attachments": attachments,
		"permissions": gin.H{"can_edit": true, "can_publish": true, "can_archive": true},
	})
}

func (s Server) updateAssignment(c *gin.Context) {
	body, ok := bindMap(c)
	if !ok {
		return
	}
	current, err := s.app.Store.QueryOne(c.Request.Context(), `SELECT * FROM assignments WHERE id = $1`, c.Param("assignment_id"))
	if err != nil {
		s.failDB(c, err, "assignment_not_found")
		return
	}
	title := coalesceString(stringField(body, "title"), asString(current["title"]))
	subject := coalesceString(stringField(body, "subject"), asString(current["subject"]))
	requirements := coalesceString(stringField(body, "requirements"), asString(current["requirements"]))
	teacherContact := coalesceString(stringField(body, "teacher_contact"), asString(current["teacher_contact"]))
	policy := current["policy"]
	if body["policy"] != nil {
		policy = body["policy"]
	}
	deadline := deadlineField(body, "deadline_at")
	assignment, err := s.app.Store.QueryOne(c.Request.Context(), `
		UPDATE assignments
		SET title = $2, subject = $3, requirements = $4, teacher_contact = $5,
		    deadline_at = COALESCE($6, deadline_at), policy = $7, updated_at = now()
		WHERE id = $1
		RETURNING *
	`, c.Param("assignment_id"), title, subject, requirements, teacherContact, deadline, store.JSON(policy))
	if err != nil {
		s.failDB(c, err, "assignment_not_updated")
		return
	}
	httpx.OK(c, 200, gin.H{"assignment": assignment})
}

func (s Server) publishAssignment(c *gin.Context) {
	s.setAssignmentState(c, "published", "assignment.published")
}

func (s Server) archiveAssignment(c *gin.Context) {
	s.setAssignmentState(c, "archived", "assignment.archived")
}

func (s Server) setAssignmentState(c *gin.Context, state, action string) {
	p, _ := principal(c)
	assignment, err := s.app.Store.QueryOne(c.Request.Context(), `
		UPDATE assignments
		SET state = $2,
		    published_at = CASE WHEN $2 IN ('published','active') AND published_at IS NULL THEN now() ELSE published_at END,
		    updated_at = now()
		WHERE id = $1
		RETURNING *
	`, c.Param("assignment_id"), state)
	if err != nil {
		s.failDB(c, err, "assignment_not_found")
		return
	}
	s.audit(c, p, action, "assignment", c.Param("assignment_id"), nil)
	httpx.OK(c, 200, gin.H{"assignment": assignment, "published_at": assignment["published_at"]})
}

func (s Server) duplicateAssignment(c *gin.Context) {
	p, ok := principal(c)
	if !ok {
		return
	}
	body, _ := bindMap(c)
	source, err := s.app.Store.QueryOne(c.Request.Context(), `SELECT * FROM assignments WHERE id = $1`, c.Param("assignment_id"))
	if err != nil {
		s.failDB(c, err, "assignment_not_found")
		return
	}
	title := stringField(body, "title")
	if title == "" {
		title = "Copy of " + asString(source["title"])
	}
	copy, err := s.app.Store.QueryOne(c.Request.Context(), `
		INSERT INTO assignments (id, institution_id, educator_id, title, subject, requirements, teacher_contact, deadline_at, policy)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING *
	`, store.NewID("asg"), p.InstitutionID, p.UserID, title, source["subject"], source["requirements"], source["teacher_contact"], source["deadline_at"], store.JSON(source["policy"]))
	if err != nil {
		s.failDB(c, err, "assignment_not_duplicated")
		return
	}
	httpx.OK(c, 201, gin.H{"assignment": copy})
}

func (s Server) reopenAssignment(c *gin.Context) {
	p, _ := principal(c)
	body, ok := bindMap(c)
	if !ok {
		return
	}
	studentID := stringField(body, "student_id")
	if studentID == "" {
		httpx.Fail(c, 422, "validation_failed", "student_id is required.", nil)
		return
	}
	_, err := s.app.Store.QueryOne(c.Request.Context(), `
		UPDATE drafts
		SET status = 'reopened', updated_at = now()
		WHERE assignment_id = $1 AND student_id = $2
		RETURNING id
	`, c.Param("assignment_id"), studentID)
	if err != nil {
		s.failDB(c, err, "draft_not_found")
		return
	}
	s.audit(c, p, "assignment.reopened", "assignment", c.Param("assignment_id"), body)
	httpx.OK(c, 200, gin.H{"assignment_id": c.Param("assignment_id"), "student_assignment_state": "reopened"})
}

func (s Server) addAssignmentAttachment(c *gin.Context) {
	body, ok := bindMap(c)
	if !ok {
		return
	}
	attachment, err := s.app.Store.QueryOne(c.Request.Context(), `
		INSERT INTO assignment_attachments (id, assignment_id, file_id, label)
		VALUES ($1, $2, $3, $4)
		RETURNING *
	`, store.NewID("att"), c.Param("assignment_id"), stringField(body, "file_id"), stringField(body, "label"))
	if err != nil {
		s.failDB(c, err, "attachment_not_created")
		return
	}
	httpx.OK(c, 201, gin.H{"attachment": attachment})
}

func (s Server) removeAssignmentAttachment(c *gin.Context) {
	err := s.app.Store.Exec(c.Request.Context(), `
		DELETE FROM assignment_attachments WHERE assignment_id = $1 AND id = $2
	`, c.Param("assignment_id"), c.Param("attachment_id"))
	if err != nil {
		s.failDB(c, err, "attachment_not_removed")
		return
	}
	httpx.NoContent(c)
}

func (s Server) createStudentInvites(c *gin.Context) {
	p, _ := principal(c)
	body, ok := bindMap(c)
	if !ok {
		return
	}
	rawEmails := body["emails"]
	emails := []string{}
	if values, ok := rawEmails.([]any); ok {
		for _, value := range values {
			if email, ok := value.(string); ok && strings.Contains(email, "@") {
				emails = append(emails, email)
			}
		}
	}
	invites := []gin.H{}
	enrolled := []gin.H{}
	invalid := []string{}
	for _, email := range emails {
		student, err := s.app.Store.QueryOne(c.Request.Context(), `
			SELECT id, display_name, email
			FROM users
			WHERE lower(email) = lower($1) AND primary_role = 'student'
			LIMIT 1
		`, email)
		if err == nil {
			_, enrollErr := s.app.Store.QueryOne(c.Request.Context(), `
				INSERT INTO enrollments (id, assignment_id, student_id, state)
				VALUES ($1, $2, $3, 'active')
				ON CONFLICT (assignment_id, student_id) DO UPDATE SET state = 'active'
				RETURNING id
			`, store.NewID("enr"), c.Param("assignment_id"), student["id"])
			if enrollErr == nil {
				enrolled = append(enrolled, gin.H{
					"email":        email,
					"student_id":   student["id"],
					"display_name": student["display_name"],
					"status":       "enrolled",
				})
				continue
			}
		}
		token := randomPasscode()
		invite, err := s.app.Store.QueryOne(c.Request.Context(), `
			INSERT INTO assignment_invites (id, assignment_id, email, token_hash, expires_at)
			VALUES ($1, $2, $3, $4, $5)
			RETURNING id
		`, store.NewID("inv"), c.Param("assignment_id"), email, tokenHash(token), time.Now().UTC().Add(30*24*time.Hour))
		if err != nil {
			invalid = append(invalid, email)
			continue
		}
		invites = append(invites, gin.H{
			"id":       invite["id"],
			"email":    email,
			"status":   "pending_account",
			"url":      joinURL(s.app.Config.PublicBaseURL, token),
			"passcode": token,
		})
	}
	s.audit(c, p, "assignment.students_invited", "assignment", c.Param("assignment_id"), gin.H{
		"enrolled_count": len(enrolled),
		"pending_count":  len(invites),
	})
	httpx.OK(c, 200, gin.H{"enrolled": enrolled, "invites": invites, "invalid_emails": invalid})
}

func (s Server) createShareLink(c *gin.Context) {
	body, _ := bindMap(c)
	token := randomPasscode()
	expires := deadlineField(body, "expires_at")
	if expires == nil {
		defaultExpiry := time.Now().UTC().Add(30 * 24 * time.Hour)
		expires = &defaultExpiry
	}
	accessTokenID := store.NewID("aat")
	_, err := s.app.Store.QueryOne(c.Request.Context(), `
		INSERT INTO assignment_access_tokens (id, assignment_id, token_hash, restricted_to_domain, expires_at)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id
	`, accessTokenID, c.Param("assignment_id"), tokenHash(token), stringField(body, "restricted_to_domain"), expires)
	if err != nil {
		s.failDB(c, err, "share_link_not_created")
		return
	}
	httpx.OK(c, 200, gin.H{
		"access_token_id": accessTokenID,
		"url":             joinURL(s.app.Config.PublicBaseURL, token),
		"passcode":        token,
		"expires_at":      expires.UTC().Format(time.RFC3339),
	})
}

func (s Server) getAssignmentQRCode(c *gin.Context) {
	token := randomPasscode()
	expires := time.Now().UTC().Add(30 * 24 * time.Hour)
	_, _ = s.app.Store.QueryOne(c.Request.Context(), `
		INSERT INTO assignment_access_tokens (id, assignment_id, token_hash, expires_at)
		VALUES ($1, $2, $3, $4)
		RETURNING id
	`, store.NewID("aat"), c.Param("assignment_id"), tokenHash(token), expires)
	link := joinURL(s.app.Config.PublicBaseURL, token)
	httpx.OK(c, 200, gin.H{
		"image_url":  "https://api.qrserver.com/v1/create-qr-code/?size=180x180&data=" + url.QueryEscape(link),
		"join_url":   link,
		"passcode":   token,
		"expires_at": expires.Format(time.RFC3339),
	})
}

func (s Server) assignmentRosterSummary(c *gin.Context) {
	items, err := s.app.Store.QueryMany(c.Request.Context(), `
		SELECT u.id AS student_id, u.display_name, u.email,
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
		ORDER BY u.display_name
	`, c.Param("assignment_id"))
	if err != nil {
		s.failDB(c, err, "roster_not_found")
		return
	}
	httpx.OK(c, 200, gin.H{"items": items, "totals": rosterTotals(items)})
}

func (s Server) resolveInvite(c *gin.Context) {
	hash := tokenHash(c.Param("invite_token"))
	invite, err := s.app.Store.QueryOne(c.Request.Context(), `
		SELECT ai.id AS token_id, ai.assignment_id, i.name AS institution_name,
		       a.title AS assignment_title, ai.email AS recipient_email,
		       ai.state, ai.expires_at, 'invite' AS token_type
		FROM assignment_invites ai
		JOIN assignments a ON a.id = ai.assignment_id
		JOIN institutions i ON i.id = a.institution_id
		WHERE ai.token_hash = $1 AND ai.expires_at > now()
		UNION ALL
		SELECT aat.id AS token_id, aat.assignment_id, i.name AS institution_name,
		       a.title AS assignment_title, '' AS recipient_email,
		       aat.state, aat.expires_at, 'share_link' AS token_type
		FROM assignment_access_tokens aat
		JOIN assignments a ON a.id = aat.assignment_id
		JOIN institutions i ON i.id = a.institution_id
		WHERE aat.token_hash = $1 AND aat.expires_at > now() AND aat.state = 'valid'
		LIMIT 1
	`, hash)
	if err != nil {
		s.failDB(c, err, "invite_not_found")
		return
	}
	httpx.OK(c, 200, gin.H{"invite": invite})
}

func (s Server) acceptInvite(c *gin.Context) {
	p, ok := principal(c)
	if !ok {
		return
	}
	hash := tokenHash(c.Param("invite_token"))
	invite, err := s.app.Store.QueryOne(c.Request.Context(), `
		UPDATE assignment_invites
		SET state = 'accepted', accepted_user_id = $2, accepted_at = now()
		WHERE token_hash = $1 AND expires_at > now() AND state = 'valid'
		RETURNING *
	`, hash, p.UserID)
	if err != nil {
		invite, err = s.app.Store.QueryOne(c.Request.Context(), `
			SELECT * FROM assignment_access_tokens
			WHERE token_hash = $1 AND expires_at > now() AND state = 'valid'
		`, hash)
		if err != nil {
			s.failDB(c, err, "invite_not_found")
			return
		}
	}
	_, _ = s.app.Store.QueryOne(c.Request.Context(), `
		INSERT INTO enrollments (id, assignment_id, student_id, state)
		VALUES ($1, $2, $3, 'active')
		ON CONFLICT (assignment_id, student_id) DO UPDATE SET state = 'active'
		RETURNING id
	`, store.NewID("enr"), invite["assignment_id"], p.UserID)
	httpx.OK(c, 200, gin.H{
		"assignment_id":            invite["assignment_id"],
		"student_assignment_state": "new",
		"redirect_to":              "/student/assignments/" + asString(invite["assignment_id"]),
	})
}

func defaultAssignmentPolicy() gin.H {
	return gin.H{
		"autosave_interval_seconds":  10,
		"paste_policy":               "allowed_with_tracking",
		"ai_use_policy":              "disclose_if_used",
		"allow_reopen":               true,
		"reflection_prompts_enabled": true,
	}
}

func coalesceString(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func randomToken() string {
	raw := make([]byte, 32)
	_, _ = rand.Read(raw)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func randomPasscode() string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	raw := make([]byte, 8)
	_, _ = rand.Read(raw)
	var builder strings.Builder
	for _, item := range raw {
		builder.WriteByte(alphabet[int(item)%len(alphabet)])
	}
	return builder.String()
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func joinURL(base, token string) string {
	if parsed, err := url.Parse(base); err == nil {
		if parsed.Host == "localhost:8080" || parsed.Host == "127.0.0.1:8080" {
			parsed.Scheme = "http"
			parsed.Host = "127.0.0.1:5173"
			base = parsed.String()
		}
	}
	return publicURL(base, "/auth/invite/"+token)
}

func rosterTotals(items []map[string]any) gin.H {
	totals := gin.H{"new": 0, "not_started": 0, "in_progress": 0, "submitted": 0, "under_review": 0}
	for _, item := range items {
		state := asString(item["state"])
		if _, ok := totals[state]; ok {
			totals[state] = totals[state].(int) + 1
		}
	}
	return totals
}
