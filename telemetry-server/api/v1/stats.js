import crypto from "node:crypto";
import { get, list } from "@vercel/blob";

function authorized(req) {
  const expected = process.env.TELEMETRY_ADMIN_TOKEN || "";
  if (!expected) return false;
  const auth = req.headers.authorization || "";
  const got = auth.startsWith("Bearer ") ? auth.slice(7).trim() : "";
  const a = Buffer.from(expected);
  const b = Buffer.from(got);
  if (a.length !== b.length) return false;
  return crypto.timingSafeEqual(a, b);
}

async function mapLimit(items, limit, fn) {
  const results = [];
  let idx = 0;
  const workers = Array.from({ length: Math.min(limit, items.length) }, async () => {
    while (idx < items.length) {
      const i = idx++;
      results[i] = await fn(items[i]);
    }
  });
  await Promise.all(workers);
  return results;
}

function median(nums) {
  if (!nums.length) return 0;
  const sorted = [...nums].sort((a, b) => a - b);
  const mid = Math.floor(sorted.length / 2);
  return sorted.length % 2 ? sorted[mid] : Math.round((sorted[mid - 1] + sorted[mid]) / 2);
}

export default async function handler(req, res) {
  if (req.method !== "GET") {
    return res.status(405).json({ ok: false, error: "use GET" });
  }
  if (!authorized(req)) {
    return res.status(401).json({ ok: false, error: "unauthorized" });
  }

  try {
    const blobs = [];
    let cursor;
    do {
      const page = await list({ prefix: "installs/", cursor, limit: 1000 });
      blobs.push(...page.blobs);
      cursor = page.hasMore ? page.cursor : undefined;
    } while (cursor);

    const records = (
      await mapLimit(blobs, 4, async (b) => {
        try {
          const out = await get(b.pathname, { access: "private" });
          if (!out || out.statusCode !== 200 || !out.stream) return null;
          const text = await new Response(out.stream).text();
          return JSON.parse(text);
        } catch {
          return null;
        }
      })
    ).filter(Boolean);

    const now = Date.now();
    const dayMs = 24 * 60 * 60 * 1000;
    let active24h = 0;
    let active7d = 0;
    let active30d = 0;
    let autoUpdateOn = 0;
    let iosPairedInstalls = 0;
    let iosDevicesTotal = 0;
    let events24hSum = 0;
    let eventsTotalSum = 0;
    const events24hList = [];
    const sourceInstalls = {};
    const sourceConnections = {};
    const agentInstalls = {};
    const agentConnections = {};
    const primaryInbox = {};
    const versions = {};

    for (const r of records) {
      const ts = Date.parse(r.updated_at || "");
      const age = Number.isFinite(ts) ? now - ts : Infinity;
      if (age <= dayMs) active24h++;
      if (age <= 7 * dayMs) active7d++;
      if (age <= 30 * dayMs) active30d++;
      if (r.auto_update) autoUpdateOn++;
      const ios = Number(r.ios_devices) || 0;
      if (ios > 0) {
        iosPairedInstalls++;
        iosDevicesTotal += ios;
      }
      const e24 = Number(r.events_24h) || 0;
      const eTot = Number(r.events_total) || 0;
      if (age <= dayMs) events24hSum += e24;
      eventsTotalSum += eTot;
      if (age <= 7 * dayMs) events24hList.push(e24);

      for (const [k, v] of Object.entries(r.sources || {})) {
        const n = Number(v) || 0;
        if (n > 0) {
          sourceInstalls[k] = (sourceInstalls[k] || 0) + 1;
          sourceConnections[k] = (sourceConnections[k] || 0) + n;
        }
      }
      for (const [k, v] of Object.entries(r.agents || {})) {
        const n = Number(v) || 0;
        if (n > 0) {
          agentInstalls[k] = (agentInstalls[k] || 0) + 1;
          agentConnections[k] = (agentConnections[k] || 0) + n;
        }
      }
      const pi = r.primary_inbox || "none";
      primaryInbox[pi] = (primaryInbox[pi] || 0) + 1;
      const ver = r.app_commit ? `${r.app_version} (${r.app_commit})` : r.app_version || "unknown";
      versions[ver] = (versions[ver] || 0) + 1;
    }

    return res.status(200).json({
      ok: true,
      generated_at: new Date().toISOString(),
      installs: {
        total: records.length,
        active_24h: active24h,
        active_7d: active7d,
        active_30d: active30d,
        auto_update_on: autoUpdateOn,
        ios_paired_installs: iosPairedInstalls,
        ios_devices_total: iosDevicesTotal,
      },
      events: {
        events_24h_sum: events24hSum,
        events_24h_median_active_7d: median(events24hList),
        events_total_sum: eventsTotalSum,
      },
      sources: { installs: sourceInstalls, connections: sourceConnections },
      agents: { installs: agentInstalls, connections: agentConnections },
      primary_inbox: primaryInbox,
      versions,
    });
  } catch (err) {
    console.error("stats failed:", err?.message || err);
    return res.status(500).json({ ok: false, error: "stats error" });
  }
}
