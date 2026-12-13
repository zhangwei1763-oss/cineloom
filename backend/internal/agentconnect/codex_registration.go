package agentconnect

import (
	"github.com/pelletier/go-toml/v2"
	"os"
	"os/exec"
	"path/filepath"
)

// CodexRegistrationOK checks the desktop-managed entry without starting a
// subprocess or reading the credential file. It is not a live MCP handshake.
func (m *Manager) CodexRegistrationOK(clientID, tokenFile string) bool {
	root := filepath.Join(m.Home, ".codex")
	if custom := os.Getenv("CODEX_HOME"); custom != "" {
		root = custom
	}
	data, err := os.ReadFile(filepath.Join(root, "config.toml"))
	if err != nil {
		return false
	}
	var cfg struct {
		Servers map[string]struct {
			Enabled *bool             `toml:"enabled"`
			Command string            `toml:"command"`
			Args    []string          `toml:"args"`
			Env     map[string]string `toml:"env"`
		} `toml:"mcp_servers"`
	}
	if toml.Unmarshal(data, &cfg) != nil {
		return false
	}
	s, ok := cfg.Servers[ServerName]
	if !ok || (s.Enabled != nil && !*s.Enabled) || len(s.Args) < 2 || s.Args[0] != "mcp" || s.Args[1] != "serve" {
		return false
	}
	if _, err := exec.LookPath(s.Command); err != nil {
		return false
	}
	return s.Env["CINELOOM_CLIENT_ID"] == clientID && s.Env["CINELOOM_CLIENT_TOKEN_FILE"] == tokenFile && s.Env["CINELOOM_DATA_DIR"] == m.DataDir
}
