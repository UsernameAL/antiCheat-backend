package api

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/UsernameAL/antiCheat-backend/internal/domain"
	"github.com/UsernameAL/antiCheat-backend/internal/httpx"
	"github.com/UsernameAL/antiCheat-backend/internal/store"
	"github.com/gin-gonic/gin"
)

func (s Server) listReports(c *gin.Context) {
	p, ok := principal(c)
	if !ok {
		return
	}
	items, err := s.app.Store.QueryMany(c.Request.Context(), `
		SELECT er.*,
		       viewed.viewed_at,
		       resolved.resolved_at,
		       to_jsonb(a) AS assignment,
		       jsonb_build_object(
		         'id', u.id,
		         'display_name', u.display_name,
		         'email', u.email,
		         'role', u.primary_role,
		         'institution_id', u.institution_id
		       ) AS student,
		       to_jsonb(sub) AS submission
		FROM evidence_reports er
		JOIN assignments a ON a.id = er.assignment_id
		JOIN users u ON u.id = er.student_id
		JOIN submissions sub ON sub.id = er.submission_id
		LEFT JOIN LATERAL (
		  SELECT max(created_at) AS viewed_at
		  FROM audit_logs
		  WHERE resource_type = 'report'
		    AND resource_id = er.id
		    AND action = 'report.viewed'
		) viewed ON true
		LEFT JOIN LATERAL (
		  SELECT max(created_at) AS resolved_at
		  FROM review_decisions
		  WHERE report_id = er.id
		) resolved ON true
		WHERE a.institution_id = $1
		  AND ($2 = true OR a.educator_id = $3 OR er.student_id = $3)
		ORDER BY er.generated_at DESC NULLS LAST, er.created_at DESC
		LIMIT $4
	`, p.InstitutionID, hasRole(p, "admin"), p.UserID, limitQuery(c, 100))
	if err != nil {
		s.failDB(c, err, "reports_not_found")
		return
	}
	httpx.OK(c, 200, page(items))
}

func (s Server) submitDraft(c *gin.Context) {
	body, ok := bindMap(c)
	if !ok {
		return
	}
	if confirmed, _ := body["confirm_final"].(bool); !confirmed {
		httpx.Fail(c, 422, "validation_failed", "confirm_final must be true.", nil)
		return
	}
	draftVersion := intField(body, "draft_version")
	draft, err := s.app.Store.QueryOne(c.Request.Context(), `SELECT * FROM drafts WHERE id = $1 AND version = $2`, c.Param("draft_id"), draftVersion)
	if err != nil {
		httpx.Fail(c, 409, "draft_version_conflict", "Draft version conflict.", nil)
		return
	}
	hash := contentHash(draft["content"])
	submission, err := s.app.Store.QueryOne(c.Request.Context(), `
		INSERT INTO submissions (id, draft_id, assignment_id, student_id, draft_version, content_hash, supporting_file_count)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING *
	`, store.NewID("sub"), draft["id"], draft["assignment_id"], draft["student_id"], draft["version"], hash, len(stringSliceField(body, "supporting_file_ids")))
	if err != nil {
		s.failDB(c, err, "submission_not_created")
		return
	}
	_ = s.app.Store.Exec(c.Request.Context(), `UPDATE drafts SET status = 'submitted', updated_at = now() WHERE id = $1`, draft["id"])
	_ = s.app.Store.Exec(c.Request.Context(), `UPDATE writing_sessions SET state = 'closed', closed_at = now() WHERE draft_id = $1 AND state <> 'closed'`, draft["id"])

	analysisRun, _ := s.app.Store.QueryOne(c.Request.Context(), `
		INSERT INTO analysis_runs (id, submission_id, analysis_version, status, started_at, completed_at)
		VALUES ($1, $2, $3, 'completed', now(), now())
		RETURNING *
	`, store.NewID("arun"), submission["id"], domain.AnalysisVersion)
	report, err := s.app.Store.QueryOne(c.Request.Context(), `
		INSERT INTO evidence_reports (id, submission_id, assignment_id, student_id, analysis_run_id, status, analysis_version, generated_at)
		VALUES ($1, $2, $3, $4, $5, 'ready', $6, now())
		RETURNING *
	`, store.NewID("rpt"), submission["id"], submission["assignment_id"], submission["student_id"], analysisRun["id"], domain.AnalysisVersion)
	if err != nil {
		s.failDB(c, err, "report_not_created")
		return
	}
	s.generateReportSections(c, report, submission)
	s.publishAssignmentUpdate(c, asString(submission["assignment_id"]), "submission.created", gin.H{"submission_id": submission["id"], "report_id": report["id"]})
	httpx.OK(c, http.StatusCreated, gin.H{
		"submission": submission,
		"report":     gin.H{"id": report["id"], "status": report["status"]},
	})
}

