//go:build commercial

package license

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"infinite-canvas/backend/internal/buildinfo"
)

// Overridable via -ldflags "-X infinite-canvas/backend/internal/license.ServerURL=..."
var (
	ServerURL       = "https://jiying.work/cl-license"
	PublicKeyBase64 = "JZwaOnlIMNgaREeGaDfUUsBgeKKGBYIZXkJ7Bvtw6Mw="
	WeChatID        = "FNjj_11"
	PurchaseURL     = "https://pawpair.fun/"
)

// Enabled reports whether commercial license enforcement is compiled in.
func Enabled() bool { return true }

type storedLicense struct {
	Token      string `json:"token"`
	LastSeenAt int64  `json:"last_seen_at"`
}

type Manager struct {
	mu         sync.Mutex
	dataDir    string
	serverURL  string
	pubKey     ed25519.PublicKey
	machineID  string
	httpClient *http.Client
	nowFn      func() time.Time
	lastSync   time.Time
}

func NewManager(dataDir, serverURL, pubKeyB64 string) (*Manager, error) {
	pubRaw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(pubKeyB64))
	if err != nil || len(pubRaw) != ed25519.PublicKeySize {
		return nil, errors.New("invalid embedded license public key")
	}
	return &Manager{
		dataDir:    strings.TrimSpace(dataDir),
		serverURL:  strings.TrimRight(strings.TrimSpace(serverURL), "/"),
		pubKey:     ed25519.PublicKey(pubRaw),
		machineID:  computeMachineID(),
		httpClient: &http.Client{Timeout: 12 * time.Second},
		nowFn:      time.Now,
	}, nil
}

func (m *Manager) licenseFilePath() string {
	return filepath.Join(m.dataDir, "license.json")
}

func (m *Manager) loadStored() (storedLicense, bool) {
	raw, err := os.ReadFile(m.licenseFilePath())
	if err != nil {
		return storedLicense{}, false
	}
	var st storedLicense
	if json.Unmarshal(raw, &st) != nil || strings.TrimSpace(st.Token) == "" {
		return storedLicense{}, false
	}
	return st, true
}

func (m *Manager) saveStored(st storedLicense) error {
	if err := os.MkdirAll(m.dataDir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp := m.licenseFilePath() + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, m.licenseFilePath())
}

func (m *Manager) clearStored() {
	_ = os.Remove(m.licenseFilePath())
}

func VerifyToken(tok string, pub ed25519.PublicKey) (Payload, error) {
	var p Payload
	parts := strings.Split(strings.TrimSpace(tok), ".")
	if len(parts) != 2 {
		return p, errors.New("授权票据格式无效")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return p, errors.New("授权票据载荷解码失败")
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || len(sig) != ed25519.SignatureSize {
		return p, errors.New("授权票据签名格式无效")
	}
	if !ed25519.Verify(pub, raw, sig) {
		return p, errors.New("授权票据签名校验失败")
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return p, fmt.Errorf("解析授权票据失败: %w", err)
	}
	return p, nil
}

func (m *Manager) baseStatus() Status {
	return Status{
		Required:    true,
		MachineID:   m.machineID,
		WeChat:      WeChatID,
		PurchaseURL: PurchaseURL,
	}
}

func (m *Manager) Status(allowHeartbeat bool) Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.statusLocked(allowHeartbeat)
}

