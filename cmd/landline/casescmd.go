package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/delty/landline/internal/cases"
	"github.com/delty/landline/internal/threads"
)

const casesUsage = `usage: landline lifeline <command> [flags]  (alias: landline cases)

  init            initialize a private Lifeline directory (default ~/lifeline, mode 0700, local-only git, life.db)
  serve           run the separate-process Lifeline Shepherd daemon (leases, locks, wakes, collectors, dispatch)
  status          human-readable 4-bucket overview (Waiting On You, Working Now, Scheduled, Done) (--dir, --json)
  tick            run one Shepherd tick immediately (--sync-collectors, --json)
  jobs            list scheduled collector/backup/shepherd jobs (--json)
  health          check life.db integrity, unknown effects, overdue leases, and daemon status
  doctor          run all 11 Lifeline onboarding readiness probes (--strict exits non-zero until 11/11 pass)
  onboard         idempotent onboarding resume: status | next | set-master <thread_id> (--dir, --json)
  map             inspect, lint, search, add, or manage events: status | lint | search <q> | add | events | event-add | prune
  open            open or deduplicate a Lifeline Case
  list            list Lifeline Cases (--status, --mandate, --goal)
  show            inspect one Case with its events, effects, runs, and children
  action          apply approve | skip | defer | drop | retry | feedback | complete to a Case
  dispatch        mark a queued Case running on a harness/thread (--harness, --thread-id)
  next            show next unchecked required checklist item for a Case
  check           verify or update checklist items on a Case (--item, --status, --evidence)
  exit            record a structured Actor exit (completed|tool_unavailable|transient_error|missing_fact|auth_required|policy_blocked|effect_unknown|no_progress)
  verify          independently verify and close a completed waiting Case (--harness, --proof, [--fyi])
  verify-approval independently fact-check a blocked draft before alerting the user (--harness, --summary, --why)
  event           expand a multi-step life event into a dependency tree of Cases
  recall          full-text FTS5 search over provenance-tagged facts
  ingest          ingest collector JSONL records from stdin into life.db
  backup          create and verify an online SQLite backup (--to <dir>)
  rollback        revert config | db | gate | improvement <ref> (CLI-only safety guard)
  replay          run a deterministic synthetic JSONL fixture in isolation
`

func casesCmd(args []string) {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(os.Stderr, casesUsage)
		return
	}
	sub := args[0]
	rest := args[1:]
	switch sub {
	case "init":
		casesInitCmd(rest)
	case "serve":
		casesServeCmd(rest)
	case "status":
		casesStatusCmd(rest)
	case "tick":
		casesTickCmd(rest)
	case "jobs":
		casesJobsCmd(rest)
	case "health":
		casesHealthCmd(rest)
	case "doctor":
		casesDoctorCmd(rest)
	case "onboard":
		casesOnboardCmd(rest)
	case "map":
		casesMapCmd(rest)
	case "open":
		casesOpenCmd(rest)
	case "list":
		casesListCmd(rest)
	case "show":
		casesShowCmd(rest)
	case "action":
		casesActionCmd(rest)
	case "dispatch":
		casesDispatchCmd(rest)
	case "next":
		casesNextCmd(rest)
	case "check":
		casesCheckCmd(rest)
	case "exit":
		casesExitCmd(rest)
	case "verify":
		casesVerifyCmd(rest)
	case "verify-approval":
		casesVerifyApprovalCmd(rest)
	case "event":
		casesEventCmd(rest)
	case "recall":
		casesRecallCmd(rest)
	case "ingest":
		casesIngestCmd(rest)
	case "backup":
		casesBackupCmd(rest)
	case "rollback":
		casesRollbackCmd(rest)
	case "replay":
		casesReplayCmd(rest)
	default:
		bad("unknown cases command %q", sub)
		fmt.Fprint(os.Stderr, casesUsage)
		os.Exit(2)
	}
}

