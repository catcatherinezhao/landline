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
)

const casesUsage = `usage: landline cases <command> [flags]

  init      initialize a private Autonomous Cases directory (mode 0700, local-only git, life.db)
  serve     run the separate-process Shepherd daemon (leases, locks, wakes, reconciliation)
  health    check life.db integrity, unknown effects, overdue leases, and daemon status
  open      open or deduplicate a Case
  list      list Cases (--status, --mandate, --goal)
  show      inspect one Case with its events, effects, runs, and children
  action    apply approve | skip | defer | drop | retry | feedback | complete to a Case
  event     expand a multi-step life event into a dependency tree of Cases
  recall    full-text FTS5 search over provenance-tagged facts
  ingest    ingest collector JSONL records from stdin into life.db
  backup    create and verify an online SQLite backup (--to <dir>)
  rollback  revert config | db | gate | improvement <ref> (CLI-only safety guard)
  replay    run a deterministic synthetic JSONL fixture in isolation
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
	case "health":
		casesHealthCmd(rest)
	case "open":
		casesOpenCmd(rest)
	case "list":
		casesListCmd(rest)
	case "show":
		casesShowCmd(rest)
	case "action":
		casesActionCmd(rest)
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
	ok("initialized Autonomous Cases in %s", res.Dir)
	ok("database ready at %s", res.DBPath)
	if res.GitReady {
		ok("local-only git ready (push blocked, commit %s)", res.InitialCommit)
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
	say("landline cases serve running on %s (interval=%s)", st.Dir, interval.String())
	if err := sh.Serve(ctx, *interval); err != nil {
		bad("%v", err)
		os.Exit(1)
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
		PlaybookRef:   *playbook,
		Status:        *status,
	})
	if err != nil {
		bad("%v", err)
		os.Exit(1)
	}
	if *asJSON {
		emitJSON(map[string]any{"created": created, "case": c})
		return
	}
	if created {
		ok("opened %s [%s/%s] %s", c.ID, c.Mandate, c.Priority, c.Title)
	} else {
		ok("existing open case %s matched dedupe key", c.ID)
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
