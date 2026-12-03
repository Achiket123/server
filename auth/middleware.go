package auth

import (
	"net/http"
	"ot/utils"
	"strings"

	"github.com/gin-gonic/gin"
)

const (
	ContextUserIDKey   = "user_id"
	ContextUserNameKey = "user_name"
)

func extractBearerToken(c *gin.Context) string {
	header := strings.TrimSpace(c.GetHeader("Authorization"))
	if len(header) < 7 || !strings.EqualFold(header[:7], "Bearer ") {
		return ""
	}
	return strings.TrimSpace(header[7:])
}

func authenticateWithToken(c *gin.Context, token string) {
	if token == "" {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "missing access token"})
		return
	}

	claims, err := utils.ParseToken(token, utils.TokenTypeAccess)
	if err != nil {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid or expired access token"})
		return
	}

	c.Set(ContextUserIDKey, int(claims.UserID))
	c.Set(ContextUserNameKey, claims.Name)
	c.Next()
}

// AuthMiddleware verifies the Bearer access token from the Authorization header.
func AuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		authenticateWithToken(c, extractBearerToken(c))
	}
}

// WSAuthMiddleware verifies the access token from the Authorization header or ?token= query parameter.
func WSAuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		token := extractBearerToken(c)
		if token == "" {
			token = strings.TrimSpace(c.Query("token"))
		}
		authenticateWithToken(c, token)
	}
}