func emitJSON(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func casesInitCmd(args []string) {
	fs := flag.NewFlagSet("cases init", flag.ExitOnError)
	dir := fs.String("dir", cases.DefaultDir(), "private directory for life.db and config")
	asJSON := fs.Bool("json", false, "JSON output")
	_ = fs.Parse(args)

	res, err := cases.InitDir(*dir)
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	if *asJSON {
		emitJSON(res)
		return
	}
	ok("initialized Lifeline in %s", res.Dir)
	ok("database ready at %s", res.DBPath)
	if res.GitReady {
		ok("local-only git ready (push blocked, commit %s)", res.InitialCommit)
	}
}

func configureNativeFallback(sh *cases.Shepherd, dir string) {
	cfg := cases.LoadConfig(dir)
	if cfg.DispatchCmd == "" && cfg.AutoDispatch {
		sh.DispatchFn = func(ctx context.Context, c cases.Case) (string, string, string, error) {
			harness := firstNonEmpty(c.OwnerHarness, cfg.DefaultHarness)
			title := fmt.Sprintf("Case %s: %s", c.ID, c.Title)
			msg := fmt.Sprintf("Execute Autonomous Case %s (%s/%s): %s. Read %s/AGENTS.md, %s/config.yaml, and run `landline cases show %s --dir %s`. Record structured exit with `landline cases exit %s --status <status> --dir %s`.",
				c.ID, c.Mandate, c.Priority, c.Title, dir, dir, c.ID, dir, c.ID, dir)
			tctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
			defer cancel()
			res, err := threads.Create(tctx, harness, title, dir, msg)
			if err != nil {
				return "", "", "", err
			}
			return res.Harness, res.ThreadID, "", nil
		}
	}
	if cfg.NudgeCmd == "" && cfg.AutoDispatch {
		sh.NudgeFunc = func(ctx context.Context, c cases.Case) error {
			if c.OwnerHarness == "" || c.OwnerThreadID == "" {
				return nil
			}
			tctx, cancel := context.WithTimeout(ctx, 60*time.Second)
			defer cancel()
			msg := fmt.Sprintf("Lease check for Case %s (%s): report progress or record structured exit with `landline cases exit %s --status <status> --dir %s`.",
				c.ID, c.Title, c.ID, dir)
			_, err := threads.Send(tctx, c.OwnerHarness, c.OwnerThreadID, c.Title, msg)
			return err
		}
	}
}

func casesServeCmd(args []string) {
	fs := flag.NewFlagSet("cases serve", flag.ExitOnError)
	dir := fs.String("dir", cases.DefaultDir(), "private directory")
	interval := fs.Duration("interval", 60*time.Second, "shepherd tick interval")
	_ = fs.Parse(args)

	st, err := cases.Open(*dir)
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	defer st.Close()

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	sh := cases.NewShepherd(st)
	configureNativeFallback(sh, st.Dir)
	say("landline lifeline serve running on %s (interval=%s)", st.Dir, interval.String())
	if err := sh.Serve(ctx, *interval); err != nil {
		bad("%v", err)
		os.Exit(1)
	}
}

func casesTickCmd(args []string) {
	fs := flag.NewFlagSet("cases tick", flag.ExitOnError)
	dir := fs.String("dir", cases.DefaultDir(), "private directory")
	syncCols := fs.Bool("sync-collectors", false, "wait for due collectors to finish")
	asJSON := fs.Bool("json", false, "JSON output")
	_ = fs.Parse(args)

	st, err := cases.Open(*dir)
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	defer st.Close()

	sh := cases.NewShepherd(st)
	sh.SyncCollectors = *syncCols
	configureNativeFallback(sh, st.Dir)
	rep, err := sh.Tick(context.Background())
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	if *asJSON {
		emitJSON(rep)
		return
	}
	ok("tick complete (dispatched=%d collectors=%d backup=%v nudged=%d failover=%d woken=%d exp=%d)",
		rep.Dispatched, rep.CollectorsStarted, rep.BackupRan, rep.LeasesNudged, rep.LeasesFailedOver, rep.DeferredWoken, rep.ExpectationsFired)
}

func casesJobsCmd(args []string) {
	fs := flag.NewFlagSet("cases jobs", flag.ExitOnError)
	dir := fs.String("dir", cases.DefaultDir(), "private directory")
	asJSON := fs.Bool("json", false, "JSON output")
	_ = fs.Parse(args)

	st, err := cases.Open(*dir)
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	defer st.Close()

	jobs, err := st.ListJobs()
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	if *asJSON {
		emitJSON(map[string]any{"jobs": jobs})
		return
	}
	for _, j := range jobs {
		fmt.Printf("%-28s %-10s %6ds next=%s err=%s\n", j.JobName, j.LastStatus, j.IntervalSec, j.NextRunAt, j.LastError)
	}
}

func casesDispatchCmd(args []string) {
	fs := flag.NewFlagSet("cases dispatch", flag.ExitOnError)
	dir := fs.String("dir", cases.DefaultDir(), "private directory")
	harness := fs.String("harness", "codex", "harness name")
	threadID := fs.String("thread-id", "", "thread id")
	chromeProfile := fs.String("chrome-profile", "", "optional chrome profile lock")
	leaseMin := fs.Int("lease-min", 15, "lease TTL in minutes")
	asJSON := fs.Bool("json", false, "JSON output")
	_ = fs.Parse(args)
	if fs.NArg() < 1 {
		bad("usage: landline cases dispatch <id> --harness <h> --thread-id <tid>")
		os.Exit(2)
	}
	id := fs.Arg(0)
	st, err := cases.Open(*dir)
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	defer st.Close()
	cfg := cases.LoadConfig(st.Dir)
	c, err := st.DispatchCase(id, *harness, *threadID, *chromeProfile, cfg.MaxActors, time.Duration(*leaseMin)*time.Minute)
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	if *asJSON {
		emitJSON(map[string]any{"ok": true, "case": c})
		return
	}
	ok("dispatched %s -> %s (%s)", c.ID, c.OwnerHarness, c.OwnerThreadID)
}

func casesNextCmd(args []string) {
	fs := flag.NewFlagSet("cases next", flag.ExitOnError)
	dir := fs.String("dir", cases.DefaultDir(), "private directory")
	asJSON := fs.Bool("json", false, "JSON output")
	_ = fs.Parse(args)
	if fs.NArg() < 1 {
		bad("usage: landline cases next <case_id> [--dir <dir>] [--json]")
		os.Exit(2)
	}
	id := fs.Arg(0)
	st, err := cases.Open(*dir)
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	defer st.Close()

	rep, err := st.NextChecklistItem(id)
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	if *asJSON {
		emitJSON(rep)
		return
	}
	if rep.NextItem == nil && rep.ReadyToComplete {
		ok("%s checklist ready (%d/%d required passed)", rep.CaseID, rep.PassedRequired, rep.TotalRequired)
		return
	}
	if rep.NextItem != nil {
		warn("%s next required item [%s]: %s (status=%s)", rep.CaseID, rep.NextItem.ID, rep.NextItem.Label, rep.NextItem.Status)
	}
	for _, r := range rep.BlockingReasons {
		say("  blocker: %s", r)
	}
}

func casesCheckCmd(args []string) {
	fs := flag.NewFlagSet("cases check", flag.ExitOnError)
	dir := fs.String("dir", cases.DefaultDir(), "private directory")
	itemID := fs.String("item", "", "checklist item id (omit to run all check_cmd items)")
	status := fs.String("status", "", "pass | fail | pending (omit to execute check_cmd)")
	evidence := fs.String("evidence", "", "evidence note")
	asJSON := fs.Bool("json", false, "JSON output")
	_ = fs.Parse(args)
	if fs.NArg() < 1 {
		bad("usage: landline cases check <case_id> [--item <id>] [--status pass|fail] [--evidence \"...\"]")
		os.Exit(2)
	}
	id := fs.Arg(0)
	st, err := cases.Open(*dir)
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	defer st.Close()

	rep, err := st.CheckCaseChecklist(context.Background(), id, *itemID, *status, *evidence)
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	if *asJSON {
		emitJSON(rep)
		return
	}
	if rep.ReadyToComplete {
		ok("%s checklist passed (%d/%d required)", rep.CaseID, rep.PassedRequired, rep.TotalRequired)
	} else {
		warn("%s checklist %d/%d required passed (%d blocker(s))", rep.CaseID, rep.PassedRequired, rep.TotalRequired, len(rep.BlockingReasons))
	}
}

func casesExitCmd(args []string) {
	fs := flag.NewFlagSet("cases exit", flag.ExitOnError)
	dir := fs.String("dir", cases.DefaultDir(), "private directory")
	status := fs.String("status", "", "exit_status (completed|tool_unavailable|transient_error|missing_fact|auth_required|policy_blocked|effect_unknown|no_progress)")
	harness := fs.String("harness", "", "actor harness")
	modelTier := fs.String("model-tier", "tier3", "model tier")
	threadID := fs.String("thread-id", "", "thread id")
	reason := fs.String("reason", "", "reason code")
	detail := fs.String("detail", "", "detail note")
	proof := fs.String("proof", "", "proof_ref for completed exits")
	fallback := fs.String("fallback-harness", "", "optional fallback harness")
	tokens := fs.Int64("tokens", 0, "input tokens")
	apiUSD := fs.Float64("api-usd", 0, "api usd")
	estSubUSD := fs.Float64("est-sub-usd", 0, "estimated subscription usd")
	asJSON := fs.Bool("json", false, "JSON output")
	_ = fs.Parse(args)
	if fs.NArg() < 1 || strings.TrimSpace(*status) == "" {
		bad("usage: landline cases exit <id> --status <exit_status> [--harness ...] [--proof ...]")
		os.Exit(2)
	}
	id := fs.Arg(0)
	st, err := cases.Open(*dir)
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	defer st.Close()
	out, err := st.HandleActorExit(cases.ActorExitInput{
		CaseID:          id,
		Harness:         *harness,
		ModelTier:       *modelTier,
		ThreadID:        *threadID,
		ExitStatus:      *status,
		ReasonCode:      *reason,
		Detail:          *detail,
		ProofRef:        *proof,
		FallbackHarness: *fallback,
		InputTokens:     *tokens,
		APIUSD:          *apiUSD,
		EstSubUSD:       *estSubUSD,
	})
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	if *asJSON {
		emitJSON(out)
		return
	}
	ok("%s exit=%s -> %s (%s)", out.CaseID, *status, out.NewStatus, out.NextAction)
}

func casesVerifyCmd(args []string) {
	// Support both `verify <id> --harness ... --proof ... [--fyi ...]` and `verify --pass --dir ... <id>`.
	dirVal := cases.DefaultDir()
	harnessVal := ""
	proofVal := ""
	fyiVal := ""
	asJSON := false
	caseID := ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--dir" && i+1 < len(args):
			dirVal = args[i+1]
			i++
		case strings.HasPrefix(a, "--dir="):
			dirVal = strings.TrimPrefix(a, "--dir=")
		case a == "--harness" && i+1 < len(args):
			harnessVal = args[i+1]
			i++
		case strings.HasPrefix(a, "--harness="):
			harnessVal = strings.TrimPrefix(a, "--harness=")
		case a == "--proof" && i+1 < len(args):
			proofVal = args[i+1]
			i++
		case strings.HasPrefix(a, "--proof="):
			proofVal = strings.TrimPrefix(a, "--proof=")
		case a == "--fyi" && i+1 < len(args):
			fyiVal = args[i+1]
			i++
		case strings.HasPrefix(a, "--fyi="):
			fyiVal = strings.TrimPrefix(a, "--fyi=")
		case a == "--pass":
			// explicit pass confirmation flag (accepted cleanly)
		case a == "--json":
			asJSON = true
		case !strings.HasPrefix(a, "-") && caseID == "":
			caseID = a
		}
	}
	if strings.TrimSpace(caseID) == "" || strings.TrimSpace(proofVal) == "" {
		bad("usage: landline lifeline verify <id> --harness <verifier_harness> --proof <proof_ref> [--fyi \"...\"]")
		os.Exit(2)
	}
	st, err := cases.Open(dirVal)
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	defer st.Close()
	c, err := st.VerifyCloseWithFYI(caseID, harnessVal, proofVal, fyiVal)
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	if asJSON {
		emitJSON(map[string]any{"ok": true, "case": c})
		return
	}
	if strings.TrimSpace(fyiVal) != "" {
		ok("verified and closed %s (verifier=%s; fyi_deliverable queued)", c.ID, harnessVal)
		return
	}
	ok("verified and closed %s (verifier=%s)", c.ID, harnessVal)
}

