package api

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/UsernameAL/antiCheat-backend/internal/auth"
	"github.com/UsernameAL/antiCheat-backend/internal/httpx"
	"github.com/UsernameAL/antiCheat-backend/internal/store"
	"github.com/gin-gonic/gin"
)

func (s Server) login(c *gin.Context) {
	body, ok := bindMap(c)
	if !ok {
		return
	}
	email := stringField(body, "email")
	password := stringField(body, "password")
	if email == "" || password == "" {
		httpx.Fail(c, 422, "validation_failed", "Email and password are required.", nil)
		return
	}

	user, err := s.app.Store.QueryOne(c.Request.Context(), `
		SELECT u.*, i.password_hash
		FROM users u
		JOIN identities i ON i.user_id = u.id
		WHERE u.email = $1 AND i.provider = 'email_password'
	`, email)
	if err != nil || !auth.VerifyPassword(asString(user["password_hash"]), password) {
		httpx.Fail(c, 401, "invalid_credentials", "Invalid email or password.", nil)
		return
	}

	s.issueSession(c, user, map[string]any{"label": c.GetHeader("User-Agent"), "ip_hint": c.ClientIP()})
}

func (s Server) passwordlessStart(c *gin.Context) {
	body, ok := bindMap(c)
	if !ok {
		return
	}
	email := stringField(body, "email")
	if email == "" {
		httpx.Fail(c, 422, "validation_failed", "Email is required.", nil)
		return
	}
	if _, err := s.app.Store.QueryOne(c.Request.Context(), `SELECT id FROM users WHERE email = $1`, email); err != nil {
		httpx.Fail(c, 404, "user_not_found", "No account exists for that email.", nil)
		return
	}

	challengeID := store.NewID("chl")
	code := "123456"
	if !s.app.Config.PasswordlessDevMode {
		code = store.NewID("code")
	}
	payload, _ := json.Marshal(map[string]any{"email": email, "code": code})
	if err := s.app.Redis.Set(c.Request.Context(), "passwordless:"+challengeID, payload, 10*time.Minute).Err(); err != nil {
		s.failDB(c, err, "challenge_not_created")
		return
	}

	response := gin.H{
		"challenge_id": challengeID,
		"delivery":     "email",
		"expires_at":   time.Now().UTC().Add(10 * time.Minute).Format(time.RFC3339),
	}
	if s.app.Config.PasswordlessDevMode {
		response["dev_code"] = code
	}
	httpx.OK(c, http.StatusOK, response)
}

func (s Server) passwordlessVerify(c *gin.Context) {
	body, ok := bindMap(c)
	if !ok {
		return
	}
	challengeID := stringField(body, "challenge_id")
	code := stringField(body, "code")
	raw, err := s.app.Redis.Get(c.Request.Context(), "passwordless:"+challengeID).Bytes()
	if err != nil {
		httpx.Fail(c, 401, "invalid_challenge", "Passwordless challenge is invalid or expired.", nil)
		return
	}
	var payload map[string]string
	if err := json.Unmarshal(raw, &payload); err != nil || payload["code"] != code {
		httpx.Fail(c, 401, "invalid_challenge", "Passwordless challenge is invalid or expired.", nil)
		return
	}
	user, err := s.app.Store.QueryOne(c.Request.Context(), `SELECT * FROM users WHERE email = $1`, payload["email"])
	if err != nil {
		s.failDB(c, err, "user_not_found")
		return
	}
	_ = s.app.Redis.Del(c.Request.Context(), "passwordless:"+challengeID).Err()
	s.issueSession(c, user, map[string]any{"label": c.GetHeader("User-Agent"), "ip_hint": c.ClientIP()})
}

func (s Server) refresh(c *gin.Context) {
	body, ok := bindMap(c)
	if !ok {
		return
	}
	token := stringField(body, "refresh_token")
	session, err := s.app.Store.QueryOne(c.Request.Context(), `
		SELECT s.id AS auth_session_id, u.*
		FROM auth_sessions s
		JOIN users u ON u.id = s.user_id
		WHERE s.refresh_token_hash = $1
		  AND s.state = 'active'
		  AND s.expires_at > now()
	`, refreshHash(token))
	if err != nil {
		httpx.Fail(c, 401, "invalid_refresh_token", "Refresh token is invalid or expired.", nil)
		return
	}
	_ = s.app.Store.Exec(c.Request.Context(), `UPDATE auth_sessions SET last_seen_at = now() WHERE id = $1`, session["auth_session_id"])
	s.respondTokens(c, session, "")
}

