# Lifeline Onboarding & Long-Horizon Verification

This document defines Landline's **enforced 11-step Lifeline onboarding state machine**, idempotent resume protocol, Living Life Map reality check, and anti-laziness verification gates (`internal/cases/`, CLI `landline lifeline`, alias `landline cases`).

## Hard Invariant: Anti-Laziness Verification Gate

**No agent, installer, or automation may claim Lifeline setup is complete until:**

```sh
landline lifeline doctor --strict --dir <private-dir>
```

exits `0` with `ready: true` (`11/11` probes passing).

- Checking only that files exist on disk is insufficient.
- Leaving `dispatch_cmd` unwired, collectors unscheduled in `jobs`, inert `expectations` rows with blank keys, an unpopulated/stale `life-map/`, or a truncated historical backfill causes `landline lifeline doctor --strict` to exit non-zero and name the exact failing step and remediation command.

## State Machine

Lifeline transitions through three observable states computed dynamically from `life.db` and the private instance directory (default `~/lifeline`, override via `LANDLINE_LIFELINE_DIR`):

1. `uninitialized` (`0/11` passing): directory or `life.db` has not been created yet.
2. `onboarding` (`1..10/11` passing): partial setup; `next_step` identifies the first unverified step and its `fix_cmd`.
3. `steady_state` (`11/11` passing, `ready: true`): daemon, hooks, scheduled collectors, backups, Living Life Map, backfill, playbooks, telemetry, and live autonomous dispatch are all verified.

## The 11 Machine Probes

| # | Step ID | What Is Probed | Pass Requirement |
|---|---|---|---|
| 1 | `init_dir` | Directory mode & SQLite DB | Dir exists with mode `0700`; `life.db` exists, `PRAGMA quick_check=ok`, `schema_version >= 2`. |
| 2 | `versioning` | Local-only git & backups | `.git` present, `pushInsteadOf` dead-URL rewrite configured, executable `.git/hooks/pre-push`, and verified backup recorded (`last_backup_at` or snapshot file). |
| 3 | `skills_and_rules` | Operating contract & profile | `AGENTS.md`, `config.yaml`, and concise `profile/core.md` (`<= 600` words) exist and are non-empty. |
| 4 | `daemon_and_hooks` | Shepherd daemon & dispatch hook | `life.db` health `ok`, `landline lifeline serve` PID alive, and `hooks.dispatch_cmd` resolves to an executable binary (or `hooks.auto_dispatch: true`). |
| 5 | `collectors_and_jobs` | Scheduled collectors & backup job | At least one scheduled collector or backup job configured; every enabled collector and backup job is registered in `jobs` with `0` rows in `error` state. |
| 6 | `expectations_valid` | Expectations schema integrity | At least one active `expectations` row, zero active rows with empty `entity_key`, and zero active `absence` rows with empty `expected_by`. |
| 7 | `life_map` | Living Entity-Relationship Life Map | Built BEFORE historical backfill: `life-map/INDEX.md` and `decisions.md` non-template, `decisions.md` has `>= 1` `YYYY-MM-DD` dated entry, `>= 1` valid entity file under `entities/{people,orgs,projects,accounts}/` with `0` lint errors, and freshness `<= 30` days. |
| 8 | `historical_backfill` | Historical analysis & cursors | `backfill.completed_at` (or `cursor.backfill_completed_at`) set, baseline report file exists on disk, at least one source `cursor.*` stamped, and backfill not flagged truncated. |
| 9 | `benchmark_and_playbooks` | Decision rubric & playbooks | Valid `models/active_gate.json` (`gate_version` set), non-empty `models/RUBRIC.md`, and at least one `.md` playbook under `playbooks/`. |
| 10 | `master_thread_and_ui` | Control plane & telemetry | Non-empty `QUEUE.md`, valid JSON in `telemetry/quota.json` and `telemetry/resources.json`, at least one active fact indexed in FTS5 `facts`, and `master_thread_id` pinned (`kv` or `config.yaml`). |
| 11 | `steady_state_active` | Proven autonomous execution | Shepherd daemon alive AND at least one Case in `running`, `waiting`, or `done` (or at least one logged `actor`/`verifier` run). |

## 3-Pillar General Discovery & Dynamic Stage 4 Synthesis

Lifeline discovery MUST stay domain-agnostic (zero hardcoded use-case lists or static Case tables) across both initial onboarding backfill and recurring Scout sweeps:

