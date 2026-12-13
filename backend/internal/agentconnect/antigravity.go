package agentconnect

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
)

func (m *Manager) AntigravityRegistered(spec LaunchSpec) bool {
	data, err := os.ReadFile(filepath.Join(m.Home, ".gemini", "config", "mcp_config.json"))
	if err != nil {
		return false
	}
	var config struct {
		Servers map[string]struct {
			Command  string
			Args     []string
			Env      map[string]string
			Disabled bool
		} `json:"mcpServers"`
	}
	if json.Unmarshal(data, &config) != nil {
		return false
	}
	entry, ok := config.Servers[ServerName]
	if !ok || entry.Disabled || entry.Command != spec.Command || !slices.Equal(entry.Args, spec.Args) {
		return false
	}
	for _, kv := range spec.Env {
		if entry.Env[kv.Key] != kv.Value {
			return false
		}
	}
	return true
}
