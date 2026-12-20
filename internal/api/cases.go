package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/delty/landline/internal/cases"
	"github.com/delty/landline/internal/store"
)

// casesModules stores UI module toggles for Autonomous Cases.
type casesModules struct {
	Backfill      bool `json:"backfill"`
	RealtimeGate  bool `json:"realtime_gate"`
	FastLane      bool `json:"fast_lane"`
	GoalsScout    bool `json:"goals_scout"`
	CostResources bool `json:"cost_resources"`
}

func defaultCasesModules() casesModules {
	return casesModules{
		Backfill:      true,
		RealtimeGate:  true,
		FastLane:      true,
		GoalsScout:    true,
		CostResources: true,
	}
}

func (s *Server) lifelineFeatureEnabled() bool {
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("LANDLINE_ENABLE_LIFELINE"))); v == "1" || v == "true" || v == "on" {
		return true
	}
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("LANDLINE_ENABLE_LIFELINE"))); v == "0" || v == "false" || v == "off" {
		return false
	}
	if s.S != nil && (s.S.Get("lifeline.feature") == "1" || s.S.Get("cases.enabled") == "1") {
		return true
	}
	return false
}

func (s *Server) lifelineGate(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.lifelineFeatureEnabled() {
			fail(w, 404, "Lifeline is disabled", "Set LANDLINE_ENABLE_LIFELINE=1 to enable experimental Lifeline features")
			return
		}
		h(w, r)
	}
}

func (s *Server) casesRoutes(mux *http.ServeMux) {
	// Primary /v1/lifeline/* endpoints plus backward-compatible /v1/cases/* aliases.
	// Gated behind LANDLINE_ENABLE_LIFELINE=1 (disabled by default for public installs).
	for _, pref := range []string{"/v1/cases", "/v1/lifeline"} {
		mux.HandleFunc(pref+"/status", s.admin(s.lifelineGate(s.casesStatus)))
		mux.HandleFunc(pref+"/onboarding", s.admin(s.lifelineGate(s.casesOnboarding)))
		mux.HandleFunc(pref+"/map/events", s.admin(s.lifelineGate(s.casesMapEvents)))
		mux.HandleFunc(pref+"/map/prune", s.admin(s.lifelineGate(s.casesMapPrune)))
		mux.HandleFunc(pref+"/map", s.admin(s.lifelineGate(s.casesMap)))
		mux.HandleFunc(pref+"/enable", s.admin(s.lifelineGate(s.casesEnable)))
		mux.HandleFunc(pref+"/daemon/start", s.admin(s.lifelineGate(s.casesDaemonStart)))
		mux.HandleFunc(pref+"/list", s.admin(s.lifelineGate(s.casesList)))
		mux.HandleFunc(pref+"/goals", s.admin(s.lifelineGate(s.casesGoals)))
		mux.HandleFunc(pref+"/runs", s.admin(s.lifelineGate(s.casesRuns)))
		mux.HandleFunc(pref+"/facts", s.admin(s.lifelineGate(s.casesFacts)))
		mux.HandleFunc(pref+"/improvements", s.admin(s.lifelineGate(s.casesImprovements)))
		mux.HandleFunc(pref+"/notifications", s.admin(s.lifelineGate(s.casesNotifications)))
		mux.HandleFunc(pref+"/backfill/start", s.admin(s.lifelineGate(s.casesBackfillStart)))
		mux.HandleFunc(pref+"/", s.admin(s.lifelineGate(s.casesItem)))
	}
}

// casesDaemonCmd can be overridden in unit tests to inject a mock daemon command.
var casesDaemonCmd func(dir string) *exec.Cmd

func (s *Server) casesDir() string {
	if d := strings.TrimSpace(s.S.Get("cases.dir")); d != "" {
		return cases.ExpandDir(d)
	}
	return cases.DefaultDir()
}

func (s *Server) casesEnabled() bool {
	if !s.lifelineFeatureEnabled() {
		return false
	}
	if s.S.Get("cases.enabled") == "1" {
		return true
	}
	// If LANDLINE_LIFELINE_DIR or LANDLINE_LIFE_DIR points at an existing life.db, treat as enabled unless explicitly disabled ("0").
	if s.S.Get("cases.enabled") == "0" {
		return false
	}
	for _, envKey := range []string{"LANDLINE_LIFELINE_DIR", "LANDLINE_LIFE_DIR"} {
		if d := strings.TrimSpace(os.Getenv(envKey)); d != "" {
			if _, err := os.Stat(filepath.Join(cases.ExpandDir(d), "life.db")); err == nil {
				return true
			}
		}
	}
	return false
}

