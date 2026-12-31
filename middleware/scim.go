package middleware

import (
	"crypto/subtle"
	"net/http"
	"os"
	"strings"

	"github.com/gin-gonic/gin"
)

// SCIMAuth protects the SCIM 2.0 provisioning endpoints with a dedicated
// bearer token (SCIM_TOKEN). The dashboard cookies and API access tokens are
// intentionally not accepted here.
func SCIMAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		token := strings.TrimSpace(os.Getenv("SCIM_TOKEN"))
		if token == "" {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{
				"schemas": []string{"urn:ietf:params:scim:api:messages:2.0:Error"},
				"status":  "503",
				"detail":  "SCIM provisioning is not configured",
			})
			return
		}
		parts := strings.Fields(c.GetHeader("Authorization"))
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") ||
			subtle.ConstantTimeCompare([]byte(parts[1]), []byte(token)) != 1 {
			c.Header("WWW-Authenticate", `Bearer realm="scim"`)
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"schemas": []string{"urn:ietf:params:scim:api:messages:2.0:Error"},
				"status":  "401",
				"detail":  "Invalid or missing SCIM bearer token",
			})
			return
		}
		c.Next()
	}
}
