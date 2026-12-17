package api

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestNotifyDeepLinkResolutionAndHeaders(t *testing.T) {
	e := start(t)

	var mu sync.Mutex
	var lastClick, lastActions, lastTitle string
	ntfySink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		lastClick = r.Header.Get("Click")
		lastActions = r.Header.Get("Actions")
		lastTitle = r.Header.Get("Title")
		mu.Unlock()
		w.WriteHeader(200)
	}))
	defer ntfySink.Close()

	// Configure ntfy sink (disable macOS osascript during test).
	code, _, _ := e.do("POST", "/v1/notify", e.s.Admin, map[string]any{
		"ntfy_url": ntfySink.URL + "/test-topic",
		"macos":    false,
	})
	if code != 200 {
		t.Fatalf("POST /v1/notify config failed: %d", code)
	}

	tok := e.agent("antigravity", "events:read")
	cases := []struct {
		name     string
		args     map[string]any
		wantLink string
	}{
		{
			name:     "antigravity thread fallback",
			args:     map[string]any{"title": "AGY alert", "message": "Need decision", "harness": "antigravity", "thread_id": "2d1eacc9-9e77-4ddc-82ef-6c896c868a0b"},
			wantLink: "http://" + e.s.Addr + "/open/thread?harness=antigravity&thread_id=2d1eacc9-9e77-4ddc-82ef-6c896c868a0b",
		},
		{
			name:     "antigravity with case_id",
			args:     map[string]any{"title": "AGY case", "message": "Need approval", "harness": "antigravity", "thread_id": "2d1eacc9-9e77-4ddc-82ef-6c896c868a0b", "case_id": "L-6"},
			wantLink: "http://" + e.s.Addr + "/#lifeline/L-6",
		},
		{
			name:     "codex",
			args:     map[string]any{"title": "Codex alert", "message": "Need decision", "harness": "codex", "thread_id": "019d8000-1111-2222-3333-444455556666"},
			wantLink: "codex://threads/019d8000-1111-2222-3333-444455556666?hostId=local",
		},
		{
			name:     "claude-code",
			args:     map[string]any{"title": "Claude alert", "message": "Need decision", "harness": "claude-code", "thread_id": "4d22833e-7d6f-421f-9c53-c4e1da3969c1"},
			wantLink: "claude://code/continue?session=4d22833e-7d6f-421f-9c53-c4e1da3969c1",
		},
		{
			name:     "case_id fallback",
			args:     map[string]any{"title": "Case alert", "message": "Case waiting", "case_id": "L-6"},
			wantLink: "http://" + e.s.Addr + "/#lifeline/L-6",
		},
		{
			name:     "explicit click_url wins",
			args:     map[string]any{"title": "Explicit", "message": "Open explicit", "harness": "codex", "thread_id": "ignored", "click_url": "https://example.com/custom"},
			wantLink: "https://example.com/custom",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mu.Lock()
			lastClick, lastActions, lastTitle = "", "", ""
			mu.Unlock()
			code, resp, _ := e.do("POST", "/v1/tools/notify_user", tok, tc.args, "X-Landline-Inbox", "1")
			if code != 200 || resp["ok"] != true {
				t.Fatalf("notify_user failed: code=%d resp=%v", code, resp)
			}
			if resp["click_url"] != tc.wantLink {
				t.Fatalf("resp click_url=%v, want %s", resp["click_url"], tc.wantLink)
			}
			mu.Lock()
			gotClick, gotActions, gotTitle := lastClick, lastActions, lastTitle
			mu.Unlock()
			if gotClick != tc.wantLink {
				t.Fatalf("Click header=%q, want %q", gotClick, tc.wantLink)
			}
			wantActions := "view, Open thread, " + tc.wantLink
			if tc.args["harness"] == "antigravity" && tc.wantLink != "antigravity://open" {
				wantActions += "; view, Open Antigravity, antigravity://open"
			}
			if gotActions != wantActions {
				t.Fatalf("Actions header=%q, want %q", gotActions, wantActions)
			}
			if gotTitle == "" {
				t.Fatalf("expected non-empty Title header")
			}
		})
	}

	// Also verify POST /v1/notify admin alert endpoint with harness+thread_id.
	code, adminResp, _ := e.do("POST", "/v1/notify", e.s.Admin, map[string]any{
		"title":     "Admin alert",
		"message":   "Check thread",
		"harness":   "antigravity",
		"thread_id": "abc-123",
	})
	wantAdmin := "http://" + e.s.Addr + "/open/thread?harness=antigravity&thread_id=abc-123"
	if code != 200 || adminResp["click_url"] != wantAdmin {
		t.Fatalf("admin POST /v1/notify failed: code=%d resp=%v", code, adminResp)
	}
}
