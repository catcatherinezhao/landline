# Autonomous Cases Onboarding & Long-Horizon Verification

This document defines Landline's **enforced 10-step onboarding state machine**, idempotent resume protocol, and anti-laziness verification gate for Autonomous Cases (`internal/cases/`).

## Hard Invariant: Anti-Laziness Verification Gate

**No agent, installer, or automation may claim Autonomous Cases setup is complete until:**

```sh
landline cases doctor --strict --dir <private-dir>
```

exits `0` with `ready: true` (`10/10` probes passing).

- Checking only that files exist on disk is insufficient.
- Leaving `dispatch_cmd` unwired, collectors unscheduled in `jobs`, inert `expectations` rows with blank keys, or a truncated historical backfill causes `landline cases doctor --strict` to exit non-zero and name the exact failing step and remediation command.

## State Machine

Autonomous Cases transitions through three observable states computed dynamically from `life.db` and the private instance directory:

1. `uninitialized` (`0/10` passing): directory or `life.db` has not been created yet.
2. `onboarding` (`1..9/10` passing): partial setup; `next_step` identifies the first unverified step and its `fix_cmd`.
3. `steady_state` (`10/10` passing, `ready: true`): daemon, hooks, scheduled collectors, backups, backfill, playbooks, telemetry, and live autonomous dispatch are all verified.

## The 10 Machine Probes

| # | Step ID | What Is Probed | Pass Requirement |
|---|---|---|---|
| 1 | `init_dir` | Directory mode & SQLite DB | Dir exists with mode `0700`; `life.db` exists, `PRAGMA quick_check=ok`, `schema_version >= 1`. |
| 2 | `versioning` | Local-only git & backups | `.git` present, `pushInsteadOf` dead-URL rewrite configured, executable `.git/hooks/pre-push`, and verified backup recorded (`last_backup_at` or snapshot file). |
| 3 | `skills_and_rules` | Operating contract & profile | `AGENTS.md`, `config.yaml`, and concise `profile/core.md` (`<= 600` words) exist and are non-empty. |
| 4 | `daemon_and_hooks` | Shepherd daemon & dispatch hook | `life.db` health `ok`, `landline cases serve` PID alive, and `hooks.dispatch_cmd` resolves to an executable binary (or `hooks.auto_dispatch: true`). |
| 5 | `collectors_and_jobs` | Scheduled collectors & backup job | At least one scheduled collector or backup job configured; every enabled collector and backup job is registered in `jobs` with `0` rows in `error` state. |
| 6 | `expectations_valid` | Expectations schema integrity | Zero active `expectations` rows with empty `entity_key`, and zero active `absence` rows with empty `expected_by`. |
| 7 | `historical_backfill` | Historical analysis & cursors | `backfill.completed_at` (or `cursor.backfill_completed_at`) set, baseline report file exists on disk, at least one source `cursor.*` stamped, and backfill not flagged truncated. |
| 8 | `benchmark_and_playbooks` | Decision rubric & playbooks | Valid `models/active_gate.json` (`gate_version` set), non-empty `models/RUBRIC.md`, and at least one `.md` playbook under `playbooks/`. |
| 9 | `master_thread_and_ui` | Control plane & telemetry | Non-empty `QUEUE.md`, valid JSON in `telemetry/quota.json` and `telemetry/resources.json`, and at least one active fact indexed in FTS5 `facts`. |
| 10 | `steady_state_active` | Proven autonomous execution | Shepherd daemon alive AND at least one Case in `running`, `waiting`, or `done` (or at least one logged `actor`/`verifier` run). |

## Idempotent Resume Protocol

Any agent or user resuming setup across sessions or compactions runs:

```sh
# 1. Inspect the exact next incomplete step and fix command
landline cases onboard next --dir <private-dir>

# 2. Execute the reported fix_cmd, then re-verify
landline cases onboard status --dir <private-dir>

# 3. Final hard gate before declaring completion
landline cases doctor --strict --dir <private-dir> --json
```

## HTTP & MCP Visibility

- `GET /v1/cases/onboarding` returns the full `OnboardingReport` JSON for the localhost UI checklist (`#cases`).
- `GET /v1/cases/status` and MCP tool `cases_status` embed the same `onboarding` object so every connected agent immediately sees whether the system is in `onboarding` or `steady_state` and what `next_step` requires attention.

---

## Daily Long-Horizon Execution: Generic Case Checklists & Hard Completion Gate

The exact same anti-laziness verification discipline applies to **every multi-step Case** (`schema_version = 2`), without hardcoding any domain or workflow.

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

### 2. Resumable Actor Loop (`next` & `check`)

Because Actors may compact, time out, or fail over to another harness mid-Case, every Actor resumes from durable DB state:

```sh
# 1. Fetch the next unchecked required checklist item and current blockers
landline cases next <case_id> --dir <private-dir> --json

# 2. Execute check_cmd probes (when --status is omitted) or record explicit evidence
landline cases check <case_id> --dir <private-dir> --json
landline cases check <case_id> --item <id> --status pass --evidence "artifact path or output" --dir <private-dir>
```

### 3. Hard Completion Gate (`landline cases exit <case_id> --status completed`)

`HandleActorExit` refuses `exit_status="completed"` with `ErrCompletionGateBlocked` (and leaves the Case in `running`) whenever ANY of these hold:

1. `proof_ref` is empty.
2. Any external `effects` row for `<case_id>` remains in `unknown` or `dispatching` state.
3. Any checklist item with `required: true` does not have `status == "pass"`.

The refusal error lists every blocking item explicitly so the Actor (or failover harness) completes the missing verification instead of prematurely declaring success.