func casesVerifyApprovalCmd(args []string) {
	// Support both `verify-approval <id> --dir ...` and `verify-approval --dir ... <id>`.
	dirVal := cases.DefaultDir()
	harnessVal := ""
	summaryVal := ""
	whyVal := ""
	reasonVal := ""
	asJSON := false
	caseID := ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--dir" && i+1 < len(args):
			dirVal = args[i+1]
			i++
		case strings.HasPrefix(a, "--dir="):
			dirVal = strings.TrimPrefix(a, "--dir=")
		case a == "--harness" && i+1 < len(args):
			harnessVal = args[i+1]
			i++
		case strings.HasPrefix(a, "--harness="):
			harnessVal = strings.TrimPrefix(a, "--harness=")
		case a == "--summary" && i+1 < len(args):
			summaryVal = args[i+1]
			i++
		case strings.HasPrefix(a, "--summary="):
			summaryVal = strings.TrimPrefix(a, "--summary=")
		case a == "--why" && i+1 < len(args):
			whyVal = args[i+1]
			i++
		case strings.HasPrefix(a, "--why="):
			whyVal = strings.TrimPrefix(a, "--why=")
		case a == "--reason" && i+1 < len(args):
			reasonVal = args[i+1]
			i++
		case strings.HasPrefix(a, "--reason="):
			reasonVal = strings.TrimPrefix(a, "--reason=")
		case a == "--json":
			asJSON = true
		case !strings.HasPrefix(a, "-") && caseID == "":
			caseID = a
		}
	}
	if strings.TrimSpace(caseID) == "" || strings.TrimSpace(summaryVal) == "" {
		bad("usage: landline lifeline verify-approval <id> --dir <dir> --harness <h> --summary \"...\" --why \"...\"")
		os.Exit(2)
	}
	st, err := cases.Open(dirVal)
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	defer st.Close()
	c, err := st.VerifyApproval(caseID, harnessVal, summaryVal, whyVal, reasonVal)
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	hv := st.BuildCaseHumanView(*c)
	c.Human = &hv
	if asJSON {
		emitJSON(map[string]any{"ok": true, "case": c})
		return
	}
	ok("verified approval for %s (verifier=%s); notification queued", c.ID, harnessVal)
}

