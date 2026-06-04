package api

import (
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/UsernameAL/antiCheat-backend/internal/httpx"
	"github.com/UsernameAL/antiCheat-backend/internal/store"
	"github.com/gin-gonic/gin"
)

func (s Server) createUploadSession(c *gin.Context) {
	p, ok := principal(c)
	if !ok {
		return
	}
	body, ok := bindMap(c)
	if !ok {
		return
	}
	purpose := stringField(body, "purpose")
	filename := filepath.Base(stringField(body, "filename"))
	contentType := stringField(body, "content_type")
	if purpose == "" || filename == "." || contentType == "" {
		httpx.Fail(c, 422, "validation_failed", "purpose, filename, and content_type are required.", nil)
		return
	}
	maxSize := s.app.Config.MaxAssignmentAttachmentSize
	if purpose == "student_supporting_file" || purpose == "student_source" {
		maxSize = s.app.Config.MaxSupportingFileSize
	}
	if int64(intField(body, "size_bytes")) > maxSize {
		httpx.Fail(c, 422, "file_too_large", "File exceeds the configured size limit.", gin.H{"max_size_bytes": maxSize})
		return
	}
	fileID := store.NewID("file")
	uploadID := store.NewID("upl")
	storageKey := filepath.ToSlash(filepath.Join(p.InstitutionID, fileID, filename))
	file, err := s.app.Store.QueryOne(c.Request.Context(), `
		INSERT INTO files (id, purpose, owner_user_id, institution_id, filename, content_type, size_bytes, sha256, storage_key, scan_status, status)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 'pending', 'created')
		RETURNING *
	`, fileID, purpose, p.UserID, p.InstitutionID, filename, contentType, intField(body, "size_bytes"), stringField(body, "sha256"), storageKey)
	if err != nil {
		s.failDB(c, err, "file_not_created")
		return
	}
	scope := map[string]any{}
	if raw, ok := body["scope"].(map[string]any); ok {
		scope = raw
	}
	scopeType := asString(scope["type"])
	scopeID := asString(scope["id"])
	expires := time.Now().UTC().Add(15 * time.Minute)
	upload, err := s.app.Store.QueryOne(c.Request.Context(), `
		INSERT INTO upload_sessions (id, file_id, purpose, scope_type, scope_id, max_size_bytes, allowed_content_types, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING *
	`, uploadID, fileID, purpose, scopeType, scopeID, maxSize, []string{"application/pdf", "image/png", "image/jpeg", "text/plain", "application/vnd.openxmlformats-officedocument.wordprocessingml.document"}, expires)
	if err != nil {
		s.failDB(c, err, "upload_session_not_created")
		return
	}
	httpx.OK(c, 201, gin.H{"upload_session": decorateUploadSession(s.app.Config.PublicBaseURL, upload, file, contentType)})
}

func (s Server) uploadBytes(c *gin.Context) {
	upload, err := s.app.Store.QueryOne(c.Request.Context(), `
		SELECT us.*, f.storage_key
		FROM upload_sessions us
		JOIN files f ON f.id = us.file_id
		WHERE us.id = $1 AND us.status = 'created' AND us.expires_at > now()
	`, c.Param("upload_session_id"))
	if err != nil {
		s.failDB(c, err, "upload_session_not_found")
		return
	}
	target := filepath.Join(s.app.Config.UploadRoot, filepath.FromSlash(asString(upload["storage_key"])))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		s.failDB(c, err, "upload_storage_unavailable")
		return
	}
	file, err := os.Create(target)
	if err != nil {
		s.failDB(c, err, "upload_storage_unavailable")
		return
	}
	defer file.Close()
	if _, err := io.Copy(file, c.Request.Body); err != nil {
		s.failDB(c, err, "upload_failed")
		return
	}
	_ = s.app.Store.Exec(c.Request.Context(), `UPDATE upload_sessions SET status = 'uploaded' WHERE id = $1`, c.Param("upload_session_id"))
	_ = s.app.Store.Exec(c.Request.Context(), `UPDATE files SET status = 'uploaded', updated_at = now() WHERE id = $1`, upload["file_id"])
	httpx.NoContent(c)
}

