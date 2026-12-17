# Lifeline End-to-End User Journey

This guide walks through the full lifecycle of a Landline user enabling **Lifeline**—from fresh install or update, through 1-click UI enablement and deep Living Life Map onboarding, to verified `11/11` steady-state autonomous meta-analysis and life improvement.

## 1. Fresh Install or Update -> 1-Click `#lifeline` Enablement

1. Install or update Landline and open the local dashboard (`http://127.0.0.1:47600/#lifeline`; `#cases` aliases cleanly).
2. When Lifeline is not yet enabled, `#lifeline` presents the **Enable Lifeline** view:
   - Choose the private local directory (default `~/lifeline`, stored outside git, mode `0700`).
   - Toggle desired modules (Historical Analysis, Real-Time Gate, Fast-Lane Alerts, Goals & Scout, Cost & Resources).
   - Click **Enable** (`POST /v1/lifeline/enable`).
3. Landline runs `cases.InitDir` under the hood:
   - Creates `life.db` (separate SQLite WAL database so Lifeline queries never block live Landline message wakes).
   - Initializes a local-only git repository with `pushInsteadOf` dead-URL safety + executable `pre-push` block.
   - Scaffolds generic starter templates (`config.yaml`, `profile/`, `models/`, `playbooks/`, `life-map/{_schema.md, INDEX.md, decisions.md, entities/{people,orgs,projects,accounts}/}`).
   - Refreshes thin-shim agent skills across detected local harnesses.

## 2. Guided Onboarding: Deep Living Life Map -> `doctor --strict` (`11/11`)

After enablement, `#lifeline` displays the collapsible **Onboarding Checklist (`X/11`)** driven by `GET /v1/lifeline/onboarding` and `landline lifeline onboard next`.

1. **Configure Operating Contract & Hooks (`init_dir` -> `collectors_and_jobs`):**
   - Author `AGENTS.md`, concise `profile/core.md` (`<= 500` tokens), `config.yaml` (`hooks.dispatch_cmd` or `auto_dispatch`, explicit `ask_first`, `backup_dir`, and `collectors:`).
   - Start the separate-process Shepherd daemon (`landline lifeline serve --dir ~/lifeline`) and run an off-disk SQLite backup (`landline lifeline backup --to <backup-dir>`).
2. **Build the Living Entity-Relationship Life Map BEFORE Historical Backfill (`life_map`, step 7):**
   - Synthesize current truth across authoritative local project folders, recent conversations across all installed local harnesses (Antigravity, Codex, Claude Code), recent Landline events, and connected cloud agents.
   - Populate `life-map/INDEX.md`, dated pivots/decisions in `life-map/decisions.md` (`## YYYY-MM-DD — <Decision>`), and pointer-first Markdown entity files under `life-map/entities/{people,orgs,projects,accounts}/*.md` (zero secrets or raw sensitive records).
   - Validate with `landline lifeline map lint --dir ~/lifeline`.
3. **Run Capped One-Time Historical Analysis (`historical_backfill`, step 8):**
   - Click **Run Historical Analysis** in `#lifeline` (or run configured `backfill_cmd` under memory/worker caps with a hard USD budget).
   - Reality-check every candidate opportunity against `life-map/INDEX.md`, `decisions.md`, and active external threads so superseded plans or externally-owned topics never become active Cases; promote only unowned high-value opportunities and stamp high-water cursors for incremental mode.
4. **Reach Verified Steady State (`11/11`):**
   - Confirm `landline lifeline doctor --strict --dir ~/lifeline` exits `0` (`ready: true`, `state: "steady_state"`).
   - The `#lifeline` header collapses the checklist into a single green clickable **`Steady State · 11/11`** pill.

## 3. Steady-State Daily Loop

- **Two Clean Human Surfaces:**
  - A pinned thin-shim Master Command Thread (`Lifeline — Master`) for conversational steering, deferrals, goals, and feedback (zero copied rules; callbacks live in `life.db`).
  - The localhost `#lifeline` inspector (Queue & Cases with WAL/Checklist/Effects drawer, Living Life Map browser, Goals & 4-KPI Scorecard, Cost/Quota/Resources, Meta Improvements & FTS5 Facts search).