func casesStatusCmd(args []string) {
	fs := flag.NewFlagSet("cases status", flag.ExitOnError)
	dir := fs.String("dir", cases.DefaultDir(), "private directory")
	asJSON := fs.Bool("json", false, "JSON output")
	_ = fs.Parse(args)

	st, err := cases.Open(*dir)
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	defer st.Close()

	h := st.Health()
	d := st.CheckDaemonStatus()
	overview, counts := st.BuildCasesOverview(200)
	notifs, _ := st.ListNotifications("", 30)
	jobsSummary := st.BuildJobsSummary()
	recentActivity := st.ListRecentActivity(15)
	if *asJSON {
		emitJSON(map[string]any{
			"dir":              st.Dir,
			"health":           h,
			"daemon":           d,
			"counts_by_bucket": counts,
			"cases_overview":   overview,
			"notifications":    notifs,
			"jobs_summary":     jobsSummary,
			"recent_activity":  recentActivity,
		})
		return
	}

	sections := []struct {
		label   string
		buckets map[string]bool
	}{
		{"Waiting On You", map[string]bool{"needs_you": true}},
		{"Working Now", map[string]bool{"working_now": true, "verifying": true}},
		{"Scheduled", map[string]bool{"scheduled": true}},
		{"Done", map[string]bool{"done": true, "dropped": true}},
	}
	head("Lifeline Status (%s | daemon running=%v pid=%d)", st.Dir, d.Running, d.PID)
	for _, sec := range sections {
		var items []cases.Case
		for _, c := range overview {
			if c.Human != nil && sec.buckets[c.Human.Bucket] {
				items = append(items, c)
			}
		}
		fmt.Printf("\n%s (%d)\n", sec.label, len(items))
		if len(items) == 0 {
			fmt.Println("  (none)")
			continue
		}
		for _, c := range items {
			hv := c.Human
			ntfyStr := "not notified"
			if hv.LastNotified != nil {
				switch {
				case hv.LastNotified.Sent:
					ntfyStr = fmt.Sprintf("ntfy sent (%s via %s)", hv.LastNotified.At, hv.LastNotified.Channel)
				case hv.LastNotified.Deferred:
					ntfyStr = "ntfy deferred"
				case hv.LastNotified.Skipped:
					ntfyStr = "ntfy skipped"
				}
			}
			summaryText := firstNonEmpty(hv.WhatWasDone, hv.PlainSummary)
			delivSuffix := ""
			if len(hv.DeliverableFiles) > 0 {
				delivSuffix = fmt.Sprintf(" [%d deliverable(s)]", len(hv.DeliverableFiles))
			}
			fmt.Printf("  %-5s  %-38s  %s%s\n", c.ID, hv.WhoIsWorking, summaryText, delivSuffix)
			if hv.WhereWorking != "" {
				fmt.Printf("         Where:  %s\n", hv.WhereWorking)
			}
			if hv.ActionNeeded != "" {
				fmt.Printf("         Action: %s | %s\n", hv.ActionNeeded, ntfyStr)
			} else if hv.LastNotified != nil && hv.LastNotified.Sent {
				fmt.Printf("         Alert:  %s\n", ntfyStr)
			}
		}
	}

	fmt.Printf("\nProactive Agents & Schedules (%d)\n", len(jobsSummary))
	if len(jobsSummary) == 0 {
		fmt.Println("  (none)")
	} else {
		for _, js := range jobsSummary {
			stLabel := js.LastStatus
			if js.Running {
				stLabel = "running"
			}
			cadence := "-"
			if js.IntervalSec > 0 {
				cadence = (time.Duration(js.IntervalSec) * time.Second).String()
			}
			fmt.Printf("  %-24s %-10s every %-8s next=%s\n", js.Label, stLabel, cadence, js.NextRunAt)
		}
	}
}

func casesHealthCmd(args []string) {
	fs := flag.NewFlagSet("cases health", flag.ExitOnError)
	dir := fs.String("dir", cases.DefaultDir(), "private directory")
	asJSON := fs.Bool("json", false, "JSON output")
	_ = fs.Parse(args)

	st, err := cases.Open(*dir)
	if err != nil {
		if *asJSON {
			emitJSON(map[string]any{"ok": false, "error": err.Error()})
		} else {
			bad("%v", err)
		}
		os.Exit(1)
	}
	defer st.Close()

	h := st.Health()
	d := st.CheckDaemonStatus()
	if *asJSON {
		emitJSON(map[string]any{"dir": st.Dir, "health": h, "daemon": d})
		if !h.OK {
			os.Exit(1)
		}
		return
	}
	if h.OK {
		ok("life.db healthy (schema v%d, open=%d, running=%d, waiting=%d, blocked=%d)",
			h.SchemaVersion, h.OpenCases, h.RunningCases, h.WaitingCases, h.BlockedCases)
	} else {
		bad("life.db health issues: %s", strings.Join(h.Issues, "; "))
		os.Exit(1)
	}
}