func (m *Manager) statusLocked(allowHeartbeat bool) Status {
	st := m.baseStatus()
	stored, ok := m.loadStored()
	if !ok {
		st.Reason = "not_activated"
		st.Message = "请输入卡密激活后使用"
		return st
	}
	payload, err := VerifyToken(stored.Token, m.pubKey)
	if err != nil {
		st.Reason = "invalid_token"
		st.Message = "本地授权票据无效，请重新输入卡密激活"
		return st
	}
	if strings.TrimSpace(payload.MachineID) != m.machineID {
		st.Reason = "machine_mismatch"
		st.Message = "当前设备与授权票据不匹配，请重新激活或联系客服解绑"
		return st
	}

	now := m.nowFn().Unix()
	clockRollback := stored.LastSeenAt > 0 && now < stored.LastSeenAt-300
	if !clockRollback && now > stored.LastSeenAt {
		stored.LastSeenAt = now
		_ = m.saveStored(stored)
	}

	// Online heartbeat if clock rolled back, refresh window passed, or past offline grace.
	needsRefresh := clockRollback || (payload.RefreshAfter > 0 && now >= payload.RefreshAfter) || (payload.GraceUntil > 0 && now > payload.GraceUntil)
	if allowHeartbeat && needsRefresh && time.Since(m.lastSync) >= 15*time.Second {
		m.lastSync = time.Now()
		refreshed, hbCode, hbMsg, hbErr := m.callHeartbeat(payload.Code)
		if hbErr == nil && refreshed != "" {
			if nextPayload, vErr := VerifyToken(refreshed, m.pubKey); vErr == nil && nextPayload.MachineID == m.machineID {
				seen := now
				if nextPayload.ServerTime > seen {
					seen = nextPayload.ServerTime
				}
				_ = m.saveStored(storedLicense{Token: refreshed, LastSeenAt: seen})
				payload = nextPayload
				clockRollback = false
			}
		} else if hbCode == "revoked" || hbCode == "expired" || hbCode == "machine_mismatch" || hbCode == "not_found" {
			m.clearStored()
			st.Reason = hbCode
			st.Message = hbMsg
			if st.Message == "" {
				st.Message = "卡密已失效，请重新激活"
			}
			return st
		}
	}

	if clockRollback {
		st.Reason = "clock_rollback"
		st.Message = "检测到系统时间异常回拨，请联网重新验证卡密"
		return st
	}
	if payload.ExpiresAt > 0 && now > payload.ExpiresAt {
		st.Code = payload.Code
		st.Plan = payload.Plan
		st.ExpiresAt = payload.ExpiresAt
		st.Reason = "expired"
		st.Message = "卡密已到期，请续费或更换新卡密"
		return st
	}
	if payload.GraceUntil > 0 && now > payload.GraceUntil {
		st.Code = payload.Code
		st.Plan = payload.Plan
		st.ExpiresAt = payload.ExpiresAt
		st.Reason = "offline_grace_expired"
		st.Message = "离线宽限期已过，请连接网络后点击重新验证"
		return st
	}

	remDays := 0
	if payload.ExpiresAt > now {
		remDays = int((payload.ExpiresAt - now + 86399) / 86400)
	}
	st.Licensed = true
	st.Code = payload.Code
	st.Plan = payload.Plan
	st.DurationDays = payload.DurationDays
	st.ExpiresAt = payload.ExpiresAt
	st.RemainingDays = remDays
	st.OfflineGrace = payload.RefreshAfter > 0 && now >= payload.RefreshAfter
	return st
}

