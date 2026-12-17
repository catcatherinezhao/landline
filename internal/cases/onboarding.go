package cases

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// OnboardingStep represents one verified probe in the 10-step onboarding state machine.
type OnboardingStep struct {
	ID       string `json:"id"`
	Order    int    `json:"order"`
	Title    string `json:"title"`
	Status   string `json:"status"` // pass | warn | fail
	Evidence string `json:"evidence"`
	FixCmd   string `json:"fix_cmd"`
}

// OnboardingReport is the complete 10-step readiness evaluation.
type OnboardingReport struct {
	Ready     bool             `json:"ready"`
	State     string           `json:"state"` // uninitialized | onboarding | steady_state
	Passed    int              `json:"passed"`
	Total     int              `json:"total"`
	CheckedAt string           `json:"checked_at"`
	NextStep  *OnboardingStep  `json:"next_step"`
	Steps     []OnboardingStep `json:"steps"`
}

// EvaluateOnboarding runs all 10 real machine probes against dir (and st if non-nil).
// Safe to call even when dir or life.db does not exist yet.
func EvaluateOnboarding(st *Store, dir string) OnboardingReport {
	dir = ExpandDir(dir)
	ownStore := false
	if st == nil {
		if _, err := os.Stat(filepath.Join(dir, "life.db")); err == nil {
			if opened, oerr := Open(dir); oerr == nil {
				st = opened
				ownStore = true
			}
		}
	}
	if ownStore {
		defer st.Close()
	}

	cfg := LoadConfig(dir)
	steps := []OnboardingStep{
		probeInitDir(st, dir),
		probeVersioning(st, dir, cfg),
		probeSkillsAndRules(dir),
		probeDaemonAndHooks(st, dir, cfg),
		probeCollectorsAndJobs(st, dir, cfg),
		probeExpectationsValid(st),
		probeLifeMap(dir),
		probeHistoricalBackfill(st, dir),
		probeBenchmarkAndPlaybooks(dir),
		probeMasterThreadAndUI(st, dir),
		probeSteadyStateActive(st, dir),
	}

	passed := 0
	var next *OnboardingStep
	for i := range steps {
		steps[i].Order = i + 1
		if steps[i].Status == "pass" {
			passed++
		} else if next == nil {
			cp := steps[i]
			next = &cp
		}
	}

	ready := passed == len(steps)
	state := "onboarding"
	if ready {
		state = "steady_state"
	} else if passed == 0 {
		state = "uninitialized"
	}
	return OnboardingReport{
		Ready:     ready,
		State:     state,
		Passed:    passed,
		Total:     len(steps),
		CheckedAt: Now(),
		NextStep:  next,
		Steps:     steps,
	}
}

func probeInitDir(st *Store, dir string) OnboardingStep {
	step := OnboardingStep{
		ID:    "init_dir",
		Title: "Private Directory & DB",
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		step.Status = "fail"
		step.Evidence = "directory does not exist: " + dir
		step.FixCmd = fmt.Sprintf("landline lifeline init --dir %q", dir)
		return step
	}
	perm := info.Mode().Perm()
	if perm&0o077 != 0 {
		step.Status = "fail"
		step.Evidence = fmt.Sprintf("directory permissions %04o are too open (require 0700)", perm)
		step.FixCmd = fmt.Sprintf("chmod 700 %q", dir)
		return step
	}
	if st == nil {
		step.Status = "fail"
		step.Evidence = "life.db missing or unreadable"
		step.FixCmd = fmt.Sprintf("landline lifeline init --dir %q", dir)
		return step
	}
	h := st.Health()
	if h.SQLiteIntegrity != "ok" {
		step.Status = "fail"
		step.Evidence = "life.db integrity check: " + h.SQLiteIntegrity
		step.FixCmd = fmt.Sprintf("landline lifeline init --dir %q", dir)
		return step
	}
	step.Status = "pass"
	step.Evidence = fmt.Sprintf("mode %04o, life.db schema v%d integrity ok", perm, h.SchemaVersion)
	return step
}

