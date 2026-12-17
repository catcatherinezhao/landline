package cases

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func isRunnableShellCmd(cmd string) bool {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return false
	}
	for _, pref := range []string{
		"landline ", "chmod ", "printf ", "python3 ", "cd ", "LANDLINE_LIFELINE_DIR=", "sqlite3 ", "wc ", "grep ",
	} {
		if strings.HasPrefix(cmd, pref) {
			return true
		}
	}
	return false
}

func TestOnboardingStateMachineAllTenProbes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "life")

	// 1. Uninitialized state: 0/11 pass, ready=false, next_step=init_dir.
	rep0 := EvaluateOnboarding(nil, dir)
	if rep0.Ready || rep0.Total != 11 || rep0.NextStep == nil || rep0.NextStep.ID != "init_dir" {
		t.Fatalf("unexpected uninitialized onboarding report: %+v", rep0)
	}

	// 2. After InitDir: starter AGENTS.md, playbooks/starter.md, and starter scripts exist (F1/F3).
	// expectations_valid MUST fail honestly on 0 expectations (F4), and every failing FixCmd must be runnable (F5).
	if _, err := InitDir(dir); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"AGENTS.md", "playbooks/starter.md", "scripts/quota.py", "scripts/resources.py", "scripts/backfill_starter.py"} {
		if info, err := os.Stat(filepath.Join(dir, rel)); err != nil || info.Size() == 0 {
			t.Fatalf("expected starter file %s after InitDir", rel)
		}
	}
	rep1 := EvaluateOnboarding(nil, dir)
	if rep1.Ready || rep1.Passed < 1 || rep1.Passed >= 11 || rep1.State != "onboarding" {
		t.Fatalf("expected partial onboarding after InitDir, got %+v", rep1)
	}
	for _, step := range rep1.Steps {
		if step.ID == "expectations_valid" && step.Status == "pass" {
			t.Fatalf("F4 violation: expectations_valid must NOT pass vacuously with 0 expectations: %+v", step)
		}
		if step.ID == "daemon_and_hooks" && strings.Contains(step.Evidence, "landline cases serve") {
			t.Fatalf("F2 violation: stale 'landline cases serve' evidence: %q", step.Evidence)
		}
		if step.Status != "pass" && !isRunnableShellCmd(step.FixCmd) {
			t.Fatalf("F5 violation: step %s FixCmd is not a runnable shell command: %q", step.ID, step.FixCmd)
		}
	}

	// 2b. Starter collectors (quota.py, resources.py) run cleanly via SyncCollectors and populate telemetry JSON (F3).
	stInit, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	shInit := NewShepherd(stInit)
	shInit.SyncCollectors = true
	if _, err := shInit.Tick(context.Background()); err != nil {
		stInit.Close()
		t.Fatalf("starter collector tick failed: %v", err)
	}
	stInit.Close()
	for _, tf := range []string{"quota.json", "resources.json"} {
		if info, err := os.Stat(filepath.Join(dir, "telemetry", tf)); err != nil || info.Size() == 0 {
			t.Fatalf("F3 violation: starter collectors did not produce telemetry/%s", tf)
		}
	}

	// 3. Satisfy every single one of the 11 probes genuinely!
	backupDir := filepath.Join(t.TempDir(), "backups")
	if _, err := BackupDB(dir, backupDir); err != nil {
		t.Fatal(err)
	}
	cfgYAML := "instance:\n  backup_dir: \"" + backupDir + "\"\n  backfill_cmd: \"python3 scripts/backfill_starter.py\"\nhooks:\n  auto_dispatch: true\ncollectors:\n  demo:\n    cmd: \"true\"\n    interval_sec: 300\n"
	_ = os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(cfgYAML), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "reports", "baseline-2026-12-16.md"), []byte("# Baseline Report\n"), 0o600)
	// Populate life-map (step 7, before historical_backfill), including a future constraint date to verify clamping.
	_ = os.WriteFile(filepath.Join(dir, "life-map", "INDEX.md"), []byte("# Life Map Index\n\nActive workspace and focus areas.\n"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "life-map", "decisions.md"), []byte("# Decisions\n\n## 2026-12-16 — Focus on core product (review before 2099-05-01)\nStatus: active\n"), 0o600)
	entityDoc := "---\nid: proj-demo\nkind: project\nname: Demo Project\nstatus: active\nupdated_at: 2026-12-16\nrelations:\n  - org:org-demo\npointers:\n  - " + dir + "\n---\nActive demonstration project.\n"
	_ = os.WriteFile(filepath.Join(dir, "life-map", "entities", "projects", "demo.md"), []byte(entityDoc), 0o600)
	// Point cases-serve.pid at current test process PID so CheckDaemonStatus sees a live PID cleanly.
	_ = os.WriteFile(filepath.Join(dir, "cases-serve.pid"), []byte(fmt.Sprintf("%d\n", os.Getpid())), 0o600)

	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.UpsertJob(Job{JobName: "collector:demo", IntervalSec: 300, LastStatus: "ok"})
	_ = st.UpsertJob(Job{JobName: "backup", IntervalSec: 86400, LastStatus: "ok"})
	_, _ = st.UpsertExpectation(Expectation{ID: "EX-1", Mode: "absence", Title: "Refund", EntityKey: "merchant:refund", MatchExpr: "refund", ExpectedBy: "2026-12-30T00:00:00Z"})
	_ = st.SetKV("backfill.completed_at", Now())
	_ = st.SetKV("cursor.landline_seq", "100")
	_, _ = st.UpsertFact(Fact{Topic: "ops", Kind: "fact", FactText: "Verified fact", Source: "test"})
	c, _, _ := st.OpenCase(Case{Title: "Active autonomous task", Mandate: MandateCreate})
	_, _ = st.DispatchCase(c.ID, "codex", "th-1", "", 3, DefaultLeaseTTL)

	// F6: Without master_thread_id, Step 10 (master_thread_and_ui) MUST fail with a runnable set-master command!
	repNoMaster := EvaluateOnboarding(st, dir)
	if repNoMaster.Ready || repNoMaster.NextStep == nil || repNoMaster.NextStep.ID != "master_thread_and_ui" {
		t.Fatalf("F6 violation: expected master_thread_and_ui failure before master_thread_id is set, got ready=%v next=%+v", repNoMaster.Ready, repNoMaster.NextStep)
	}
	if !isRunnableShellCmd(repNoMaster.NextStep.FixCmd) {
		t.Fatalf("F5/F6 violation: master_thread_and_ui FixCmd not runnable: %q", repNoMaster.NextStep.FixCmd)
	}
	_ = st.SetKV("master_thread_id", "master-test-thread-1")

	repFull := EvaluateOnboarding(st, dir)
	if !repFull.Ready || repFull.Passed != 11 || repFull.State != "steady_state" || repFull.NextStep != nil {
		for _, s := range repFull.Steps {
			if s.Status != "pass" {
				t.Logf("FAILED STEP %d %s: %s (fix: %s)", s.Order, s.ID, s.Evidence, s.FixCmd)
			}
		}
		t.Fatalf("expected 11/11 steady_state, got %d/%d state=%s", repFull.Passed, repFull.Total, repFull.State)
	}

	// Verify ReadLifeMapFile security confinement & SearchLifeMap.
	if _, err := ReadLifeMapFile(dir, "../config.yaml"); err == nil {
		t.Fatalf("expected path traversal rejection on ../config.yaml")
	}
	doc, err := ReadLifeMapFile(dir, "entities/projects/demo.md")
	if err != nil || doc.Meta.ID != "proj-demo" {
		t.Fatalf("ReadLifeMapFile failed: doc=%+v err=%v", doc, err)
	}
	matches := SearchLifeMap(dir, "demonstration", 10)
	if len(matches) != 1 || matches[0].Path != "entities/projects/demo.md" {
		t.Fatalf("SearchLifeMap unexpected matches: %+v", matches)
	}
	lm := InspectLifeMap(dir)
	if lm.NewestUpdatedAt == "" || lm.NewestUpdatedAt[:4] == "2099" {
		t.Fatalf("expected future constraint date 2099-05-01 ignored in newest_updated_at, got %q", lm.NewestUpdatedAt)
	}

	// 4. Verify inert expectation row breaks expectations_valid immediately!
	_, _ = st.UpsertExpectation(Expectation{ID: "EX-BAD", Mode: "absence", Title: "Broken row"})
	repBroken := EvaluateOnboarding(st, dir)
	if repBroken.Ready || repBroken.NextStep == nil || repBroken.NextStep.ID != "expectations_valid" {
		t.Fatalf("expected expectations_valid failure for inert row, got ready=%v next=%+v", repBroken.Ready, repBroken.NextStep)
	}
}

