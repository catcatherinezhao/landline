package api

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/delty/landline/internal/cases"
)

func TestCasesDisabledByDefaultWithoutFlag(t *testing.T) {
	e := start(t)
	code, st, _ := e.do("GET", "/v1/status", e.s.Admin, nil)
	if code != 200 || st["lifeline_enabled"] != false {
		t.Fatalf("expected lifeline_enabled=false by default, got code=%d val=%v", code, st["lifeline_enabled"])
	}
	code, _, _ = e.do("GET", "/v1/lifeline/status", e.s.Admin, nil)
	if code != 404 {
		t.Fatalf("expected 404 on /v1/lifeline/status when feature flag is off, got %d", code)
	}
}

func TestCasesHTTPAndMCPContract(t *testing.T) {
	t.Setenv("LANDLINE_ENABLE_LIFELINE", "1")
	lifeDir := filepath.Join(t.TempDir(), "lifeline")
	t.Setenv("LANDLINE_LIFELINE_DIR", lifeDir)
	e := start(t)

	// 1. Disabled status initially.
	code, st0, _ := e.do("GET", "/v1/cases/status", e.s.Admin, nil)
	if code != 200 || st0["enabled"] != false {
		t.Fatalf("expected disabled status, got code=%d body=%v", code, st0)
	}

	// 2. 1-Click UI enablement.
	code, st1, _ := e.do("POST", "/v1/cases/enable", e.s.Admin, map[string]any{
		"enabled":        true,
		"dir":            lifeDir,
		"refresh_skills": false,
		"modules": map[string]any{
			"backfill":       true,
			"realtime_gate":  true,
			"fast_lane":      true,
			"goals_scout":    true,
			"cost_resources": true,
		},
	})
	if code != 200 || st1["enabled"] != true || st1["db_exists"] != true {
		t.Fatalf("enable failed: code=%d body=%v", code, st1)
	}

	// 3. Seed facts, runs, and dual-track improvements directly in isolated life.db.
	cs, err := cases.Open(lifeDir)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = cs.UpsertFact(cases.Fact{Topic: "billing", Kind: "fact", FactText: "Annual cloud invoice renews in March", Source: "test"})
	_, _ = cs.RecordRun(cases.Run{CaseID: "L-1", Role: "actor", Harness: "antigravity", ModelTier: "tier3", APIUSD: 0.01, EstSubUSD: 0.35})
	_, _ = cs.RecordImprovement(cases.Improvement{Kind: "playbook", TargetScope: cases.ScopePrivate, Title: "Private rule tweak"})
	_, _ = cs.RecordImprovement(cases.Improvement{Kind: "infra", TargetScope: cases.ScopeLandlineInfra, Title: "Generic kernel fix"})
	_ = cs.Close()

	// 4. Verify MCP tools list includes the 5 cases_* tools and strictly EXCLUDES cases_rollback!
	tok := e.agent("test-agent", "events:read")
	code, listResp, _ := e.do("POST", "/mcp", tok, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/list",
	})
	if code != 200 {
		t.Fatalf("mcp tools/list failed: %d", code)
	}
	res := listResp["result"].(map[string]any)
	rawTools := res["tools"].([]any)
	found := map[string]bool{}
	for _, rt := range rawTools {
		name := rt.(map[string]any)["name"].(string)
		found[name] = true
	}
	for _, reqTool := range []string{"cases_open", "cases_map", "cases_recall", "cases_event", "cases_feedback", "cases_status"} {
		if !found[reqTool] {
			t.Fatalf("missing expected MCP tool %q", reqTool)
		}
	}
	if found["cases_rollback"] {
		t.Fatalf("SECURITY VIOLATION: cases_rollback must NEVER be exposed via MCP")
	}

	// Calling cases_rollback via REST tool must return 404 unknown_tool.
	code, _, _ = e.do("POST", "/v1/tools/cases_rollback", tok, map[string]any{"layer": "db", "ref": "x"})
	if code != 404 {
		t.Fatalf("expected 404 for cases_rollback tool, got %d", code)
	}

	// 5. Exercise MCP tools via /v1/tools/*.
	code, opened, _ := e.do("POST", "/v1/tools/cases_open", tok, map[string]any{
		"title":    "Negotiate annual renewal discount",
		"mandate":  "create",
		"priority": "p1_high",
		"goal_id":  "G-focus",
		"value_usd": 240.0,
	})
	if code != 200 || opened["created"] != true {
		t.Fatalf("cases_open failed: code=%d body=%v", code, opened)
	}
	caseObj := opened["case"].(map[string]any)
	caseID := caseObj["id"].(string)

	code, recalled, _ := e.do("POST", "/v1/tools/cases_recall", tok, map[string]any{"query": "invoice March"})
	if code != 200 || len(recalled["facts"].([]any)) != 1 {
		t.Fatalf("cases_recall failed: code=%d body=%v", code, recalled)
	}

	code, evTree, _ := e.do("POST", "/v1/tools/cases_event", tok, map[string]any{
		"title": "Plan quarterly review",
		"steps": []string{"Gather metrics", "Draft deck"},
	})
	if code != 200 || len(evTree["children"].([]any)) != 2 {
		t.Fatalf("cases_event failed: code=%d body=%v", code, evTree)
	}

	code, fb, _ := e.do("POST", "/v1/tools/cases_feedback", tok, map[string]any{
		"case_id": caseID,
		"action":  "feedback",
		"scope":   "durable_rule",
		"note":    "Always check annual billing discounts first",
	})
	if code != 200 || fb["ok"] != true {
		t.Fatalf("cases_feedback failed: code=%d body=%v", code, fb)
	}

	code, mcpStatus, _ := e.do("POST", "/v1/tools/cases_status", tok, map[string]any{})
	if code != 200 || mcpStatus["enabled"] != true {
		t.Fatalf("cases_status failed: code=%d body=%v", code, mcpStatus)
	}

	// 6. Exercise all /v1/cases/* admin HTTP endpoints for UI.
	code, listBody, _ := e.do("GET", "/v1/cases/list?mandate=create", e.s.Admin, nil)
	if code != 200 || len(listBody["cases"].([]any)) == 0 {
		t.Fatalf("/v1/cases/list failed: code=%d body=%v", code, listBody)
	}

	code, detailBody, _ := e.do("GET", "/v1/cases/"+caseID, e.s.Admin, nil)
	if code != 200 || len(detailBody["events"].([]any)) < 2 {
		t.Fatalf("/v1/cases/{id} failed: code=%d body=%v", code, detailBody)
	}

	code, actBody, _ := e.do("POST", "/v1/cases/"+caseID+"/action", e.s.Admin, map[string]any{
		"action": "defer",
		"note":   "wait until next week",
	})
	if code != 200 || actBody["ok"] != true {
		t.Fatalf("/v1/cases/{id}/action failed: code=%d body=%v", code, actBody)
	}

	code, goalsBody, _ := e.do("GET", "/v1/cases/goals", e.s.Admin, nil)
	if code != 200 || len(goalsBody["goals"].([]any)) == 0 {
		t.Fatalf("/v1/cases/goals failed: code=%d body=%v", code, goalsBody)
	}

	code, runsBody, _ := e.do("GET", "/v1/cases/runs", e.s.Admin, nil)
	if code != 200 || len(runsBody["runs"].([]any)) != 1 {
		t.Fatalf("/v1/cases/runs failed: code=%d body=%v", code, runsBody)
	}

	code, factsBody, _ := e.do("GET", "/v1/cases/facts?q=March", e.s.Admin, nil)
	if code != 200 || len(factsBody["facts"].([]any)) != 1 {
		t.Fatalf("/v1/cases/facts failed: code=%d body=%v", code, factsBody)
	}

	code, impBody, _ := e.do("GET", "/v1/cases/improvements?scope=landline_infra", e.s.Admin, nil)
	if code != 200 || len(impBody["improvements"].([]any)) != 1 {
		t.Fatalf("/v1/cases/improvements failed: code=%d body=%v", code, impBody)
	}

	// F3: Starter backfill_starter.py runs cleanly right after 1-click enable (no longer unconfigured).
	code, bfBody, _ := e.do("POST", "/v1/lifeline/backfill/start", e.s.Admin, map[string]any{"months": 12, "max_usd": 2.0})
	if code != 200 || bfBody["ok"] != true || bfBody["started"] != true || bfBody["status"] != "running" {
		t.Fatalf("/v1/lifeline/backfill/start failed: code=%d body=%v", code, bfBody)
	}
	// Wait briefly for starter backfill script to complete and verify baseline report + completed status.
	deadline := time.Now().Add(5 * time.Second)
	var bfCompleted bool
	for time.Now().Before(deadline) {
		_, stCheck, _ := e.do("GET", "/v1/lifeline/status", e.s.Admin, nil)
		if bfm, ok := stCheck["backfill"].(map[string]any); ok && bfm["status"] == "completed" {
			bfCompleted = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !bfCompleted {
		t.Fatalf("expected starter backfill to complete within 5s")
	}

	// F2: Verify POST /v1/lifeline/daemon/start launches background daemon cleanly via injected command.
	prevDaemonCmd := casesDaemonCmd
	casesDaemonCmd = func(dir string) *exec.Cmd {
		return exec.Command("/bin/sh", "-c", "echo $$ > cases-serve.pid; sleep 0.6; rm -f cases-serve.pid")
	}
	t.Cleanup(func() { casesDaemonCmd = prevDaemonCmd })
	code, dmResp, _ := e.do("POST", "/v1/lifeline/daemon/start", e.s.Admin, nil)
	if code != 200 || dmResp["ok"] != true || dmResp["started"] != true {
		t.Fatalf("POST /v1/lifeline/daemon/start failed: code=%d body=%v", code, dmResp)
	}
	dmMap, _ := dmResp["daemon"].(map[string]any)
	if dmMap["running"] != true {
		t.Fatalf("expected daemon running=true after daemon/start, got %v", dmResp)
	}

	// 7. Verify cursor.backfill_completed_at fallback + jobs field in /v1/cases/status.
	cs2, err := cases.Open(lifeDir)
	if err != nil {
		t.Fatal(err)
	}
	_ = cs2.SetKV("backfill.completed_at", "")
	_ = cs2.SetKV("cursor.backfill_completed_at", "2026-12-16T18:00:00Z")
	_ = cs2.UpsertJob(cases.Job{JobName: "collector:demo", IntervalSec: 300, LastStatus: "ok"})
	_ = cs2.Close()

	code, st2, _ := e.do("GET", "/v1/cases/status", e.s.Admin, nil)
	if code != 200 {
		t.Fatalf("GET /v1/cases/status failed: %d", code)
	}
	bfMap := st2["backfill"].(map[string]any)
	if bfMap["status"] != "completed" || bfMap["completed_at"] != "2026-12-16T18:00:00Z" {
		t.Fatalf("expected backfill completed fallback, got %v", bfMap)
	}
	if len(st2["jobs"].([]any)) < 1 {
		t.Fatalf("expected jobs list in /v1/cases/status, got %v", st2["jobs"])
	}
	obMap, ok := st2["onboarding"].(map[string]any)
	if !ok || int(obMap["total"].(float64)) != 11 {
		t.Fatalf("expected 11-step onboarding in /v1/cases/status, got %v", st2["onboarding"])
	}
	code, obResp, _ := e.do("GET", "/v1/cases/onboarding", e.s.Admin, nil)
	if code != 200 || int(obResp["total"].(float64)) != 11 {
		t.Fatalf("GET /v1/cases/onboarding failed: code=%d body=%v", code, obResp)
	}

	// 8. Verify GET /v1/cases/map + safe ?path= confinement + MCP cases_map.
	code, mapResp, _ := e.do("GET", "/v1/cases/map", e.s.Admin, nil)
	if code != 200 || mapResp["exists"] != true {
		t.Fatalf("GET /v1/cases/map failed: code=%d body=%v", code, mapResp)
	}
	code, docResp, _ := e.do("GET", "/v1/cases/map?path=INDEX.md", e.s.Admin, nil)
	if code != 200 || docResp["path"] != "INDEX.md" {
		t.Fatalf("GET /v1/cases/map?path=INDEX.md failed: code=%d body=%v", code, docResp)
	}
	code, _, _ = e.do("GET", "/v1/cases/map?path=../config.yaml", e.s.Admin, nil)
	if code != 400 {
		t.Fatalf("expected 400 for path traversal on /v1/cases/map, got %d", code)
	}
	code, mcpMap, _ := e.do("POST", "/v1/tools/cases_map", tok, map[string]any{"action": "read", "path": "INDEX.md"})
	if code != 200 || mcpMap["path"] != "INDEX.md" {
		t.Fatalf("MCP cases_map read failed: code=%d body=%v", code, mcpMap)
	}
	// 9. Verify /v1/lifeline/* primary alias routes work identically + Rev 33 human overview & notifications.
	code, llStatus, _ := e.do("GET", "/v1/lifeline/status", e.s.Admin, nil)
	if code != 200 || llStatus["enabled"] != true {
		t.Fatalf("GET /v1/lifeline/status failed: code=%d body=%v", code, llStatus)
	}
	if _, ok := llStatus["counts_by_bucket"].(map[string]any); !ok {
		t.Fatalf("expected counts_by_bucket in /v1/lifeline/status, got %v", llStatus)
	}
	if _, ok := llStatus["cases_overview"].([]any); !ok {
		t.Fatalf("expected cases_overview in /v1/lifeline/status, got %v", llStatus)
	}
	if _, ok := llStatus["jobs_summary"].([]any); !ok {
		t.Fatalf("expected jobs_summary in /v1/lifeline/status, got %v", llStatus)
	}
	if _, ok := llStatus["recent_activity"].([]any); !ok {
		t.Fatalf("expected recent_activity in /v1/lifeline/status, got %v", llStatus)
	}
	// Rev 34: Verify GET /v1/lifeline/{id}/summary and path traversal rejection.
	wsDir := filepath.Join(lifeDir, "cases", caseID)
	_ = os.MkdirAll(filepath.Join(wsDir, "drafts"), 0o700)
	_ = os.MkdirAll(filepath.Join(wsDir, "proof"), 0o700)
	_ = os.WriteFile(filepath.Join(wsDir, "STATE.md"), []byte("# Case\n\n## Status\nDraft renewal discount comparison complete.\n"), 0o600)
	_ = os.WriteFile(filepath.Join(wsDir, "drafts", "renewal.md"), []byte("# Draft\nRequest 15% discount.\n"), 0o600)
	_ = os.WriteFile(filepath.Join(wsDir, "proof", "quote.txt"), []byte("quote ref 1\n"), 0o600)
	_ = os.WriteFile(filepath.Join(wsDir, "actor.log"), []byte("line 1\nline 2\n"), 0o600)

	code, sumResp, _ := e.do("GET", "/v1/lifeline/"+caseID+"/summary", e.s.Admin, nil)
	if code != 200 || sumResp["case_id"] != caseID || len(sumResp["deliverables"].([]any)) != 1 || len(sumResp["proofs"].([]any)) != 1 || len(sumResp["logs"].([]any)) != 1 {
		t.Fatalf("GET /v1/lifeline/%s/summary failed: code=%d body=%v", caseID, code, sumResp)
	}
	code, _, _ = e.do("GET", "/v1/lifeline/..%2Fsecret/summary", e.s.Admin, nil)
	if code != 400 {
		t.Fatalf("expected 400 for traversal case id on /summary, got %d", code)
	}
	code, _, _ = e.do("GET", "/v1/lifeline/L-9999/summary", e.s.Admin, nil)
	if code != 404 {
		t.Fatalf("expected 404 for unknown case id on /summary, got %d", code)
	}
	code, llList, _ := e.do("GET", "/v1/lifeline/list", e.s.Admin, nil)
	if code != 200 || len(llList["cases"].([]any)) == 0 {
		t.Fatalf("GET /v1/lifeline/list failed: code=%d body=%v", code, llList)
	}
	firstCase := llList["cases"].([]any)[0].(map[string]any)
	if _, ok := firstCase["human"].(map[string]any); !ok {
		t.Fatalf("expected human projection on /v1/lifeline/list item, got %v", firstCase)
	}
	code, llNotifs, _ := e.do("GET", "/v1/lifeline/notifications", e.s.Admin, nil)
	if code != 200 || llNotifs["notifications"] == nil {
		t.Fatalf("GET /v1/lifeline/notifications failed: code=%d body=%v", code, llNotifs)
	}
	code, llMap, _ := e.do("GET", "/v1/lifeline/map", e.s.Admin, nil)
	if code != 200 || llMap["exists"] != true {
		t.Fatalf("GET /v1/lifeline/map failed: code=%d body=%v", code, llMap)
	}
	// Rev 35: POST /v1/lifeline/map/events, GET /v1/lifeline/map/events, and POST /v1/lifeline/map/prune.
	code, evAdd1, _ := e.do("POST", "/v1/lifeline/map/events", e.s.Admin, map[string]any{
		"title":      "Future Planning Summit",
		"start_date": "2099-05-01",
		"end_date":   "2099-05-03",
		"kind":       "travel",
		"entities":   []string{"proj-demo"},
		"note":       "Annual summit",
	})
	if code != 200 || evAdd1["ok"] != true || evAdd1["created"] != true {
		t.Fatalf("POST /v1/lifeline/map/events active failed: code=%d body=%v", code, evAdd1)
	}
	code, evAdd2, _ := e.do("POST", "/v1/lifeline/map/events", e.s.Admin, map[string]any{
		"title":      "Expired Historical Trip",
		"start_date": "2020-01-01",
		"end_date":   "2020-01-02",
		"keep_until": "2020-01-09",
		"kind":       "travel",
	})
	if code != 200 || evAdd2["ok"] != true {
		t.Fatalf("POST /v1/lifeline/map/events expired failed: code=%d body=%v", code, evAdd2)
	}
	code, evList, _ := e.do("GET", "/v1/lifeline/map/events", e.s.Admin, nil)
	if code != 200 || int(evList["count"].(float64)) != 2 || int(evList["expired_count"].(float64)) != 1 {
		t.Fatalf("GET /v1/lifeline/map/events failed: code=%d body=%v", code, evList)
	}
	code, pruneResp, _ := e.do("POST", "/v1/lifeline/map/prune", e.s.Admin, nil)
	if code != 200 || pruneResp["ok"] != true || int(pruneResp["pruned"].(float64)) != 1 {
		t.Fatalf("POST /v1/lifeline/map/prune failed: code=%d body=%v", code, pruneResp)
	}
}