func probeVersioning(st *Store, dir string, cfg Config) OnboardingStep {
	step := OnboardingStep{
		ID:    "versioning",
		Title: "Local Git & Backups",
	}
	gitCfgPath := filepath.Join(dir, ".git", "config")
	gitCfg, err := os.ReadFile(gitCfgPath)
	if err != nil {
		step.Status = "fail"
		step.Evidence = "local-only git repo not initialized"
		step.FixCmd = fmt.Sprintf("landline lifeline init --dir %q", dir)
		return step
	}
	if !strings.Contains(strings.ToLower(string(gitCfg)), "pushinsteadof") {
		step.Status = "fail"
		step.Evidence = "missing pushInsteadOf dead-URL safety in .git/config"
		step.FixCmd = fmt.Sprintf("landline lifeline init --dir %q", dir)
		return step
	}
	prePushInfo, err := os.Stat(filepath.Join(dir, ".git", "hooks", "pre-push"))
	if err != nil || prePushInfo.Mode().Perm()&0o111 == 0 {
		step.Status = "fail"
		step.Evidence = "missing executable .git/hooks/pre-push block"
		step.FixCmd = fmt.Sprintf("landline lifeline init --dir %q", dir)
		return step
	}
	lastBackup := ""
	if st != nil {
		lastBackup = st.GetKV("last_backup_at")
	}
	if lastBackup == "" {
		// Check if any snapshot file exists in backup_dir or local backups/.
		for _, bdir := range []string{cfg.BackupDir, filepath.Join(dir, "backups")} {
			if bdir == "" || !IsBackupDestMounted(bdir) {
				continue
			}
			if matches, _ := filepath.Glob(filepath.Join(bdir, "life-*.db")); len(matches) > 0 {
				lastBackup = filepath.Base(matches[len(matches)-1])
				break
			}
		}
	}
	if lastBackup == "" {
		step.Status = "fail"
		step.Evidence = "pushInsteadOf + pre-push active, but no verified SQLite backup yet"
		toDir := firstNonEmpty(cfg.BackupDir, filepath.Join(dir, "backups"))
		step.FixCmd = fmt.Sprintf("landline lifeline backup --dir %q --to %q", dir, toDir)
		return step
	}
	step.Status = "pass"
	step.Evidence = "pushInsteadOf + pre-push active; backup " + lastBackup
	return step
}

func probeSkillsAndRules(dir string) OnboardingStep {
	step := OnboardingStep{
		ID:    "skills_and_rules",
		Title: "Rules & Agent Contract",
	}
	missing := []string{}
	for _, rel := range []string{"AGENTS.md", "config.yaml", "profile/core.md"} {
		info, err := os.Stat(filepath.Join(dir, rel))
		if err != nil || info.Size() == 0 {
			missing = append(missing, rel)
		}
	}
	if len(missing) > 0 {
		step.Status = "fail"
		step.Evidence = "missing required file(s): " + strings.Join(missing, ", ")
		step.FixCmd = fmt.Sprintf("Create %s in %q", strings.Join(missing, ", "), dir)
		return step
	}
	coreBytes, _ := os.ReadFile(filepath.Join(dir, "profile", "core.md"))
	words := len(strings.Fields(string(coreBytes)))
	if words > 600 {
		step.Status = "warn"
		step.Evidence = fmt.Sprintf("profile/core.md has %d words (keep <= 600 words / ~500 tokens)", words)
		step.FixCmd = fmt.Sprintf("Trim %q to <= 500 tokens", filepath.Join(dir, "profile", "core.md"))
		return step
	}
	step.Status = "pass"
	step.Evidence = fmt.Sprintf("AGENTS.md, config.yaml, profile/core.md (%d words) present", words)
	return step
}

func probeDaemonAndHooks(st *Store, dir string, cfg Config) OnboardingStep {
	step := OnboardingStep{
		ID:    "daemon_and_hooks",
		Title: "Shepherd Daemon & Hooks",
	}
	if st == nil {
		step.Status = "fail"
		step.Evidence = "life.db unavailable"
		step.FixCmd = fmt.Sprintf("landline lifeline init --dir %q", dir)
		return step
	}
	h := st.Health()
	if !h.OK {
		step.Status = "fail"
		step.Evidence = "health issues: " + strings.Join(h.Issues, "; ")
		step.FixCmd = fmt.Sprintf("landline lifeline health --dir %q", dir)
		return step
	}
	d := st.CheckDaemonStatus()
	if !d.Running {
		step.Status = "fail"
		step.Evidence = "landline cases serve daemon is not running"
		step.FixCmd = fmt.Sprintf("landline lifeline serve --dir %q", dir)
		return step
	}
	if cfg.DispatchCmd == "" && !cfg.AutoDispatch {
		step.Status = "fail"
		step.Evidence = "daemon running, but neither hooks.dispatch_cmd nor hooks.auto_dispatch is configured"
		step.FixCmd = fmt.Sprintf("Set hooks.dispatch_cmd or hooks.auto_dispatch: true in %q", filepath.Join(dir, "config.yaml"))
		return step
	}
	if cfg.DispatchCmd != "" && !commandExecutable(cfg.DispatchCmd) {
		step.Status = "fail"
		step.Evidence = "hooks.dispatch_cmd executable not found: " + firstToken(cfg.DispatchCmd)
		step.FixCmd = fmt.Sprintf("Fix hooks.dispatch_cmd in %q", filepath.Join(dir, "config.yaml"))
		return step
	}
	mode := "auto_dispatch"
	if cfg.DispatchCmd != "" {
		mode = "dispatch_cmd verified"
	}
	step.Status = "pass"
	step.Evidence = fmt.Sprintf("daemon pid %d running, health ok, %s", d.PID, mode)
	return step
}