func casesDoctorCmd(args []string) {
	fs := flag.NewFlagSet("cases doctor", flag.ExitOnError)
	dir := fs.String("dir", cases.DefaultDir(), "private directory")
	strict := fs.Bool("strict", false, "exit non-zero if any of the 11 readiness probes fail")
	asJSON := fs.Bool("json", false, "JSON output")
	_ = fs.Parse(args)

	rep := cases.EvaluateOnboarding(nil, *dir)
	if *asJSON {
		emitJSON(rep)
	} else {
		head("Lifeline Doctor (%d/%d — %s)", rep.Passed, rep.Total, rep.State)
		for _, step := range rep.Steps {
			switch step.Status {
			case "pass":
				ok("%2d. %-24s %s", step.Order, step.ID, step.Evidence)
			case "warn":
				warn("%2d. %-24s %s", step.Order, step.ID, step.Evidence)
				if step.Detail != "" {
					say("     %s", step.Detail)
				}
				if step.FixCmd != "" {
					fix("%s", step.FixCmd)
				}
			default:
				bad("%2d. %-24s %s", step.Order, step.ID, step.Evidence)
				if step.Detail != "" {
					say("     %s", step.Detail)
				}
				if step.FixCmd != "" {
					fix("%s", step.FixCmd)
				}
			}
		}
	}
	if *strict && !rep.Ready {
		os.Exit(1)
	}
}

func casesOnboardCmd(args []string) {
	sub := "status"
	rest := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub = args[0]
		rest = args[1:]
	}
	if sub == "set-master" {
		// Support both `set-master <thread_id> --dir <dir>` and `set-master --dir <dir> <thread_id>`.
		dirVal := cases.DefaultDir()
		asJSON := false
		threadID := ""
		for i := 0; i < len(rest); i++ {
			a := rest[i]
			switch {
			case a == "--dir" && i+1 < len(rest):
				dirVal = rest[i+1]
				i++
			case strings.HasPrefix(a, "--dir="):
				dirVal = strings.TrimPrefix(a, "--dir=")
			case a == "--thread-id" && i+1 < len(rest):
				threadID = rest[i+1]
				i++
			case strings.HasPrefix(a, "--thread-id="):
				threadID = strings.TrimPrefix(a, "--thread-id=")
			case a == "--json":
				asJSON = true
			case !strings.HasPrefix(a, "-") && threadID == "":
				threadID = a
			}
		}
		threadID = strings.TrimSpace(threadID)
		if threadID == "" {
			bad("usage: landline lifeline onboard set-master [--dir <dir>] <thread_id> [--json]")
			os.Exit(2)
		}
		st, err := cases.Open(dirVal)
		if err != nil {
			bad("%v", err)
			os.Exit(1)
		}
		defer st.Close()
		if err := st.SetKV("master_thread_id", threadID); err != nil {
			bad("%v", err)
			os.Exit(1)
		}
		rep := cases.EvaluateOnboarding(st, st.Dir)
		if asJSON {
			emitJSON(map[string]any{
				"ok":               true,
				"dir":              st.Dir,
				"master_thread_id": threadID,
				"onboarding":       rep,
			})
			return
		}
		ok("pinned master_thread_id=%s in %s (%d/%d %s)", threadID, st.Dir, rep.Passed, rep.Total, rep.State)
		return
	}

	fs := flag.NewFlagSet("cases onboard", flag.ExitOnError)
	dir := fs.String("dir", cases.DefaultDir(), "private directory")
	asJSON := fs.Bool("json", false, "JSON output")
	_ = fs.Parse(rest)

	rep := cases.EvaluateOnboarding(nil, *dir)
	switch sub {
	case "status":
		if *asJSON {
			emitJSON(rep)
			return
		}
		say("state=%s ready=%v (%d/%d)", rep.State, rep.Ready, rep.Passed, rep.Total)
		if rep.NextStep != nil {
			warn("next step #%d %s: %s", rep.NextStep.Order, rep.NextStep.ID, rep.NextStep.Evidence)
			if rep.NextStep.Detail != "" {
				say("  detail: %s", rep.NextStep.Detail)
			}
			if rep.NextStep.FixCmd != "" {
				fix("%s", rep.NextStep.FixCmd)
			}
		} else {
			ok("all %d onboarding probes passed (steady_state)", rep.Total)
		}
	case "next":
		if *asJSON {
			emitJSON(map[string]any{
				"ready":     rep.Ready,
				"state":     rep.State,
				"passed":    rep.Passed,
				"total":     rep.Total,
				"next_step": rep.NextStep,
			})
			return
		}
		if rep.NextStep == nil {
			ok("onboarding complete (%d/%d steady_state)", rep.Passed, rep.Total)
			return
		}
		warn("step %d/%d [%s] %s", rep.NextStep.Order, rep.Total, rep.NextStep.ID, rep.NextStep.Title)
		say("  evidence: %s", rep.NextStep.Evidence)
		if rep.NextStep.Detail != "" {
			say("  detail: %s", rep.NextStep.Detail)
		}
		if rep.NextStep.FixCmd != "" {
			fix("%s", rep.NextStep.FixCmd)
		}
	default:
		bad("usage: landline lifeline onboard <status|next|set-master> [--dir <dir>] [--json]")
		os.Exit(2)
	}
}

