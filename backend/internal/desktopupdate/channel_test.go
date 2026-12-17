package desktopupdate

import (
	"strings"
	"testing"
)

func TestChannelSeparation(t *testing.T) {
	for _, p := range [][2]string{{"v1.2.0", "v1.3.0-beta.2"}, {"v1.3.0-beta.2", "v1.3.0"}} {
		if _, err := compareStable(p[0], p[1]); err == nil {
			t.Fatal(p)
		}
	}
	if c, err := compareStable("v1.3.0-beta.2", "v1.3.0-beta.10"); err != nil || c >= 0 {
		t.Fatal(c, err)
	}
	p := testPayload("v1.3.0-beta.1", "darwin-arm64", "https://example.com/a.zip", strings.Repeat("ab", 32), 12, "")
	p.Channel = "beta"
	if err := validatePayload(p); err != nil {
		t.Fatal(err)
	}
	if UpdateTag("darwin-arm64", p.Version) != "updates-beta-darwin-arm64" {
		t.Fatal("wrong feed")
	}
}