func (s *Server) casesModulesCfg() casesModules {
	m := defaultCasesModules()
	s.S.GetJSON("cases.modules", &m)
	return m
}

func (s *Server) openCasesStore() (*cases.Store, error) {
	if !s.casesEnabled() {
		return nil, &apiErr{400, "cases_not_enabled", "Lifeline is not enabled yet", "Enable it in the Lifeline tab or run: landline lifeline init", false}
	}
	return cases.Open(s.casesDir())
}

func (s *Server) buildCasesStatus() map[string]any {
	enabled := s.casesEnabled()
	dir := s.casesDir()
	dbPath := filepath.Join(dir, "life.db")
	_, statErr := os.Stat(dbPath)
	dbExists := statErr == nil

	out := map[string]any{
		"enabled":     enabled,
		"dir":         dir,
		"default_dir": cases.DefaultDir(),
		"db_exists":   dbExists,
		"modules":     s.casesModulesCfg(),
		"daemon":      cases.DaemonStatus{},
		"health": cases.HealthReport{
			OK:              !enabled,
			SchemaVersion:   cases.SchemaVersion,
			SQLiteIntegrity: "not_initialized",
			Issues:          []string{},
		},
		"scorecard": cases.Scorecard{
			WindowDays: 7,
			ZeroDefect: true,
			ByMandate:  map[string]int{cases.MandateCreate: 0, cases.MandateProtect: 0, cases.MandateCompound: 0},
		},
		"quota": cases.QuotaSummary{
			DailyCapUSD: 5.0,
			PacingBand:  "normal",
			Harnesses:   []cases.HarnessQuota{},
			TopBurners:  []cases.QuotaBurnerItem{},
		},
		"resources": cases.ResourcesSummary{
			RAMStatus: "unknown",
			Raw:       map[string]any{},
		},
		"backfill": map[string]any{
			"status":       "idle",
			"started_at":   "",
			"completed_at": "",
			"last_error":   "",
			"report_path":  "",
		},
		"counts_by_bucket": map[string]int{
			"needs_you":   0,
			"working_now": 0,
			"verifying":   0,
			"scheduled":   0,
			"done":        0,
			"dropped":     0,
		},
		"cases_overview":  []cases.Case{},
		"notifications":   []cases.NotificationSummary{},
		"jobs_summary":    []cases.JobSummary{},
		"recent_activity": []cases.RecentActivityItem{},
	}

	if !enabled || !dbExists {
		out["onboarding"] = cases.EvaluateOnboarding(nil, dir)
		return out
	}
	st, err := cases.Open(dir)
	if err != nil {
		out["health"] = cases.HealthReport{
			OK:              false,
			SchemaVersion:   cases.SchemaVersion,
			SQLiteIntegrity: "error",
			Issues:          []string{err.Error()},
		}
		out["onboarding"] = cases.EvaluateOnboarding(nil, dir)
		return out
	}
	defer st.Close()

	out["daemon"] = st.CheckDaemonStatus()
	out["health"] = st.Health()
	out["scorecard"] = st.Scorecard(7)
	out["quota"] = st.QuotaSummary()
	out["resources"] = st.ResourcesSummary()
	out["onboarding"] = cases.EvaluateOnboarding(st, dir)
	overview, bucketCounts := st.BuildCasesOverview(200)
	out["counts_by_bucket"] = bucketCounts
	out["cases_overview"] = overview
	if notifs, nerr := st.ListNotifications("", 30); nerr == nil {
		out["notifications"] = notifs
	}
	out["jobs_summary"] = st.BuildJobsSummary()
	out["recent_activity"] = st.ListRecentActivity(15)
	if jobs, jerr := st.ListJobs(); jerr == nil {
		out["jobs"] = jobs
	} else {
		out["jobs"] = []cases.Job{}
	}

	completedAt := firstNonEmpty(st.GetKV("backfill.completed_at"), st.GetKV("cursor.backfill_completed_at"))
	reportPath := st.GetKV("backfill.report_path")
	if reportPath == "" {
		if matches, _ := filepath.Glob(filepath.Join(st.Dir, "reports", "baseline-*.md")); len(matches) > 0 {
			sort.Strings(matches)
			reportPath = matches[len(matches)-1]
		}
	}
	bfStatus := "idle"
	if completedAt != "" {
		bfStatus = "completed"
	}
	bf := map[string]any{
		"status":       bfStatus,
		"started_at":   st.GetKV("backfill.started_at"),
		"completed_at": completedAt,
		"last_error":   "",
		"report_path":  reportPath,
	}
	if j := st.GetJob("backfill"); j != nil {
		status := j.LastStatus
		if status == "running" && j.LockPID > 1 && syscall.Kill(j.LockPID, 0) != nil {
			status = "stopped"
		}
		if status != "" {
			bf["status"] = status
		}
		bf["last_error"] = j.LastError
	}
	out["backfill"] = bf
	return out
}

