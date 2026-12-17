# Autonomous Cases End-to-End User Journey

This guide walks through the full lifecycle of a Landline user enabling Autonomous Cases—from fresh install or update, through 1-click UI enablement and deep Living Life Map onboarding, to verified `11/11` steady-state autonomous execution.

## 1. Fresh Install or Update -> 1-Click `#cases` Enablement

1. Install or update Landline and open the local dashboard (`http://127.0.0.1:47600/#cases`).
2. When Autonomous Cases is not yet enabled, `#cases` presents the **1-Click Enablement** view:
   - Choose the private local directory (default `~/life-handling`, stored outside git, mode `0700`).
   - Toggle desired modules (Historical Analysis, Real-Time Gate, Fast-Lane Alerts, Goals & Scout, Cost & Resources).
   - Click **Enable** (`POST /v1/cases/enable`).
3. Landline runs `cases.InitDir` under the hood:
   - Creates `life.db` (separate SQLite WAL database so case queries never block live message wakes).
   - Initializes a local-only git repository with `pushInsteadOf` dead-URL safety + executable `pre-push` block.
   - Scaffolds generic starter templates (`config.yaml`, `profile/`, `models/`, `playbooks/`, `life-map/{_schema.md, INDEX.md, decisions.md, entities/{people,orgs,projects,accounts}/}`).
   - Refreshes thin-shim agent skills across detected local harnesses.

## 2. Guided Onboarding: Deep Living Life Map -> `doctor --strict` (`11/11`)

After enablement, `#cases` displays the collapsible **Onboarding Checklist (`X/11`)** driven by `GET /v1/cases/onboarding` and `landline cases onboard next`.

1. **Configure Operating Contract & Hooks (`init_dir` -> `collectors_and_jobs`):**
   - Author `AGENTS.md`, concise `profile/core.md` (`<= 500` tokens), `config.yaml` (`hooks.dispatch_cmd` or `auto_dispatch`, explicit `ask_first`, `backup_dir`, and `collectors:`).
   - Start the separate-process Shepherd daemon (`landline cases serve --dir <dir>`) and run an off-disk SQLite backup (`landline cases backup --to <backup-dir>`).
2. **Build the Living Entity-Relationship Life Map BEFORE Historical Backfill (`life_map`, step 7):**
   - Synthesize current truth across authoritative local project folders, recent conversations across all installed local harnesses (Antigravity, Codex, Claude Code), recent Landline events, and connected cloud agents.
   - Populate `life-map/INDEX.md`, dated pivots/decisions in `life-map/decisions.md` (`## YYYY-MM-DD — <Decision>`), and pointer-first Markdown entity files under `life-map/entities/{people,orgs,projects,accounts}/*.md` (zero secrets or raw sensitive records).
   - Validate with `landline cases map lint --dir <dir>`.
3. **Run Capped One-Time Historical Analysis (`historical_backfill`, step 8):**
   - Click **Run Historical Analysis** in `#cases` (or run configured `backfill_cmd` under memory/worker caps with a hard USD budget).
   - Reality-check every candidate opportunity against `life-map/INDEX.md` and `decisions.md` so superseded plans never become active Cases; promote only the top verified opportunities and stamp high-water cursors for incremental mode.
4. **Reach Verified Steady State (`11/11`):**
   - Confirm `landline cases doctor --strict --dir <dir>` exits `0` (`ready: true`, `state: "steady_state"`).
   - The `#cases` header collapses the checklist into a single green clickable **`Steady State · 11/11`** pill.

## 3. Steady-State Daily Loop

- **Two Clean Human Surfaces:**
  - A pinned thin-shim Master Command Thread for conversational steering, deferrals, goals, and feedback (zero copied rules; callbacks live in `life.db`).
  - The localhost `#cases` inspector (Queue & Cases with WAL/Checklist/Effects drawer, Living Life Map browser, Goals & 4-KPI Scorecard, Cost/Quota/Resources, Meta Improvements & FTS5 Facts search).
