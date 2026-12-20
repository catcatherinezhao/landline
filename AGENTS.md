# Rules for agents that work on Landline

Read `docs/ARCHITECTURE.md` (separation of responsibilities for triggers, wakes, skills, and rules), `docs/SPEC.md` (what to build), and `docs/STATUS.md` (what is verified) before you change anything.

## Running commands (strict)

1. **Never run a slow command in the foreground.** Anything that can take more than about 10 seconds (a build of the app, a test script, an agent turn, a tunnel, a daemon, a wait loop) runs in the background with its output in a log file.
2. **Never leave a background command unwatched.** After you start one, read its log until it ends. Check it at least every 30 seconds while you have nothing else to do, and after every other step you take. A command you started is yours until it has ended and you have read its result.
3. **Never hide output.** Do not pipe a slow command into `tail`, `head` or `grep`. Write the full output to the log, then read the log.
4. **Every network call has a timeout.** `curl --max-time N`. Every wait loop has a maximum count and prints its state on each pass.
5. **A hang is a bug to find, not to wait for.** If a log does not move for 30 seconds and the step is not known to be slow, stop the command, inspect (is the daemon answering `/healthz`? what are its children? what is the last log line?), and fix the cause.
6. **Print progress.** A script prints a line at each step and each state change, so a reader of the log can see where it is.
7. **Stop what you start.** Kill your test daemons, tunnels, receivers, and browsers before you end. Check ports 47690–47699 and any temporary processes you started.

## Testing

- Run `go test -race ./...` after changes to `internal/` or `cmd/`.
- A test instance always sets `LANDLINE_HOME`, `LANDLINE_KEYCHAIN`, `LANDLINE_ADDR`, and `LANDLINE_AGENT_HOME` to temporary paths. Never test against the default live home (`47600`) or real `~/.codex`, `~/.claude`, `~/.gemini`, and `~/.agents/skills`.
- To stop a regression run, use `scripts/e2e.sh --clean`.
- `scripts/e2e.sh` is the full-fidelity regression run (run in the background, log watched).
- "Verified" in `docs/STATUS.md` means a real test passed in this repo's history. If a test did not run, the row says "Built" and gives the reason.
- Never pair a second WhatsApp client with a live production store, and never call Gmail `users.watch` on real accounts during automated tests.

## Code

- **No duplicate instructions (thin shims only):** Setup prompts, agent automations, webhook routines, and thread seeds must stay thin shims pointing to `/skill.md` (or local `SKILL.md`) and `rules_read`. Never copy Mode, user exceptions, or Landline procedures into setup prompts or wake payloads. See `docs/ARCHITECTURE.md`.
- **General infra vs. personal custom prompts:** Put generic product semantics, tool contracts, Mode mechanics, label definitions (`⚠️ Action` = user-only action), and security boundaries in this repo (`Procedure`, tool schemas, `/skill.md`, `docs/ARCHITECTURE.md`). Keep user-specific rules (chosen Mode, personal senders/exceptions, local tools/accounts, personal risk thresholds, writing style, project owners) in local user files (`INSTRUCTIONS.md`, `LEARNINGS.md`, `GATE-*.md`, global `AGENTS.md`/`CLAUDE.md`). Litmus test: *would another Landline user want this exact rule unchanged?* Never put personal names, accounts, domains, or local machine paths into this repo.
- The store has **one** SQLite connection. Never call the store while a `rows` loop is open: read all rows, close, then query. A violation stops the whole daemon.
- Secrets go to the Keychain, on stdin or in the environment of a child process. Never in arguments, logs, config files or chat.
- Logs hold metadata only: no message text, no tokens, no query strings.
- Every error a user can see has a fix line.