func (s *Server) casesStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		fail(w, 405, "use GET", "")
		return
	}
	writeJSON(w, 200, s.buildCasesStatus())
}

func (s *Server) casesOnboarding(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		fail(w, 405, "use GET", "")
		return
	}
	writeJSON(w, 200, cases.EvaluateOnboarding(nil, s.casesDir()))
}

func (s *Server) casesMap(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		fail(w, 405, "use GET", "")
		return
	}
	if rel := strings.TrimSpace(r.URL.Query().Get("path")); rel != "" {
		doc, err := cases.ReadLifeMapFile(s.casesDir(), rel)
		if err != nil {
			code := 400
			if strings.Contains(err.Error(), "not found") {
				code = 404
			}
			fail(w, code, err.Error(), "pass a relative path inside life-map/ such as INDEX.md or entities/projects/<file>.md")
			return
		}
		writeJSON(w, 200, doc)
		return
	}
	writeJSON(w, 200, cases.InspectLifeMap(s.casesDir()))
}

func (s *Server) casesMapEvents(w http.ResponseWriter, r *http.Request) {
	if !s.casesEnabled() {
		writeErr(w, &apiErr{400, "cases_not_enabled", "Lifeline is not enabled yet", "Enable it in the Lifeline tab or run: landline lifeline init", false})
		return
	}
	dir := s.casesDir()
	switch r.Method {
	case http.MethodGet:
		events, _ := cases.ParseLifeMapEvents(dir, time.Now())
		expired := 0
		for _, ev := range events {
			if ev.State == "expired" {
				expired++
			}
		}
		writeJSON(w, 200, map[string]any{
			"events":        events,
			"count":         len(events),
			"expired_count": expired,
		})
	case http.MethodPost:
		var ev cases.LifeMapEvent
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err := json.Unmarshal(body, &ev); err != nil {
			fail(w, 400, "body is not valid JSON", "send {\"title\":\"...\",\"start_date\":\"YYYY-MM-DD\"}")
			return
		}
		created, err := cases.UpsertLifeMapEvent(dir, ev)
		if err != nil {
			fail(w, 400, err.Error(), "")
			return
		}
		writeJSON(w, 200, map[string]any{
			"ok":      true,
			"created": created,
			"map":     cases.InspectLifeMap(dir),
		})
	default:
		fail(w, 405, "use GET or POST", "")
	}
}

func (s *Server) casesMapPrune(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		fail(w, 405, "use POST", "")
		return
	}
	if !s.casesEnabled() {
		writeErr(w, &apiErr{400, "cases_not_enabled", "Lifeline is not enabled yet", "Enable it in the Lifeline tab or run: landline lifeline init", false})
		return
	}
	dir := s.casesDir()
	pruned, err := cases.PruneExpiredLifeEvents(dir, time.Now())
	if err != nil {
		fail(w, 500, err.Error(), "")
		return
	}
	writeJSON(w, 200, map[string]any{
		"ok":     true,
		"pruned": pruned,
		"map":    cases.InspectLifeMap(dir),
	})
}

func (s *Server) casesEnable(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		fail(w, 405, "use POST", "")
		return
	}
	var req struct {
		Enabled       *bool         `json:"enabled"`
		Dir           string        `json:"dir"`
		Modules       *casesModules `json:"modules"`
		RefreshSkills *bool         `json:"refresh_skills"`
		StartDaemon   *bool         `json:"start_daemon"`
	}
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if len(body) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			fail(w, 400, "body is not valid JSON", "send {\"enabled\":true,\"dir\":\"~/lifeline\"}")
			return
		}
	}
	enable := true
	if req.Enabled != nil {
		enable = *req.Enabled
	}
	if req.Modules != nil {
		s.S.SetJSON("cases.modules", *req.Modules)
	}
	if !enable {
		s.S.Set("cases.enabled", "0")
		writeJSON(w, 200, s.buildCasesStatus())
		return
	}

	dir := strings.TrimSpace(req.Dir)
	if dir == "" {
		dir = s.casesDir()
	} else {
		dir = cases.ExpandDir(dir)
	}
	if _, err := cases.InitDir(dir); err != nil {
		fail(w, 500, "could not initialize Lifeline directory: "+err.Error(), "check permissions on "+dir)
		return
	}
	s.S.Set("cases.dir", dir)
	s.S.Set("cases.enabled", "1")
	if req.Modules == nil && s.S.Get("cases.modules") == "" {
		s.S.SetJSON("cases.modules", defaultCasesModules())
	}
	if req.RefreshSkills == nil || *req.RefreshSkills {
		s.RefreshSkills()
	}
	if req.StartDaemon != nil && *req.StartDaemon {
		if _, _, derr := s.startCasesDaemon(dir); derr != nil {
			s.S.Log("warn", "cases", "lifeline daemon start failed on enable", map[string]any{"dir": dir, "err": derr.Error()})
		}
	}
	s.S.Log("info", "cases", "lifeline enabled", map[string]any{"dir": dir})
	writeJSON(w, 200, s.buildCasesStatus())
}

