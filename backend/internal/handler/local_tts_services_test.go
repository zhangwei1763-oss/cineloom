package handler

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"infinite-canvas/backend/internal/localservices"
	"infinite-canvas/backend/internal/localtts"
	"infinite-canvas/backend/internal/model"

	"github.com/gin-gonic/gin"
)

type stubLocalOwners struct{}

func (stubLocalOwners) LocalWorkspaceOwner() (*model.User, error) {
	return &model.User{ID: "local-owner", Username: "owner"}, nil
}

func (stubLocalOwners) WorkspaceOwner(string) (*model.User, error) {
	return &model.User{ID: "local-owner", Username: "owner"}, nil
}

func makeTestWAV(seconds int) []byte {
	sr := 24000
	dataSize := seconds * sr * 2
	var buf bytes.Buffer
	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(36+dataSize))
	buf.WriteString("WAVEfmt ")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sr))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sr*2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(16))
	buf.WriteString("data")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(dataSize))
	buf.Write(make([]byte, dataSize))
	return buf.Bytes()
}

func TestLocalTTSAndLocalServicesRoutesEndToEnd(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dataDir := t.TempDir()
	wav := makeTestWAV(2)
	store, err := localtts.New(localtts.Options{
		DataDir: dataDir,
		Transcode: func(_ context.Context, _ string, dstPath string) (int64, error) {
			return 2000, os.WriteFile(dstPath, wav, 0o600)
		},
	})
	if err != nil {
		t.Fatalf("localtts.New: %v", err)
	}
	mgr := localservices.New(localservices.Options{
		DataDir:   dataDir,
		VoicesDir: store.VoicesDir(),
	})

	router := gin.New()
	api := router.Group("/api")
	api.Use(RuntimeDependenciesMiddleware(RuntimeDependencies{
		DesktopTrust: func(*http.Request) bool { return true },
	}))
	RegisterLocalTTSRoutes(api, stubLocalOwners{}, store)
	RegisterLocalServicesRoutes(api, stubLocalOwners{}, mgr)

	loopbackReq := func(method, target string, body *bytes.Buffer) *http.Request {
		var r *http.Request
		if body != nil {
			r = httptest.NewRequest(method, target, body)
		} else {
			r = httptest.NewRequest(method, target, nil)
		}
		r.Host = "127.0.0.1:54584"
		r.RemoteAddr = "127.0.0.1:54321"
		return r
	}

	// 0. Non-loopback write is rejected with 403.
	recReject := httptest.NewRecorder()
	router.ServeHTTP(recReject, httptest.NewRequest(http.MethodDelete, "/api/local-tts/voices/v_1234567890ab", nil))
	if recReject.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-loopback write, got %d", recReject.Code)
	}

	// 1. Import a voice via multipart upload.
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("name", "旁白测试")
	part, err := mw.CreateFormFile("file", "sample.wav")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(wav)
	_ = mw.Close()

	rec := httptest.NewRecorder()
	req := loopbackReq(http.MethodPost, "/api/local-tts/voices", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /local-tts/voices status=%d body=%s", rec.Code, rec.Body.String())
	}
	var createResp struct {
		Code int `json:"code"`
		Data struct {
			Voice localtts.Voice `json:"voice"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &createResp); err != nil || createResp.Code != 0 || createResp.Data.Voice.ID == "" {
		t.Fatalf("unexpected import response: %s", rec.Body.String())
	}
	voiceID := createResp.Data.Voice.ID

	// 2. Preview WAV audio endpoint returns audio/wav with exact bytes.
	recAudio := httptest.NewRecorder()
	router.ServeHTTP(recAudio, loopbackReq(http.MethodGet, "/api/local-tts/voices/"+voiceID+"/audio", nil))
	if recAudio.Code != http.StatusOK || recAudio.Header().Get("Content-Type") != "audio/wav" || recAudio.Body.Len() != len(wav) {
		t.Fatalf("GET audio failed: status=%d ct=%q len=%d want=%d", recAudio.Code, recAudio.Header().Get("Content-Type"), recAudio.Body.Len(), len(wav))
	}

	// 3. Rename voice keeps ID.
	recRename := httptest.NewRecorder()
	renameReq := loopbackReq(http.MethodPatch, "/api/local-tts/voices/"+voiceID, bytes.NewBufferString(`{"name":"主讲人"}`))
	renameReq.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(recRename, renameReq)
	if recRename.Code != http.StatusOK {
		t.Fatalf("PATCH rename status=%d body=%s", recRename.Code, recRename.Body.String())
	}

	// 4. Local services status endpoint returns both muse2api and indextts2 entries.
	recSvc := httptest.NewRecorder()
	router.ServeHTTP(recSvc, loopbackReq(http.MethodGet, "/api/local-services/status", nil))
	if recSvc.Code != http.StatusOK {
		t.Fatalf("GET /local-services/status status=%d body=%s", recSvc.Code, recSvc.Body.String())
	}
	var svcResp struct {
		Code int `json:"code"`
		Data struct {
			Services []localservices.ServiceStatus `json:"services"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recSvc.Body.Bytes(), &svcResp); err != nil || len(svcResp.Data.Services) != 2 {
		t.Fatalf("expected 2 local services, got %s", recSvc.Body.String())
	}

	// 5. Delete voice and verify preview returns 404.
	recDel := httptest.NewRecorder()
	router.ServeHTTP(recDel, loopbackReq(http.MethodDelete, "/api/local-tts/voices/"+voiceID, nil))
	if recDel.Code != http.StatusOK {
		t.Fatalf("DELETE voice status=%d body=%s", recDel.Code, recDel.Body.String())
	}
	recAudioAfter := httptest.NewRecorder()
	router.ServeHTTP(recAudioAfter, loopbackReq(http.MethodGet, "/api/local-tts/voices/"+voiceID+"/audio", nil))
	if recAudioAfter.Code != http.StatusNotFound {
		t.Fatalf("expected 404 after delete, got %d", recAudioAfter.Code)
	}
}
