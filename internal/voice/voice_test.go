package voice

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/delty/landline/internal/store"
	"github.com/delty/landline/internal/threads"
)

func TestVocabSelfLearningLoopAndReset(t *testing.T) {
	t.Setenv("LANDLINE_HOME", t.TempDir())
	st, err := store.Open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.DB.Close() })

	mgr := NewManager(st)
	// Add one manual term.
	manual, created := mgr.AddTerm("Landline", "product", "manual")
	if !created || manual.ID == "" {
		t.Fatalf("AddTerm manual failed: %+v", manual)
	}

	// Simulate user editing a misheard transcript -> self-learning extracts heard->intended + new vocab term.
	corrs, terms := mgr.LearnFromDiff(
		"Route to the cube control thread and ask post gress to run tail scale",
		"Route to the kubectl thread and ask Postgres to run Tailscale",
		"user_edit",
	)
	if len(corrs) < 2 {
		t.Fatalf("expected at least 2 learned corrections, got %+v (terms=%+v)", corrs, terms)
	}

	// Next dispatch automatically corrects the misheard phrases in <1ms.
	fixed, applied := mgr.ApplyCorrections("Check cube control status and ping post gress about tail scale.")
	if !strings.Contains(fixed, "kubectl") || !strings.Contains(fixed, "Postgres") || !strings.Contains(fixed, "Tailscale") {
		t.Fatalf("ApplyCorrections did not fix expected phrases: %q (applied=%+v)", fixed, applied)
	}
	if len(applied) < 2 {
		t.Fatalf("expected applied corrections recorded, got %+v", applied)
	}

	// TermStrings includes learned intended spellings for STT biasing.
	vocabTerms := mgr.TermStrings(50)
	joined := strings.Join(vocabTerms, ",")
	for _, want := range []string{"Landline", "kubectl", "Postgres", "Tailscale"} {
		if !strings.Contains(joined, want) {
			t.Errorf("TermStrings missing %q: %v", want, vocabTerms)
		}
	}

	// Reset("learned") removes auto-learned items while preserving manual term.
	afterLearned := mgr.Reset("learned")
	if len(afterLearned.Corrections) != 0 || len(afterLearned.Terms) != 1 || afterLearned.Terms[0].Term != "Landline" {
		t.Fatalf("Reset(learned) unexpected state: %+v", afterLearned)
	}

	// Reset("all") wipes everything cleanly from scratch.
	afterAll := mgr.Reset("all")
	if len(afterAll.Terms) != 0 || len(afterAll.Corrections) != 0 || afterAll.Stats.TotalDispatches != 0 {
		t.Fatalf("Reset(all) did not wipe cleanly: %+v", afterAll)
	}
}

func TestTranscribeDeepgramKeytermBiasing(t *testing.T) {
	var gotKeyterms []string
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotKeyterms = r.URL.Query()["keyterm"]
		json.NewEncoder(w).Encode(map[string]any{
			"results": map[string]any{
				"channels": []map[string]any{{
					"alternatives": []map[string]any{{"transcript": "Route to kubectl thread"}},
				}},
			},
		})
	}))
	defer srv.Close()

	orig := DeepgramBaseURL
	DeepgramBaseURL = srv.URL
	t.Cleanup(func() { DeepgramBaseURL = orig })

	txt, prov, _, err := Transcribe(context.Background(), TranscribeRequest{
		Provider: "deepgram-nova3",
		Audio:    []byte("fake-audio"),
		Filename: "clip.m4a",
		Terms:    []string{"kubectl", "Postgres"},
		APIKey:   "dg-test-key",
	})
	if err != nil {
		t.Fatalf("Transcribe failed: %v", err)
	}
	if txt != "Route to kubectl thread" || prov != "deepgram-nova3" || gotAuth != "Token dg-test-key" {
		t.Fatalf("unexpected result: txt=%q prov=%q auth=%q", txt, prov, gotAuth)
	}
	if len(gotKeyterms) != 2 || gotKeyterms[0] != "kubectl" || gotKeyterms[1] != "Postgres" {
		t.Fatalf("keyterms not forwarded to Deepgram: %v", gotKeyterms)
	}
}

func TestChooseTargetDeterministic(t *testing.T) {
	cands := []threads.Candidate{
		{Harness: "claude-code", ID: "t-k8s", Title: "Kubernetes Deploy Pipeline", Workspace: "/work/k8s"},
		{Harness: "codex", ID: "t-tax", Title: "Quarterly Tax Filing", Workspace: "/work/tax"},
	}
	agents := []AgentCandidate{
		{ID: "antigravity", Name: "Antigravity", Kind: "antigravity"},
		{ID: "muse", Name: "Muse", Kind: "email-wake"},
	}

	// Matches existing Kubernetes thread.
	tgt, _ := ChooseTarget(context.Background(), RouteRequest{
		Transcript: "Check the Kubernetes deploy pipeline status",
		Mode:       "auto",
		Threads:    cands,
		Agents:     agents,
		DisableLLM: true,
	})
	if tgt.Kind != "thread" || tgt.ThreadID != "t-k8s" || tgt.Harness != "claude-code" {
		t.Fatalf("expected t-k8s thread match, got %+v", tgt)
	}

	// Explicit new thread in Codex.
	tgt2, _ := ChooseTarget(context.Background(), RouteRequest{
		Transcript: "Start a new thread in Codex to audit API latency",
		Mode:       "auto",
		Threads:    cands,
		Agents:     agents,
		DisableLLM: true,
	})
	if tgt2.Kind != "new_thread" || tgt2.Harness != "codex" {
		t.Fatalf("expected new_thread in codex, got %+v", tgt2)
	}

	// Explicit agent mention routes to Muse.
	tgt3, _ := ChooseTarget(context.Background(), RouteRequest{
		Transcript: "Tell Muse to check my calendar tomorrow",
		Mode:       "auto",
		Threads:    cands,
		Agents:     agents,
		DisableLLM: true,
	})
	if tgt3.Kind != "agent" || tgt3.AgentID != "muse" {
		t.Fatalf("expected muse agent match, got %+v", tgt3)
	}
}
