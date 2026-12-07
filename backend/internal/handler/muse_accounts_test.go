package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"
	"infinite-canvas/backend/internal/localservices"
)

func TestMuseDesktopAccounts(t *testing.T) {
	t.Setenv("MUSE2API_KEY", "")
	var calls atomic.Int32
	admin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer fake-local-key" {
			t.Error("incorrect admin authorization")
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /admin/accounts":
			fmt.Fprint(w, `{"accounts":[{"id":"acc1","label":"Studio","ok":true,"enabled":true,"cookies":{"private":"never-return"},"quota":{"found":true,"weekly_used_pct":20}}]}`)
		case "POST /admin/accounts":
			var input map[string]string
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input["label"] != "Studio" || input["cookie_header"] != "fake-credential" {
				t.Error("incorrect import payload")
			}
			fmt.Fprint(w, `{"count":1,"added":[{"cookies":"never-return"}]}`)
		case "POST /admin/accounts/acc1/test":
			fmt.Fprint(w, `{"ok":false,"message":"never-return"}`)
		case "DELETE /admin/accounts/acc1":
			fmt.Fprint(w, `{"deleted":true}`)
		case "POST /admin/accounts/keepalive":
			fmt.Fprint(w, `{"status":"busy"}`)
		default:
			t.Errorf("unexpected admin route %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer admin.Close()
	address, _ := url.Parse(admin.URL)
	port, _ := strconv.Atoi(address.Port())
	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, "data"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "data", "apikey.txt"), []byte("fake-local-key\n"), 0600); err != nil {
		t.Fatal(err)
	}
	mgr := localservices.New(localservices.Options{DataDir: t.TempDir()})
	if _, err := mgr.UpdateConfig(localservices.ConfigPatch{Muse: &localservices.ServiceConfigPatch{ServiceDir: &home, Port: &port}}); err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	group := router.Group("/api", RuntimeDependenciesMiddleware(RuntimeDependencies{DesktopTrust: func(r *http.Request) bool { return r.Header.Get("X-Test-Trusted") == "yes" }}))
	RegisterLocalServicesRoutes(group, stubLocalOwners{}, mgr)
	request := func(method, path, body string, trusted bool, status int, expected string) {
		r := httptest.NewRequest(method, "http://127.0.0.1/api/local-services/muse2api"+path, strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:12345"
		if trusted {
			r.Header.Set("X-Test-Trusted", "yes")
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, r)
		if rec.Code != status || !strings.Contains(rec.Body.String(), expected) || strings.Contains(rec.Body.String(), "never-return") || strings.Contains(rec.Body.String(), "fake-local-key") {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
		}
	}
	request("GET", "/accounts", "", false, 403, "")
	request("POST", "/accounts", `{}`, false, 403, "")
	request("POST", "/popup-login", `{}`, false, 403, "")
	request("POST", "/popup-login/cancel", `{}`, false, 403, "")
	if calls.Load() != 0 {
		t.Fatal("untrusted request reached admin upstream")
	}
	request("GET", "/accounts", "", true, 200, `"label":"Studio"`)
	request("POST", "/accounts", `{"label":"Studio","credential":"fake-credential"}`, true, 200, `"count":1`)
	request("POST", "/accounts/acc1/test", "", true, 200, `"ok":false`)
	request("DELETE", "/accounts/acc1", "", true, 200, "")
	request("POST", "/keepalive", "", true, 200, `"status":"busy"`)
	request("GET", "/popup-login", "", true, 200, `"status":"idle"`)
	if calls.Load() != 5 {
		t.Fatal("missing admin requests")
	}
}
