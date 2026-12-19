package api

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/delty/landline/internal/core"
	"github.com/delty/landline/internal/store"
)

func TestVoiceShareMultipartPhotoLinkAndNote(t *testing.T) {
	home := t.TempDir()
	t.Setenv("LANDLINE_HOME", home)
	s, err := store.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer s.DB.Close()

	// Add a connected inbox agent so share dispatches into it.
	s.SaveAgent(store.Agent{ID: "antigravity", Name: "Antigravity", Kind: "antigravity", Scopes: "events:read"}, "test-agent-token")

	srv := &Server{S: s, P: &core.Pipeline{S: s}, Admin: "test-admin-secret-token-0123456789"}
	h := srv.Handler()

	// Build a multipart share request with a photo (with traversal filename), a link, and a note.
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("note", "Check this receipt and link")
	_ = mw.WriteField("title", "Example Page")
	_ = mw.WriteField("url", "https://example.com/article")
	_ = mw.WriteField("sync", "1")
	fw, err := mw.CreateFormFile("files", "../../IMG 001.png")
	if err != nil {
		t.Fatal(err)
	}
	// Minimal PNG header bytes so DetectContentType identifies image/png.
	pngHeader := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0}
	_, _ = fw.Write(pngHeader)
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:47600/v1/voice/share", &body)
	req.RemoteAddr = "127.0.0.1:54321"
	req.Header.Set("Authorization", "Bearer "+srv.Admin)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != 200 {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		OK       bool               `json:"ok"`
		Files    []sharedFileRecord `json:"files"`
		URLs     []string           `json:"urls"`
		Dispatch struct {
			ID         string `json:"id"`
			Status     string `json:"status"`
			Transcript string `json:"transcript"`
		} `json:"dispatch"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !resp.OK || len(resp.Files) != 1 || len(resp.URLs) != 1 {
		t.Fatalf("unexpected response: %+v", resp)
	}
	f := resp.Files[0]
	if f.Kind != "photo" {
		t.Fatalf("expected photo kind, got %q", f.Kind)
	}
	if strings.Contains(f.Path, "..") || !strings.HasPrefix(f.Path, filepath.Join(home, "shared")) {
		t.Fatalf("unsafe saved path: %q", f.Path)
	}
	savedBytes, err := os.ReadFile(f.Path)
	if err != nil || !bytes.Equal(savedBytes, pngHeader) {
		t.Fatalf("saved file mismatch: err=%v len=%d", err, len(savedBytes))
	}
	if !strings.Contains(resp.Dispatch.Transcript, "Check this receipt and link") ||
		!strings.Contains(resp.Dispatch.Transcript, "https://example.com/article") ||
		!strings.Contains(resp.Dispatch.Transcript, f.Path) {
		t.Fatalf("dispatch prompt missing expected details:\n%s", resp.Dispatch.Transcript)
	}
}
