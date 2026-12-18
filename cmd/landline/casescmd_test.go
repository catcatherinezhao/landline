package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCasesCLIEndToEndAndReplayFixtures(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "landline-test")
	build := exec.Command("go", "build", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build failed: %v\n%s", err, string(out))
	}

	lifeDir := filepath.Join(t.TempDir(), "life")
	homeDir := filepath.Join(t.TempDir(), "home")
	agentDir := filepath.Join(t.TempDir(), "agent")
	backupDir := filepath.Join(t.TempDir(), "backups")
	env := append(os.Environ(),
		"LANDLINE_HOME="+homeDir,
		"LANDLINE_LIFE_DIR="+lifeDir,
		"LANDLINE_AGENT_HOME="+agentDir,
		"LANDLINE_ADDR=127.0.0.1:47696",
	)

	run := func(stdin string, args ...string) string {
		t.Helper()
		cmd := exec.Command(bin, args...)
		cmd.Env = env
		if stdin != "" {
			cmd.Stdin = strings.NewReader(stdin)
		}
		var out bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &out
		if err := cmd.Run(); err != nil {
			t.Fatalf("landline %s failed: %v\n%s", strings.Join(args, " "), err, out.String())
		}
		return out.String()
	}

	// 1. init + health + doctor + onboard + map (verify primary `lifeline` command AND `cases` alias)
	run("", "lifeline", "init", "--dir", lifeDir, "--json")
	run("", "lifeline", "health", "--dir", lifeDir, "--json")
	run("", "lifeline", "doctor", "--dir", lifeDir, "--json")
	run("", "lifeline", "onboard", "status", "--dir", lifeDir, "--json")
	run("", "lifeline", "onboard", "next", "--dir", lifeDir, "--json")
	run("", "lifeline", "map", "status", "--dir", lifeDir, "--json")
	run("", "cases", "map", "search", "--dir", lifeDir, "--json", "Index")
	// map lint must fail on unpopulated starter template, then pass after `lifeline map add` (F5)
	lintCmd := exec.Command(bin, "lifeline", "map", "lint", "--dir", lifeDir, "--json")
	lintCmd.Env = env
	if err := lintCmd.Run(); err == nil {
		t.Fatalf("expected map lint to exit non-zero on starter template")
	}
	run("", "lifeline", "map", "add", "--dir", lifeDir, "--kind", "project", "--id", "primary-workspace", "--name", "Primary Workspace", "--decision", "Initial Lifeline focus", "--json")
	run("", "lifeline", "map", "lint", "--dir", lifeDir, "--json")
	// Rev 35: CLI map event-add, events, and prune
	run("", "lifeline", "map", "event-add", "--dir", lifeDir, "--title", "Expired Event", "--start", "2020-01-01", "--end", "2020-01-02", "--keep-until", "2020-01-05", "--kind", "travel", "--note", "Past trip", "--json")
	run("", "lifeline", "map", "event-add", "--dir", lifeDir, "--title", "Future Milestone", "--start", "2099-06-01", "--kind", "milestone", "--entities", "primary-workspace", "--json")
	run("", "lifeline", "map", "events", "--dir", lifeDir, "--json")
	pruneOut := run("", "lifeline", "map", "prune", "--dir", lifeDir, "--json")
	if !strings.Contains(pruneOut, `"pruned": 1`) {
		t.Fatalf("expected CLI map prune to archive 1 expired event, got: %s", pruneOut)
	}
	// onboard set-master supports both flag orders (F6)
	run("", "lifeline", "onboard", "set-master", "--dir", lifeDir, "master-cli-1", "--json")
	run("", "lifeline", "onboard", "set-master", "master-cli-2", "--dir", lifeDir, "--json")
	// doctor --strict must exit non-zero on fresh init dir (incomplete onboarding)
	strictCmd := exec.Command(bin, "cases", "doctor", "--strict", "--dir", lifeDir, "--json")
	strictCmd.Env = env
	if err := strictCmd.Run(); err == nil {
		t.Fatalf("expected doctor --strict to exit non-zero on incomplete onboarding dir")
	}

	// 2. open (with checklist) + list + show + dispatch + next + check + hard completion gate + exit + verify + event
	clJSON := `[{"id":"s1","label":"Check proof","required":true}]`
	openOut := run("", "cases", "open", "--dir", lifeDir, "--title", "Verify vendor credit", "--mandate", "protect", "--priority", "p1_high", "--checklist", clJSON, "--json")
	var opened struct {
		Created bool `json:"created"`
		Case    struct {
			ID string `json:"id"`
		} `json:"case"`
	}
	if err := json.Unmarshal([]byte(openOut), &opened); err != nil || !opened.Created || opened.Case.ID == "" {
		t.Fatalf("unexpected open output: %s", openOut)
	}
	run("", "cases", "list", "--dir", lifeDir, "--json")
	run("", "cases", "show", "--dir", lifeDir, "--json", opened.Case.ID)
	run("", "cases", "dispatch", "--dir", lifeDir, "--harness", "codex", "--thread-id", "th-cli-1", "--json", opened.Case.ID)
	run("", "cases", "next", "--dir", lifeDir, "--json", opened.Case.ID)
	// exit --status completed must fail while checklist item s1 is pending!
	blockedExit := exec.Command(bin, "cases", "exit", "--dir", lifeDir, "--status", "completed", "--harness", "codex", "--proof", "receipt:123", opened.Case.ID)
	blockedExit.Env = env
	if err := blockedExit.Run(); err == nil {
		t.Fatalf("expected hard completion gate to block exit before checklist item s1 passes")
	}
	run("", "cases", "check", "--dir", lifeDir, "--item", "s1", "--status", "pass", "--evidence", "verified", "--json", opened.Case.ID)
	run("", "cases", "exit", "--dir", lifeDir, "--status", "completed", "--harness", "codex", "--proof", "receipt:123", "--json", opened.Case.ID)
	run("", "cases", "verify", "--pass", "--dir", lifeDir, "--harness", "claude-code", "--proof", "receipt:123", "--fyi", "Vendor credit receipt verified and ready.", "--json", opened.Case.ID)
	run("", "cases", "tick", "--dir", lifeDir, "--json")
	run("", "cases", "jobs", "--dir", lifeDir, "--json")
	// Rev 33: CLI status (human + JSON) and verify-approval.
	bOut := run("", "lifeline", "open", "--dir", lifeDir, "--title", "Review vendor inquiry", "--mandate", "protect", "--json")
	var bCase struct {
		Case struct {
			ID string `json:"id"`
		} `json:"case"`
	}
	_ = json.Unmarshal([]byte(bOut), &bCase)
	run("", "lifeline", "dispatch", "--dir", lifeDir, "--harness", "claude-code-headless", "--thread-id", "th-va", "--json", bCase.Case.ID)
	run("", "lifeline", "exit", "--dir", lifeDir, "--status", "policy_blocked", "--harness", "claude-code-headless", "--reason", "outbound_human_contact", "--detail", "Draft email ready", "--json", bCase.Case.ID)
	run("", "lifeline", "verify-approval", bCase.Case.ID, "--dir", lifeDir, "--harness", "codex-headless", "--summary", "Verified vendor invoice discrepancy against ledger.", "--why", "Approve sending inquiry or drop.", "--json")
	stOut := run("", "lifeline", "status", "--dir", lifeDir)
	if !strings.Contains(stOut, "Waiting On You") || !strings.Contains(stOut, "Verified vendor invoice discrepancy") || !strings.Contains(stOut, "Proactive Agents & Schedules") {
		t.Fatalf("unexpected lifeline status output:\n%s", stOut)
	}
	run("", "lifeline", "status", "--dir", lifeDir, "--json")
	run("", "cases", "event", "--dir", lifeDir, "--steps", "Step A;Step B", "--json", "Quarterly renewal")

	// 3. ingest + recall
	ingestData := `{"type":"fact","topic":"ops","kind":"fact","fact_text":"Backup snapshots run nightly","source":"cli-test"}` + "\n"
	run(ingestData, "cases", "ingest", "--dir", lifeDir, "--json")
	recallOut := run("", "cases", "recall", "--dir", lifeDir, "--json", "snapshots")
	if !strings.Contains(recallOut, "Backup snapshots run nightly") {
		t.Fatalf("recall did not return ingested fact: %s", recallOut)
	}

	// 4. backup + rollback db + rollback gate
	bkOut := run("", "cases", "backup", "--dir", lifeDir, "--to", backupDir, "--json")
	var bk struct {
		SnapshotPath string `json:"snapshot_path"`
		Integrity    string `json:"integrity"`
	}
	if err := json.Unmarshal([]byte(bkOut), &bk); err != nil || bk.Integrity != "ok" || bk.SnapshotPath == "" {
		t.Fatalf("unexpected backup output: %s", bkOut)
	}
	run("", "cases", "rollback", "--dir", lifeDir, "--json", "db", bk.SnapshotPath)
	run("", "cases", "rollback", "--dir", lifeDir, "--json", "gate", "v2")

	// 5. All 8 synthetic replay fixtures via CLI.
	fixtures, err := filepath.Glob(filepath.Join("..", "..", "internal", "cases", "fixtures", "*.jsonl"))
	if err != nil || len(fixtures) != 8 {
		t.Fatalf("expected 8 fixtures, got %d (err=%v)", len(fixtures), err)
	}
	for _, f := range fixtures {
		out := run("", "cases", "replay", "--json", f)
		var rep struct {
			Passed bool `json:"passed"`
		}
		if err := json.Unmarshal([]byte(out), &rep); err != nil || !rep.Passed {
			t.Fatalf("CLI replay %s failed: %s", f, out)
		}
	}
}