func (s Server) logout(c *gin.Context) {
	body, ok := bindMap(c)
	if !ok {
		return
	}
	token := stringField(body, "refresh_token")
	_ = s.app.Store.Exec(c.Request.Context(), `
		UPDATE auth_sessions SET state = 'revoked', last_seen_at = now()
		WHERE refresh_token_hash = $1
	`, refreshHash(token))
	httpx.NoContent(c)
}

func (s Server) listAuthSessions(c *gin.Context) {
	p, ok := principal(c)
	if !ok {
		return
	}
	items, err := s.app.Store.QueryMany(c.Request.Context(), `
		SELECT id, user_id, state, created_at, last_seen_at, expires_at, device
		FROM auth_sessions
		WHERE user_id = $1
		ORDER BY last_seen_at DESC
	`, p.UserID)
	if err != nil {
		s.failDB(c, err, "auth_sessions_not_found")
		return
	}
	httpx.OK(c, 200, gin.H{"items": items})
}

func (s Server) revokeAuthSession(c *gin.Context) {
	p, ok := principal(c)
	if !ok {
		return
	}
	err := s.app.Store.Exec(c.Request.Context(), `
		UPDATE auth_sessions SET state = 'revoked', last_seen_at = now()
		WHERE id = $1 AND user_id = $2
	`, c.Param("auth_session_id"), p.UserID)
	if err != nil {
		s.failDB(c, err, "auth_session_not_found")
		return
	}
	httpx.NoContent(c)
}

func (s Server) me(c *gin.Context) {
	p, ok := principal(c)
	if !ok {
		return
	}
	user, err := s.app.Store.QueryOne(c.Request.Context(), `SELECT * FROM users WHERE id = $1`, p.UserID)
	if err != nil {
		s.failDB(c, err, "user_not_found")
		return
	}
	roles, _ := s.rolesForUser(c.Request.Context(), p.UserID)
	institution, _ := s.app.Store.QueryOne(c.Request.Context(), `SELECT id, name FROM institutions WHERE id = $1`, user["institution_id"])
	httpx.OK(c, 200, gin.H{
		"user":             userSummary(user),
		"roles":            p.Roles,
		"role_assignments": roles,
		"permissions":      permissionSets(roles),
		"active_session":   gin.H{"state": "active"},
		"institution":      institution,
		"settings": gin.H{
			"locale":        user["locale"],
			"timezone":      user["timezone"],
			"accessibility": user["accessibility"],
		},
	})
}

func (s Server) updateSettings(c *gin.Context) {
	p, ok := principal(c)
	if !ok {
		return
	}
	body, ok := bindMap(c)
	if !ok {
		return
	}
	accessibility := body["accessibility"]
	if accessibility == nil {
		accessibility = map[string]any{}
	}
	user, err := s.app.Store.QueryOne(c.Request.Context(), `
		UPDATE users
		SET locale = COALESCE(NULLIF($2, ''), locale),
		    timezone = COALESCE(NULLIF($3, ''), timezone),
		    accessibility = CASE WHEN $4::jsonb = '{}'::jsonb THEN accessibility ELSE $4::jsonb END,
		    updated_at = now()
		WHERE id = $1
		RETURNING *
	`, p.UserID, stringField(body, "locale"), stringField(body, "timezone"), store.JSON(accessibility))
	if err != nil {
		s.failDB(c, err, "user_not_found")
		return
	}
	httpx.OK(c, 200, gin.H{"settings": gin.H{"locale": user["locale"], "timezone": user["timezone"], "accessibility": user["accessibility"]}})
}

func (s Server) permissions(c *gin.Context) {
	p, ok := principal(c)
	if !ok {
		return
	}
	scopeType := c.Query("scope_type")
	scopeID := c.Query("scope_id")
	httpx.OK(c, 200, gin.H{
		"permission_set": gin.H{
			"scope_type":   scopeType,
			"scope_id":     scopeID,
			"permissions":  permissionsForPrincipal(p, scopeType),
			"evaluated_at": time.Now().UTC().Format(time.RFC3339),
		},
	})
}

