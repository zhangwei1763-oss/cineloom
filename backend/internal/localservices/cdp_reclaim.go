package localservices

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

// tryCloseHeadlessCDP gracefully closes an orphaned HeadlessChrome instance
// listening on 127.0.0.1:<port> via CDP Browser.close so the original CDP port
// can be cleanly reclaimed instead of leaking old browser processes across restarts.
// Non-headless browsers and unrelated services are never touched.
func tryCloseHeadlessCDP(ctx context.Context, port int) bool {
	if port <= 0 {
		return false
	}
	client := &http.Client{
		Timeout:   800 * time.Millisecond,
		Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/json/version", port), nil)
	if err != nil {
		return false
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	var info struct {
		Browser              string `json:"Browser"`
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	decErr := json.NewDecoder(resp.Body).Decode(&info)
	_ = resp.Body.Close()
	if decErr != nil || !strings.Contains(strings.ToLower(info.Browser), "headless") || strings.TrimSpace(info.WebSocketDebuggerURL) == "" {
		return false
	}

	dialer := websocket.Dialer{
		Proxy:            nil,
		HandshakeTimeout: 2 * time.Second,
	}
	conn, _, err := dialer.DialContext(ctx, info.WebSocketDebuggerURL, nil)
	if err != nil {
		return false
	}
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"id":1,"method":"Browser.close"}`))
	_ = conn.Close()

	deadline := time.Now().Add(2500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if !tcpPortInUse(port) {
			return true
		}
		time.Sleep(150 * time.Millisecond)
	}
	return !tcpPortInUse(port)
}