func (s Server) completeUploadSession(c *gin.Context) {
	body, _ := bindMap(c)
	upload, err := s.app.Store.QueryOne(c.Request.Context(), `
		UPDATE upload_sessions SET status = 'ready'
		WHERE id = $1 AND status IN ('uploaded','created')
		RETURNING *
	`, c.Param("upload_session_id"))
	if err != nil {
		s.failDB(c, err, "upload_session_not_found")
		return
	}
	file, err := s.app.Store.QueryOne(c.Request.Context(), `
		UPDATE files
		SET status = 'ready', scan_status = 'clean',
		    size_bytes = CASE WHEN $2::bigint > 0 THEN $2 ELSE size_bytes END,
		    sha256 = COALESCE(NULLIF($3, ''), sha256),
		    updated_at = now()
		WHERE id = $1
		RETURNING *
	`, upload["file_id"], intField(body, "size_bytes"), stringField(body, "sha256"))
	if err != nil {
		s.failDB(c, err, "file_not_found")
		return
	}
	httpx.OK(c, 200, gin.H{"file": decorateFile(s.app.Config.PublicBaseURL, file)})
}

func (s Server) cancelUploadSession(c *gin.Context) {
	upload, err := s.app.Store.QueryOne(c.Request.Context(), `
		UPDATE upload_sessions SET status = 'canceled'
		WHERE id = $1
		RETURNING id, status
	`, c.Param("upload_session_id"))
	if err != nil {
		s.failDB(c, err, "upload_session_not_found")
		return
	}
	httpx.OK(c, 200, gin.H{"upload_session": upload})
}

func (s Server) getFile(c *gin.Context) {
	file, err := s.app.Store.QueryOne(c.Request.Context(), `SELECT * FROM files WHERE id = $1`, c.Param("file_id"))
	if err != nil {
		s.failDB(c, err, "file_not_found")
		return
	}
	httpx.OK(c, 200, gin.H{"file": decorateFile(s.app.Config.PublicBaseURL, file)})
}

func (s Server) downloadFileURL(c *gin.Context) {
	file, err := s.app.Store.QueryOne(c.Request.Context(), `SELECT * FROM files WHERE id = $1`, c.Param("file_id"))
	if err != nil {
		s.failDB(c, err, "file_not_found")
		return
	}
	httpx.OK(c, 200, gin.H{
		"url":        publicURL(s.app.Config.PublicBaseURL, "/api/v1/files/"+asString(file["id"])+"/bytes"),
		"expires_at": time.Now().UTC().Add(time.Hour).Format(time.RFC3339),
	})
}

func (s Server) deleteFile(c *gin.Context) {
	err := s.app.Store.Exec(c.Request.Context(), `
		UPDATE files SET status = 'canceled', updated_at = now()
		WHERE id = $1
	`, c.Param("file_id"))
	if err != nil {
		s.failDB(c, err, "file_not_deleted")
		return
	}
	httpx.NoContent(c)
}

func decorateUploadSession(baseURL string, upload map[string]any, file map[string]any, contentType string) gin.H {
	return gin.H{
		"id":                    upload["id"],
		"file_id":               upload["file_id"],
		"purpose":               upload["purpose"],
		"status":                upload["status"],
		"max_size_bytes":        upload["max_size_bytes"],
		"allowed_content_types": upload["allowed_content_types"],
		"upload": gin.H{
			"method":     "PUT",
			"url":        publicURL(baseURL, "/api/v1/uploads/"+asString(upload["id"])+"/bytes"),
			"headers":    gin.H{"Content-Type": contentType},
			"expires_at": upload["expires_at"],
		},
		"file": file,
	}
}

func decorateFile(baseURL string, file map[string]any) gin.H {
	return gin.H{
		"id":             file["id"],
		"purpose":        file["purpose"],
		"owner_user_id":  file["owner_user_id"],
		"institution_id": file["institution_id"],
		"filename":       file["filename"],
		"content_type":   file["content_type"],
		"size_bytes":     file["size_bytes"],
		"sha256":         file["sha256"],
		"scan_status":    file["scan_status"],
		"status":         file["status"],
		"created_at":     file["created_at"],
		"download": gin.H{
			"url":        publicURL(baseURL, "/api/v1/files/"+asString(file["id"])+"/bytes"),
			"expires_at": time.Now().UTC().Add(time.Hour).Format(time.RFC3339),
		},
	}
}