func (s Server) getSubmission(c *gin.Context) {
	submission, err := s.app.Store.QueryOne(c.Request.Context(), `SELECT * FROM submissions WHERE id = $1`, c.Param("submission_id"))
	if err != nil {
		s.failDB(c, err, "submission_not_found")
		return
	}
	supporting, _ := s.app.Store.QueryMany(c.Request.Context(), `
		SELECT dsf.*, f.*
		FROM draft_supporting_files dsf
		JOIN files f ON f.id = dsf.file_id
		WHERE dsf.draft_id = $1
	`, submission["draft_id"])
	httpx.OK(c, 200, gin.H{"submission": submission, "paper_file": nil, "supporting_files": supporting})
}

func (s Server) getReport(c *gin.Context) {
	report, err := s.app.Store.QueryOne(c.Request.Context(), `SELECT * FROM evidence_reports WHERE id = $1`, c.Param("report_id"))
	if err != nil {
		s.failDB(c, err, "report_not_found")
		return
	}
	s.respondReport(c, report)
}

func (s Server) getReportBySubmission(c *gin.Context) {
	report, err := s.app.Store.QueryOne(c.Request.Context(), `
		SELECT * FROM evidence_reports
		WHERE submission_id = $1
		ORDER BY created_at DESC
		LIMIT 1
	`, c.Param("submission_id"))
	if err != nil {
		s.failDB(c, err, "report_not_found")
		return
	}
	s.respondReport(c, report)
}

func (s Server) respondReport(c *gin.Context, report map[string]any) {
	assignment, _ := s.app.Store.QueryOne(c.Request.Context(), `SELECT * FROM assignments WHERE id = $1`, report["assignment_id"])
	student, _ := s.app.Store.QueryOne(c.Request.Context(), `SELECT * FROM users WHERE id = $1`, report["student_id"])
	submission, _ := s.app.Store.QueryOne(c.Request.Context(), `SELECT * FROM submissions WHERE id = $1`, report["submission_id"])
	viewed, _ := s.app.Store.QueryOne(c.Request.Context(), `
		SELECT max(created_at) AS viewed_at
		FROM audit_logs
		WHERE resource_type = 'report' AND resource_id = $1 AND action = 'report.viewed'
	`, report["id"])
	resolved, _ := s.app.Store.QueryOne(c.Request.Context(), `
		SELECT max(created_at) AS resolved_at
		FROM review_decisions
		WHERE report_id = $1
	`, report["id"])
	sections, _ := s.app.Store.QueryMany(c.Request.Context(), `
		SELECT section_key AS id, title, provenance, summary, data, evidence_refs
		FROM report_sections
		WHERE report_id = $1
		ORDER BY created_at, section_key
	`, report["id"])
	reflections, _ := s.app.Store.QueryMany(c.Request.Context(), `
		SELECT id, draft_id, session_id, prompt_id, response, response->>'free_text' AS free_text, created_at
		FROM reflection_checkins
		WHERE draft_id = $1
		ORDER BY created_at
	`, submission["draft_id"])
	disclosures, _ := s.app.Store.QueryMany(c.Request.Context(), `
		SELECT id, draft_id, session_id, tool_type, tool_name, used_for, free_text, created_at
		FROM tool_use_disclosures
		WHERE draft_id = $1
		ORDER BY created_at
	`, submission["draft_id"])
	for _, section := range sections {
		sectionID := asString(section["id"])
		if sectionID == "reflection_summary" {
			section["provenance"] = "student_reported"
			section["data"] = gin.H{"reflections": reflections}
			section["summary"] = studentReflectionSummary(reflections)
			continue
		}
		if sectionID == "ai_use_context" {
			section["data"] = gin.H{"student_disclosures": disclosures}
			if len(disclosures) > 0 {
				section["provenance"] = "student_reported"
				section["summary"] = studentDisclosureSummary(disclosures)
			}
			continue
		}
		if asString(section["summary"]) == "" || asString(section["summary"]) == "Initial deterministic report section." {
			section["summary"] = reportSectionSummary(sectionID)
		}
	}
	report["viewed_at"] = viewed["viewed_at"]
	report["resolved_at"] = resolved["resolved_at"]
	httpx.OK(c, 200, gin.H{"report": report, "assignment": assignment, "student": userSummary(student), "submission": submission, "sections": sections})
}