func (s *Server) startCasesDaemon(dir string) (bool, cases.DaemonStatus, error) {
	st, err := cases.Open(dir)
	if err != nil {
		return false, cases.DaemonStatus{}, err
	}
	ds := st.CheckDaemonStatus()
	_ = st.Close()
	if ds.Running {
		return false, ds, nil
	}

	var cmd *exec.Cmd
	if casesDaemonCmd != nil {
		cmd = casesDaemonCmd(dir)
	} else {
		exe, _ := os.Executable()
		if exe == "" || strings.HasSuffix(filepath.Base(exe), ".test") {
			exe, _ = exec.LookPath("landline")
		}
		if exe == "" {
			return false, ds, fmt.Errorf("landline executable not found for background daemon start")
		}
		cmd = exec.Command(exe, "lifeline", "serve", "--dir", dir)
	}

	_ = os.MkdirAll(filepath.Join(dir, "reports"), 0o700)
	logFile, err := os.OpenFile(filepath.Join(dir, "reports", "shepherd.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return false, ds, fmt.Errorf("open shepherd log: %w", err)
	}
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "LANDLINE_LIFELINE_DIR="+dir, "LANDLINE_LIFE_DIR="+dir)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		logFile.Close()
		return false, ds, fmt.Errorf("start landline lifeline serve: %w", err)
	}
	logFile.Close()
	go func() { _ = cmd.Wait() }()

	// Poll briefly so the returned DaemonStatus reflects the started PID immediately.
	deadline := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if st2, oerr := cases.Open(dir); oerr == nil {
			ds = st2.CheckDaemonStatus()
			_ = st2.Close()
			if ds.Running {
				return true, ds, nil
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return true, cases.DaemonStatus{Running: syscall.Kill(cmd.Process.Pid, 0) == nil, PID: cmd.Process.Pid}, nil
}

func (s *Server) casesDaemonStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		fail(w, 405, "use POST", "")
		return
	}
	if !s.casesEnabled() {
		writeErr(w, &apiErr{400, "cases_not_enabled", "Lifeline is not enabled yet", "Enable it in the Lifeline tab or run: landline lifeline init", false})
		return
	}
	started, ds, err := s.startCasesDaemon(s.casesDir())
	if err != nil {
		fail(w, 500, err.Error(), "run: landline lifeline serve --dir "+s.casesDir())
		return
	}
	writeJSON(w, 200, map[string]any{
		"ok":      true,
		"started": started,
		"daemon":  ds,
	})
}

func (s *Server) casesList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		fail(w, 405, "use GET", "")
		return
	}
	st, err := s.openCasesStore()
	if err != nil {
		writeErr(w, err)
		return
	}
	defer st.Close()

	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	list, err := st.ListCases(cases.CaseFilter{
		Status:  q.Get("status"),
		Mandate: q.Get("mandate"),
		GoalID:  q.Get("goal_id"),
		Limit:   limit,
	})
	if err != nil {
		fail(w, 500, err.Error(), "")
		return
	}
	bucketCounts := map[string]int{
		"needs_you": 0, "working_now": 0, "verifying": 0, "scheduled": 0, "done": 0, "dropped": 0,
	}
	for i := range list {
		hv := st.BuildCaseHumanView(list[i])
		list[i].Human = &hv
		bucketCounts[hv.Bucket]++
	}
	writeJSON(w, 200, map[string]any{
		"cases":            list,
		"counts":           st.CaseCounts(),
		"counts_by_bucket": bucketCounts,
	})
}

