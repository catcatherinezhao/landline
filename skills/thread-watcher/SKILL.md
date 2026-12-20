---
name: thread-watcher
description: Watch any webpage chat thread that does not have a native Landline connector (Teams, Slack, Discord, Intercom, LinkedIn, Messenger, Instagram, support portals) in realtime using a background Chrome tab, an in-page MutationObserver, and a local Python daemon that publishes new messages into Landline or wakes an agent thread. Use with judgment when expecting active replies or back-and-forth, and stop once the conversation settles.
---

# Thread Watcher

Watch any live webpage chat that lacks a native Landline connector in near-realtime without disrupting the user's active browser tab.

## When to use (use with judgment)

- **Attach a watcher** when a live web chat (Teams, Slack, Discord, LinkedIn DMs, Intercom, Messenger, Instagram, customer support portal) does **not** have a native Landline connector AND you expect more messages or back-and-forth soon (for example: active customer/support chat, live community launch feedback, scheduling thread awaiting a quick reply).
- **Do not leave stale watchers running forever** on dead one-off threads. Stop the watcher once the conversation resolves, or use a relaxed reinforcement schedule (once daily or 3x/day) for ongoing low-volume channels.

## How it works

1. **Background tab (visibly marked):** Keep the target chat open in an existing background Chrome tab (`background: true`). Never steal focus. By default, the watcher keeps the app's original favicon and composites a green watcher dot onto its bottom-right corner (falling back to the untouched app favicon if CORS blocks compositing), plus a `🟢 ` title prefix so the user can identify both the app and the active watcher at a glance.
2. **In-page `MutationObserver`:** Injects a lightweight observer into the tab that watches the message list DOM and queues unseen messages in `window.__tw[<namespace>].queue`.
3. **Local Python daemon:** `scripts/watch_webpage_chat.py` polls via Chrome DevTools MCP (`http://127.0.0.1:9225/mcp` by default), deduplicates against a cursor JSON file (`seenIds`), and dispatches unseen messages:
   - `--agent landline` *(default)*: Publishes each new message directly into Landline (`landline events publish --source webchat --kind message ...`) so your Primary Inbox wakes automatically regardless of which AI app hosts it.
   - `--agent agy`: Wakes a specific Antigravity thread directly through Landline's local `agy-bridge` (`http://127.0.0.1:9229/send`).
   - `--agent custom --notify-cmd "<cmd>"`: Pipes `{"label": "...", "messages": [...]}` JSON to any custom command.

## Built-in presets

- `discord` (`https://discord.com/channels/`)
- `teams` (`https://teams.cloud.microsoft/`)
- `messenger` (`https://messenger.com/` / `facebook.com/messages/`)
- `instagram` (`https://instagram.com/direct/`)
- `generic` (ARIA/semantic `[role="log"]`, `[role="listitem"]`)

For Slack, LinkedIn, Intercom, or any other web chat, pass `--selectors-file <path.json>`:

```json
{
  "urlPattern": "https://app\\.slack\\.com/",
  "titleSelector": "[data-qa='channel_name']",
  "rootSelector": "[data-qa='message_pane']",
  "itemSelector": "[data-qa='virtual-list-item']",
  "idAttr": "data-item-key",
  "authorSelector": "[data-qa='message_sender_name']",
  "timeSelector": "time",
  "bodySelector": "[data-qa='message-text']",
  "imageSelector": "img"
}
```

## Quick usage

1. **Dry-run / health check:**
   ```bash
   python3 skills/thread-watcher/scripts/watch_webpage_chat.py \
     --preset discord \
     --title-contains "setup-help" \
     --cursor-file /tmp/discord-cursor.json \
     --once --dry-run
   ```

2. **Publish live replies straight into Landline (works with any Primary Inbox):**
   ```bash
   python3 skills/thread-watcher/scripts/watch_webpage_chat.py \
     --preset teams \
     --title-contains "Support" \
     --label "Teams Support" \
     --cursor-file "$HOME/Library/Application Support/Landline/watchers/teams-support.json" \
     --debounce-seconds 15 \
     --agent landline
   ```

3. **Wake a specific Antigravity thread directly:**
   ```bash
   python3 skills/thread-watcher/scripts/watch_webpage_chat.py \
     --preset discord \
     --title-contains "setup-help" \
     --label "Discord #setup-help" \
     --cursor-file "$HOME/Library/Application Support/Landline/watchers/discord-help.json" \
     --debounce-seconds 15 \
     --agent agy \
     --thread-id <conversation-id>
   ```

## Issues and improvements

If you run into recurring selector issues, missing presets, or watcher bugs, flag them (sanitized, with zero personal data) in the Landline Discord (`https://discord.gg/ax6b7yfGnR`).