func casesMapCmd(args []string) {
	sub := "status"
	rest := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub = args[0]
		rest = args[1:]
	}
	fs := flag.NewFlagSet("cases map", flag.ExitOnError)
	dir := fs.String("dir", cases.DefaultDir(), "private directory")
	limit := fs.Int("limit", 25, "max search matches")
	kind := fs.String("kind", "project", "entity kind for add (person|org|project|account) or event kind for event-add (event|travel|milestone|deadline|health)")
	id := fs.String("id", "", "entity id for add")
	name := fs.String("name", "", "entity display name for add")
	status := fs.String("status", "active", "entity status for add")
	summary := fs.String("summary", "", "entity summary for add")
	decision := fs.String("decision", "", "optional dated decision to record in life-map/decisions.md")
	title := fs.String("title", "", "event title for event-add")
	startDate := fs.String("start", "", "event start date YYYY-MM-DD for event-add")
	endDate := fs.String("end", "", "optional event end date YYYY-MM-DD for event-add")
	keepUntil := fs.String("keep-until", "", "optional keep_until date YYYY-MM-DD for event-add")
	entitiesCSV := fs.String("entities", "", "optional comma-separated entity IDs for event-add")
	note := fs.String("note", "", "optional short note for event-add")
	asJSON := fs.Bool("json", false, "JSON output")
	_ = fs.Parse(rest)

	switch sub {
	case "events":
		events, _ := cases.ParseLifeMapEvents(*dir, time.Now())
		expired := 0
		for _, ev := range events {
			if ev.State == "expired" {
				expired++
			}
		}
		if *asJSON {
			emitJSON(map[string]any{"events": events, "count": len(events), "expired_count": expired})
			return
		}
		if len(events) == 0 {
			say("no life events recorded in %s/life-map/events.md", *dir)
			return
		}
		head("Life Events (%d total, %d expired)", len(events), expired)
		for _, ev := range events {
			span := ev.StartDate
			if ev.EndDate != "" && ev.EndDate != ev.StartDate {
				span += ".." + ev.EndDate
			}
			line := fmt.Sprintf("  %-8s  %-22s  %-10s  %s", ev.State, span, ev.Kind, ev.Title)
			if ev.Note != "" {
				line += " — " + ev.Note
			}
			fmt.Println(line)
		}
	case "event-add":
		evKind := *kind
		if evKind == "project" {
			evKind = "event"
		}
		var ents []string
		for _, p := range strings.Split(*entitiesCSV, ",") {
			if cp := strings.TrimSpace(p); cp != "" {
				ents = append(ents, cp)
			}
		}
		created, err := cases.UpsertLifeMapEvent(*dir, cases.LifeMapEvent{
			Title:     *title,
			StartDate: *startDate,
			EndDate:   *endDate,
			KeepUntil: *keepUntil,
			Kind:      evKind,
			Entities:  ents,
			Note:      *note,
		})
		if err != nil {
			bad("%v", err)
			os.Exit(1)
		}
		if *asJSON {
			emitJSON(map[string]any{"ok": true, "created": created, "events": cases.InspectLifeMap(*dir).Events})
			return
		}
		verb := "updated"
		if created {
			verb = "added"
		}
		ok("%s life event %q (%s) in %s/life-map/events.md", verb, *title, *startDate, *dir)
	case "prune":
		pruned, err := cases.PruneExpiredLifeEvents(*dir, time.Now())
		if err != nil {
			bad("%v", err)
			os.Exit(1)
		}
		if *asJSON {
			emitJSON(map[string]any{"ok": true, "pruned": pruned})
			return
		}
		ok("pruned %d expired life event(s) -> %s/life-map/events-archive.md", pruned, *dir)
	case "add":
		rel, err := cases.AddLifeMapEntity(*dir, *kind, *id, *name, *status, *summary, *decision)
		if err != nil {
			bad("%v", err)
			os.Exit(1)
		}
		rep := cases.InspectLifeMap(*dir)
		if *asJSON {
			emitJSON(map[string]any{"ok": true, "path": rel, "life_map": rep})
			return
		}
		ok("added life-map entity %s (ready=%v, %d entities, %d decisions)", rel, rep.Ready, rep.Counts["total"], rep.DecisionsCount)
	case "status":
		rep := cases.InspectLifeMap(*dir)
		if *asJSON {
			emitJSON(rep)
			return
		}
		if rep.Ready {
			ok("life-map ready (%d entities: people=%d orgs=%d projects=%d accounts=%d; %d decisions; updated %dd ago)",
				rep.Counts["total"], rep.Counts["people"], rep.Counts["orgs"], rep.Counts["projects"], rep.Counts["accounts"], rep.DecisionsCount, rep.StaleDays)
		} else {
			warn("life-map incomplete (%d error(s), %d warning(s))", len(rep.Errors), len(rep.Warnings))
			for _, e := range rep.Errors {
				bad("%s", e)
			}
		}
	case "lint":
		rep := cases.InspectLifeMap(*dir)
		if *asJSON {
			emitJSON(map[string]any{
				"ready":    rep.Ready,
				"fresh":    rep.Fresh,
				"counts":   rep.Counts,
				"errors":   rep.Errors,
				"warnings": rep.Warnings,
			})
		} else {
			if len(rep.Errors) == 0 {
				ok("life-map lint passed (%d entities, %d decisions, %d warning(s))", rep.Counts["total"], rep.DecisionsCount, len(rep.Warnings))
			} else {
				for _, e := range rep.Errors {
					bad("%s", e)
				}
			}
			for _, w := range rep.Warnings {
				warn("%s", w)
			}
		}
		if len(rep.Errors) > 0 {
			os.Exit(1)
		}
	case "search":
		q := strings.Join(fs.Args(), " ")
		matches := cases.SearchLifeMap(*dir, q, *limit)
		if *asJSON {
			emitJSON(map[string]any{"query": q, "matches": matches})
			return
		}
		for _, m := range matches {
			fmt.Printf("%-36s %s — %s\n", m.Path, m.Title, m.Snippet)
		}
	default:
		bad("usage: landline lifeline map <status|lint|search|add|events|event-add|prune> [--dir <dir>] [--json]")
		os.Exit(2)
	}
}

