package httpx

import (
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type Principal struct {
	UserID        string
	InstitutionID string
	Email         string
	Roles         []string
}

type TokenVerifier interface {
	VerifyAccessToken(token string) (Principal, error)
}

const PrincipalKey = "principal"

func RequestIDMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		requestID := c.GetHeader("X-Request-Id")
		if requestID == "" {
			requestID = "req_" + uuid.NewString()
		}
		c.Set(RequestIDKey, requestID)
		c.Header("X-Request-Id", requestID)
		c.Next()
	}
}

func SecurityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("X-Frame-Options", "DENY")
		c.Header("Referrer-Policy", "no-referrer")
		c.Next()
	}
}

func AccessLog() gin.HandlerFunc {
	return gin.LoggerWithFormatter(func(param gin.LogFormatterParams) string {
		return param.TimeStamp.Format(time.RFC3339) + " " + param.Method + " " + param.Path + " " + param.StatusCodeColor() + param.Latency.String() + param.ResetColor() + "\n"
	})
}

func AuthRequired(verifier TokenVerifier) gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.GetHeader("Authorization")
		token := strings.TrimPrefix(header, "Bearer ")
		if token == "" || token == header {
			Fail(c, 401, "unauthenticated", "Authentication is required.", nil)
			c.Abort()
			return
		}
		principal, err := verifier.VerifyAccessToken(token)
		if err != nil {
			Fail(c, 401, "unauthenticated", "Invalid or expired access token.", nil)
			c.Abort()
			return
		}
		c.Set(PrincipalKey, principal)
		c.Next()
	}
}

func RequireIdempotency() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method == "POST" || c.Request.Method == "PATCH" || c.Request.Method == "PUT" {
			if c.GetHeader("Idempotency-Key") == "" {
				Fail(c, 400, "idempotency_key_required", "Idempotency-Key header is required for mutating requests.", nil)
				c.Abort()
				return
			}
		}
		c.Next()
	}
}

func CurrentPrincipal(c *gin.Context) (Principal, bool) {
	value, ok := c.Get(PrincipalKey)
	if !ok {
		return Principal{}, false
	}
	principal, ok := value.(Principal)
	return principal, ok
}
