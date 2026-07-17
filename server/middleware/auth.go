package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"alphahunter/service"
)

// Context key for user_id (set by Auth middleware).
const (
	CtxUserID = "user_id"
)

// Auth returns a gin middleware that validates the JWT in the
// Authorization header (Bearer scheme) and sets user_id on the context.
//
// Usage:
//
//	r.Use(middleware.Auth(authSvc))
//	// handler reads user_id via c.GetInt64(middleware.CtxUserID)
//
// On invalid / missing token, responds 401 and aborts. Handlers behind
// this middleware can assume c.GetInt64(CtxUserID) > 0.
//
// Note: This middleware is a *hard* gate. Endpoints that should work
// both anonymously and authenticated (e.g. /health) must be registered
// before r.Use(Auth(...)) in the router.
func Auth(authSvc *service.AuthService) gin.HandlerFunc {
	return func(c *gin.Context) {
		token := extractBearer(c.GetHeader("Authorization"))
		if token == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"error": "missing or invalid Authorization header",
			})
			return
		}
		userID, err := authSvc.VerifyToken(token)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"error": "invalid or expired token",
			})
			return
		}
		c.Set(CtxUserID, userID)
		c.Next()
	}
}

// extractBearer parses "Bearer <token>" (case-insensitive scheme, trims spaces).
// Returns empty string if header is missing or malformed.
func extractBearer(header string) string {
	if header == "" {
		return ""
	}
	parts := strings.SplitN(header, " ", 2)
	if len(parts) != 2 {
		return ""
	}
	if !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return strings.TrimSpace(parts[1])
}