func probeCollectorsAndJobs(st *Store, dir string, cfg Config) OnboardingStep {
	step := OnboardingStep{
		ID:    "collectors_and_jobs",
		Title: "Scheduled Collectors & Jobs",
	}
	if st == nil {
		step.Status = "fail"
		step.Evidence = "life.db unavailable"
		step.FixCmd = fmt.Sprintf("landline lifeline init --dir %q", dir)
		return step
	}
	enabledCols := []CollectorConfig{}
	for _, c := range cfg.Collectors {
		if c.Enabled && strings.TrimSpace(c.Cmd) != "" {
			enabledCols = append(enabledCols, c)
		}
	}
	if len(enabledCols) == 0 && cfg.BackupDir == "" {
		step.Status = "fail"
		step.Evidence = "no collectors or backup_dir configured in config.yaml"
		step.FixCmd = fmt.Sprintf("Configure collectors: or backup_dir: in %q", filepath.Join(dir, "config.yaml"))
		return step
	}
	jobs, _ := st.ListJobs()
	byName := map[string]Job{}
	for _, j := range jobs {
		byName[j.JobName] = j
	}
	missing := []string{}
	errored := []string{}
	for _, c := range enabledCols {
		jn := "collector:" + c.Name
		j, ok := byName[jn]
		if !ok {
			missing = append(missing, c.Name)
		} else if j.LastStatus == "error" {
			errored = append(errored, c.Name)
		}
	}
	if cfg.BackupDir != "" && !hasCollectorNamed(cfg.Collectors, "daily_backup") {
		j, ok := byName["backup"]
		if !ok {
			missing = append(missing, "backup")
		} else if j.LastStatus == "error" {
			errored = append(errored, "backup")
		}
	}
	if len(missing) > 0 {
		step.Status = "fail"
		step.Evidence = fmt.Sprintf("%d job(s) not yet registered in jobs: %s", len(missing), strings.Join(missing, ", "))
		step.FixCmd = fmt.Sprintf("landline lifeline tick --dir %q --sync-collectors", dir)
		return step
	}
	if len(errored) > 0 {
		step.Status = "fail"
		step.Evidence = fmt.Sprintf("%d job(s) in error state: %s", len(errored), strings.Join(errored, ", "))
		step.FixCmd = fmt.Sprintf("landline lifeline jobs --dir %q", dir)
		return step
	}
	step.Status = "pass"
	step.Evidence = fmt.Sprintf("%d collector(s) registered in jobs, 0 errors", len(enabledCols))
	return step
}

func probeExpectationsValid(st *Store) OnboardingStep {
	step := OnboardingStep{
		ID:    "expectations_valid",
		Title: "Expectations Integrity",
	}
	if st == nil {
		step.Status = "fail"
		step.Evidence = "life.db unavailable"
		step.FixCmd = "landline cases init"
		return step
	}
	list, err := st.ListExpectations("active")
	if err != nil {
		step.Status = "fail"
		step.Evidence = err.Error()
		step.FixCmd = "landline cases health"
		return step
	}
	inert := []string{}
	for _, ex := range list {
		if strings.TrimSpace(ex.EntityKey) == "" || (ex.Mode == "absence" && strings.TrimSpace(ex.ExpectedBy) == "") {
			inert = append(inert, ex.ID)
		}
	}
	if len(inert) > 0 {
		step.Status = "fail"
		step.Evidence = fmt.Sprintf("%d active expectation(s) inert (missing entity_key or expected_by): %s", len(inert), strings.Join(inert, ", "))
		step.FixCmd = "Fix expectations with non-empty entity_key, match_expr, expected_by and re-ingest via landline cases ingest"
		return step
	}
	step.Status = "pass"
	step.Evidence = fmt.Sprintf("%d active expectation(s), 0 inert rows", len(list))
	return step
}

