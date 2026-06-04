package api

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/UsernameAL/antiCheat-backend/internal/app"
	"github.com/UsernameAL/antiCheat-backend/internal/auth"
	"github.com/UsernameAL/antiCheat-backend/internal/httpx"
	"github.com/UsernameAL/antiCheat-backend/internal/store"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5"
)

type Server struct {
	app      app.App
	upgrader websocket.Upgrader
}

func NewRouter(application app.App) *gin.Engine {
	if application.Config.AppEnv == "production" {
		gin.SetMode(gin.ReleaseMode)
	}

	router := gin.New()
	router.Use(httpx.AccessLog(), gin.Recovery(), httpx.RequestIDMiddleware(), httpx.SecurityHeaders())

	server := Server{
		app: application,
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool { return true },
		},
	}

	router.GET("/healthz", server.health)

	v1 := router.Group("/api/v1")
	{
		v1.POST("/auth/login", server.login)
		v1.POST("/auth/passwordless/start", server.passwordlessStart)
		v1.POST("/auth/passwordless/verify", server.passwordlessVerify)
		v1.POST("/auth/refresh", server.refresh)
		v1.GET("/auth/invites/:invite_token", server.resolveInvite)
	}

	authed := v1.Group("", httpx.AuthRequired(application.Tokens))
	{
		authed.POST("/auth/logout", server.logout)
		authed.GET("/auth/sessions", server.listAuthSessions)
		authed.DELETE("/auth/sessions/:auth_session_id", server.revokeAuthSession)
		authed.POST("/auth/invites/:invite_token/accept", server.acceptInvite)
		authed.GET("/auth/permissions", server.permissions)

		authed.GET("/me", server.me)
		authed.PATCH("/me/settings", server.updateSettings)

		authed.POST("/uploads", httpx.RequireIdempotency(), server.createUploadSession)
		authed.PUT("/uploads/:upload_session_id/bytes", server.uploadBytes)
		authed.POST("/uploads/:upload_session_id/complete", server.completeUploadSession)
		authed.POST("/uploads/:upload_session_id/cancel", server.cancelUploadSession)
		authed.GET("/files/:file_id", server.getFile)
		authed.POST("/files/:file_id/download-url", server.downloadFileURL)
		authed.DELETE("/files/:file_id", server.deleteFile)

		authed.GET("/educator/assignments", server.listEducatorAssignments)
		authed.POST("/assignments", httpx.RequireIdempotency(), server.createAssignment)
		authed.GET("/assignments/:assignment_id", server.getAssignment)
		authed.PATCH("/assignments/:assignment_id", server.updateAssignment)
		authed.POST("/assignments/:assignment_id/publish", httpx.RequireIdempotency(), server.publishAssignment)
		authed.POST("/assignments/:assignment_id/duplicate", server.duplicateAssignment)
		authed.POST("/assignments/:assignment_id/archive", server.archiveAssignment)
		authed.POST("/assignments/:assignment_id/reopen", server.reopenAssignment)
		authed.POST("/assignments/:assignment_id/attachments", server.addAssignmentAttachment)
		authed.DELETE("/assignments/:assignment_id/attachments/:attachment_id", server.removeAssignmentAttachment)
		authed.POST("/assignments/:assignment_id/distribution/invites", httpx.RequireIdempotency(), server.createStudentInvites)
		authed.POST("/assignments/:assignment_id/distribution/link", server.createShareLink)
		authed.GET("/assignments/:assignment_id/distribution/qr", server.getAssignmentQRCode)
		authed.GET("/assignments/:assignment_id/roster-summary", server.assignmentRosterSummary)
		authed.GET("/assignments/:assignment_id/live-sessions", server.liveSessions)
		authed.POST("/assignments/:assignment_id/reminders", server.sendAssignmentReminder)
		authed.GET("/realtime/assignments/:assignment_id", server.assignmentRealtime)

		authed.GET("/student/assignments", server.listStudentAssignments)
		authed.GET("/student/assignments/:assignment_id", server.getStudentAssignment)
		authed.POST("/assignments/:assignment_id/drafts", server.getOrCreateDraft)
		authed.GET("/drafts/:draft_id", server.getDraft)
		authed.PATCH("/drafts/:draft_id/autosave", httpx.RequireIdempotency(), server.autosaveDraft)
		authed.POST("/drafts/:draft_id/reflection-checkins", server.createReflectionCheckin)
		authed.POST("/drafts/:draft_id/tool-use-disclosures", server.createToolUseDisclosure)
		authed.POST("/drafts/:draft_id/supporting-files", server.addDraftSupportingFile)
		authed.GET("/drafts/:draft_id/supporting-files", server.listDraftSupportingFiles)
		authed.DELETE("/drafts/:draft_id/supporting-files/:supporting_file_id", server.removeDraftSupportingFile)
		authed.POST("/drafts/:draft_id/sessions", server.startWritingSession)
		authed.POST("/drafts/:draft_id/submit", httpx.RequireIdempotency(), server.submitDraft)

		authed.POST("/sessions/:session_id/heartbeat", server.heartbeatSession)
		authed.POST("/sessions/:session_id/events:batch", httpx.RequireIdempotency(), server.ingestEvents)
		authed.POST("/sessions/:session_id/pause", server.pauseSession)
		authed.POST("/sessions/:session_id/resume", server.resumeSession)
		authed.POST("/sessions/:session_id/close", server.closeSession)

		authed.GET("/reports", server.listReports)
		authed.GET("/reports/:report_id", server.getReport)
		authed.GET("/submissions/:submission_id/report", server.getReportBySubmission)
		authed.GET("/reports/:report_id/timeline", server.reportTimeline)
		authed.GET("/reports/:report_id/snapshots", server.reportSnapshot)
		authed.GET("/reports/:report_id/paste-events", server.pasteEvents)
		authed.GET("/reports/:report_id/signals", server.reportSignals)
		authed.GET("/reports/:report_id/struggle-indicators", server.struggleIndicators)
		authed.GET("/reports/:report_id/ai-use-context", server.aiUseContext)
		authed.POST("/reports/:report_id/exports", httpx.RequireIdempotency(), server.createExport)
		authed.GET("/exports/:export_id", server.getExport)
		authed.GET("/submissions/:submission_id", server.getSubmission)
		authed.POST("/reports/:report_id/viewed", server.markReportViewed)

		authed.GET("/notifications", server.listNotifications)
		authed.GET("/reports/:report_id/reviewer-notes", server.listReviewerNotes)
		authed.POST("/reports/:report_id/reviewer-notes", server.createReviewerNote)
		authed.POST("/reports/:report_id/review-assignments", server.assignSecondReview)
		authed.POST("/reports/:report_id/resolve", server.resolveReportReview)

		authed.GET("/institutions/:institution_id/policy", server.getInstitutionPolicy)
		authed.PATCH("/institutions/:institution_id/policy", server.updateInstitutionPolicy)
		authed.GET("/assignments/:assignment_id/accommodations", server.getStudentAccommodation)
		authed.PUT("/assignments/:assignment_id/accommodations/:student_id", server.updateStudentAccommodation)

		authed.GET("/admin/audit-logs", server.listAuditLogs)
		authed.GET("/admin/analysis-jobs/health", server.analysisJobHealth)
	}

	return router
}

