package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/localservices"
)

func registerMuseAccountsRoutes(group *gin.RouterGroup, mgr *localservices.Manager) {
	muse := group.Group("/muse2api")
	// Restrict both account metadata and the login session to the trusted desktop.
	muse.Use(func(c *gin.Context) {
		if !isLoopbackRequest(c.Request) {
			failService(c, kernel.Forbidden("Muse 账号只能在本机管理"))
			c.Abort()
			return
		}
		if _, external := externalBusiness(c); external {
			failService(c, kernel.Forbidden("Muse 账号只能在桌面应用内管理"))
			c.Abort()
			return
		}
		if !requireTrustedDesktopWritePrincipal(c, "Muse 账号只能在桌面应用内管理") {
			c.Abort()
		}
	})
	send := func(c *gin.Context, v any, err error) {
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, v)
	}
	bind := func(c *gin.Context, v any) bool {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 128<<10)
		if err := c.ShouldBindJSON(v); err != nil {
			failService(c, kernel.BadAuthRequest("Muse 账号请求格式无效"))
			return false
		}
		return true
	}
	muse.GET("/accounts", func(c *gin.Context) { v, e := mgr.ListMuseAccounts(c.Request.Context()); send(c, v, e) })
	muse.POST("/accounts", func(c *gin.Context) {
		var input localservices.MuseImport
		if !bind(c, &input) {
			return
		}
		v, e := mgr.ImportMuseAccount(c.Request.Context(), input)
		send(c, v, e)
	})
	muse.POST("/accounts/:id/test", func(c *gin.Context) {
		v, e := mgr.MuseAccountAction(c.Request.Context(), c.Param("id"), false)
		send(c, v, e)
	})
	muse.DELETE("/accounts/:id", func(c *gin.Context) {
		v, e := mgr.MuseAccountAction(c.Request.Context(), c.Param("id"), true)
		send(c, v, e)
	})
	muse.POST("/keepalive", func(c *gin.Context) { v, e := mgr.KeepaliveMuseAccounts(c.Request.Context()); send(c, v, e) })
	muse.POST("/popup-login", func(c *gin.Context) {
		var input struct {
			Label string `json:"label"`
		}
		if !bind(c, &input) {
			return
		}
		v, e := mgr.StartMuseLogin(input.Label)
		send(c, v, e)
	})
	muse.GET("/popup-login", func(c *gin.Context) { ok(c, mgr.MuseLoginStatus()) })
	muse.POST("/popup-login/cancel", func(c *gin.Context) { ok(c, mgr.CancelMuseLogin()) })
}
