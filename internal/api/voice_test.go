package api

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/delty/landline/internal/store"
	"github.com/delty/landline/internal/threads"
	"github.com/delty/landline/internal/voice"
)

func TestVoicePairingDispatchSelfLearningAndReset(t *testing.T) {
	e := start(t)
	e.s.S.Set("ingress.url", "https://voice-demo.example.ts.net")

	// Register one local agent to receive routed voice dispatches.
	e.s.S.SaveAgent(store.Agent{ID: "antigravity", Name: "Antigravity", Kind: "antigravity", Scopes: "events:read"}, store.Hash("agy-tok-1"))
	var mu sync.Mutex
	var routedCalls []string
	e.s.SendToThread = func(ctx context.Context, harness, threadID, title, message string) (*threads.SendResult, error) {
		mu.Lock()
		routedCalls = append(routedCalls, harness+":"+threadID+":"+message)
		mu.Unlock()
		return &threads.SendResult{OK: true, Harness: harness, ThreadID: threadID, Status: "delivered"}, nil
	}

	// Mock Deepgram STT server: returns raw misheard phrase on call 1, and records keyterms on call 2.
	var dgMu sync.Mutex
	var dgCalls int
	var dgKeyterms [][]string
	dgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dgMu.Lock()
		dgCalls++
		callNo := dgCalls
		dgKeyterms = append(dgKeyterms, append([]string(nil), r.URL.Query()["keyterm"]...))
		dgMu.Unlock()
		txt := "Route this to the cube control thread and ask post gress"
		if callNo >= 2 {
			txt = "Check cube control status with post gress"
		}
		json.NewEncoder(w).Encode(map[string]any{
			"results": map[string]any{
				"channels": []map[string]any{{
					"alternatives": []map[string]any{{"transcript": txt}},
				}},
			},
		})
	}))
	defer dgSrv.Close()
	origDG := voice.DeepgramBaseURL
	voice.DeepgramBaseURL = dgSrv.URL
	t.Cleanup(func() { voice.DeepgramBaseURL = origDG })
	t.Setenv("DEEPGRAM_API_KEY", "dg-test-key")

	// 1. Admin starts iPhone pairing -> gets 6-digit code, public URL, deep link, and QR PNG data URI.
	code, pairStart, _ := e.do("POST", "/v1/voice/pair/start", "admin-secret", nil)
	if code != 200 || pairStart["ok"] != true {
		t.Fatalf("pair/start failed: %d %v", code, pairStart)
	}
	pairCode, _ := pairStart["code"].(string)
	qrPNG, _ := pairStart["qr_png"].(string)
	if len(pairCode) != 6 || !strings.HasPrefix(qrPNG, "data:image/png;base64,") {
		t.Fatalf("unexpected pair/start response: %v", pairStart)
	}
	if pairStart["url"] != "https://voice-demo.example.ts.net" {
		t.Fatalf("expected public URL in pair/start, got %v", pairStart["url"])
	}

	// 2. iPhone completes pairing with the 6-digit code -> receives persistent Bearer token.
	code, pairDone, _ := e.do("POST", "/v1/voice/pair/complete", "", map[string]any{
		"code": pairCode, "device_name": "Test iPhone 17 Pro",
	})
	if code != 200 || pairDone["ok"] != true {
		t.Fatalf("pair/complete failed: %d %v", code, pairDone)
	}
	iosTok, _ := pairDone["token"].(string)
	if !strings.HasPrefix(iosTok, "llv_") {
		t.Fatalf("expected llv_ device token, got %q", iosTok)
	}
	// Reusing the same 6-digit code must fail (single-use).
	code2, _, _ := e.do("POST", "/v1/voice/pair/complete", "", map[string]any{"code": pairCode, "device_name": "Replay"})
	if code2 != 401 {
		t.Fatalf("reused pairing code should return 401, got %d", code2)
	}

	// 3. iPhone uploads audio to /v1/voice/dispatch (multipart form) targeting a thread.
	sendMultipart := func(audio []byte) (int, map[string]any) {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, _ := mw.CreateFormFile("audio", "prompt.m4a")
		fw.Write(audio)
		mw.WriteField("provider", "deepgram-nova3")
		mw.WriteField("target_harness", "claude-code")
		mw.WriteField("target_thread_id", "thr-123")
		mw.WriteField("sync", "true")
		mw.Close()
		req, _ := http.NewRequest(http.MethodPost, e.url+"/v1/voice/dispatch", &buf)
		req.Header.Set("Authorization", "Bearer "+iosTok)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("multipart dispatch: %v", err)
		}
		defer resp.Body.Close()
		var out map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}

	dCode, dRes := sendMultipart([]byte("fake-m4a-bytes"))
	if dCode != 200 || dRes["ok"] != true {
		t.Fatalf("voice/dispatch 1 failed: %d %v", dCode, dRes)
	}
	dispID, _ := dRes["dispatch_id"].(string)
	if dispID == "" || dRes["transcript"] != "Route this to the cube control thread and ask post gress" {
		t.Fatalf("unexpected dispatch 1 response: %v", dRes)
	}

	// 4. User corrects transcript on iPhone -> self-learning loop extracts "cube control"->"kubectl" and "post gress"->"Postgres".
	code, corrRes, _ := e.do("POST", "/v1/voice/dispatches/"+dispID+"/correct", iosTok, map[string]any{
		"corrected_text": "Route this to the kubectl thread and ask Postgres",
	})
	if code != 200 || corrRes["ok"] != true {
		t.Fatalf("dispatch correct failed: %d %v", code, corrRes)
	}

	// 5. Second audio dispatch receives BOTH Deepgram keyterms AND <1ms deterministic self-learning correction!
	dCode2, dRes2 := sendMultipart([]byte("fake-m4a-bytes-2"))
	if dCode2 != 200 || dRes2["ok"] != true {
		t.Fatalf("voice/dispatch 2 failed: %d %v", dCode2, dRes2)
	}
	gotTxt, _ := dRes2["transcript"].(string)
	if !strings.Contains(gotTxt, "kubectl") || !strings.Contains(gotTxt, "Postgres") {
		t.Fatalf("self-learning loop did not fix second dispatch: %q (full=%v)", gotTxt, dRes2)
	}
	dgMu.Lock()
	if len(dgKeyterms) < 2 || !strings.Contains(strings.Join(dgKeyterms[1], ","), "kubectl") {
		dgMu.Unlock()
		t.Fatalf("Deepgram did not receive learned keyterms on call 2: %v", dgKeyterms)
	}
	dgMu.Unlock()

	// 6. Connected agent calls MCP voice_learn tool -> adds agent-sourced rule.
	code, vlRes, _ := e.do("POST", "/v1/tools/voice_learn", "agy-tok-1", map[string]any{
		"heard": "tail scale", "intended": "Tailscale",
	})
	if code != 200 || vlRes["ok"] != true {
		t.Fatalf("voice_learn tool failed: %d %v", code, vlRes)
	}

	// 7. Inspectable vocab contains both user_edit and agent:antigravity rules; Reset("all") wipes everything cleanly.
	code, vocabRes, _ := e.do("GET", "/v1/voice/vocab", iosTok, nil)
	if code != 200 || !strings.Contains(mustJSON(vocabRes), "Tailscale") || !strings.Contains(mustJSON(vocabRes), "Postgres") {
		t.Fatalf("vocab inspect missing learned items: %d %v", code, vocabRes)
	}
	code, resetRes, _ := e.do("POST", "/v1/voice/vocab/reset", iosTok, map[string]any{"scope": "all"})
	if code != 200 || resetRes["ok"] != true {
		t.Fatalf("vocab reset failed: %d %v", code, resetRes)
	}
	code, vocabAfter, _ := e.do("GET", "/v1/voice/vocab", iosTok, nil)
	if code != 200 || len(vocabAfter["terms"].([]any)) != 0 || len(vocabAfter["corrections"].([]any)) != 0 {
		t.Fatalf("vocab should be empty after reset(all): %v", vocabAfter)
	}
}
