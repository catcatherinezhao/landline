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
   - Scaffolds generic starter templates (`AGENTS.md`, `config.yaml`, `profile/`, `models/`, `playbooks/starter.md`, `scripts/{quota.py,resources.py,backfill_starter.py}`, `life-map/{_schema.md, INDEX.md, events.md, decisions.md, entities/{people,orgs,projects,accounts}/}`).
   - Refreshes thin-shim agent skills across detected local harnesses (and supports 1-click background Shepherd start via `POST /v1/lifeline/daemon/start` or `start_daemon: true`).

## 2. Guided Onboarding: Deep Living Life Map -> `doctor --strict` (`11/11`)

After enablement, `#lifeline` displays the collapsible **Onboarding Checklist (`X/11`)** driven by `GET /v1/lifeline/onboarding` and `landline lifeline onboard next`.

1. **Configure Operating Contract & Hooks (`init_dir` -> `collectors_and_jobs`):**
   - Author `AGENTS.md`, concise `profile/core.md` (`<= 500` tokens), `config.yaml` (`hooks.dispatch_cmd` or `auto_dispatch`, explicit `ask_first`, `backup_dir`, and `collectors:`).
   - Start the separate-process Shepherd daemon (`landline lifeline serve --dir ~/lifeline`) and run an off-disk SQLite backup (`landline lifeline backup --to <backup-dir>`).
2. **Build the Living Entity-Relationship Life Map via 3-Pillar Discovery BEFORE Historical Backfill (`life_map`, step 7):**
   - **Pillar 1 (Workspace Headers & Stop Rules):** Dynamically scan recently modified workspace `STATE.md`, `ledger.md`, and `README.md` headers to extract `active`, `closed_canceled`, or `stalled` status, owner thread IDs, schedules, and open blockers. Strictly honor `CLOSED/CANCELED` stop rules so retired initiatives are never resumed.
   - **Pillar 2 (All-Harness & Cloud Workstreams):** Sweep active and scheduled threads across **all** installed local harnesses (Antigravity, Codex, Claude Code, etc.) plus connected cloud agent open worries. Mark actively scheduled threads `owned_externally: true` so Lifeline never duplicates them while spotting cross-source meta-gaps (such as cash settlement checks for externally tracked returns) and stalled unowned projects.
   - Populate `life-map/INDEX.md`, active/upcoming/recent happenings in `life-map/events.md` (`landline lifeline map event-add` or `{"type": "life_event", ...}` JSONL collector ingestion), dated pivots/decisions in `life-map/decisions.md` (`## YYYY-MM-DD — <Decision>`), and pointer-first Markdown entity files under `life-map/entities/{people,orgs,projects,accounts}/*.md` (zero secrets; `landline lifeline map add` can scaffold entries cleanly).
   - Validate with `landline lifeline map lint --dir ~/lifeline` and inspect active happenings with `landline lifeline map events --dir ~/lifeline`.
3. **Run Capped Historical Analysis with Dynamic Stage 4 Synthesis (`historical_backfill`, step 8):**
   - Click **Run Historical Analysis** in `#lifeline` (or run configured `backfill_cmd` under memory/worker caps with a hard USD budget).
   - **Pillar 3 (Dynamic Stage 4 Synthesis):** Assemble a bounded, redacted Discovery Packet (historical decision-model clusters, workspace states, all-harness active workstreams, cloud open worries, and quantitative anomalies) and synthesize `life_map_updates`, cross-source `expectations`, and strictly unowned or cross-source META `proposed_cases` dynamically against `life-map/INDEX.md` and `decisions.md` — never from hardcoded Case lists. Reuse the same pipeline on recurring Scout runs.
   - Stamp high-water cursors for incremental mode and pin the Master Command Thread (`landline lifeline onboard set-master --dir ~/lifeline <thread_id>`).
4. **Reach Verified Steady State (`11/11`):**
   - Confirm `landline lifeline doctor --strict --dir ~/lifeline` exits `0` (`ready: true`, `state: "steady_state"`).
   - The `#lifeline` header collapses the checklist into a single green clickable **`Steady State · 11/11`** pill.

## 3. Steady-State Daily Loop

- **Two Clean Human Surfaces & Full Agent Activity Visibility:**
  - A pinned thin-shim Master Command Thread (`Lifeline — Master`) for conversational steering, deferrals, goals, and feedback (zero copied rules; callbacks live in `life.db`).
  - The localhost `#lifeline` inspector (4-Bucket human board — **Waiting On You**, **Working Now**, **Scheduled**, **Done** — with `what_was_done` and `where_working` projections, Case drawer showing live `STATE.md`/deliverables/logs via `/v1/lifeline/{id}/summary` plus WAL/Checklist/Effects/Alerts, **Proactive Agents & Schedules** plus **Recent Activity** feed, Living Life Map browser, Goals & 4-KPI Scorecard, Cost/Quota/Resources, Meta Improvements & FTS5 Facts search).
- **Temporal Inbox vs. Meta Lifeline Boundary (Zero Sidebar Spam):**
  - **Landline Inbox** handles immediate real-time emails, texts, and calls directly via existing active owning threads (`Do not create new chats automatically`).
  - **Lifeline** handles **META analysis, multi-event aggregate patterns, and unowned long-term or short-term improvements** — NEVER single incoming emails, SMS, OTPs, login notices, or topics already owned by an active/pinned/timer-armed thread.
  - Background Actors and Close Verifiers run headlessly without polluting desktop sidebars. Under the **Impact-Based Approval Policy**, routine low-impact support/bank/KYC/billing-desk follow-ups auto-execute via idempotent `effects` WAL keys, while high-impact `ask_first` actions (interpersonal, sales/investor, named business/landlord, peer-to-peer payment requests, legal/immigration, account closures) transition straight to `blocked` (`Needs You`) with zero rerouting.