1. **Pillar 1 — Workspace State & Stop-Rule Scanning:**
   - Dynamically discover recently modified project workspaces containing `STATE.md`, `ledger.md`, or `README.md` (bounded line reads, redacted, under memory and worker caps).
   - Extract structured `status` (`active`, `closed_canceled`, `stalled`), `owner_thread_id`, active schedules, and open blockers into `facts` and `life-map/`.
   - Strictly honor `CLOSED/CANCELED` stop rules: never open Cases for canceled or retired initiatives, and retire any stale expectations that contradict a closed workspace.
2. **Pillar 2 — All-Harness & Cloud Workstream Sweep:**
   - Harvest active and scheduled threads across **all** installed local harnesses (Antigravity, Codex, Claude Code, etc.) together with connected cloud agent open worries and preferences.
   - Mark actively owned or scheduled threads `owned_externally: true` so Lifeline never spawns duplicate workstreams, while surfacing **cross-source meta-gaps** (such as downstream financial settlement checks for externally tracked returns) and **stalled unowned projects**.
3. **Pillar 3 — Dynamic Stage 4 Synthesis (Never Hardcoded Case Lists):**
   - Assemble a bounded, redacted Discovery Packet combining decision-model historical clusters, workspace states, all-harness active workstreams, cloud open worries, and quantitative anomalies.
   - Run a dynamic synthesis pass against `life-map/INDEX.md` and `life-map/decisions.md` to emit structured `life_map_updates`, cross-source `expectations`, and strictly unowned or cross-source META `proposed_cases`.
   - Reuse the exact same synthesis pipeline in both onboarding Stage 4 backfill and recurring Scout runs so discovery compounds over time without hardcoding workflows.

## Why `life_map` Precedes `historical_backfill`

Historical messages often contain superseded plans, retired projects, or old strategies. Building `life-map/{INDEX.md, events.md, decisions.md, entities/}` first from authoritative local workspaces, recent cross-harness threads, calendars, and cloud agent memory ensures every proposed Lifeline Case is reality-checked against current truth before entering `queued`.

### Living Life Events (`life-map/events.md`) & Auto-Expiry

Permanent entity cards (`entities/{people,orgs,projects,accounts}/*.md`) hold durable facts and relationships; temporary active, upcoming, and recent happenings (travel, milestones, appointments, deadlines) live in **`life-map/events.md`** so entity files never go stale:

- **Line format:** `- [YYYY-MM-DD..YYYY-MM-DD] **Title** (kind | entities: a, b | keep_until: YYYY-MM-DD) — Note` (single-day `[YYYY-MM-DD]` defaults `end_date = start_date`; omitted `keep_until` defaults to `end_date + 7 days`).
- **Automatic Shepherd expiry:** On every `Shepherd.Tick()`, `PruneExpiredLifeEvents` moves any event past `keep_until` out of `life-map/events.md` and appends it to `life-map/events-archive.md` (`archived: YYYY-MM-DD`), keeping `events.md` concise while preserving history.
- **Collector & CLI updates:** Collectors emit `{"type": "life_event", "title": "...", "start_date": "YYYY-MM-DD", "end_date": "YYYY-MM-DD", "keep_until": "YYYY-MM-DD", "kind": "event|travel|milestone|deadline|health", "entities": [...], "note": "..."}` on stdout for `Store.IngestJSONL` (idempotent upsert), or agents/users manage events directly via CLI or HTTP (`POST /v1/lifeline/map/events`, `POST /v1/lifeline/map/prune`).

### Temporal Inbox vs. Meta Lifeline Boundary

- **Temporal Inbox (Landline triage):** Handles immediate real-time emails, SMS, and calls directly in existing owning threads (`Do not create new chats automatically`).
- **Meta Lifeline (`<lifeline-dir>/life.db`):** Reserved strictly for **META analysis, multi-event aggregate patterns, and unowned long-term/short-term improvements** — NEVER single incoming emails, SMS, OTPs, login notices, or topics already owned by an active, pinned, or timer-armed thread.
- **Impact-Based Approval & Pre-Approval Verification Gate:** Routine low-impact bureaucratic, bank/KYC, utility, SaaS, and customer-support follow-ups, spam reports, unsubscribes, and `$0` free-cancel holds auto-execute autonomously via idempotent `effects` WAL keys. High-impact external actions under `ask_first` (interpersonal/friend/family/colleague messages, sales/investor/networking outreach, named business/landlord relationships, peer-to-peer payment requests after ±14d cross-rail reconciliation, legal/immigration filings, account closures, and out-of-envelope spend) transition straight to `blocked` via `policy_blocked` with zero reroute (rerouting once ONLY on `harness_refusal`). When `hooks.verify_cmd` is configured, Shepherd runs a **cross-family Pre-Approval Verification pass (`verify_mode: pre_approval`)** BEFORE notifying the user: facts and drafts are verified (`landline lifeline verify-approval`), rejected back to `queued` on an alternate harness (3-retry cap), or dropped if false positive — ensuring only fact-checked, plain-English `needs_approval` alerts ever reach the user.
- **Human Status Overview (`landline lifeline status`):** Groups Cases into four plain-English buckets (`Waiting On You`, `Working Now`, `Scheduled`, `Done`) showing who is working, plain-English summary, action needed, and exact delivered `ntfy` status.
- **Phone-Reachable, Zero-Prior-Context Alerts (`notify_user`):** Alerts must assume zero prior context (state what the issue/ID is, why it matters, and the exact next step in 1–2 sanitized plain sentences; omit credentials, OTPs, account numbers, SSNs, and email addresses). Prefer native phone-reachable thread deep links (`codex://threads/<id>?hostId=local` when available) rather than `127.0.0.1` or private tailnet URLs that cannot open from a phone off tailnet.

