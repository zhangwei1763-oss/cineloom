package agentconnect

import (
	"infinite-canvas/backend/internal/agentops"
	"os/exec"
	"testing"
)

func TestAntigravityLocalRegistration(t *testing.T) {
	if _, err := exec.LookPath("agy"); err != nil {
		t.Skip("agy not installed")
	}
	m := NewDefault(t.TempDir())
	m.Home = t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", m.Home+"/.config")
	kind := agentops.ClientKindAntigravity
	spec := Launch("/tmp/CineLoom Test/cli", m.DataDir, m.TokenPath(kind), agentops.ClientReadWrite, "test-only")
	for i := 0; i < 2; i++ {
		if err := m.Connect(kind, spec); err != nil {
			t.Fatal(err)
		}
		if !m.AntigravityRegistered(spec) {
			t.Fatal("registration missing")
		}
	}
	if err := m.RemoveConfig(kind); err != nil {
		t.Fatal(err)
	}
	if m.AntigravityRegistered(spec) {
		t.Fatal("registration remains")
	}
}