func casesOpenCmd(args []string) {
	fs := flag.NewFlagSet("cases open", flag.ExitOnError)
	dir := fs.String("dir", cases.DefaultDir(), "private directory")
	title := fs.String("title", "", "case title")
	mandate := fs.String("mandate", cases.MandateProtect, "create | protect | compound")
	priority := fs.String("priority", cases.PriorityP2Normal, "p0_now | p1_high | p2_normal | p3_low")
	goal := fs.String("goal", "", "goal id")
	parent := fs.String("parent", "", "parent case id")
	blockedBy := fs.String("blocked-by", "", "blocking case id")
	optGroup := fs.String("option-group", "", "option group id")
	dedupe := fs.String("dedupe", "", "dedupe key")
	due := fs.String("due", "", "due_at RFC3339 or YYYY-MM-DD")
	deferUntil := fs.String("defer-until", "", "defer_until RFC3339 or YYYY-MM-DD")
	wakeEntity := fs.String("wake-entity", "", "wake_entity_key")
	wakeEvent := fs.String("wake-event", "", "wake_event_type")
	valueUSD := fs.Float64("value-usd", 0, "estimated or verified USD value")
	doneCrit := fs.String("done-criteria", "", "observable close criteria")
	checklistJSON := fs.String("checklist", "", "optional JSON array of checklist items")
	playbook := fs.String("playbook", "", "playbook ref")
	status := fs.String("status", cases.StatusQueued, "proposed | queued")
	asJSON := fs.Bool("json", false, "JSON output")
	_ = fs.Parse(args)

	if strings.TrimSpace(*title) == "" && fs.NArg() > 0 {
		*title = strings.Join(fs.Args(), " ")
	}
	st, err := cases.Open(*dir)
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	defer st.Close()

	c, created, err := st.OpenCase(cases.Case{
		Title:         *title,
		Mandate:       *mandate,
		Priority:      *priority,
		GoalID:        *goal,
		ParentID:      *parent,
		BlockedBy:     *blockedBy,
		OptionGroupID: *optGroup,
		DedupeKey:     *dedupe,
		DueAt:         *due,
		DeferUntil:    *deferUntil,
		WakeEntityKey: *wakeEntity,
		WakeEventType: *wakeEvent,
		ValueUSD:      *valueUSD,
		DoneCriteria:  *doneCrit,
		ChecklistJSON: *checklistJSON,
		PlaybookRef:   *playbook,
		Status:        *status,
	})
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	hint := cases.LifeMapHint(st.Dir)
	if *asJSON {
		out := map[string]any{"created": created, "case": c}
		if hint != "" {
			out["life_map_hint"] = hint
		}
		emitJSON(out)
		return
	}
	if created {
		ok("opened %s [%s/%s] %s", c.ID, c.Mandate, c.Priority, c.Title)
	} else {
		ok("existing open case %s matched dedupe key", c.ID)
	}
	if hint != "" {
		say("  note: %s", hint)
	}
}

func casesListCmd(args []string) {
	fs := flag.NewFlagSet("cases list", flag.ExitOnError)
	dir := fs.String("dir", cases.DefaultDir(), "private directory")
	status := fs.String("status", "", "status filter")
	mandate := fs.String("mandate", "", "mandate filter")
	goal := fs.String("goal", "", "goal id filter")
	limit := fs.Int("limit", 100, "max rows")
	asJSON := fs.Bool("json", false, "JSON output")
	_ = fs.Parse(args)

	st, err := cases.Open(*dir)
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	defer st.Close()

	list, err := st.ListCases(cases.CaseFilter{
		Status:  *status,
		Mandate: *mandate,
		GoalID:  *goal,
		Limit:   *limit,
	})
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	if *asJSON {
		emitJSON(map[string]any{"cases": list, "counts": st.CaseCounts()})
		return
	}
	for _, c := range list {
		fmt.Printf("%-6s %-8s %-9s %-9s %s\n", c.ID, c.Status, c.Mandate, c.Priority, c.Title)
	}
}

func casesShowCmd(args []string) {
	fs := flag.NewFlagSet("cases show", flag.ExitOnError)
	dir := fs.String("dir", cases.DefaultDir(), "private directory")
	asJSON := fs.Bool("json", false, "JSON output")
	_ = fs.Parse(args)
	if fs.NArg() < 1 {
		bad("usage: landline cases show <id> [--json]")
		os.Exit(2)
	}
	id := fs.Arg(0)
	st, err := cases.Open(*dir)
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	defer st.Close()

	c, err := st.GetCase(id)
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	evs, _ := st.ListEvents(id, 200)
	effs, _ := st.ListEffects(id)
	runs, _ := st.ListRuns(id, "", 50)
	children, _ := st.ListCases(cases.CaseFilter{Parent: id, Limit: 100})
	if *asJSON {
		emitJSON(map[string]any{"case": c, "events": evs, "effects": effs, "runs": runs, "children": children})
		return
	}
	fmt.Printf("%s [%s | %s | %s] %s\n", c.ID, c.Status, c.Mandate, c.Priority, c.Title)
	fmt.Printf("events: %d, effects: %d, runs: %d, children: %d\n", len(evs), len(effs), len(runs), len(children))
}

func casesActionCmd(args []string) {
	fs := flag.NewFlagSet("cases action", flag.ExitOnError)
	dir := fs.String("dir", cases.DefaultDir(), "private directory")
	note := fs.String("note", "", "note or feedback")
	deferUntil := fs.String("defer-until", "", "defer timestamp")
	wakeEntity := fs.String("wake-entity", "", "wake_entity_key")
	wakeEvent := fs.String("wake-event", "", "wake_event_type")
	scope := fs.String("scope", "this_item", "this_item | durable_rule")
	asJSON := fs.Bool("json", false, "JSON output")
	_ = fs.Parse(args)
	if fs.NArg() < 2 {
		bad("usage: landline cases action <id> <approve|skip|defer|drop|retry|feedback|complete> [--note ...]")
		os.Exit(2)
	}
	id, act := fs.Arg(0), fs.Arg(1)
	st, err := cases.Open(*dir)
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	defer st.Close()

	c, err := st.ApplyAction(id, cases.ActionInput{
		Action:        act,
		Note:          *note,
		DeferUntil:    *deferUntil,
		WakeEntityKey: *wakeEntity,
		WakeEventType: *wakeEvent,
		Scope:         *scope,
		Actor:         "cli",
	})
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	if *asJSON {
		emitJSON(map[string]any{"ok": true, "case": c})
		return
	}
	ok("%s -> %s", c.ID, c.Status)
}

