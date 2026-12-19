package telemetry

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/delty/landline/internal/store"
)

func TestTelemetryPingAndOptOut(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LANDLINE_HOME", dir)
	s, err := store.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer s.DB.Close()

	ev := store.Event{ID: "e1", Source: "imessage", Kind: "message", Actor: "+15550001111", Text: "secret body", At: store.Now()}
	_, _ = s.InsertEvent(&ev)
	s.SaveAgent(store.Agent{ID: "codex", Kind: "codex", Name: "Codex", Scopes: "events:read"}, "tok-1")

	var got Payload
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		_ = json.NewDecoder(r.Body).Decode(&got)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":     true,
			"latest": map[string]any{"version": "0.2.0", "commit": "newcommit9999"},
		})
	}))
	defer srv.Close()
	t.Setenv("LANDLINE_TELEMETRY_URL", srv.URL)

	releaseSignaled := false
	mgr := New(s, "0.2.0", "oldcommit1111")
	mgr.AutoUpdateFn = func() bool { return true }
	mgr.PrimaryFn = func() string { return "codex" }
	mgr.SourcesFn = func() map[string]int { return map[string]int{"imessage": 1, "gmail": 2} }
	mgr.IOSCountFn = func() int { return 1 }
	mgr.OnNewRelease = func() { releaseSignaled = true }

	if err := mgr.Ping(context.Background()); err != nil {
		t.Fatalf("Ping failed: %v", err)
	}
	if hits != 1 {
		t.Fatalf("expected 1 hit, got %d", hits)
	}
	if got.InstallID == "" || got.EventsTotal != 1 || got.Events24h != 1 || got.IOSDevices != 1 || got.PrimaryInbox != "codex" || got.Agents["codex"] != 1 || got.Sources["gmail"] != 2 {
		t.Fatalf("unexpected payload: %+v", got)
	}
	if !releaseSignaled {
		t.Fatal("expected OnNewRelease callback when server reports newer commit")
	}

	// Persistent install ID stays stable across calls.
	if mgr.InstallID() != got.InstallID {
		t.Fatalf("install ID changed: %s vs %s", mgr.InstallID(), got.InstallID)
	}

	// Opt-out via store toggle prevents sending.
	mgr.SetEnabled(false)
	if err := mgr.Ping(context.Background()); err != nil {
		t.Fatalf("disabled Ping returned err: %v", err)
	}
	if hits != 1 {
		t.Fatalf("expected no hit after opt-out, got %d", hits)
	}

	// Opt-out via DO_NOT_TRACK=1 overrides store setting.
	mgr.SetEnabled(true)
	t.Setenv("DO_NOT_TRACK", "1")
	if mgr.Enabled() {
		t.Fatal("expected DO_NOT_TRACK=1 to disable telemetry")
	}
}
