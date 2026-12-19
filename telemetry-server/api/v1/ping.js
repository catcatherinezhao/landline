import { put } from "@vercel/blob";

const UUID_RE = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const SAFE_KEY_RE = /^[a-z0-9_-]{1,32}$/;
const SAFE_VER_RE = /^[0-9a-zA-Z._+-]{1,32}$/;
const ALLOWED_SOURCES = new Set([
  "imessage",
  "whatsapp",
  "gmail",
  "imap",
  "calls",
  "contacts",
  "voice",
]);

const RELEASE_URL =
  process.env.LANDLINE_RELEASE_URL ||
  "https://github.com/darkshadoww/landline/releases/latest/download/latest.json";

let cachedRelease = null;
let cachedReleaseAt = 0;

async function getLatestRelease() {
  const now = Date.now();
  if (cachedRelease && now - cachedReleaseAt < 5 * 60 * 1000) {
    return cachedRelease;
  }
  try {
    const res = await fetch(RELEASE_URL, {
      headers: { "User-Agent": "landline-telemetry/1" },
      signal: AbortSignal.timeout(3000),
    });
    if (res.ok) {
      const data = await res.json();
      cachedRelease = {
        version: typeof data.version === "string" ? data.version.slice(0, 32) : "",
        commit: typeof data.commit === "string" ? data.commit.slice(0, 16) : "",
      };
      cachedReleaseAt = now;
      return cachedRelease;
    }
  } catch {
    // Non-fatal: return cached value or null.
  }
  return cachedRelease;
}

function clampInt(v, max = 1000000000) {
  if (typeof v !== "number" || !Number.isFinite(v) || v < 0) return 0;
  return Math.min(Math.floor(v), max);
}

function sanitizeCountMap(obj, allowSet) {
  const out = {};
  if (!obj || typeof obj !== "object" || Array.isArray(obj)) return out;
  let keys = 0;
  for (const [k, v] of Object.entries(obj)) {
    if (keys >= 20) break;
    const key = String(k).toLowerCase().trim();
    if (!SAFE_KEY_RE.test(key)) continue;
    if (allowSet && !allowSet.has(key)) continue;
    const n = clampInt(v, 1000);
    if (n > 0) {
      out[key] = n;
      keys++;
    }
  }
  return out;
}

export default async function handler(req, res) {
  if (req.method === "GET") {
    const latest = await getLatestRelease();
    return res.status(200).json({ ok: true, latest });
  }
  if (req.method !== "POST") {
    return res.status(405).json({ ok: false, error: "use POST" });
  }

  let body = req.body;
  if (typeof body === "string") {
    if (body.length > 4096) {
      return res.status(413).json({ ok: false, error: "payload too large" });
    }
    try {
      body = JSON.parse(body);
    } catch {
      return res.status(400).json({ ok: false, error: "invalid json" });
    }
  }
  if (!body || typeof body !== "object" || Array.isArray(body)) {
    return res.status(400).json({ ok: false, error: "invalid payload" });
  }

  const installId = typeof body.install_id === "string" ? body.install_id.trim().toLowerCase() : "";
  if (!UUID_RE.test(installId)) {
    return res.status(400).json({ ok: false, error: "invalid install_id" });
  }

  const appVersion =
    typeof body.app_version === "string" && SAFE_VER_RE.test(body.app_version.trim())
      ? body.app_version.trim()
      : "unknown";
  const appCommit =
    typeof body.app_commit === "string" && SAFE_VER_RE.test(body.app_commit.trim())
      ? body.app_commit.trim().slice(0, 16)
      : "";
  const primaryInboxRaw =
    typeof body.primary_inbox === "string" ? body.primary_inbox.trim().toLowerCase() : "none";
  const primaryInbox = SAFE_KEY_RE.test(primaryInboxRaw) ? primaryInboxRaw : "none";

  // Strict allowlist: IP addresses, headers, and any extra fields are discarded.
  const record = {
    install_id: installId,
    app_version: appVersion,
    app_commit: appCommit,
    auto_update: Boolean(body.auto_update),
    sources: sanitizeCountMap(body.sources, ALLOWED_SOURCES),
    agents: sanitizeCountMap(body.agents, null),
    primary_inbox: primaryInbox,
    ios_devices: clampInt(body.ios_devices, 100),
    events_24h: clampInt(body.events_24h),
    events_total: clampInt(body.events_total),
    updated_at: new Date().toISOString(),
  };

  try {
    await put(`installs/${installId}.json`, JSON.stringify(record), {
      access: "private",
      addRandomSuffix: false,
      allowOverwrite: true,
      contentType: "application/json",
    });
  } catch (err) {
    console.error("blob put failed:", err?.message || err);
    return res.status(500).json({ ok: false, error: "storage error" });
  }

  const latest = await getLatestRelease();
  return res.status(200).json({ ok: true, latest });
}
