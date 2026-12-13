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

// appendDetectedProxyEnv preserves explicit proxy env vars, and on macOS GUI launches
// falls back to the active system HTTP/HTTPS proxy from `scutil --proxy` so managed
// Muse2API Python requests and headless Chromium do not silently lose local proxies
// (e.g. Clash/Mihomo on 127.0.0.1:7897) when CineLoom.app starts outside a shell.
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