func (s Server) issueSession(c *gin.Context, user map[string]any, device map[string]any) {
	refreshToken, refreshTokenHash, err := auth.NewRefreshToken()
	if err != nil {
		s.failDB(c, err, "token_not_created")
		return
	}
	_, err = s.app.Store.QueryOne(c.Request.Context(), `
		INSERT INTO auth_sessions (id, user_id, device, refresh_token_hash, expires_at)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id
	`, store.NewID("auth_ses"), user["id"], store.JSON(device), refreshTokenHash, time.Now().UTC().Add(s.app.Config.RefreshTokenTTL))
	if err != nil {
		s.failDB(c, err, "auth_session_not_created")
		return
	}
	s.respondTokens(c, user, refreshToken)
}

func (s Server) respondTokens(c *gin.Context, user map[string]any, refreshToken string) {
	p, err := s.principalForUser(c.Request.Context(), user)
	if err != nil {
		s.failDB(c, err, "principal_not_created")
		return
	}
	accessToken, expiresIn, err := s.app.Tokens.IssueAccessToken(p)
	if err != nil {
		s.failDB(c, err, "token_not_created")
		return
	}
	tokens := gin.H{
		"access_token":       accessToken,
		"expires_in_seconds": expiresIn,
		"refresh_token":      refreshToken,
		"token_type":         "Bearer",
	}
	httpx.OK(c, 200, gin.H{"tokens": tokens, "principal": gin.H{
		"user":           userSummary(user),
		"roles":          p.Roles,
		"permissions":    permissionsForPrincipal(p, "institution"),
		"active_session": gin.H{"state": "active"},
	}})
}

func (s Server) principalForUser(ctx context.Context, user map[string]any) (httpx.Principal, error) {
	roles, err := s.rolesForUser(ctx, asString(user["id"]))
	if err != nil {
		return httpx.Principal{}, err
	}
	roleNames := []string{asString(user["primary_role"])}
	for _, role := range roles {
		roleName := asString(role["role"])
		if roleName != "" && !contains(roleNames, roleName) {
			roleNames = append(roleNames, roleName)
		}
	}
	return httpx.Principal{
		UserID:        asString(user["id"]),
		InstitutionID: asString(user["institution_id"]),
		Email:         asString(user["email"]),
		Roles:         roleNames,
	}, nil
}

func (s Server) rolesForUser(ctx context.Context, userID string) ([]map[string]any, error) {
	return s.app.Store.QueryMany(ctx, `
		SELECT role, scope_type, scope_id, institution_id
		FROM role_assignments
		WHERE user_id = $1
		ORDER BY scope_type, scope_id, role
	`, userID)
}

func userSummary(user map[string]any) gin.H {
	return gin.H{
		"id":             user["id"],
		"display_name":   user["display_name"],
		"email":          user["email"],
		"role":           user["primary_role"],
		"institution_id": user["institution_id"],
	}
}

func permissionSets(roles []map[string]any) []gin.H {
	items := make([]gin.H, 0, len(roles))
	for _, role := range roles {
		items = append(items, gin.H{
			"scope_type":  role["scope_type"],
			"scope_id":    role["scope_id"],
			"permissions": permissionsForRole(asString(role["role"])),
		})
	}
	return items
}

func permissionsForPrincipal(p httpx.Principal, scopeType string) []string {
	perms := []string{}
	for _, role := range p.Roles {
		for _, perm := range permissionsForRole(role) {
			if !contains(perms, perm) {
				perms = append(perms, perm)
			}
		}
	}
	return perms
}

func permissionsForRole(role string) []string {
	switch role {
	case "admin":
		return []string{"can_manage_policy", "can_view_report", "can_export_report", "can_create_assignment", "can_edit_assignment", "can_publish_assignment", "can_view_live_session"}
	case "educator":
		return []string{"can_create_assignment", "can_edit_assignment", "can_publish_assignment", "can_view_live_session", "can_view_report", "can_export_report"}
	case "student":
		return []string{"can_write_assignment", "can_submit_draft"}
	default:
		return []string{}
	}
}

func asString(value any) string {
	if value == nil {
		return ""
	}
	switch typed := value.(type) {
	case string:
		return typed
	case []byte:
		return string(typed)
	default:
		return ""
	}
}

func contains(values []string, value string) bool {
	for _, item := range values {
		if item == value {
			return true
		}
	}
	return false
}
