package agentconnect

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestCodexRegistration(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CODEX_HOME", root)
	m := Manager{Home: root, DataDir: "data"}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if m.CodexRegistrationOK("id", "file") {
		t.Fatal("missing config")
	}
	for _, tc := range []struct {
		enabled, command string
		want             bool
	}{{"", exe, true}, {"enabled=true", exe, true}, {"enabled=false", exe, false}, {"", filepath.Join(root, "missing"), false}} {
		content := fmt.Sprintf(`[mcp_servers.cineloom]
%s
command=%q
args=["mcp","serve"]
[mcp_servers.cineloom.env]
CINELOOM_CLIENT_ID="id"
CINELOOM_CLIENT_TOKEN_FILE="file"
CINELOOM_DATA_DIR="data"
`, tc.enabled, tc.command)
		if err := os.WriteFile(filepath.Join(root, "config.toml"), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		if m.CodexRegistrationOK("id", "file") != tc.want || m.CodexRegistrationOK("other", "file") {
			t.Errorf("unexpected registration status: %+v", tc)
		}
	}
}