func (s Server) health(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()
	if err := s.app.Store.Ping(ctx); err != nil {
		httpx.Fail(c, 503, "postgres_unhealthy", "Postgres is unavailable.", map[string]any{"cause": err.Error()})
		return
	}
	if err := s.app.Redis.Ping(ctx).Err(); err != nil {
		httpx.Fail(c, 503, "redis_unhealthy", "Redis is unavailable.", map[string]any{"cause": err.Error()})
		return
	}
	httpx.OK(c, 200, gin.H{"status": "ok"})
}

func bindMap(c *gin.Context) (map[string]any, bool) {
	body := map[string]any{}
	if c.Request.Body == nil {
		return body, true
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		httpx.Fail(c, 400, "invalid_json", "Request body must be valid JSON.", map[string]any{"cause": err.Error()})
		return nil, false
	}
	return body, true
}

func principal(c *gin.Context) (httpx.Principal, bool) {
	p, ok := httpx.CurrentPrincipal(c)
	if !ok {
		httpx.Fail(c, 401, "unauthenticated", "Authentication is required.", nil)
		return httpx.Principal{}, false
	}
	return p, true
}

func stringField(body map[string]any, key string) string {
	if value, ok := body[key].(string); ok {
		return value
	}
	return ""
}

func stringSliceField(body map[string]any, key string) []string {
	raw, ok := body[key].([]any)
	if !ok {
		return []string{}
	}
	values := make([]string, 0, len(raw))
	for _, item := range raw {
		if value, ok := item.(string); ok {
			values = append(values, value)
		}
	}
	return values
}

func intField(body map[string]any, key string) int {
	switch value := body[key].(type) {
	case float64:
		return int(value)
	case int:
		return value
	default:
		return 0
	}
}

func deadlineField(body map[string]any, key string) *time.Time {
	value := stringField(body, key)
	if value == "" {
		return nil
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return nil
	}
	return &parsed
}

func limitQuery(c *gin.Context, fallback int) int {
	limit, err := strconv.Atoi(c.DefaultQuery("limit", strconv.Itoa(fallback)))
	if err != nil || limit <= 0 || limit > 200 {
		return fallback
	}
	return limit
}

func page(items []map[string]any) gin.H {
	return gin.H{"items": items, "page": gin.H{"next_cursor": nil, "has_more": false}}
}

func (s Server) failDB(c *gin.Context, err error, notFoundCode string) {
	if store.IsNotFound(err) {
		httpx.Fail(c, 404, notFoundCode, "Resource not found.", nil)
		return
	}
	if store.IsConflict(err) {
		httpx.Fail(c, 409, "state_conflict", "The request conflicts with current state.", nil)
		return
	}
	httpx.Fail(c, 500, "server_error", "Unexpected server error.", map[string]any{"cause": err.Error()})
}

func refreshHash(token string) string {
	return auth.HashOpaqueToken(token)
}

func contentHash(value any) string {
	sum := sha256.Sum256(store.JSON(value))
	return "sha256:" + base64.RawURLEncoding.EncodeToString(sum[:])
}

func hasRole(p httpx.Principal, role string) bool {
	for _, item := range p.Roles {
		if item == role {
			return true
		}
	}
	return false
}

func isNoRows(err error) bool {
	return errors.Is(err, pgx.ErrNoRows)
}

func publicURL(base, path string) string {
	return strings.TrimRight(base, "/") + path
}