func probeLifeMap(dir string) OnboardingStep {
	step := OnboardingStep{
		ID:    "life_map",
		Title: "Living Life Map",
	}
	rep := InspectLifeMap(dir)
	if !rep.Ready {
		step.Status = "fail"
		if len(rep.Errors) > 0 {
			step.Evidence = rep.Errors[0]
		} else {
			step.Evidence = "life-map is incomplete or stale"
		}
		step.FixCmd = fmt.Sprintf("landline lifeline map lint --dir %q", dir)
		return step
	}
	step.Status = "pass"
	step.Evidence = fmt.Sprintf("%d entities, %d dated decision(s), updated %dd ago",
		rep.Counts["total"], rep.DecisionsCount, rep.StaleDays)
	return step
}

func probeHistoricalBackfill(st *Store, dir string) OnboardingStep {
	step := OnboardingStep{
		ID:    "historical_backfill",
		Title: "Historical Analysis",
	}
	if st == nil {
		step.Status = "fail"
		step.Evidence = "life.db unavailable"
		step.FixCmd = fmt.Sprintf("landline lifeline init --dir %q", dir)
		return step
	}
	completedAt := firstNonEmpty(st.GetKV("backfill.completed_at"), st.GetKV("cursor.backfill_completed_at"))
	if completedAt == "" {
		step.Status = "fail"
		step.Evidence = "historical analysis not completed yet"
		step.FixCmd = "Click Run Historical Analysis in #lifeline or run backfill_cmd"
		return step
	}
	if trunc := strings.ToLower(strings.TrimSpace(st.GetKV("backfill.truncated"))); trunc == "1" || trunc == "true" {
		step.Status = "fail"
		step.Evidence = "backfill is marked truncated; rerun full historical window"
		step.FixCmd = "Run full historical analysis without artificial truncation"
		return step
	}
	reportPath := st.GetKV("backfill.report_path")
	if reportPath == "" {
		if matches, _ := filepath.Glob(filepath.Join(dir, "reports", "baseline-*.md")); len(matches) > 0 {
			sort.Strings(matches)
			reportPath = matches[len(matches)-1]
		}
	}
	if reportPath == "" {
		step.Status = "fail"
		step.Evidence = "completed timestamp present, but baseline report file missing under reports/"
		step.FixCmd = "Run historical analysis to generate reports/baseline-YYYY-MM-DD.md"
		return step
	}
	if info, err := os.Stat(reportPath); err != nil || info.Size() == 0 {
		step.Status = "fail"
		step.Evidence = "baseline report missing or empty: " + filepath.Base(reportPath)
		step.FixCmd = "Run historical analysis to regenerate " + filepath.Base(reportPath)
		return step
	}
	// Verify at least 1 source high-water cursor is stamped.
	st.mu.Lock()
	var cursorCount int
	_ = st.DB.QueryRow(`SELECT COUNT(*) FROM kv WHERE k LIKE 'cursor.%' AND k != 'cursor.backfill_completed_at' AND v != ''`).Scan(&cursorCount)
	st.mu.Unlock()
	if cursorCount == 0 {
		step.Status = "fail"
		step.Evidence = "report exists, but 0 source high-water cursors stamped in kv"
		step.FixCmd = "Ingest high-water cursor records via landline cases ingest"
		return step
	}
	step.Status = "pass"
	step.Evidence = fmt.Sprintf("completed, report %s, %d high-water cursor(s)", filepath.Base(reportPath), cursorCount)
	return step
}

func probeBenchmarkAndPlaybooks(dir string) OnboardingStep {
	step := OnboardingStep{
		ID:    "benchmark_and_playbooks",
		Title: "Gate Rubric & Playbooks",
	}
	gatePath := filepath.Join(dir, "models", "active_gate.json")
	rawGate, err := os.ReadFile(gatePath)
	if err != nil {
		step.Status = "fail"
		step.Evidence = "models/active_gate.json missing"
		step.FixCmd = fmt.Sprintf("landline lifeline rollback gate v1 --dir %q", dir)
		return step
	}
	var gm struct {
		GateVersion string `json:"gate_version"`
	}
	if json.Unmarshal(rawGate, &gm) != nil || strings.TrimSpace(gm.GateVersion) == "" {
		step.Status = "fail"
		step.Evidence = "models/active_gate.json missing valid gate_version"
		step.FixCmd = fmt.Sprintf("landline lifeline rollback gate v1 --dir %q", dir)
		return step
	}
	if info, err := os.Stat(filepath.Join(dir, "models", "RUBRIC.md")); err != nil || info.Size() == 0 {
		step.Status = "fail"
		step.Evidence = "models/RUBRIC.md missing or empty"
		step.FixCmd = fmt.Sprintf("landline lifeline init --dir %q", dir)
		return step
	}
	playbooks, _ := filepath.Glob(filepath.Join(dir, "playbooks", "*.md"))
	if len(playbooks) == 0 {
		step.Status = "fail"
		step.Evidence = "no *.md playbooks found in playbooks/"
		step.FixCmd = fmt.Sprintf("Add at least one playbook markdown file in %q", filepath.Join(dir, "playbooks"))
		return step
	}
	step.Status = "pass"
	step.Evidence = fmt.Sprintf("active gate %s, RUBRIC.md + %d playbook(s)", gm.GateVersion, len(playbooks))
	return step
}