- **Autonomous Execution with Hard Safety Bounds:**
  - `landline lifeline serve` runs scheduled collectors (including `{"type": "life_event", ...}` JSONL upserts into `life-map/events.md`), automatic Shepherd expiry (`PruneExpiredLifeEvents` moving events past `keep_until` into `life-map/events-archive.md`, also callable via `landline lifeline map prune`), daily off-disk backups, lease checks, effect reconciliation, expectation checks, and Case dispatch up to configured concurrency caps (`max 3 Actors`, `1/Chrome`).
  - Every Actor reads `life-map/` (`INDEX.md`, `events.md`, `decisions.md`, and matching entities) first, writes durable state to `cases/<id>/`, advances checklist items via `lifeline next`/`lifeline check`, records newly discovered trips/deadlines/milestones via `landline lifeline map event-add`, and cannot close without passing the Hard Completion Gate (`proof_ref`, `0` unknown effects, all required checklist items `pass`).
  - **Instant `ntfy` + Daily Digest Notifications:** Every `notify_user` alert must be self-contained with zero prior context (what the issue/ID is, why it matters, and the exact next step in 1–2 sanitized sentences) and prefer phone-reachable native thread deep links (`codex://threads/<id>?hostId=local` when available, posting full context/draft/deliverable into a persistent mobile review thread first when work ran headlessly; `127.0.0.1` and private tailnet URLs are unreachable from phones off tailnet). Immediate pushes fire for: (a) urgent risks (`p0_now`), (b) verified `needs_approval` decisions, and (c) completed Cases with an actionable deliverable or choice ready for the user (`fyi_deliverable`, emitted via `landline lifeline verify --pass --fyi "<summary>"`). In addition, a once-daily **Daily Lifeline Brief** (`digest`) posts a self-contained summary (`Waiting On You`, `What Agents Did`, `Running / Scheduled`, `New Discoveries`) to the mobile review thread and sends one phone-clickable push (deduped 1/day, respecting quiet hours), while routine internal logs, heartbeats, retries, and tool failures stay quiet.

---

## 4. Six End-to-End Validation Scenarios

| # | Scenario | System Path | Expected Verified Outcome |
|---|---|---|---|
| 1 | **Urgent incoming email needing a user decision** | Landline inbox triage handles in existing thread -> `notify_user(harness, thread_id)` | Handled immediately in inbox/owning thread (zero Lifeline spam Case); sanitized `ntfy` alert arrives with both `Click` and `Actions: view, Open thread, <url>` pointing directly to the owning thread; zero secrets in push text. |
| 2 | **Multi-step unowned refund, billing chase, or proactive shortlist** | `expectations` (`mode=absence`) past tolerance or Scout discovery -> Headless Actor runs `lifeline next`/`check` -> Headless Close Verifier (`--pass --fyi`) | Durable workspace `cases/<id>/{STATE.md,ledger.jsonl,proof/}` recorded and viewable in `#lifeline` (`/v1/lifeline/{id}/summary` + `what_was_done`/`where_working`); Hard Completion Gate blocks early exit until proof artifact + checklist pass; independent cross-harness verifier closes to `done`, queues an `fyi_deliverable` push when an actionable deliverable/choice awaits the user, and updates the Daily Lifeline Brief (`digest`) with zero sidebar threads. |
| 3 | **Stale signal contradicting a dated decision in `life-map/decisions.md`** | Collector / Actor reads `life-map/INDEX.md` + `decisions.md` (`lifeline map search` / `cases_map`) | Proposed Case is dropped or reframed with exact pointer to the dated pivot in `case_events`; zero wasted work on retired plans. |
| 4 | **High-impact external outreach (`ask_first`: interpersonal, named business/landlord, sales, peer payment)** | Headless Actor investigates, reconciles cross-rail history (`±14d` for payments), writes drafts into `cases/<id>/drafts/`, stops before send -> Shepherd runs cross-family `verify_mode: pre_approval` before alerting | Actor exits `policy_blocked` (`reason_code=outbound_human_contact` or `peer_payment_request`); independent cross-family verifier fact-checks primary sources, rejects errors back to `queued` (3-retry cap), drops false positives, or passes `verify-approval` to queue ONE sanitized, zero-prior-context `ntfy` alert persisted with exact delivered text and shown under **Waiting On You** in `#lifeline` and `landline lifeline status`. |
| 5 | **Process crash after external side effect** | `effects` transitions `prepared -> dispatching -> unknown` on crash/lease expiry -> Shepherd `ReconcileProbe` | Provider state checked first (`ReconcileUnknownEffects`); duplicate dispatch returns `ErrDuplicateEffect`; DB rollback preserves post-snapshot effects and reconciles before resuming. |
| 6 | **Dual-Track Meta-Improver + Life Map refresh** | Weekly audit mines corrections/failures -> updates Track A (`private` playbooks/rules/`life-map/`) or Track B (`landline_infra` gated by `check-no-personal-data.sh` + isolated `LANDLINE_HOME` tests) | Logged in `improvements` (`target_scope`, `git_commit`, `revert_cmd`), `life-map/` stays fresh (`<= 30d`), and `landline lifeline doctor --strict` remains `11/11`. |