func (m *Manager) Activate(code string) (Status, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	cleanCode := strings.ToUpper(strings.TrimSpace(code))
	if cleanCode == "" {
		return m.baseStatus(), errors.New("请输入卡密")
	}
	hostname, _ := os.Hostname()
	reqBody, _ := json.Marshal(map[string]any{
		"code":        cleanCode,
		"machine_id":  m.machineID,
		"hostname":    hostname,
		"os":          runtime.GOOS + "/" + runtime.GOARCH,
		"app_version": buildinfo.Version,
	})
	resp, err := m.httpClient.Post(m.serverURL+"/api/v1/activate", "application/json", bytes.NewReader(reqBody))
	if err != nil {
		return m.baseStatus(), fmt.Errorf("无法连接卡密验证服务器，请检查网络: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var parsed struct {
		OK    bool   `json:"ok"`
		Token string `json:"token"`
		Code  string `json:"code"`
		Msg   string `json:"msg"`
	}
	_ = json.Unmarshal(raw, &parsed)
	if resp.StatusCode != http.StatusOK || !parsed.OK || strings.TrimSpace(parsed.Token) == "" {
		msg := strings.TrimSpace(parsed.Msg)
		if msg == "" {
			msg = fmt.Sprintf("激活失败 (HTTP %d)", resp.StatusCode)
		}
		return m.baseStatus(), errors.New(msg)
	}
	payload, err := VerifyToken(parsed.Token, m.pubKey)
	if err != nil {
		return m.baseStatus(), fmt.Errorf("服务器返回的授权票据验签失败: %w", err)
	}
	if strings.TrimSpace(payload.MachineID) != m.machineID {
		return m.baseStatus(), errors.New("授权票据设备指纹不匹配")
	}
	seen := m.nowFn().Unix()
	if payload.ServerTime > seen {
		seen = payload.ServerTime
	}
	if err := m.saveStored(storedLicense{Token: parsed.Token, LastSeenAt: seen}); err != nil {
		return m.baseStatus(), fmt.Errorf("保存本地授权文件失败: %w", err)
	}
	m.lastSync = time.Now()
	return m.statusLocked(false), nil
}

func (m *Manager) Deactivate() (Status, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if stored, ok := m.loadStored(); ok {
		if payload, err := VerifyToken(stored.Token, m.pubKey); err == nil && payload.Code != "" {
			reqBody, _ := json.Marshal(map[string]any{
				"code":       payload.Code,
				"machine_id": m.machineID,
			})
			resp, err := m.httpClient.Post(m.serverURL+"/api/v1/deactivate", "application/json", bytes.NewReader(reqBody))
			if err == nil && resp != nil {
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
			}
		}
	}
	m.clearStored()
	return m.statusLocked(false), nil
}

func (m *Manager) callHeartbeat(code string) (tok, errCode, errMsg string, err error) {
	reqBody, _ := json.Marshal(map[string]any{
		"code":        code,
		"machine_id":  m.machineID,
		"app_version": buildinfo.Version,
	})
	resp, err := m.httpClient.Post(m.serverURL+"/api/v1/heartbeat", "application/json", bytes.NewReader(reqBody))
	if err != nil {
		return "", "", "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var parsed struct {
		OK    bool   `json:"ok"`
		Token string `json:"token"`
		Code  string `json:"code"`
		Msg   string `json:"msg"`
	}
	_ = json.Unmarshal(raw, &parsed)
	if resp.StatusCode != http.StatusOK || !parsed.OK {
		return "", parsed.Code, parsed.Msg, errors.New(parsed.Msg)
	}
	return parsed.Token, "", "", nil
}

func isLicenseExemptPath(path string) bool {
	if strings.HasPrefix(path, "/api/license/") ||
		path == "/api/health" ||
		path == "/api/system/status" ||
		strings.HasPrefix(path, "/api/desktop/") {
		return true
	}
	return false
}

// RegisterRoutes registers commercial license API endpoints and returns the enforcement middleware.
func RegisterRoutes(api *gin.RouterGroup, dataDir string) gin.HandlerFunc {
	mgr, err := NewManager(dataDir, ServerURL, PublicKeyBase64)
	if err != nil {
		return func(c *gin.Context) {
			if isLicenseExemptPath(c.Request.URL.Path) {
				c.Next()
				return
			}
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"code": "license_misconfigured", "error": err.Error()})
		}
	}

	api.GET("/license/status", func(c *gin.Context) {
		c.JSON(http.StatusOK, mgr.Status(true))
	})
	api.POST("/license/activate", func(c *gin.Context) {
		var body struct {
			Code string `json:"code"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "请输入有效的卡密"})
			return
		}
		st, err := mgr.Activate(body.Code)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "status": st})
			return
		}
		c.JSON(http.StatusOK, st)
	})
	api.POST("/license/deactivate", func(c *gin.Context) {
		st, _ := mgr.Deactivate()
		c.JSON(http.StatusOK, st)
	})
	api.POST("/license/refresh", func(c *gin.Context) {
		mgr.mu.Lock()
		mgr.lastSync = time.Time{}
		st := mgr.statusLocked(true)
		mgr.mu.Unlock()
		c.JSON(http.StatusOK, st)
	})

	return func(c *gin.Context) {
		if isLicenseExemptPath(c.Request.URL.Path) {
			c.Next()
			return
		}
		st := mgr.Status(false)
		if !st.Licensed {
			c.AbortWithStatusJSON(http.StatusPaymentRequired, gin.H{
				"code":    "license_required",
				"reason":  st.Reason,
				"error":   st.Message,
				"wechat":  st.WeChat,
				"machine": st.MachineID,
			})
			return
		}
		c.Next()
	}
}

func computeMachineID() string {
	raw := readHardwareUUID()
	if raw == "" {
		host, _ := os.Hostname()
		raw = runtime.GOOS + ":" + runtime.GOARCH + ":" + host
	}
	sum := sha256.Sum256([]byte("cineloom-machine-v1:" + strings.TrimSpace(raw)))
	return "CLM-" + strings.ToUpper(hex.EncodeToString(sum[:12]))
}

func readHardwareUUID() string {
	switch runtime.GOOS {
	case "darwin":
		out, err := exec.Command("ioreg", "-rd1", "-c", "IOPlatformExpertDevice").Output()
		if err == nil {
			for _, line := range strings.Split(string(out), "\n") {
				if strings.Contains(line, "IOPlatformUUID") {
					if idx := strings.LastIndex(line, "\""); idx > 0 {
						trimmed := line[:idx]
						if start := strings.LastIndex(trimmed, "\""); start >= 0 {
							return strings.TrimSpace(trimmed[start+1:])
						}
					}
				}
			}
		}
	case "windows":
		out, err := exec.Command("reg", "query", `HKLM\SOFTWARE\Microsoft\Cryptography`, "/v", "MachineGuid").Output()
		if err == nil {
			for _, line := range strings.Split(string(out), "\n") {
				if strings.Contains(line, "MachineGuid") {
					fields := strings.Fields(line)
					if len(fields) >= 3 {
						return strings.TrimSpace(fields[len(fields)-1])
					}
				}
			}
		}
	default:
		for _, p := range []string{"/etc/machine-id", "/var/lib/dbus/machine-id"} {
			if raw, err := os.ReadFile(p); err == nil && strings.TrimSpace(string(raw)) != "" {
				return strings.TrimSpace(string(raw))
			}
		}
	}
	return ""
}