func (s Server) reportTimeline(c *gin.Context) {
	after := 0
	if cursor := c.Query("cursor"); cursor != "" {
		after, _ = strconvAtoi(cursor)
	}
	items, err := s.app.Store.QueryMany(c.Request.Context(), `
		SELECT se.id AS event_id, se.event_type, se.server_ts, se.client_ts, se.seq_no,
		       se.position_start, se.position_end, se.char_count, se.content_excerpt
		FROM session_events se
		JOIN submissions sub ON sub.draft_id = se.draft_id
		JOIN evidence_reports er ON er.submission_id = sub.id
		WHERE er.id = $1
		  AND ($2 = '' OR se.event_type = $2)
		  AND se.seq_no > $3
		ORDER BY se.seq_no
		LIMIT $4
	`, c.Param("report_id"), c.Query("event_type"), after, limitQuery(c, 100))
	if err != nil {
		s.failDB(c, err, "timeline_not_found")
		return
	}
	httpx.OK(c, 200, page(items))
}

func (s Server) reportSnapshot(c *gin.Context) {
	report, err := s.app.Store.QueryOne(c.Request.Context(), `SELECT * FROM evidence_reports WHERE id = $1`, c.Param("report_id"))
	if err != nil {
		s.failDB(c, err, "report_not_found")
		return
	}
	submission, _ := s.app.Store.QueryOne(c.Request.Context(), `SELECT * FROM submissions WHERE id = $1`, report["submission_id"])
	draft, _ := s.app.Store.QueryOne(c.Request.Context(), `SELECT content FROM drafts WHERE id = $1`, submission["draft_id"])
	httpx.OK(c, 200, gin.H{
		"seq_no":                        c.DefaultQuery("at_seq_no", "latest"),
		"content":                       draft["content"],
		"generated_from_events_through": c.DefaultQuery("at_seq_no", "latest"),
	})
}

func (s Server) pasteEvents(c *gin.Context) {
	items, err := s.app.Store.QueryMany(c.Request.Context(), `
		SELECT se.id AS event_id, se.server_ts AS occurred_at, se.char_count,
		       se.position_start, se.content_excerpt, '[]'::jsonb AS related_signal_ids
		FROM session_events se
		JOIN submissions sub ON sub.draft_id = se.draft_id
		JOIN evidence_reports er ON er.submission_id = sub.id
		WHERE er.id = $1 AND se.event_type = 'paste'
		ORDER BY se.seq_no
	`, c.Param("report_id"))
	if err != nil {
		s.failDB(c, err, "paste_events_not_found")
		return
	}
	httpx.OK(c, 200, gin.H{"items": items})
}

func (s Server) reportSignals(c *gin.Context) {
	items, err := s.app.Store.QueryMany(c.Request.Context(), `SELECT * FROM risk_signals WHERE report_id = $1 ORDER BY created_at`, c.Param("report_id"))
	if err != nil {
		s.failDB(c, err, "signals_not_found")
		return
	}
	httpx.OK(c, 200, gin.H{"items": items})
}

