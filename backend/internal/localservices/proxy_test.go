package localservices

import (
	"strings"
	"testing"
)

func TestParseMacScutilProxy(t *testing.T) {
	sample := `<dictionary> {
  HTTPEnable : 1
  HTTPPort : 7897
  HTTPProxy : 127.0.0.1
  HTTPSEnable : 1
  HTTPSPort : 7897
  HTTPSProxy : 127.0.0.1
}`
	if got := parseMacScutilProxy(sample); got != "http://127.0.0.1:7897" {
		t.Fatalf("parseMacScutilProxy = %q, want http://127.0.0.1:7897", got)
	}

	disabled := `<dictionary> {
  HTTPEnable : 0
  HTTPPort : 7897
  HTTPProxy : 127.0.0.1
  HTTPSEnable : 0
}`
	if got := parseMacScutilProxy(disabled); got != "" {
		t.Fatalf("disabled proxy should return empty, got %q", got)
	}
}

func TestAppendDetectedProxyEnvRespectsExplicitProxy(t *testing.T) {
	base := []string{"PATH=/usr/bin", "HTTPS_PROXY=http://127.0.0.1:9999"}
	got := appendDetectedProxyEnv(base)
	if len(got) != len(base) {
		t.Fatalf("explicit proxy must not be overwritten: %v", got)
	}
	for _, entry := range got {
		if strings.HasPrefix(entry, "HTTPS_PROXY=") && entry != "HTTPS_PROXY=http://127.0.0.1:9999" {
			t.Fatalf("unexpected HTTPS_PROXY: %q", entry)
		}
	}
}

func TestParseWindowsProxyServer(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"127.0.0.1:7897", "http://127.0.0.1:7897"},
		{"http://127.0.0.1:7897/", "http://127.0.0.1:7897"},
		{"http=127.0.0.1:7890;https=127.0.0.1:7891;socks=127.0.0.1:7892", "http://127.0.0.1:7891"},
		{"http=127.0.0.1:7890", "http://127.0.0.1:7890"},
		{"socks=127.0.0.1:10808", "socks5://127.0.0.1:10808"},
		{"", ""},
		{"invalid", ""},
	}
	for _, tc := range cases {
		if got := parseWindowsProxyServer(tc.in); got != tc.want {
			t.Errorf("parseWindowsProxyServer(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