func (s *Server) casesItem(w http.ResponseWriter, r *http.Request) {
	rel := r.URL.Path
	switch {
	case strings.HasPrefix(rel, "/v1/lifeline/"):
		rel = strings.TrimPrefix(rel, "/v1/lifeline/")
	default:
		rel = strings.TrimPrefix(rel, "/v1/cases/")
	}
	rel = strings.Trim(rel, "/")
	if rel == "" {
		fail(w, 404, "case id required", "use GET /v1/cases/list or GET /v1/cases/<id>")
		return
	}
	parts := strings.Split(rel, "/")
	id := parts[0]
	if strings.Contains(r.URL.RawPath, "..") || strings.Contains(rel, "..") {
		fail(w, 400, "invalid case id", "case id must contain only letters, digits, hyphens, and underscores")
		return
	}

	st, err := s.openCasesStore()
	if err != nil {
		writeErr(w, err)
		return
	}
	defer st.Close()

	// GET /v1/lifeline/{id}/summary (and /v1/cases/{id}/summary)
	if len(parts) == 2 && parts[1] == "summary" {
		if r.Method != http.MethodGet {
			fail(w, 405, "use GET", "")
			return
		}
		if !cases.IsValidCaseID(id) {
			fail(w, 400, "invalid case id", "case id must contain only letters, digits, hyphens, and underscores")
			return
		}
		if _, gerr := st.GetCase(id); gerr != nil {
			fail(w, 404, gerr.Error(), "")
			return
		}
		sum, serr := st.ReadCaseSummary(id)
		if serr != nil {
			fail(w, 400, serr.Error(), "")
			return
		}
		writeJSON(w, 200, sum)
		return
	}

	// POST /v1/cases/{id}/action
	if len(parts) == 2 && parts[1] == "action" {
		if r.Method != http.MethodPost {
			fail(w, 405, "use POST", "")
			return
		}
		var in cases.ActionInput
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err := json.Unmarshal(body, &in); err != nil {
			fail(w, 400, "body is not valid JSON", "send {\"action\":\"approve|skip|defer|drop|retry|feedback|complete\"}")
			return
		}
		c, err := st.ApplyAction(id, in)
		if err != nil {
			fail(w, 400, err.Error(), "")
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "case": c})
		return
	}

	if len(parts) != 1 || r.Method != http.MethodGet {
		fail(w, 404, "unknown cases endpoint", "")
		return
	}
	c, err := st.GetCase(id)
	if err != nil {
		fail(w, 404, err.Error(), "")
		return
	}
	hv := st.BuildCaseHumanView(*c)
	c.Human = &hv
	events, _ := st.ListEvents(id, 200)
	effects, _ := st.ListEffects(id)
	runs, _ := st.ListRuns(id, "", 50)
	children, _ := st.ListCases(cases.CaseFilter{Parent: id, Limit: 100})
	notifs, _ := st.ListNotifications(id, 20)
	writeJSON(w, 200, map[string]any{
		"case":          c,
		"events":        events,
		"effects":       effects,
		"runs":          runs,
		"children":      children,
		"notifications": notifs,
	})
}

func (s *Server) casesNotifications(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		fail(w, 405, "use GET", "")
		return
	}
	st, err := s.openCasesStore()
	if err != nil {
		writeErr(w, err)
		return
	}
	defer st.Close()
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	list, err := st.ListNotifications(q.Get("case_id"), limit)
	if err != nil {
		fail(w, 500, err.Error(), "")
		return
	}
	writeJSON(w, 200, map[string]any{
		"notifications": list,
	})
}

func (s *Server) casesGoals(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		fail(w, 405, "use GET", "")
		return
	}
	st, err := s.openCasesStore()
	if err != nil {
		writeErr(w, err)
		return
	}
	defer st.Close()
	writeJSON(w, 200, map[string]any{
		"goals":     st.Goals(),
		"scorecard": st.Scorecard(7),
	})
}

func (s *Server) casesRuns(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		fail(w, 405, "use GET", "")
		return
	}
	st, err := s.openCasesStore()
	if err != nil {
		writeErr(w, err)
		return
	}
	defer st.Close()

	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	runs, err := st.ListRuns(q.Get("case_id"), q.Get("harness"), limit)
	if err != nil {
		fail(w, 500, err.Error(), "")
		return
	}
	var totalAPI, totalSub float64
	for _, run := range runs {
		totalAPI += run.APIUSD
		totalSub += run.EstSubUSD
	}
	quota := st.QuotaSummary()
	writeJSON(w, 200, map[string]any{
		"runs": runs,
		"summary": map[string]any{
			"total_runs":  len(runs),
			"api_usd":     totalAPI,
			"est_sub_usd": totalSub,
			"by_harness":  quota.Harnesses,
			"top_burners": quota.TopBurners,
		},
	})
}

func (s *Server) casesFacts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		fail(w, 405, "use GET", "")
		return
	}
	st, err := s.openCasesStore()
	if err != nil {
		writeErr(w, err)
		return
	}
	defer st.Close()

	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	query := strings.TrimSpace(q.Get("q"))
	facts, err := st.RecallFacts(query, q.Get("topic"), q.Get("kind"), limit)
	if err != nil {
		fail(w, 500, err.Error(), "")
		return
	}
	writeJSON(w, 200, map[string]any{
		"query": query,
		"facts": facts,
	})
}

