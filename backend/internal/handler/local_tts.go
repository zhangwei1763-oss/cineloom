package handler

import (
	"errors"
	"net/http"
	"strings"

	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/localtts"

	"github.com/gin-gonic/gin"
)

// RegisterLocalTTSRoutes mounts workspace-local IndexTTS2 reference voice CRUD and preview routes.
// These routes are excluded from the external Agent business catalog.
func RegisterLocalTTSRoutes(r *gin.RouterGroup, owners workspaceOwners, store *localtts.Store) {
	if store == nil {
		return
	}
	group := r.Group("/local-tts")
	group.Use(func(c *gin.Context) {
		if _, err := currentUser(c, owners); err != nil {
			failService(c, err)
			c.Abort()
			return
		}
	})

	group.POST("/vox/check", func(c *gin.Context) {
		if !requireTrustedDesktopWritePrincipal(c, "仅桌面应用可检查云端服务") {
			return
		}
		if err := localtts.CheckVox(c.Request.Context()); err != nil {
			failService(c, kernel.BadAuthRequest(err.Error()))
			return
		}
		ok(c, gin.H{"ready": true})
	})
	group.POST("/acestep/check", func(c *gin.Context) {
		if !requireTrustedDesktopWritePrincipal(c, "仅桌面应用可检查云端服务") {
			return
		}
		var req struct {
			Token string `json:"token"`
		}
		_ = c.ShouldBindJSON(&req)
		if err := localtts.CheckAceStep(c.Request.Context(), req.Token); err != nil {
			failService(c, kernel.BadAuthRequest(err.Error()))
			return
		}
		ok(c, gin.H{"ready": true})
	})
	group.PATCH("/voices/:id/vox", func(c *gin.Context) {
		if !requireTrustedDesktopWritePrincipal(c, "仅桌面应用可授权云端配音") {
			return
		}
		var req struct {
			Allowed bool   `json:"allowed"`
			Prompt  string `json:"promptText"`
		}
		if c.ShouldBindJSON(&req) != nil {
			failService(c, kernel.BadAuthRequest("配置格式错误"))
			return
		}
		if err := store.SetVox(c.Param("id"), req.Prompt, req.Allowed); err != nil {
			failService(c, kernel.BadAuthRequest(err.Error()))
			return
		}
		ok(c, gin.H{"saved": true})
	})
	group.GET("/voices", func(c *gin.Context) {
		voices, err := store.List()
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{
			"voices":    voices,
			"voicesDir": store.VoicesDir(),
		})
	})

	group.POST("/voices", func(c *gin.Context) {
		if !requireTrustedDesktopWritePrincipal(c, "本地音色管理只能在桌面应用内执行") {
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, localtts.MaxUploadBytes+(1<<20))
		name := strings.TrimSpace(c.PostForm("name"))
		header, err := c.FormFile("file")
		if err != nil {
			failService(c, kernel.BadAuthRequest("请选择要导入的参考音频文件"))
			return
		}
		if name == "" {
			name = strings.TrimSuffix(header.Filename, ".wav")
		}
		file, err := header.Open()
		if err != nil {
			failService(c, kernel.BadAuthRequest("无法读取上传的参考音频文件"))
			return
		}
		defer file.Close()

		voice, err := store.Import(c.Request.Context(), name, file, header.Filename)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"voice": voice})
	})

	group.PATCH("/voices/:id", func(c *gin.Context) {
		if !requireTrustedDesktopWritePrincipal(c, "本地音色管理只能在桌面应用内执行") {
			return
		}
		var req struct {
			Name string `json:"name"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			failService(c, kernel.BadAuthRequest("请提供新的音色名称"))
			return
		}
		voice, err := store.Rename(c.Param("id"), req.Name)
		if err != nil {
			if errors.Is(err, localtts.ErrVoiceNotFound) {
				fail(c, http.StatusNotFound, err)
				return
			}
			failService(c, err)
			return
		}
		ok(c, gin.H{"voice": voice})
	})

	group.DELETE("/voices/:id", func(c *gin.Context) {
		if !requireTrustedDesktopWritePrincipal(c, "本地音色管理只能在桌面应用内执行") {
			return
		}
		if err := store.Delete(c.Param("id")); err != nil {
			if errors.Is(err, localtts.ErrVoiceNotFound) {
				fail(c, http.StatusNotFound, err)
				return
			}
			failService(c, err)
			return
		}
		ok(c, gin.H{"deleted": true})
	})

	group.GET("/voices/:id/audio", func(c *gin.Context) {
		file, info, err := store.OpenAudio(c.Param("id"))
		if err != nil {
			if errors.Is(err, localtts.ErrVoiceNotFound) {
				fail(c, http.StatusNotFound, err)
				return
			}
			failService(c, err)
			return
		}
		defer file.Close()
		c.Header("Content-Type", "audio/wav")
		c.Header("Cache-Control", "no-store")
		http.ServeContent(c.Writer, c.Request, info.Name(), info.ModTime(), file)
	})
}