- **Temporal Inbox vs. Meta Lifeline Boundary (Zero Sidebar Spam):**
  - **Landline Inbox** handles immediate real-time emails, texts, and calls directly via existing active owning threads (`Do not create new chats automatically`).
  - **Lifeline** handles **META analysis, multi-event aggregate patterns, and unowned long-term or short-term improvements** — NEVER single incoming emails, SMS, OTPs, login notices, or topics already owned by an active/pinned/timer-armed thread.
  - Background Actors and Close Verifiers run headlessly without polluting desktop sidebars; `policy_blocked` (`outbound_human_contact`, `ask_first`, `spend_limit`, etc.) transitions straight to `blocked` (`Needs You`) with zero rerouting.
- **Autonomous Execution with Hard Safety Bounds:**
  - `landline lifeline serve` runs scheduled collectors, daily off-disk backups, lease checks, effect reconciliation, expectation checks, and Case dispatch up to configured concurrency caps (`max 3 Actors`, `1/Chrome`).
  - Every Actor reads `life-map/` first, writes durable state to `cases/<id>/`, advances checklist items via `lifeline next`/`lifeline check`, and cannot close without passing the Hard Completion Gate (`proof_ref`, `0` unknown effects, all required checklist items `pass`).
  - Urgent `notify_user` alerts attach harness-agnostic deep links (`Click` + `Actions`: `codex://threads/...`, `claude://code/continue?session=...`, or Landline `/#lifeline/<id>` / `/open/thread?...` + `antigravity://open`).

---

## 4. Six End-to-End Validation Scenarios

| # | Scenario | System Path | Expected Verified Outcome |
|---|---|---|---|
| 1 | **Urgent incoming email needing a user decision** | Landline inbox triage handles in existing thread -> `notify_user(harness, thread_id)` | Handled immediately in inbox/owning thread (zero Lifeline spam Case); sanitized `ntfy` alert arrives with both `Click` and `Actions: view, Open thread, <url>` pointing directly to the owning thread; zero secrets in push text. |
| 2 | **Multi-step unowned refund or billing chase** | `expectations` (`mode=absence`) past tolerance -> Shepherd opens chase Case -> Headless Actor runs `lifeline next`/`check` -> Headless Close Verifier | Durable workspace `cases/<id>/{STATE.md,ledger.jsonl,proof/}` recorded; Hard Completion Gate blocks early exit until proof artifact + checklist pass; independent cross-harness verifier closes to `done` with zero sidebar threads. |
| 3 | **Stale signal contradicting a dated decision in `life-map/decisions.md`** | Collector / Actor reads `life-map/INDEX.md` + `decisions.md` (`lifeline map search` / `cases_map`) | Proposed Case is dropped or reframed with exact pointer to the dated pivot in `case_events`; zero wasted work on retired plans. |
| 4 | **Action requiring external human outreach (`outbound_human_contact`)** | Headless Actor investigates, maps context, writes drafts into `cases/<id>/drafts/`, stops before send | Actor exits `policy_blocked` (`reason_code=outbound_human_contact`), Case transitions straight to `blocked` (`Needs You`) with zero reroute and drafts ready; zero unapproved emails/texts/DMs sent. |
| 5 | **Process crash after external side effect** | `effects` transitions `prepared -> dispatching -> unknown` on crash/lease expiry -> Shepherd `ReconcileProbe` | Provider state checked first (`ReconcileUnknownEffects`); duplicate dispatch returns `ErrDuplicateEffect`; DB rollback preserves post-snapshot effects and reconciles before resuming. |
| 6 | **Dual-Track Meta-Improver + Life Map refresh** | Weekly audit mines corrections/failures -> updates Track A (`private` playbooks/rules/`life-map/`) or Track B (`landline_infra` gated by `check-no-personal-data.sh` + isolated `LANDLINE_HOME` tests) | Logged in `improvements` (`target_scope`, `git_commit`, `revert_cmd`), `life-map/` stays fresh (`<= 30d`), and `landline lifeline doctor --strict` remains `11/11`. |