func (s Server) struggleIndicators(c *gin.Context) {
	items, err := s.app.Store.QueryMany(c.Request.Context(), `
		SELECT 'prolonged_stall' AS type, 'low' AS severity, '' AS section_hint,
		       'Long inactive windows are available in the editing-time report section.' AS explanation,
		       'Use as support context, not as misconduct evidence.' AS support_guidance
		FROM evidence_reports
		WHERE id = $1
	`, c.Param("report_id"))
	if err != nil {
		s.failDB(c, err, "struggle_indicators_not_found")
		return
	}
	httpx.OK(c, 200, gin.H{"items": items})
}

func (s Server) aiUseContext(c *gin.Context) {
	report, err := s.app.Store.QueryOne(c.Request.Context(), `SELECT * FROM evidence_reports WHERE id = $1`, c.Param("report_id"))
	if err != nil {
		s.failDB(c, err, "report_not_found")
		return
	}
	disclosures, _ := s.app.Store.QueryMany(c.Request.Context(), `
		SELECT tud.*
		FROM tool_use_disclosures tud
		JOIN submissions sub ON sub.draft_id = tud.draft_id
		WHERE sub.id = $1
		ORDER BY tud.created_at
	`, report["submission_id"])
	httpx.OK(c, 200, gin.H{
		"assignment_policy":   "disclose_if_used",
		"student_disclosures": disclosures,
		"related_segments":    []gin.H{},
		"guidance":            "Use this context to compare disclosed use with assignment policy.",
	})
}

func (s Server) createExport(c *gin.Context) {
	body, ok := bindMap(c)
	if !ok {
		return
	}
	exportType := stringField(body, "type")
	if exportType == "" {
		httpx.Fail(c, 422, "validation_failed", "Export type is required.", nil)
		return
	}
	expires := time.Now().UTC().Add(24 * time.Hour)
	downloadURL := "data:text/plain;charset=utf-8," + url.QueryEscape("DraftTrace "+exportType+" export for "+c.Param("report_id")+"\nGenerated "+time.Now().UTC().Format(time.RFC3339))
	job, err := s.app.Store.QueryOne(c.Request.Context(), `
		INSERT INTO export_jobs (id, report_id, type, status, download_url, expires_at)
		VALUES ($1, $2, $3, 'ready', $4, $5)
		RETURNING *
	`, store.NewID("exp"), c.Param("report_id"), exportType, downloadURL, expires)
	if err != nil {
		s.failDB(c, err, "export_not_created")
		return
	}
	httpx.OK(c, 201, gin.H{"export_job": job})
}

func (s Server) getExport(c *gin.Context) {
	job, err := s.app.Store.QueryOne(c.Request.Context(), `SELECT * FROM export_jobs WHERE id = $1`, c.Param("export_id"))
	if err != nil {
		s.failDB(c, err, "export_not_found")
		return
	}
	httpx.OK(c, 200, gin.H{"export_job": job})
}

func (s Server) markReportViewed(c *gin.Context) {
	p, _ := principal(c)
	s.audit(c, p, "report.viewed", "report", c.Param("report_id"), nil)
	httpx.OK(c, 200, gin.H{"report_id": c.Param("report_id"), "viewed_at": time.Now().UTC().Format(time.RFC3339)})
}

func (s Server) generateReportSections(c *gin.Context, report map[string]any, submission map[string]any) {
	eventSummary, _ := s.app.Store.QueryOne(c.Request.Context(), `
		SELECT count(*)::int AS total_events,
		       count(*) FILTER (WHERE event_type = 'paste')::int AS paste_events,
		       COALESCE(sum(char_count) FILTER (WHERE event_type IN ('insert','paste','replace')), 0)::int AS added_chars
		FROM session_events
		WHERE draft_id = $1
	`, submission["draft_id"])
	for _, key := range domain.RequiredReportSections {
		provenance := "derived"
		if key == "copy_paste_events" || key == "process_playback" {
			provenance = "observed"
		}
		_, _ = s.app.Store.QueryOne(c.Request.Context(), `
			INSERT INTO report_sections (id, report_id, section_key, title, provenance, summary, data, evidence_refs)
			VALUES ($1, $2, $3, $4, $5, $6, $7, '[]'::jsonb)
			ON CONFLICT (report_id, section_key) DO UPDATE
			SET title = EXCLUDED.title, provenance = EXCLUDED.provenance,
			    summary = EXCLUDED.summary, data = EXCLUDED.data
			RETURNING id
		`, store.NewID("rsec"), report["id"], key, titleFromKey(key), provenance, reportSectionSummary(key), store.JSON(eventSummary))
	}
	if intFromAny(eventSummary["paste_events"]) > 0 {
		_, _ = s.app.Store.QueryOne(c.Request.Context(), `
			INSERT INTO risk_signals (id, report_id, type, severity, provenance, title, explanation, rule_source, threshold, reliability, evidence_refs, review_guidance)
			VALUES ($1, $2, 'paste_activity', 'medium', 'derived', 'Paste activity observed',
			        'One or more paste events were captured during the writing session.',
			        'rule:paste_count:v1', '{"min_count":1}'::jsonb, 'medium', '[]'::jsonb,
			        'Review paste context before drawing conclusions.')
			RETURNING id
		`, store.NewID("sig"), report["id"])
	}
}

