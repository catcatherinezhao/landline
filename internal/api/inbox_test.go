package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/delty/landline/internal/core"
	"github.com/delty/landline/internal/store"
)

func TestPrimaryInboxAPIAndSingleWakeRouting(t *testing.T) {
	t.Setenv("LANDLINE_HOME", t.TempDir())
	t.Setenv("LANDLINE_KEYCHAIN", "landline-test-"+t.Name())

	st, err := store.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer st.DB.Close()

	p := core.NewPipeline(st)
	adminTok := "adm_test_inbox_tok"
	srv := &Server{
		S:     st,
		P:     p,
		Admin: adminTok,
		Addr:  "127.0.0.1:47699",
	}
	h := srv.Handler()

	// Save three agents with full ReadScopes.
	for _, ag := range []store.Agent{
		{ID: "codex", Kind: "codex", Name: "ChatGPT (Codex)", Scopes: core.ReadScopes, Config: map[string]string{}},
		{ID: "claude-code", Kind: "claude-code", Name: "Claude (Code)", Scopes: core.ReadScopes, Config: map[string]string{}},
		{ID: "antigravity", Kind: "antigravity", Name: "Antigravity", Scopes: core.ReadScopes, Config: map[string]string{}},
	} {
		st.SaveAgent(ag, store.Hash("tok-"+ag.ID))
	}

	reqJSON := func(method, path string, body any) *httptest.ResponseRecorder {
		var rbody *bytes.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rbody = bytes.NewReader(b)
		} else {
			rbody = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, "http://127.0.0.1:47699"+path, rbody)
		req.RemoteAddr = "127.0.0.1:54321"
		req.Header.Set("Authorization", "Bearer "+adminTok)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr
	}

	// 1. Default GET /v1/inbox resolves to recommended primary (antigravity).
	rr := reqJSON("GET", "/v1/inbox", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /v1/inbox status=%d body=%s", rr.Code, rr.Body.String())
	}
	var res map[string]any
	json.Unmarshal(rr.Body.Bytes(), &res)
	if res["inbox_agent"] != "antigravity" || res["explicit"] != false {
		t.Fatalf("GET /v1/inbox = %+v, want antigravity (auto)", res)
	}

	// 2. Switch Primary Inbox to claude-code via POST /v1/inbox.
	rr = reqJSON("POST", "/v1/inbox", map[string]string{"agent_id": "claude-code"})
	if rr.Code != http.StatusOK {
		t.Fatalf("POST /v1/inbox status=%d body=%s", rr.Code, rr.Body.String())
	}
	res = nil
	json.Unmarshal(rr.Body.Bytes(), &res)
	if res["inbox_agent"] != "claude-code" || res["explicit"] != true {
		t.Fatalf("POST /v1/inbox = %+v, want claude-code (explicit)", res)
	}

	// 3. Voice inbox resolution shares the exact same Primary Inbox.
	if vag := srv.resolveVoiceInboxAgent(""); vag == nil || vag.ID != "claude-code" {
		t.Fatalf("resolveVoiceInboxAgent = %+v, want claude-code", vag)
	}

	// 4. Incoming event wakes ONLY claude-code, NOT antigravity or codex.
	ev := &store.Event{Source: "imessage", Kind: "message", Actor: "+15550199", Text: "single inbox check"}
	if _, err := p.Publish(ev); err != nil {
		t.Fatal(err)
	}
	if len(st.BatchesWithEvent("claude-code", ev.Seq)) != 1 {
		t.Fatalf("expected 1 wake batch for claude-code")
	}
	if len(st.BatchesWithEvent("antigravity", ev.Seq)) != 0 || len(st.BatchesWithEvent("codex", ev.Seq)) != 0 {
		t.Fatalf("non-inbox agents must not receive incoming wake batches")
	}

	// 5. Non-inbox agent (codex) can still read the saved event on demand via REST/MCP.
	codexReq := httptest.NewRequest("GET", "http://127.0.0.1:47699/v1/events", nil)
	codexReq.RemoteAddr = "127.0.0.1:54321"
	codexReq.Header.Set("Authorization", "Bearer tok-codex")
	codexRR := httptest.NewRecorder()
	h.ServeHTTP(codexRR, codexReq)
	if codexRR.Code != http.StatusOK || !bytes.Contains(codexRR.Body.Bytes(), []byte("single inbox check")) {
		t.Fatalf("non-inbox agent read failed: status=%d body=%s", codexRR.Code, codexRR.Body.String())
	}

	// 6. GET /v1/agents exposes inbox_agent + per-agent is_inbox flag cleanly.
	rr = reqJSON("GET", "/v1/agents", nil)
	var agList struct {
		InboxAgent string           `json:"inbox_agent"`
		Agents     []map[string]any `json:"agents"`
	}
	json.Unmarshal(rr.Body.Bytes(), &agList)
	if agList.InboxAgent != "claude-code" {
		t.Fatalf("GET /v1/agents inbox_agent = %q, want claude-code", agList.InboxAgent)
	}
	inboxCount := 0
	for _, a := range agList.Agents {
		if a["is_inbox"] == true {
			inboxCount++
			if a["id"] != "claude-code" {
				t.Fatalf("unexpected is_inbox agent: %+v", a)
			}
		}
	}
	if inboxCount != 1 {
		t.Fatalf("want exactly 1 is_inbox agent, got %d", inboxCount)
	}
}