- **Temporal Inbox vs. Meta Cases Boundary (Zero Sidebar Spam):**
  - **Landline Inbox** handles immediate real-time emails, texts, and calls directly via existing active owning threads (`Do not create new chats automatically`).
  - **Autonomous Cases** handle **META analysis, multi-event aggregate patterns, and unowned long-term or short-term improvements** — NEVER single incoming emails, SMS, OTPs, login notices, or topics already owned by an active/pinned/timer-armed thread.
  - Background Actors and Close Verifiers run headlessly without polluting desktop sidebars; `policy_blocked` (`outbound_human_contact`, `ask_first`, `spend_limit`, etc.) transitions straight to `blocked` (`Needs You`) with zero rerouting.
- **Autonomous Execution with Hard Safety Bounds:**
  - `landline cases serve` runs scheduled collectors, daily off-disk backups, lease checks, effect reconciliation, expectation checks, and Case dispatch up to configured concurrency caps (`max 3 Actors`, `1/Chrome`).
  - Every Actor reads `life-map/` first, writes durable state to `cases/<id>/`, advances checklist items via `cases next`/`cases check`, and cannot close without passing the Hard Completion Gate (`proof_ref`, `0` unknown effects, all required checklist items `pass`).
  - Urgent `notify_user` alerts attach harness-agnostic deep links (`Click` + `Actions`: `codex://threads/...`, `claude://code/continue?session=...`, or Landline `/#cases/<id>` / `/open/thread?...` + `antigravity://open`).

---

## 4. Six End-to-End Validation Scenarios

| # | Scenario | System Path | Expected Verified Outcome |
|---|---|---|---|
| 1 | **Urgent incoming email needing a user decision** | Landline triage -> `cases_open` -> `notify_user(harness, thread_id, case_id)` | Case opened once (`dedupe_key`), sanitized `ntfy` alert arrives with both `Click` and `Actions: view, Open thread, <url>` pointing directly to the owning thread/Case; zero secrets in push text. |
| 2 | **Multi-step refund or billing chase** | `expectations` (`mode=absence`) past tolerance -> Shepherd opens chase Case -> Actor runs `cases next`/`check` -> Close Verifier | Durable workspace `cases/<id>/{STATE.md,ledger.jsonl,proof/}` recorded; Hard Completion Gate blocks early exit until proof artifact + checklist pass; independent cross-harness verifier closes to `done`. |
| 3 | **Stale signal contradicting a dated decision in `life-map/decisions.md`** | Collector / Actor reads `life-map/INDEX.md` + `decisions.md` (`cases map search` / `cases_map`) | Proposed Case is dropped or reframed with exact pointer to the dated pivot in `case_events`; zero wasted work on retired plans. |
| 4 | **Action requiring external human outreach (`outbound_human_contact`)** | Actor investigates, maps context, writes drafts into `cases/<id>/drafts/`, stops before send | Actor exits `policy_blocked` (`reason_code=outbound_human_contact`), Case moves to `blocked` (`Needs You`) with drafts ready; zero unapproved emails/texts/DMs sent. |
| 5 | **Process crash after external side effect** | `effects` transitions `prepared -> dispatching -> unknown` on crash/lease expiry -> Shepherd `ReconcileProbe` | Provider state checked first (`ReconcileUnknownEffects`); duplicate dispatch returns `ErrDuplicateEffect`; DB rollback preserves post-snapshot effects and reconciles before resuming. |
| 6 | **Dual-Track Meta-Improver + Life Map refresh** | Weekly audit mines corrections/failures -> updates Track A (`private` playbooks/rules/`life-map/`) or Track B (`landline_infra` gated by `check-no-personal-data.sh` + isolated `LANDLINE_HOME` tests) | Logged in `improvements` (`target_scope`, `git_commit`, `revert_cmd`), `life-map/` stays fresh (`<= 30d`), and `landline cases doctor --strict` remains `11/11`. |
