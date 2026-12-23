//go:build !commercial

package license

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// Enabled reports whether commercial license enforcement is compiled in.
func Enabled() bool { return false }

// RegisterRoutes mounts the open-source no-op status route and returns a pass-through middleware.
func RegisterRoutes(api *gin.RouterGroup, _ string) gin.HandlerFunc {
	if api != nil {
		api.GET("/license/status", func(c *gin.Context) {
			c.JSON(http.StatusOK, Status{Required: false, Licensed: true})
		})
	}
	return func(c *gin.Context) { c.Next() }
}