func probeMasterThreadAndUI(st *Store, dir string) OnboardingStep {
	step := OnboardingStep{
		ID:    "master_thread_and_ui",
		Title: "Telemetry & Control Plane",
	}
	if info, err := os.Stat(filepath.Join(dir, "QUEUE.md")); err != nil || info.Size() == 0 {
		step.Status = "fail"
		step.Evidence = "QUEUE.md missing or empty"
		step.FixCmd = fmt.Sprintf("landline lifeline tick --dir %q", dir)
		return step
	}
	for _, tf := range []string{"quota.json", "resources.json"} {
		b, err := os.ReadFile(filepath.Join(dir, "telemetry", tf))
		if err != nil {
			step.Status = "fail"
			step.Evidence = "telemetry/" + tf + " missing"
			step.FixCmd = fmt.Sprintf("landline lifeline tick --dir %q --sync-collectors", dir)
			return step
		}
		var obj map[string]any
		if json.Unmarshal(b, &obj) != nil {
			step.Status = "fail"
			step.Evidence = "telemetry/" + tf + " is not valid JSON"
			step.FixCmd = fmt.Sprintf("landline lifeline tick --dir %q --sync-collectors", dir)
			return step
		}
	}
	factCount := 0
	if st != nil {
		st.mu.Lock()
		_ = st.DB.QueryRow(`SELECT COUNT(*) FROM facts WHERE superseded_by=''`).Scan(&factCount)
		st.mu.Unlock()
	}
	if factCount == 0 {
		step.Status = "fail"
		step.Evidence = "0 active facts indexed in FTS5 facts table"
		step.FixCmd = fmt.Sprintf("landline lifeline tick --dir %q --sync-collectors", dir)
		return step
	}
	step.Status = "pass"
	step.Evidence = fmt.Sprintf("QUEUE.md, quota + resources telemetry valid, %d FTS5 fact(s)", factCount)
	return step
}

func probeSteadyStateActive(st *Store, dir string) OnboardingStep {
	step := OnboardingStep{
		ID:    "steady_state_active",
		Title: "Autonomous Steady State",
	}
	if st == nil {
		step.Status = "fail"
		step.Evidence = "life.db unavailable"
		step.FixCmd = fmt.Sprintf("landline lifeline init --dir %q", dir)
		return step
	}
	d := st.CheckDaemonStatus()
	if !d.Running {
		step.Status = "fail"
		step.Evidence = "Shepherd daemon is not running"
		step.FixCmd = fmt.Sprintf("landline lifeline serve --dir %q", dir)
		return step
	}
	st.mu.Lock()
	var activeOrDone, actorRuns int
	_ = st.DB.QueryRow(`SELECT COUNT(*) FROM cases WHERE status IN ('running','waiting','done')`).Scan(&activeOrDone)
	_ = st.DB.QueryRow(`SELECT COUNT(*) FROM runs WHERE role IN ('actor','verifier')`).Scan(&actorRuns)
	st.mu.Unlock()
	if activeOrDone == 0 && actorRuns == 0 {
		step.Status = "fail"
		step.Evidence = "0 cases running/waiting/done and 0 actor runs (autonomous loop unproven)"
		step.FixCmd = fmt.Sprintf("landline lifeline tick --dir %q", dir)
		return step
	}
	step.Status = "pass"
	step.Evidence = fmt.Sprintf("daemon pid %d active, %d executing/completed case(s), %d actor run(s)", d.PID, activeOrDone, actorRuns)
	return step
}

func firstToken(cmd string) string {
	fields := strings.Fields(cmd)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

func commandExecutable(cmd string) bool {
	tok := firstToken(cmd)
	if tok == "" {
		return false
	}
	if strings.Contains(tok, "/") {
		info, err := os.Stat(ExpandDir(tok))
		return err == nil && !info.IsDir() && info.Mode().Perm()&0o111 != 0
	}
	_, err := exec.LookPath(tok)
	return err == nil
}