func TestCaseChecklistAndHardCompletionGate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "life")
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	proofFile := filepath.Join(dir, "proof.txt")
	c, _, err := st.OpenCase(Case{
		Title:   "Long-horizon verified task",
		Mandate: MandateProtect,
		Checklist: []ChecklistItem{
			{ID: "artifact", Label: "Proof file exists", CheckCmd: "test -s " + proofFile, Required: true},
			{ID: "manual", Label: "Confirm receipt number", Required: true},
			{ID: "optional", Label: "Nice-to-have note", Required: false},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DispatchCase(c.ID, "codex", "th-1", "", 3, DefaultLeaseTTL); err != nil {
		t.Fatal(err)
	}

	// Next item should be "artifact".
	next1, err := st.NextChecklistItem(c.ID)
	if err != nil || next1.ReadyToComplete || next1.NextItem == nil || next1.NextItem.ID != "artifact" {
		t.Fatalf("unexpected next1: %+v err=%v", next1, err)
	}

	// Hard Completion Gate MUST block empty proof_ref and incomplete required items.
	if _, err := st.HandleActorExit(ActorExitInput{CaseID: c.ID, Harness: "codex", ExitStatus: ExitCompleted}); !errors.Is(err, ErrCompletionGateBlocked) {
		t.Fatalf("expected ErrCompletionGateBlocked, got %v", err)
	}

	// Run check_cmd before proof file exists -> status becomes fail.
	chkFail, err := st.CheckCaseChecklist(context.Background(), c.ID, "", "", "")
	if err != nil || chkFail.Checklist[0].Status != "fail" {
		t.Fatalf("expected artifact check_cmd fail, got %+v err=%v", chkFail, err)
	}

	// Create proof file -> check_cmd passes automatically!
	_ = os.WriteFile(proofFile, []byte("verified\n"), 0o600)
	chkPass1, err := st.CheckCaseChecklist(context.Background(), c.ID, "", "", "")
	if err != nil || chkPass1.Checklist[0].Status != "pass" || chkPass1.NextItem == nil || chkPass1.NextItem.ID != "manual" {
		t.Fatalf("expected artifact pass and next=manual, got %+v err=%v", chkPass1, err)
	}

	// Mark manual required item pass.
	chkPass2, err := st.CheckCaseChecklist(context.Background(), c.ID, "manual", "pass", "receipt #99")
	if err != nil || !chkPass2.ReadyToComplete || chkPass2.PassedRequired != 2 || chkPass2.TotalRequired != 2 {
		t.Fatalf("expected checklist ready_to_complete, got %+v err=%v", chkPass2, err)
	}

	// Add an unknown effect -> Hard Completion Gate MUST still block!
	_, _ = st.PrepareEffect(Effect{EffectKey: "eff-pending", CaseID: c.ID, Operation: "email_send", Target: "a@example.com"})
	_, _ = st.MarkEffectDispatching("eff-pending")
	_, _ = st.MarkEffectUnknown("eff-pending", "timeout")
	if _, err := st.HandleActorExit(ActorExitInput{CaseID: c.ID, Harness: "codex", ExitStatus: ExitCompleted, ProofRef: "proof.txt"}); !errors.Is(err, ErrCompletionGateBlocked) {
		t.Fatalf("expected ErrCompletionGateBlocked with unknown effect, got %v", err)
	}

	// Confirm effect -> now completed exit succeeds cleanly!
	_, _ = st.ConfirmEffect("eff-pending", "msg-1", "confirmed")
	out, err := st.HandleActorExit(ActorExitInput{CaseID: c.ID, Harness: "codex", ExitStatus: ExitCompleted, ProofRef: "proof.txt"})
	if err != nil || out.NewStatus != StatusWaiting {
		t.Fatalf("expected completed exit -> waiting once gate satisfied, got out=%+v err=%v", out, err)
	}
}
