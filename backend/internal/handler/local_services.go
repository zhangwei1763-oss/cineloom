package handler

import (
	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/localservices"

	"github.com/gin-gonic/gin"
)

// RegisterLocalServicesRoutes mounts desktop-only lifecycle & status controls for embedded local AI services.
// Excluded from the external Agent business catalog.
func RegisterLocalServicesRoutes(r *gin.RouterGroup, owners workspaceOwners, mgr *localservices.Manager) {
	if mgr == nil {
		return
	}
	group := r.Group("/local-services")
	group.Use(func(c *gin.Context) {
		if _, err := currentUser(c, owners); err != nil {
			failService(c, err)
			c.Abort()
			return
		}
	})

	registerMuseAccountsRoutes(group, mgr)

	group.GET("/status", func(c *gin.Context) {
		ok(c, mgr.Status(c.Request.Context()))
	})

	group.POST("/bridge-catalog/:provider", func(c *gin.Context) {
		if !requireTrustedDesktopWritePrincipal(c, "同步本机模型只能在桌面应用内执行") {
			return
		}
		res, err := mgr.LocalBridgeCatalog(c.Request.Context(), c.Param("provider"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, res)
	})

	group.POST("/codex/connect", func(c *gin.Context) {
		if !requireTrustedDesktopWritePrincipal(c, "接入本机 Codex 只能在桌面应用内执行") {
			return
		}
		res, err := mgr.ConnectLocalCodex(c.Request.Context())
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, res)
	})

	group.POST("/antigravity/connect", func(c *gin.Context) {
		if !requireTrustedDesktopWritePrincipal(c, "接入本机 Antigravity 只能在桌面应用内执行") {
			return
		}
		res, err := mgr.ConnectLocalAntigravity(c.Request.Context())
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, res)
	})

	group.GET("/indextts2/install", func(c *gin.Context) {
		ok(c, mgr.IndexTTSInstallStatus())
	})

	group.POST("/indextts2/install", func(c *gin.Context) {
		if !requireTrustedDesktopWritePrincipal(c, "下载并启动 IndexTTS 2.5 只能在桌面应用内执行") {
			return
		}
		res, err := mgr.StartIndexTTSInstall()
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, res)
	})

	group.POST("/indextts2/install/cancel", func(c *gin.Context) {
		if !requireTrustedDesktopWritePrincipal(c, "取消下载 IndexTTS 2.5 只能在桌面应用内执行") {
			return
		}
		ok(c, mgr.CancelIndexTTSInstall())
	})

	group.GET("/muse2api/install", func(c *gin.Context) {
		ok(c, mgr.MuseInstallStatus())
	})

	group.POST("/muse2api/install", func(c *gin.Context) {
		if !requireTrustedDesktopWritePrincipal(c, "安装并启动 Muse2API 只能在桌面应用内执行") {
			return
		}
		status, err := mgr.StartMuseInstall(c.Request.Context())
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, status)
	})

	group.POST("/muse2api/install/cancel", func(c *gin.Context) {
		if !requireTrustedDesktopWritePrincipal(c, "取消安装 Muse2API 只能在桌面应用内执行") {
			return
		}
		ok(c, mgr.CancelMuseInstall())
	})

	group.PUT("/config", func(c *gin.Context) {
		if !requireTrustedDesktopWritePrincipal(c, "本地服务配置只能在桌面应用内修改") {
			return
		}
		var patch localservices.ConfigPatch
		if err := c.ShouldBindJSON(&patch); err != nil {
			failService(c, kernel.BadAuthRequest("本地服务配置格式无效"))
			return
		}
		cfg, err := mgr.UpdateConfig(patch)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"config": cfg})
	})

	group.POST("/:id/start", func(c *gin.Context) {
		if !requireTrustedDesktopWritePrincipal(c, "本地服务控制只能在桌面应用内执行") {
			return
		}
		if err := mgr.Start(c.Request.Context(), c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		ok(c, mgr.Status(c.Request.Context()))
	})

	group.POST("/:id/stop", func(c *gin.Context) {
		if !requireTrustedDesktopWritePrincipal(c, "本地服务控制只能在桌面应用内执行") {
			return
		}
		if err := mgr.Stop(c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		ok(c, mgr.Status(c.Request.Context()))
	})

	group.POST("/:id/restart", func(c *gin.Context) {
		if !requireTrustedDesktopWritePrincipal(c, "本地服务控制只能在桌面应用内执行") {
			return
		}
		if err := mgr.Restart(c.Request.Context(), c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		ok(c, mgr.Status(c.Request.Context()))
	})

	group.GET("/:id/logs", func(c *gin.Context) {
		logs, err := mgr.ReadLogs(c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"logs": logs})
	})
}
