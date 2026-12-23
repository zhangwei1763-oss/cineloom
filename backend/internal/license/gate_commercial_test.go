//go:build commercial

package license

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCommercialLicenseLifecycle(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sign := func(p Payload) string {
		raw, _ := json.Marshal(p)
		sig := ed25519.Sign(priv, raw)
		return base64.RawURLEncoding.EncodeToString(raw) + "." + base64.RawURLEncoding.EncodeToString(sig)
	}

	now := time.Unix(1_750_000_000, 0)
	var activeTok string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/activate":
			var req map[string]string
			_ = json.NewDecoder(r.Body).Decode(&req)
			p := Payload{
				Code:         req["code"],
				Plan:         "month",
				DurationDays: 30,
				MachineID:    req["machine_id"],
				IssuedAt:     now.Unix(),
				ExpiresAt:    now.Add(30 * 24 * time.Hour).Unix(),
				RefreshAfter: now.Add(6 * time.Hour).Unix(),
				GraceUntil:   now.Add(72 * time.Hour).Unix(),
				ServerTime:   now.Unix(),
			}
			activeTok = sign(p)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "token": activeTok, "payload": p})
		case "/api/v1/deactivate":
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	mgr, err := NewManager(t.TempDir(), srv.URL, base64.StdEncoding.EncodeToString(pub))
	if err != nil {
		t.Fatal(err)
	}
	mgr.nowFn = func() time.Time { return now }

	// Unactivated initially
	if st := mgr.Status(false); st.Licensed || !st.Required || st.WeChat != "" || st.PurchaseURL != "" {
		t.Fatalf("unexpected initial status: %+v", st)
	}

	// Activate
	st, err := mgr.Activate("CL-TEST-1234-5678")
	if err != nil || !st.Licensed || st.RemainingDays != 30 {
		t.Fatalf("activate failed: err=%v status=%+v", err, st)
	}

	// Clock rollback detection
	mgr.nowFn = func() time.Time { return now.Add(-2 * time.Hour) }
	if rolled := mgr.Status(false); rolled.Licensed || rolled.Reason != "clock_rollback" {
		t.Fatalf("expected clock_rollback, got %+v", rolled)
	}

	// Deactivate
	mgr.nowFn = func() time.Time { return now }
	if cleared, _ := mgr.Deactivate(); cleared.Licensed {
		t.Fatalf("expected unlicensed after deactivate: %+v", cleared)
	}
}