```sh
landline lifeline map status --dir ~/lifeline
landline lifeline map lint --dir ~/lifeline
landline lifeline map search "<topic>" --dir ~/lifeline
landline lifeline map events --dir ~/lifeline [--json]
landline lifeline map event-add --title "<title>" --start YYYY-MM-DD [--end YYYY-MM-DD] [--keep-until YYYY-MM-DD] [--kind event|travel|milestone|deadline|health] [--entities a,b] [--note "<note>"] --dir ~/lifeline
landline lifeline map prune --dir ~/lifeline
```

## Idempotent Resume Protocol

Any agent or user resuming setup across sessions or compactions runs:

```sh
# 1. Inspect the exact next incomplete step and fix command
landline lifeline onboard next --dir ~/lifeline

# 2. Execute the reported fix_cmd, then re-verify
landline lifeline onboard status --dir ~/lifeline

# 3. Final hard gate before declaring completion
landline lifeline doctor --strict --dir ~/lifeline --json
```

## HTTP & MCP Visibility

- `GET /v1/lifeline/onboarding` (alias `/v1/cases/onboarding`) returns the full `OnboardingReport` JSON for the `#lifeline` UI checklist.
- `GET /v1/lifeline/map` (alias `/v1/cases/map`, plus `?path=<relpath>`) serves the Living Life Map overview (including `events`, `events_count`, and `expired_events_count`) and confined Markdown reader; `POST /v1/lifeline/map/events` upserts an event and `POST /v1/lifeline/map/prune` archives expired events into `events-archive.md`.
- `GET /v1/lifeline/status` (alias `/v1/cases/status`) and MCP tool `cases_status` embed the `onboarding` object; MCP tool `cases_map` provides read-only Life Map status/read/search/lint access.

---

## Daily Long-Horizon Execution: Generic Case Checklists & Hard Completion Gate

The exact same anti-laziness verification discipline applies to **every multi-step Lifeline Case** (`schema_version = 2`), without hardcoding any domain or workflow.

### 1. Case Checklist Schema (`cases.checklist_json`)

Any Case may carry a JSON array of verifiable checklist items:

```json
[
  {
    "id": "gather-proof",
    "label": "Capture confirmation artifact",
    "check_cmd": "test -s cases/L-1/proof.txt",
    "required": true,
    "status": "pending",
    "evidence": ""
  }
]
```

### 2. Reality-Check & Resumable Actor Loop (`map`, `next`, `check`)

Because Actors may compact, time out, or fail over mid-Case, every Actor:

1. Reads `life-map/INDEX.md`, `life-map/events.md`, `life-map/decisions.md`, and matching entity files (`landline lifeline map search <topic>`, `landline lifeline map events`, or MCP `cases_map`) before acting so no action contradicts active happenings or a dated decision/pivot.
2. Resumes from durable DB state and Case workspace (`cases/<id>/{BRIEF.md, STATE.md, ledger.jsonl, drafts/, proof/}`):

```sh
# Fetch the next unchecked required checklist item and current blockers
landline lifeline next <case_id> --dir ~/lifeline --json

# Execute check_cmd probes (when --status is omitted) or record explicit evidence
landline lifeline check <case_id> --dir ~/lifeline --json
landline lifeline check <case_id> --item <id> --status pass --evidence "artifact path or output" --dir ~/lifeline
```

3. Updates `life-map/` on Case close whenever durable entity facts, relationships, or decisions changed.

### 3. Hard Completion Gate (`landline lifeline exit <case_id> --status completed`)

`HandleActorExit` refuses `exit_status="completed"` with `ErrCompletionGateBlocked` (and leaves the Case in `running`) whenever ANY of these hold:

1. `proof_ref` is empty.
2. Any external `effects` row for `<case_id>` remains in `unknown` or `dispatching` state.
3. Any checklist item with `required: true` does not have `status == "pass"`.