func casesEventCmd(args []string) {
	fs := flag.NewFlagSet("cases event", flag.ExitOnError)
	dir := fs.String("dir", cases.DefaultDir(), "private directory")
	mandate := fs.String("mandate", cases.MandateProtect, "create | protect | compound")
	goal := fs.String("goal", "", "goal id")
	stepsRaw := fs.String("steps", "", "semicolon-separated ordered steps")
	asJSON := fs.Bool("json", false, "JSON output")
	_ = fs.Parse(args)
	if fs.NArg() < 1 {
		bad("usage: landline cases event <title> [--steps \"step1;step2\"]")
		os.Exit(2)
	}
	title := strings.Join(fs.Args(), " ")
	var steps []string
	if strings.TrimSpace(*stepsRaw) != "" {
		for _, part := range strings.Split(*stepsRaw, ";") {
			if p := strings.TrimSpace(part); p != "" {
				steps = append(steps, p)
			}
		}
	}
	st, err := cases.Open(*dir)
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	defer st.Close()

	parent, children, err := st.CreateEventTree(title, *mandate, *goal, steps)
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	if *asJSON {
		emitJSON(map[string]any{"parent": parent, "children": children})
		return
	}
	ok("created event tree %s (%s) with %d linked step(s)", parent.ID, parent.Title, len(children))
}

func casesRecallCmd(args []string) {
	fs := flag.NewFlagSet("cases recall", flag.ExitOnError)
	dir := fs.String("dir", cases.DefaultDir(), "private directory")
	topic := fs.String("topic", "", "topic filter")
	kind := fs.String("kind", "", "kind filter")
	limit := fs.Int("limit", 20, "max facts")
	asJSON := fs.Bool("json", false, "JSON output")
	_ = fs.Parse(args)
	query := strings.Join(fs.Args(), " ")

	st, err := cases.Open(*dir)
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	defer st.Close()

	facts, err := st.RecallFacts(query, *topic, *kind, *limit)
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	if *asJSON {
		emitJSON(map[string]any{"query": query, "facts": facts})
		return
	}
	for _, f := range facts {
		fmt.Printf("[%s/%s] %s (source=%s, auth=%s)\n", f.Topic, f.Kind, f.FactText, f.Source, f.Authority)
	}
}

func casesIngestCmd(args []string) {
	fs := flag.NewFlagSet("cases ingest", flag.ExitOnError)
	dir := fs.String("dir", cases.DefaultDir(), "private directory")
	asJSON := fs.Bool("json", false, "JSON output")
	_ = fs.Parse(args)

	st, err := cases.Open(*dir)
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	defer st.Close()

	sum, err := st.IngestJSONL(os.Stdin)
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	if *asJSON {
		emitJSON(sum)
		return
	}
	ok("ingested cases=%d facts=%d expectations=%d runs=%d notifications=%d improvements=%d telemetry=%d cursors=%d wakes=%d",
		sum.Cases, sum.Facts, sum.Expectations, sum.Runs, sum.Notifications, sum.Improvements, sum.Telemetry, sum.Cursors, sum.Wakes)
	if len(sum.Errors) > 0 {
		warn("%d line error(s): %s", len(sum.Errors), sum.Errors[0])
	}
}

func casesBackupCmd(args []string) {
	fs := flag.NewFlagSet("cases backup", flag.ExitOnError)
	dir := fs.String("dir", cases.DefaultDir(), "private directory")
	to := fs.String("to", "", "destination backup directory")
	asJSON := fs.Bool("json", false, "JSON output")
	_ = fs.Parse(args)

	res, err := cases.BackupDB(*dir, *to)
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	if *asJSON {
		emitJSON(res)
		return
	}
	ok("backed up life.db -> %s (%d bytes, integrity=%s)", res.SnapshotPath, res.SizeBytes, res.Integrity)
}

func casesRollbackCmd(args []string) {
	fs := flag.NewFlagSet("cases rollback", flag.ExitOnError)
	dir := fs.String("dir", cases.DefaultDir(), "private directory")
	asJSON := fs.Bool("json", false, "JSON output")
	_ = fs.Parse(args)
	if fs.NArg() < 2 {
		bad("usage: landline cases rollback <config|db|gate|improvement> <ref> [--dir <dir>]")
		os.Exit(2)
	}
	layer, ref := fs.Arg(0), fs.Arg(1)
	ctx := context.Background()

	var res *cases.RollbackResult
	var err error
	switch strings.ToLower(layer) {
	case "config":
		res, err = cases.RollbackConfig(*dir, ref)
	case "db":
		res, err = cases.RollbackDB(ctx, *dir, ref, cases.DefaultReconcileProbe{})
	case "gate":
		res, err = cases.RollbackGate(*dir, ref)
	case "improvement":
		res, err = cases.RollbackImprovement(ctx, *dir, ref, cases.DefaultReconcileProbe{})
	default:
		bad("unknown rollback layer %q (use config, db, gate, or improvement)", layer)
		os.Exit(2)
	}
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	if *asJSON {
		emitJSON(res)
		return
	}
	ok("rollback %s (%s): %s", res.Layer, res.Ref, res.Detail)
}

func casesReplayCmd(args []string) {
	fs := flag.NewFlagSet("cases replay", flag.ExitOnError)
	dir := fs.String("dir", "", "optional work directory (defaults to isolated temp dir)")
	asJSON := fs.Bool("json", false, "JSON output")
	_ = fs.Parse(args)
	if fs.NArg() < 1 {
		bad("usage: landline cases replay <fixture.jsonl> [--dir <work_dir>] [--json]")
		os.Exit(2)
	}
	fixture := fs.Arg(0)
	rep, err := cases.ReplayFile(fixture, *dir)
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	if *asJSON {
		emitJSON(rep)
	} else if rep.Passed {
		ok("replay %s passed (%d steps, %d assertions)", rep.Fixture, rep.Steps, rep.Assertions)
	} else {
		bad("replay %s FAILED: %s", rep.Fixture, strings.Join(rep.Failures, "; "))
	}
	if !rep.Passed {
		os.Exit(1)
	}
}
