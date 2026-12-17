package cases

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestOnboardingStateMachineAllTenProbes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "life")

	// 1. Uninitialized state: 0/11 pass, ready=false, next_step=init_dir.
	rep0 := EvaluateOnboarding(nil, dir)
	if rep0.Ready || rep0.Total != 11 || rep0.NextStep == nil || rep0.NextStep.ID != "init_dir" {
		t.Fatalf("unexpected uninitialized onboarding report: %+v", rep0)
	}

	// 2. After InitDir: init_dir passes, remaining steps fail honestly (including starter life-map).
	if _, err := InitDir(dir); err != nil {
		t.Fatal(err)
	}
	rep1 := EvaluateOnboarding(nil, dir)
	if rep1.Ready || rep1.Passed < 1 || rep1.Passed >= 11 || rep1.State != "onboarding" {
		t.Fatalf("expected partial onboarding after InitDir, got %+v", rep1)
	}

	// 3. Satisfy every single one of the 11 probes genuinely!
	backupDir := filepath.Join(t.TempDir(), "backups")
	if _, err := BackupDB(dir, backupDir); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("# Autonomous Cases Contract\nRun landline cases doctor --strict.\n"), 0o600)
	cfgYAML := "instance:\n  backup_dir: \"" + backupDir + "\"\nhooks:\n  auto_dispatch: true\ncollectors:\n  demo:\n    cmd: \"true\"\n    interval_sec: 300\n"
	_ = os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(cfgYAML), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "playbooks", "sample.md"), []byte("# Sample Playbook\n"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "reports", "baseline-2026-12-16.md"), []byte("# Baseline Report\n"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "telemetry", "quota.json"), []byte(`{"daily_cap_usd":2.0,"pacing_band":"normal","harnesses":[],"top_burners":[]}`), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "telemetry", "resources.json"), []byte(`{"ram_status":"ok","disk_free_gb":100}`), 0o600)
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