func (s *Server) casesImprovements(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		fail(w, 405, "use GET", "")
		return
	}
	st, err := s.openCasesStore()
	if err != nil {
		writeErr(w, err)
		return
	}
	defer st.Close()

	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	imps, err := st.ListImprovements(q.Get("scope"), q.Get("status"), limit)
	if err != nil {
		fail(w, 500, err.Error(), "")
		return
	}
	writeJSON(w, 200, map[string]any{
		"improvements": imps,
	})
}

func (s *Server) casesBackfillStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		fail(w, 405, "use POST", "")
		return
	}
	st, err := s.openCasesStore()
	if err != nil {
		writeErr(w, err)
		return
	}
	defer st.Close()

	var req struct {
		Months int     `json:"months"`
		MaxUSD float64 `json:"max_usd"`
	}
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if len(body) > 0 {
		_ = json.Unmarshal(body, &req)
	}
	if req.Months <= 0 {
		req.Months = 12
	}
	if req.MaxUSD <= 0 {
		req.MaxUSD = 2.0
	}

	if j := st.GetJob("backfill"); j != nil && j.LastStatus == "running" && j.LockPID > 1 && syscall.Kill(j.LockPID, 0) == nil {
		writeJSON(w, 200, map[string]any{
			"ok":      true,
			"started": false,
			"status":  "running",
			"job":     "backfill",
			"pid":     j.LockPID,
			"note":    "historical analysis is already running",
		})
		return
	}

	cfg := cases.LoadConfig(st.Dir)
	scriptPath := filepath.Join(st.Dir, "scripts", "backfill_history.py")
	starterPath := filepath.Join(st.Dir, "scripts", "backfill_starter.py")
	var cmd *exec.Cmd
	if strings.TrimSpace(cfg.BackfillCmd) != "" {
		fullCmd := fmt.Sprintf("%s --months %d --max-usd %.2f --ingest", strings.TrimSpace(cfg.BackfillCmd), req.Months, req.MaxUSD)
		cmd = exec.Command("/bin/sh", "-c", fullCmd)
	} else if _, err := os.Stat(scriptPath); err == nil {
		cmd = exec.Command("python3", scriptPath, "--months", fmt.Sprint(req.Months), "--max-usd", fmt.Sprintf("%.2f", req.MaxUSD), "--ingest")
	} else if _, err := os.Stat(starterPath); err == nil {
		cmd = exec.Command("python3", starterPath, "--months", fmt.Sprint(req.Months), "--max-usd", fmt.Sprintf("%.2f", req.MaxUSD), "--ingest")
	} else {
		writeJSON(w, 200, map[string]any{
			"ok":      true,
			"started": false,
			"status":  "unconfigured",
			"job":     "backfill",
			"note":    "configure backfill_cmd in config.yaml or place a collector at " + scriptPath,
		})
		return
	}

	_ = os.MkdirAll(filepath.Join(st.Dir, "reports"), 0o700)
	logFile, err := os.OpenFile(filepath.Join(st.Dir, "reports", "backfill.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		fail(w, 500, "cannot open backfill log: "+err.Error(), "")
		return
	}
	cmd.Dir = st.Dir
	cmd.Env = append(os.Environ(), "LANDLINE_LIFELINE_DIR="+st.Dir, "LANDLINE_LIFE_DIR="+st.Dir)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := cmd.Start(); err != nil {
		logFile.Close()
		fail(w, 500, "could not start backfill collector: "+err.Error(), "")
		return
	}
	nowStr := cases.Now()
	_ = st.SetKV("backfill.started_at", nowStr)
	_ = st.UpsertJob(cases.Job{
		JobName:    "backfill",
		LockPID:    cmd.Process.Pid,
		LastStatus: "running",
		UpdatedAt:  nowStr,
	})
	dir := st.Dir
	pid := cmd.Process.Pid
	go func() {
		werr := cmd.Wait()
		logFile.Close()
		if st2, oerr := cases.Open(dir); oerr == nil {
			status, lastErr := "completed", ""
			if werr != nil {
				status, lastErr = "failed", werr.Error()
			} else {
				_ = st2.SetKV("backfill.completed_at", cases.Now())
			}
			_ = st2.UpsertJob(cases.Job{
				JobName:    "backfill",
				LockPID:    0,
				LastStatus: status,
				LastError:  lastErr,
				UpdatedAt:  cases.Now(),
			})
			_ = st2.Close()
		}
	}()
	writeJSON(w, 200, map[string]any{
		"ok":      true,
		"started": true,
		"status":  "running",
		"job":     "backfill",
		"pid":     pid,
		"started_at": time.Now().UTC().Format(time.RFC3339),
	})
}