func reportSectionSummary(key string) string {
	switch key {
	case "overview":
		return "Summarizes assignment context, submission state, event volume, and review priority without treating signals as verdicts."
	case "writing_process_summary":
		return "Combines writing time, major revisions, and student-reported context into a readable process narrative."
	case "process_playback":
		return "Reconstructs accepted writing events so reviewers can scrub through major additions, pauses, and paste segments."
	case "editing_time_and_logs":
		return "Shows observed session timing, heartbeat activity, and event rows used to support the review."
	case "editing_and_rest_chart":
		return "Separates active writing windows from rest or idle periods to make pacing easier to interpret."
	case "copy_paste_events":
		return "Lists paste activity with excerpts and positions so legitimate source workflows can be reviewed in context."
	case "daily_editing_activity":
		return "Groups writing activity by day to show whether the work was distributed or compressed."
	case "additions_and_deletions":
		return "Highlights revision balance, added text, deleted text, and density of changes across the draft."
	case "typing_speed_curve":
		return "Presents tempo changes as contextual evidence rather than an automatic integrity judgment."
	case "vocabulary_analysis":
		return "Surfaces term-use consistency and vocabulary shifts that may help guide human review."
	case "vocabulary_first_appearance":
		return "Shows when key terms first appeared in the process timeline."
	case "version_comparison":
		return "Compares saved milestones so reviewers can inspect how the final draft emerged."
	case "reflection_summary":
		return "Includes student reflections and check-ins where policy enables them."
	case "ai_use_context":
		return "Connects disclosed tool use, relevant segments, and assignment AI-use policy for contextual review."
	default:
		return "Provides review evidence for this report section with provenance labels and supporting event references."
	}
}

func studentReflectionSummary(reflections []map[string]any) string {
	if len(reflections) == 0 {
		return reportSectionSummary("reflection_summary")
	}
	first := asString(reflections[len(reflections)-1]["free_text"])
	if first == "" {
		first = "Student submitted a post-submission reflection."
	}
	return "Student submitted " + strconv.Itoa(len(reflections)) + " reflection check-in(s). Latest: " + truncateSummary(first)
}

func studentDisclosureSummary(disclosures []map[string]any) string {
	if len(disclosures) == 0 {
		return reportSectionSummary("ai_use_context")
	}
	first := asString(disclosures[len(disclosures)-1]["free_text"])
	if first == "" {
		first = asString(disclosures[len(disclosures)-1]["tool_name"])
	}
	return "Student submitted " + strconv.Itoa(len(disclosures)) + " tool-use disclosure(s). Latest: " + truncateSummary(first)
}

func truncateSummary(value string) string {
	value = strings.TrimSpace(value)
	if len(value) <= 180 {
		return value
	}
	return value[:177] + "..."
}

func titleFromKey(key string) string {
	parts := strings.Split(key, "_")
	for i, part := range parts {
		if part == "" {
			continue
		}
		parts[i] = strings.ToUpper(part[:1]) + part[1:]
	}
	return strings.Join(parts, " ")
}

func strconvAtoi(value string) (int, error) {
	result := 0
	for _, r := range value {
		if r < '0' || r > '9' {
			return 0, nil
		}
		result = result*10 + int(r-'0')
	}
	return result, nil
}
