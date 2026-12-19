package localservices

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// appendDetectedProxyEnv preserves explicit proxy env vars, and on macOS/Windows GUI launches
// falls back to the active system HTTP/HTTPS proxy (macOS `scutil --proxy` or Windows WinINET
// registry) so managed Muse2API Python requests and headless Chromium share the exact same
// local proxy (e.g. Clash/Mihomo on 127.0.0.1:7897) when CineLoom starts outside a shell.
func appendDetectedProxyEnv(env []string) []string {
	if hasAnyEnv(env, "HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy") {
		return env
	}
	proxyURL := detectSystemHTTPProxy()
	if proxyURL == "" {
		return env
	}
	out := append(env,
		"HTTP_PROXY="+proxyURL,
		"HTTPS_PROXY="+proxyURL,
		"http_proxy="+proxyURL,
		"https_proxy="+proxyURL,
	)
	if !hasAnyEnv(env, "NO_PROXY", "no_proxy") {
		out = append(out, "NO_PROXY=127.0.0.1,localhost,::1", "no_proxy=127.0.0.1,localhost,::1")
	}
	return out
}

func hasAnyEnv(env []string, keys ...string) bool {
	for _, entry := range env {
		k, v, ok := strings.Cut(entry, "=")
		if !ok || strings.TrimSpace(v) == "" {
			continue
		}
		for _, target := range keys {
			if k == target {
				return true
			}
		}
	}
	return false
}

func detectSystemHTTPProxy() string {
	if runtime.GOOS == "windows" {
		return detectWindowsSystemProxy()
	}
	if runtime.GOOS != "darwin" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "scutil", "--proxy").Output()
	if err != nil {
		return ""
	}
	return parseMacScutilProxy(string(out))
}

// parseWindowsProxyServer normalizes Windows WinINET ProxyServer registry values:
// - "127.0.0.1:7897" or "http://127.0.0.1:7897"
// - "http=127.0.0.1:7890;https=127.0.0.1:7891;socks=127.0.0.1:7892"
func parseWindowsProxyServer(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "=") {
		return normalizeWindowsProxyEndpoint(raw, "http")
	}
	byScheme := map[string]string{}
	for _, part := range strings.Split(raw, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		scheme := strings.ToLower(strings.TrimSpace(k))
		addr := strings.TrimSpace(v)
		if scheme != "" && addr != "" {
			byScheme[scheme] = addr
		}
	}
	for _, scheme := range []string{"https", "http"} {
		if addr, ok := byScheme[scheme]; ok {
			if u := normalizeWindowsProxyEndpoint(addr, "http"); u != "" {
				return u
			}
		}
	}
	if addr, ok := byScheme["socks"]; ok {
		if u := normalizeWindowsProxyEndpoint(addr, "socks5"); u != "" {
			return u
		}
	}
	return ""
}

func normalizeWindowsProxyEndpoint(addr, defaultScheme string) string {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return ""
	}
	if strings.Contains(addr, "://") {
		return strings.TrimRight(addr, "/")
	}
	host, portStr, ok := strings.Cut(addr, ":")
	if !ok {
		return ""
	}
	host = strings.TrimSpace(host)
	port, err := strconv.Atoi(strings.TrimSpace(portStr))
	if host == "" || err != nil || port <= 0 || port > 65535 {
		return ""
	}
	return fmt.Sprintf("%s://%s:%d", defaultScheme, host, port)
}

func parseMacScutilProxy(raw string) string {
	fields := map[string]string{}
	for _, line := range strings.Split(raw, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key := strings.TrimSpace(k)
		val := strings.TrimSpace(v)
		if key != "" && val != "" {
			fields[key] = val
		}
	}
	if fields["HTTPSEnable"] == "1" {
		if u := formatHTTPProxy(fields["HTTPSProxy"], fields["HTTPSPort"]); u != "" {
			return u
		}
	}
	if fields["HTTPEnable"] == "1" {
		if u := formatHTTPProxy(fields["HTTPProxy"], fields["HTTPPort"]); u != "" {
			return u
		}
	}
	return ""
}

func formatHTTPProxy(host, portStr string) string {
	host = strings.TrimSpace(host)
	port, err := strconv.Atoi(strings.TrimSpace(portStr))
	if host == "" || err != nil || port <= 0 || port > 65535 {
		return ""
	}
	if strings.Contains(host, "://") {
		return strings.TrimRight(host, "/")
	}
	return fmt.Sprintf("http://%s:%d", host, port)
}