// ---- MCP tools for Autonomous Cases (cases_rollback is intentionally CLI-only, NEVER exposed in MCP) ----

func (s *Server) casesTools() []toolBase {
	return []toolBase{
		{
			Name:        "cases_open",
			Description: "Open or deduplicate an Autonomous Case in life.db (mandate: create|protect|compound, priority: p0_now|p1_high|p2_normal|p3_low). Automatically updates QUEUE.md.",
			Schema: obj(map[string]any{
				"title":           str("Short imperative title of the Case"),
				"mandate":         str("create | protect | compound (default protect)"),
				"priority":        str("p0_now | p1_high | p2_normal | p3_low (default p2_normal)"),
				"goal_id":         str("Optional goal identifier (e.g. G-focus)"),
				"parent_id":       str("Optional parent Case ID"),
				"blocked_by":      str("Optional blocking Case ID"),
				"option_group_id": str("Optional mutual-exclusion group to prevent conflicting holds/bookings"),
				"dedupe_key":      str("Optional unique key among open Cases to avoid duplicates"),
				"due_at":          str("Optional RFC3339 or YYYY-MM-DD deadline"),
				"defer_until":     str("Optional RFC3339 or YYYY-MM-DD defer timestamp"),
				"wake_entity_key": str("Optional entity key that wakes this Case on matching event"),
				"wake_event_type": str("Optional event type paired with wake_entity_key"),
				"value_usd":       map[string]any{"type": "number", "description": "Optional estimated or verified USD value"},
				"done_criteria":   str("Observable proof required to close this Case"),
				"checklist":       map[string]any{"type": "array", "description": "Optional array of {id, label, check_cmd?, required, status?, evidence?} items"},
				"playbook_ref":    str("Optional playbook file reference"),
				"status":          str("proposed | queued (default queued)"),
			}, "title"),
			ReadOnly: false,
			Scope:    "",
			Run: func(a *store.Agent, args map[string]any) (any, error) {
				st, err := s.openCasesStore()
				if err != nil {
					return nil, err
				}
				defer st.Close()
				valUSD, _ := args["value_usd"].(float64)
				checklistRaw := ""
				if cl, ok := args["checklist"]; ok && cl != nil {
					if b, err := json.Marshal(cl); err == nil {
						checklistRaw = string(b)
					}
				}
				c, created, err := st.OpenCase(cases.Case{
					Title:         asStr(args["title"]),
					Mandate:       asStr(args["mandate"]),
					Priority:      asStr(args["priority"]),
					GoalID:        asStr(args["goal_id"]),
					ParentID:      asStr(args["parent_id"]),
					BlockedBy:     asStr(args["blocked_by"]),
					OptionGroupID: asStr(args["option_group_id"]),
					DedupeKey:     asStr(args["dedupe_key"]),
					DueAt:         asStr(args["due_at"]),
					DeferUntil:    asStr(args["defer_until"]),
					WakeEntityKey: asStr(args["wake_entity_key"]),
					WakeEventType: asStr(args["wake_event_type"]),
					ValueUSD:      valUSD,
					DoneCriteria:  asStr(args["done_criteria"]),
					ChecklistJSON: checklistRaw,
					PlaybookRef:   asStr(args["playbook_ref"]),
					Status:        asStr(args["status"]),
				})
				if err != nil {
					return nil, err
				}
				resp := map[string]any{"ok": true, "created": created, "case": c}
				if hint := cases.LifeMapHint(st.Dir); hint != "" {
					resp["life_map_hint"] = hint
				}
				return resp, nil
			},
		},
		{
			Name:        "cases_map",
			Description: "Read-only access to the living entity-relationship Life Map (INDEX.md, events.md, decisions.md, and entities/{people,orgs,projects,accounts}/*.md). Reality-check proposed Cases against life-map/ before acting.",
			Schema: obj(map[string]any{
				"action": str("status | read | search | lint (default status)"),
				"path":   str("Relative path inside life-map/ when action=read (e.g. INDEX.md, decisions.md, entities/projects/foo.md)"),
				"query":  str("Search query when action=search"),
				"limit":  num("Max search matches (default 25)"),
			}),
			ReadOnly: true,
			Scope:    "",
			Run: func(a *store.Agent, args map[string]any) (any, error) {
				if !s.casesEnabled() {
					return nil, &apiErr{400, "cases_not_enabled", "Lifeline is not enabled yet", "Enable it in the Lifeline tab or run: landline lifeline init", false}
				}
				dir := s.casesDir()
				act := strings.ToLower(firstNonEmpty(asStr(args["action"]), "status"))
				switch act {
				case "status":
					return cases.InspectLifeMap(dir), nil
				case "lint":
					rep := cases.InspectLifeMap(dir)
					return map[string]any{"ready": rep.Ready, "fresh": rep.Fresh, "counts": rep.Counts, "errors": rep.Errors, "warnings": rep.Warnings}, nil
				case "read":
					return cases.ReadLifeMapFile(dir, asStr(args["path"]))
				case "search":
					q := asStr(args["query"])
					return map[string]any{"query": q, "matches": cases.SearchLifeMap(dir, q, limitOf(args, 25, 100))}, nil
				default:
					return nil, fmt.Errorf("unknown cases_map action %q (use status, read, search, or lint)", act)
				}
			},
		},
		{
			Name:        "cases_recall",
			Description: "Search provenance-tagged facts in life.db using SQLite FTS5.",
			Schema: obj(map[string]any{
				"query": str("Full-text search query (leave empty for recent active facts)"),
				"topic": str("Optional topic filter"),
				"kind":  str("Optional kind filter (fact|person|ask|offer|taste|workspace|preference)"),
				"limit": num("Max facts to return (default 20, max 200)"),
			}),
			ReadOnly: true,
			Scope:    "",
			Run: func(a *store.Agent, args map[string]any) (any, error) {
				st, err := s.openCasesStore()
				if err != nil {
					return nil, err
				}
				defer st.Close()
				facts, err := st.RecallFacts(asStr(args["query"]), asStr(args["topic"]), asStr(args["kind"]), limitOf(args, 20, 200))
				if err != nil {
					return nil, err
				}
				return map[string]any{"query": asStr(args["query"]), "facts": facts}, nil
			},
		},
		{
			Name:        "cases_event",
			Description: "Expand a multi-step life event into a parent Case and linked dependency-tree child Cases.",
			Schema: obj(map[string]any{
				"title":   str("Event title"),
				"mandate": str("create | protect | compound (default protect)"),
				"goal_id": str("Optional goal ID"),
				"steps":   strs("Ordered dependency steps; each step is blocked_by the previous one"),
			}, "title"),
			ReadOnly: false,
			Scope:    "",
			Run: func(a *store.Agent, args map[string]any) (any, error) {
				st, err := s.openCasesStore()
				if err != nil {
					return nil, err
				}
				defer st.Close()
				parent, children, err := st.CreateEventTree(asStr(args["title"]), asStr(args["mandate"]), asStr(args["goal_id"]), asList(args["steps"]))
				if err != nil {
					return nil, err
				}
				return map[string]any{"ok": true, "parent": parent, "children": children}, nil
			},
		},
		{
			Name:        "cases_feedback",
			Description: "Record feedback or apply an action (approve, skip, defer, drop, retry, feedback, complete) to an Autonomous Case.",
			Schema: obj(map[string]any{
				"case_id":         str("Case ID (e.g. L-1)"),
				"action":          str("feedback | approve | skip | defer | drop | retry | complete (default feedback)"),
				"note":            str("Feedback note or reason"),
				"scope":           str("this_item | durable_rule (for feedback)"),
				"defer_until":     str("Optional RFC3339 or YYYY-MM-DD when action=defer"),
				"wake_entity_key": str("Optional entity key when action=defer"),
				"wake_event_type": str("Optional event type when action=defer"),
			}, "case_id"),
			ReadOnly: false,
			Scope:    "",
			Run: func(a *store.Agent, args map[string]any) (any, error) {
				st, err := s.openCasesStore()
				if err != nil {
					return nil, err
				}
				defer st.Close()
				act := firstNonEmpty(asStr(args["action"]), "feedback")
				c, err := st.ApplyAction(asStr(args["case_id"]), cases.ActionInput{
					Action:        act,
					Note:          asStr(args["note"]),
					Scope:         asStr(args["scope"]),
					DeferUntil:    asStr(args["defer_until"]),
					WakeEntityKey: asStr(args["wake_entity_key"]),
					WakeEventType: asStr(args["wake_event_type"]),
					Actor:         "agent:" + a.ID,
				})
				if err != nil {
					return nil, err
				}
				return map[string]any{"ok": true, "case": c}, nil
			},
		},
		{
			Name:        "cases_status",
			Description: "Return Autonomous Cases health, open counts, and weekly scorecard.",
			Schema:      obj(map[string]any{}),
			ReadOnly:    true,
			Scope:       "",
			Run: func(a *store.Agent, _ map[string]any) (any, error) {
				st := s.buildCasesStatus()
				if s.casesEnabled() {
					if cs, err := cases.Open(s.casesDir()); err == nil {
						st["counts"] = cs.CaseCounts()
						_ = cs.Close()
					}
				}
				return st, nil
			},
		},
	}
}
