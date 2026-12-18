(() => {
  "use strict";

  const MODULES = [
    { key: "backfill", label: "Historical Analysis" },
    { key: "realtime_gate", label: "Real-Time Gate" },
    { key: "fast_lane", label: "Fast-Lane Alerts" },
    { key: "goals_scout", label: "Goals & Scout" },
    { key: "cost_resources", label: "Cost & Resources" }
  ];

  const state = {
    loaded: false,
    loading: false,
    error: null,
    status: null,
    sub: "queue",
    mandate: "all",
    bucketFilter: "all", // "all" | "needs_you" | "working" | "scheduled" | "done"
    doneExpanded: null,
    queueQuery: "",
    cases: [],
    counts: {},
    notifications: [],
    notifDrawerOpen: false,
    quickBusyId: "",
    goals: [],
    goalsScorecard: null,
    runs: [],
    runsSummary: null,
    improvements: [],
    impScope: "all",
    factsQuery: "",
    facts: [],
    factsLoading: false,
    selectedId: null,
    detail: null,
    detailSummary: null,
    detailLoading: false,
    detailError: null,
    activePanel: "", // "defer" | "drop" | "feedback" | ""
    feedbackScope: "this_item",
    busyAction: false,
    enableDraft: {
      dir: "",
      modules: {
        backfill: true,
        realtime_gate: true,
        fast_lane: true,
        goals_scout: true,
        cost_resources: true
      }
    },
    enabling: false,
    backfillBusy: false,
    togglingMod: "",
    onbExpanded: null,
    onbChecking: false,
    lifeMap: null,
    mapLoading: false,
    mapSel: "INDEX.md",
    mapFilter: "",
    mapDocs: {},
    mapDocLoading: false,
    mapDocError: null,
    mapPruning: false
  };

  let factsTimer = 0;
  let refreshBusy = false;
  let drawerEl = null;

  function LL() { return window.LL || {}; }
  function esc(v) { return LL().esc ? LL().esc(v) : String(v ?? ""); }
  function api(p, m, b) { return LL().api(p, m, b); }
  function toast(t, k) { if (LL().toast) LL().toast(t, k); }
  function errOut(e, c) { return LL().errOut ? LL().errOut(e, c) : `<div class="err">${esc(e && e.message || e)}</div>`; }
  function fmtDT(iso) { return LL().fmtDateTime ? LL().fmtDateTime(iso) : String(iso || ""); }
  function fmtD(iso) {
    if (!iso) return "";
    const s = String(iso).trim();
    if (/^\d{4}-\d{2}-\d{2}$/.test(s)) {
      const d = new Date(s + "T12:00:00");
      if (!isNaN(d.getTime())) return d.toLocaleDateString([], { month: "short", day: "numeric", year: "numeric" });
      return s;
    }
    return LL().fmtDate ? LL().fmtDate(s) : s;
  }

  function parseISODate(iso) {
    const s = String(iso || "").trim();
    if (!/^\d{4}-\d{2}-\d{2}$/.test(s)) return null;
    const d = new Date(s + "T12:00:00");
    if (isNaN(d.getTime())) return null;
    return {
      y: d.getFullYear(),
      m: d.getMonth(),
      d: d.getDate(),
      mon: d.toLocaleDateString([], { month: "short" })
    };
  }

  function fmtEventRange(startIso, endIso) {
    const s = parseISODate(startIso);
    if (!s) return String(startIso || "");
    const e = parseISODate(endIso);
    const curY = new Date().getFullYear();
    const yrS = s.y !== curY ? `, ${s.y}` : "";
    if (!e || (e.y === s.y && e.m === s.m && e.d === s.d)) {
      return `${s.mon} ${s.d}${yrS}`;
    }
    if (e.y === s.y && e.m === s.m) {
      return `${s.mon} ${s.d}–${e.d}${yrS}`;
    }
    if (e.y === s.y) {
      return `${s.mon} ${s.d}–${e.mon} ${e.d}${yrS}`;
    }
    return `${s.mon} ${s.d}–${e.mon} ${e.d}`;
  }

  function eventStateBadge(st) {
    const k = String(st || "").toLowerCase();
    if (k === "active") return `<span class="cs-badge ev-active">Active</span>`;
    if (k === "upcoming") return `<span class="cs-badge ev-upcoming">Upcoming</span>`;
    if (k === "expired") return `<span class="cs-badge s-warn">Expired</span>`;
    return `<span class="cs-badge s-dim">Recent</span>`;
  }

  function fmtUSD(v) {
    const n = Number(v);
    if (!Number.isFinite(n) || n === 0) return "$0";
    if (Math.abs(n) >= 100) return "$" + n.toLocaleString(undefined, { maximumFractionDigits: 0 });
    if (Math.abs(n) >= 0.01) return "$" + n.toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 });
    return "$" + n.toFixed(4);
  }

  function fmtNum(v) {
    const n = Number(v);
    if (!Number.isFinite(n)) return "0";
    return n.toLocaleString();
  }

  function stripFrontmatter(md) {
    const s = String(md || "");
    if (!s.startsWith("---\n") && !s.startsWith("---\r\n")) return s;
    const end = s.indexOf("\n---", 3);
    if (end < 0) return s;
    const nl = s.indexOf("\n", end + 4);
    return nl < 0 ? "" : s.slice(nl + 1).replace(/^\s*\n/, "");
  }

  function renderInlineMD(line) {
    let s = esc(line);
    s = s.replace(/`([^`]+)`/g, "<code>$1</code>");
    s = s.replace(/\*\*([^*]+)\*\*/g, "<strong>$1</strong>");
    s = s.replace(/\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)/g, '<a target="_blank" rel="noopener" href="$2">$1</a>');
    return s;
  }

  function renderMD(raw) {
    const text = stripFrontmatter(raw).replace(/\r\n/g, "\n");
    if (!text.trim()) return `<div class="empty">Empty document</div>`;
    const lines = text.split("\n");
    const out = [];
    let i = 0;
    while (i < lines.length) {
      const ln = lines[i];
      const trim = ln.trim();
      if (!trim) { i++; continue; }
      if (trim.startsWith("```")) {
        const code = [];
        i++;
        while (i < lines.length && !lines[i].trim().startsWith("```")) {
          code.push(lines[i]);
          i++;
        }
        i++;
        out.push(`<pre><code>${esc(code.join("\n"))}</code></pre>`);
        continue;
      }
      const hm = trim.match(/^(#{1,3})\s+(.*)$/);
      if (hm) {
        const lvl = hm[1].length;
        out.push(`<h${lvl}>${renderInlineMD(hm[2])}</h${lvl}>`);
        i++;
        continue;
      }
      if (/^[-*]{3,}$/.test(trim)) {
        out.push(`<hr style="border:0;border-top:1px solid var(--rule);margin:12px 0">`);
        i++;
        continue;
      }
      if (trim.startsWith("|") && i + 1 < lines.length && /^\|[\s:|-]+\|?$/.test(lines[i + 1].trim())) {
        const splitRow = (r) => r.trim().replace(/^\|/, "").replace(/\|$/, "").split("|").map((c) => c.trim());
        const head = splitRow(trim);
        i += 2;
        const rows = [];
        while (i < lines.length && lines[i].trim().startsWith("|")) {
          rows.push(splitRow(lines[i]));
          i++;
        }
        out.push(`<table><thead><tr>${head.map((c) => `<th>${renderInlineMD(c)}</th>`).join("")}</tr></thead><tbody>${rows.map((r) => `<tr>${r.map((c) => `<td>${renderInlineMD(c)}</td>`).join("")}</tr>`).join("")}</tbody></table>`);
        continue;
      }
      if (/^[-*]\s+/.test(trim)) {
        const items = [];
        while (i < lines.length && /^[-*]\s+/.test(lines[i].trim())) {
          items.push(`<li>${renderInlineMD(lines[i].trim().replace(/^[-*]\s+/, ""))}</li>`);
          i++;
        }
        out.push(`<ul>${items.join("")}</ul>`);
        continue;
      }
      if (/^\d+\.\s+/.test(trim)) {
        const items = [];
        while (i < lines.length && /^\d+\.\s+/.test(lines[i].trim())) {
          items.push(`<li>${renderInlineMD(lines[i].trim().replace(/^\d+\.\s+/, ""))}</li>`);
          i++;
        }
        out.push(`<ol>${items.join("")}</ol>`);
        continue;
      }
      const para = [];
      while (i < lines.length) {
        const t = lines[i].trim();
        if (!t || t.startsWith("#") || t.startsWith("```") || /^[-*]\s+/.test(t) || /^\d+\.\s+/.test(t) || t.startsWith("|")) break;
        para.push(renderInlineMD(t));
        i++;
      }
      out.push(`<p>${para.join(" ")}</p>`);
    }
    return `<div class="cs-md">${out.join("")}</div>`;
  }

  function rootEl() { return document.getElementById("v-lifeline") || document.getElementById("v-cases"); }

  function ensureDrawer() {
    if (drawerEl && drawerEl.isConnected) return drawerEl;
    drawerEl = document.createElement("div");
    drawerEl.className = "cs-drawer-scrim";
    drawerEl.id = "csDrawerScrim";
    drawerEl.setAttribute("aria-hidden", "true");
    drawerEl.innerHTML = `<aside class="cs-drawer" role="dialog" aria-modal="true" aria-label="Case detail" id="csDrawer"></aside>`;
    drawerEl.addEventListener("click", (e) => {
      if (e.target === drawerEl) closeDrawer();
    });
    document.body.appendChild(drawerEl);
    return drawerEl;
  }

  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape" && (state.selectedId || state.notifDrawerOpen)) {
      closeDrawer();
    }
  });

  const RAW_TOKEN_MAP = {
    outbound_human_contact: "Needs approval before contacting someone externally",
    policy_blocked: "Paused for your approval",
    ask_first: "Paused for your approval",
    spend_limit: "Needs approval for spend above limit",
    physical_world: "Needs approval for physical action",
    auth_required: "Needs sign-in or authorization",
    harness_refusal: "Rerouting to another agent",
    hard_policy_violation: "Blocked by safety rule"
  };

  function cleanText(raw, fallback) {
    let s = String(raw ?? "").replace(/\s+/g, " ").trim();
    if (!s) return fallback || "";
    const low = s.toLowerCase();
    if (RAW_TOKEN_MAP[low]) return RAW_TOKEN_MAP[low];
    s = s.replace(/\b(outbound_human_contact|policy_blocked|ask_first|spend_limit|physical_world|auth_required|harness_refusal|hard_policy_violation)\b/gi, (tok) => {
      return RAW_TOKEN_MAP[tok.toLowerCase()] || "";
    });
    s = s.replace(/\s*[—–]\s*/g, " · ").replace(/\s+/g, " ").trim();
    return s || fallback || "";
  }

  function safeDeepLink(u) {
    const t = String(u || "").trim();
    if (!t) return "";
    if (/^(https?:|codex:|claude:|antigravity:)\/\//i.test(t)) return t;
    if (t.startsWith("#lifeline") || t.startsWith("#cases") || t.startsWith("/")) return t;
    return "";
  }

  function fmtElapsed(iso) {
    if (!iso) return "";
    const ts = Date.parse(iso);
    if (Number.isNaN(ts)) return "";
    const sec = Math.max(0, Math.floor((Date.now() - ts) / 1000));
    if (sec < 60) return "<1m";
    const min = Math.floor(sec / 60);
    if (min < 60) return min + "m";
    const hr = Math.floor(min / 60);
    if (hr < 48) return hr + "h";
    return Math.floor(hr / 24) + "d";
  }

  function getHuman(c) {
    const h = (c && c.human) || {};
    const st = String((c && c.status) || "").toLowerCase();
    let rawBucket = String(h.bucket || "").toLowerCase();
    if (!rawBucket) {
      if (st === "running") rawBucket = "working_now";
      else if (st === "waiting") rawBucket = "verifying";
      else if (st === "done") rawBucket = "done";
      else if (st === "dropped") rawBucket = "dropped";
      else if (st === "deferred" || (c && c.defer_until && (st === "queued" || st === "waiting" || st === "proposed") && (Number.isNaN(Date.parse(c.defer_until)) || Date.parse(c.defer_until) > Date.now()))) rawBucket = "scheduled";
      else if (st === "blocked" || st === "proposed" || st === "needs_you") rawBucket = "needs_you";
      else rawBucket = "working_now";
    }
    let uiBucket = "working";
    if (rawBucket === "needs_you") uiBucket = "needs_you";
    else if (rawBucket === "working_now" || rawBucket === "verifying") uiBucket = "working";
    else if (rawBucket === "scheduled") uiBucket = "scheduled";
    else uiBucket = "done";

    let who = cleanText(h.who_is_working);
    if (!who) {
      const owner = (c && c.owner_harness) ? String(c.owner_harness) : "Lifeline";
      if (rawBucket === "needs_you") who = "Paused · waiting on you";
      else if (rawBucket === "verifying") who = `${owner} · verifying`;
      else if (rawBucket === "working_now") who = st === "running" ? `${owner} · working now` : "Queued · starting next tick";
      else if (rawBucket === "scheduled") who = (c && c.defer_until) ? `Scheduled · wakes ${fmtD(c.defer_until)}` : "Scheduled";
      else if (rawBucket === "done") who = "Completed (verified)";
      else who = "Closed / dropped";
    }

    const plainSummary = cleanText(h.plain_summary, cleanText(c && c.title, c && c.id));
    const whatWasDone = cleanText(h.what_was_done, "");
    const whereWorking = cleanText(h.where_working, "");
    const workspaceRel = String(h.workspace_rel || "").trim();
    const deliverableFiles = Array.isArray(h.deliverable_files) ? h.deliverable_files.filter(Boolean) : [];
    const actionNeeded = cleanText(h.action_needed, rawBucket === "needs_you" ? "Review draft and approve, defer, or drop." : "");
    return {
      rawBucket,
      uiBucket,
      who,
      plainSummary,
      whatWasDone,
      whereWorking,
      workspaceRel,
      deliverableFiles,
      actionNeeded,
      preApprovalVerified: !!h.pre_approval_verified,
      lastNotified: h.last_notified || null
    };
  }

  function fmtBytes(n) {
    const b = Number(n);
    if (!Number.isFinite(b) || b <= 0) return "";
    if (b < 1024) return b + " B";
    if (b < 1048576) return (b / 1024).toFixed(1) + " KB";
    return (b / 1048576).toFixed(1) + " MB";
  }

  function fmtCadence(sec) {
    const s = Number(sec);
    if (!Number.isFinite(s) || s <= 0) return "";
    if (s < 60) return s + "s";
    if (s < 3600) return Math.round(s / 60) + "m";
    if (s < 86400) return (s % 3600 === 0 ? (s / 3600) : (s / 3600).toFixed(1)) + "h";
    return (s % 86400 === 0 ? (s / 86400) : (s / 86400).toFixed(1)) + "d";
  }

  function notifSeverityBadge(sev) {
    const k = String(sev || "").toLowerCase();
    if (k === "p0_now" || k === "urgent") return `<span class="cs-badge p-urgent">Urgent</span>`;
    if (k === "needs_approval" || k === "high") return `<span class="cs-badge s-warn">Approval</span>`;
    if (k === "fyi_deliverable") return `<span class="cs-badge s-ok">Deliverable</span>`;
    if (k === "digest") return `<span class="cs-badge m-compound">Daily Brief</span>`;
    return "";
  }

  function notifStatusBadge(n, compact) {
    if (!n) return `<span class="cs-badge s-dim">Not yet notified</span>`;
    if (n.sent) {
      const ch = cleanText(n.channel || "ntfy");
      if (compact) return `<span class="cs-badge s-ok">${esc(ch)} sent${n.at ? " " + esc(fmtDT(n.at)) : ""}</span>`;
      return `<span class="cs-badge s-ok">Sent via ${esc(ch)}</span>`;
    }
    if (n.deferred) return `<span class="cs-badge s-warn">Deferred</span>`;
    if (n.skipped) return `<span class="cs-badge s-dim">Skipped</span>`;
    return `<span class="cs-badge s-warn">${compact ? "Not yet notified" : "Pending"}</span>`;
  }

  function renderNotifCardHTML(n, showCaseBtn) {
    if (!n) return "";
    const link = safeDeepLink(n.deep_link);
    const isExt = link && !link.startsWith("#");
    const title = cleanText(n.title, n.case_id ? `Alert ${n.case_id}` : "Alert");
    const body = cleanText(n.body, "");
    const cid = n.case_id || "";
    const sevBadge = notifSeverityBadge(n.severity);
    return `<div class="cs-notif-box">
      <div class="cs-notif-top">
        <span style="display:inline-flex;align-items:center;gap:6px;flex-wrap:wrap">
          ${showCaseBtn && cid ? `<button type="button" class="kill" data-cs-open="${esc(cid)}" style="padding:2px 6px">${esc(cid)}</button>` : ""}
          ${sevBadge}
          ${notifStatusBadge(n, false)}
        </span>
        <span>${n.at ? esc(fmtDT(n.at)) : ""}</span>
      </div>
      <div class="cs-notif-title">${esc(title)}</div>
      ${body ? `<div class="cs-notif-body">${esc(body)}</div>` : ""}
      ${link ? `<div class="cs-notif-foot"><a class="cs-link" href="${esc(link)}" ${isExt ? `target="_blank" rel="noopener"` : ""}>Open review</a></div>` : ""}
    </div>`;
  }

  function mandateBadge(m) {
    const k = String(m || "").toLowerCase();
    if (!k) return "";
    const cls = k === "create" ? "m-create" : k === "protect" ? "m-protect" : k === "compound" ? "m-compound" : "";
    const lbl = k.charAt(0).toUpperCase() + k.slice(1);
    return `<span class="cs-badge ${cls}">${esc(lbl)}</span>`;
  }

  function statusBadge(s) {
    const k = String(s || "").toLowerCase();
    let cls = "s-dim";
    let lbl = k.replace(/_/g, " ");
    if (k === "done" || k === "confirmed" || k === "completed" || k === "active" || k === "verified" || k === "ok" || k === "applied") cls = "s-ok";
    else if (k === "running" || k === "dispatching" || k === "waiting" || k === "queued" || k === "proposed" || k === "pending") cls = "s-warn";
    else if (k === "blocked" || k === "unknown" || k === "failed" || k === "reverted" || k === "error" || k === "policy_blocked") cls = "s-bad";
    if (k === "policy_blocked") lbl = "needs approval";
    else if (k === "blocked") lbl = "waiting on you";
    return `<span class="cs-badge ${cls}">${esc(lbl)}</span>`;
  }

  function scopeBadge(sc) {
    const k = String(sc || "private").toLowerCase();
    const isInfra = k === "landline_infra" || k === "infra";
    return `<span class="cs-badge ${isInfra ? "m-compound" : "s-dim"}">${isInfra ? "Infra" : "Private"}</span>`;
  }

  // ---------- Data loading ----------

  async function loadStatus(silent) {
    if (!silent) {
      state.loading = true;
      state.error = null;
      render();
    }
    try {
      const st = await api("/v1/lifeline/status");
      state.status = st;
      if (Array.isArray(st.notifications)) {
        state.notifications = st.notifications;
      }
      state.loaded = true;
      state.error = null;
      if (!state.enableDraft.dir) {
        state.enableDraft.dir = st.dir || st.default_dir || "~/lifeline";
      }
      if (st.modules) {
        for (const m of MODULES) {
          if (typeof st.modules[m.key] === "boolean") {
            state.enableDraft.modules[m.key] = st.modules[m.key];
          }
        }
      }
      state.loading = false;
      render();
      if (st.enabled) {
        await loadSubData(state.sub, true);
      }
    } catch (err) {
      state.loading = false;
      state.error = err;
      render();
    }
  }

  async function loadSubData(sub, silent) {
    if (!state.status || !state.status.enabled) return;
    try {
      if (sub === "queue") {
        const res = await api("/v1/lifeline/list?limit=250");
        state.cases = Array.isArray(res.cases) ? res.cases : [];
        state.counts = res.counts || {};
      } else if (sub === "map") {
        state.mapLoading = !state.lifeMap;
        const res = await api("/v1/lifeline/map");
        state.lifeMap = res || {};
        state.mapLoading = false;
        if (state.mapSel && state.mapSel !== "INDEX.md" && state.mapSel !== "decisions.md" && state.mapSel !== "events.md" && !state.mapDocs[state.mapSel]) {
          loadMapDoc(state.mapSel);
        }
      } else if (sub === "goals") {
        const res = await api("/v1/lifeline/goals");
        state.goals = Array.isArray(res.goals) ? res.goals : [];
        state.goalsScorecard = res.scorecard || null;
      } else if (sub === "cost") {
        const res = await api("/v1/lifeline/runs?limit=30");
        state.runs = Array.isArray(res.runs) ? res.runs : [];
        state.runsSummary = res.summary || null;
      } else if (sub === "meta") {
        const [impRes, factsRes] = await Promise.all([
          api("/v1/lifeline/improvements?limit=50"),
          api("/v1/lifeline/facts?limit=30&q=" + encodeURIComponent(state.factsQuery || ""))
        ]);
        state.improvements = Array.isArray(impRes.improvements) ? impRes.improvements : [];
        state.facts = Array.isArray(factsRes.facts) ? factsRes.facts : [];
      }
      render();
    } catch (err) {
      if (!silent) toast(err.message || "Failed to load data", "fail");
    }
  }

  async function loadMapDoc(relPath) {
    if (!relPath || relPath === "INDEX.md" || relPath === "decisions.md" || relPath === "events.md") {
      state.mapSel = relPath || "INDEX.md";
      state.mapDocLoading = false;
      state.mapDocError = null;
      render();
      return;
    }
    state.mapSel = relPath;
    state.mapDocError = null;
    if (state.mapDocs[relPath]) {
      state.mapDocLoading = false;
      render();
      return;
    }
    state.mapDocLoading = true;
    render();
    try {
      const doc = await api("/v1/lifeline/map?path=" + encodeURIComponent(relPath));
      state.mapDocs[relPath] = doc;
      if (state.mapSel !== relPath) return;
      state.mapDocLoading = false;
      render();
    } catch (err) {
      if (state.mapSel !== relPath) return;
      state.mapDocLoading = false;
      state.mapDocError = err;
      render();
    }
  }

  async function searchFacts(q) {
    state.factsQuery = q;
    state.factsLoading = true;
    renderFactsList();
    try {
      const res = await api("/v1/cases/facts?limit=30&q=" + encodeURIComponent(q || ""));
      if (state.factsQuery !== q) return;
      state.facts = Array.isArray(res.facts) ? res.facts : [];
    } catch (err) {
      toast(err.message || "Fact search failed", "fail");
    } finally {
      state.factsLoading = false;
      renderFactsList();
    }
  }

  async function fetchCaseSummary(id) {
    try {
      return await api("/v1/lifeline/" + encodeURIComponent(id) + "/summary");
    } catch (_) {
      try {
        return await api("/v1/cases/" + encodeURIComponent(id) + "/summary");
      } catch (__) {
        return null;
      }
    }
  }

  async function openCase(id, initialPanel) {
    state.notifDrawerOpen = false;
    state.selectedId = id;
    state.detail = null;
    state.detailSummary = null;
    state.detailError = null;
    state.detailLoading = true;
    state.activePanel = initialPanel || "";
    render();
    renderDrawer();
    try {
      const [res, sum] = await Promise.all([
        api("/v1/lifeline/" + encodeURIComponent(id)),
        fetchCaseSummary(id)
      ]);
      if (state.selectedId !== id) return;
      state.detail = res;
      state.detailSummary = sum;
      state.detailLoading = false;
      renderDrawer();
    } catch (err) {
      if (state.selectedId !== id) return;
      state.detailLoading = false;
      state.detailError = err;
      renderDrawer();
    }
  }

  async function openNotifDrawer() {
    state.selectedId = null;
    state.detail = null;
    state.detailError = null;
    state.activePanel = "";
    state.notifDrawerOpen = true;
    renderDrawer();
    try {
      const res = await api("/v1/lifeline/notifications");
      if (Array.isArray(res.notifications)) {
        state.notifications = res.notifications;
        if (state.notifDrawerOpen) renderDrawer();
      }
    } catch (_) {}
  }

  function closeDrawer() {
    state.selectedId = null;
    state.notifDrawerOpen = false;
    state.detail = null;
    state.detailSummary = null;
    state.detailError = null;
    state.activePanel = "";
    if (drawerEl) {
      drawerEl.classList.remove("open");
      drawerEl.setAttribute("aria-hidden", "true");
    }
    document.querySelectorAll(".cs-row.selected,.cs-work-row.selected").forEach((el) => el.classList.remove("selected"));
  }

  async function runQuickApprove(id) {
    if (state.quickBusyId) return;
    state.quickBusyId = id;
    render();
    try {
      await api("/v1/lifeline/" + encodeURIComponent(id) + "/action", "POST", { action: "approve" });
      toast("Approved");
      state.quickBusyId = "";
      await Promise.all([loadSubData("queue", true), loadStatus(true)]);
    } catch (err) {
      state.quickBusyId = "";
      toast(err.message || "Approval failed", "fail");
      render();
    }
  }

  async function runCaseAction(id, payload, okMsg) {
    if (state.busyAction) return;
    state.busyAction = true;
    renderDrawer();
    try {
      await api("/v1/cases/" + encodeURIComponent(id) + "/action", "POST", payload);
      toast(okMsg || "Updated");
      state.activePanel = "";
      state.busyAction = false;
      await Promise.all([openCase(id), loadSubData("queue", true), loadStatus(true)]);
    } catch (err) {
      state.busyAction = false;
      state.detailError = err;
      renderDrawer();
    }
  }

  // ---------- Rendering ----------

  function render() {
    const el = rootEl();
    if (!el) return;

    if (state.loading && !state.loaded) {
      el.innerHTML = `<div class="card">
        <div class="cs-skel short"></div>
        <div class="cs-skel med"></div>
        <div class="cs-skel"></div>
      </div>`;
      return;
    }

    if (state.error && !state.status) {
      el.innerHTML = `<div class="card"><h2>Lifeline</h2><div class="out">${errOut(state.error, { area: "lifeline", action: "status" })}</div>
        <div class="acts"><button type="button" class="kill primary" id="csRetryStatus">Retry</button></div></div>`;
      const btn = document.getElementById("csRetryStatus");
      if (btn) btn.onclick = () => loadStatus(false);
      return;
    }

    const st = state.status || {};
    if (!st.enabled) {
      renderEnableView(el, st);
      return;
    }
    renderInspector(el, st);
  }

  function renderEnableView(el, st) {
    const dirVal = state.enableDraft.dir || st.dir || st.default_dir || "~/lifeline";
    const modRows = MODULES.map((m) => {
      const on = !!state.enableDraft.modules[m.key];
      return `<div class="cs-mod-row">
        <span class="cs-mod-name">${esc(m.label)}</span>
        <span class="cs-mod-ctrl">
          <span class="cs-mod-state">${on ? "On" : "Off"}</span>
          <button type="button" class="sw" role="switch" aria-checked="${on}" aria-label="${esc(m.label)}" data-en-mod="${esc(m.key)}" ${state.enabling ? "disabled" : ""}></button>
        </span>
      </div>`;
    }).join("");

    el.innerHTML = `<div class="card cs-enable">
      <h1 class="cs-enable-title">Lifeline</h1>
      <div class="cs-field">
        <label for="csDirInput">Directory</label>
        <input id="csDirInput" type="text" value="${esc(dirVal)}" placeholder="~/lifeline" autocomplete="off" spellcheck="false" ${state.enabling ? "disabled" : ""}>
      </div>
      <h2>Modules</h2>
      <div class="cs-mod-list">${modRows}</div>
      <div class="cs-enable-acts">
        <button type="button" class="btn" id="csEnableBtn" ${state.enabling ? "disabled" : ""}>${state.enabling ? "Enabling…" : "Enable Lifeline"}</button>
      </div>
      <div class="out" id="csEnableOut" style="margin-top:10px">${state.error ? errOut(state.error, { area: "lifeline", action: "enable" }) : ""}</div>
    </div>`;

    const dirInput = document.getElementById("csDirInput");
    if (dirInput) {
      dirInput.oninput = (e) => { state.enableDraft.dir = e.target.value; };
    }
    el.querySelectorAll("[data-en-mod]").forEach((btn) => {
      btn.onclick = () => {
        const k = btn.dataset.enMod;
        state.enableDraft.modules[k] = !state.enableDraft.modules[k];
        render();
      };
    });
    const enableBtn = document.getElementById("csEnableBtn");
    if (enableBtn) {
      enableBtn.onclick = async () => {
        const dir = (state.enableDraft.dir || "").trim() || "~/lifeline";
        state.enabling = true;
        state.error = null;
        render();
        try {
          const next = await api("/v1/cases/enable", "POST", {
            enabled: true,
            dir,
            modules: Object.assign({}, state.enableDraft.modules),
            refresh_skills: true
          });
          state.status = next;
          state.enabling = false;
          toast("Lifeline enabled");
          render();
          await loadSubData(state.sub, true);
        } catch (err) {
          state.enabling = false;
          state.error = err;
          render();
        }
      };
    }
  }

  function renderOnboardingHTML(st) {
    const ob = st.onboarding;
    if (!ob || !Array.isArray(ob.steps) || !ob.steps.length) return "";
    const expanded = state.onbExpanded !== null ? state.onbExpanded : !ob.ready;
    if (!expanded) return "";
    const total = Number(ob.total) || ob.steps.length || 10;
    const passed = Number(ob.passed) || 0;
    const pct = Math.max(0, Math.min(100, Math.round((passed / Math.max(1, total)) * 100)));
    const bf = st.backfill || {};
    const bfRunning = String(bf.status || "").toLowerCase() === "running" || state.backfillBusy;

    const rows = ob.steps.map((step) => {
      const s = String(step.status || "fail").toLowerCase();
      const lCls = s === "pass" ? "ok" : (s === "warn" ? "busy" : "bad");
      const showBackfill = step.id === "historical_backfill" && s !== "pass";
      const showOpenMap = step.id === "life_map" && s !== "pass";
      const showCopy = s !== "pass" && step.fix_cmd;
      const ord = step.order ? `${step.order}. ` : "";
      return `<div class="cs-onb-step">
        <span class="lamp ${lCls}" aria-label="${esc(s)}"></span>
        <span class="cs-onb-name" title="${esc(step.title || step.id)}">${esc(ord + (step.title || step.id))}</span>
        <span class="cs-onb-ev" title="${esc(step.evidence || "")}">${esc(step.evidence || "")}</span>
        <span class="cs-onb-acts">
          ${showOpenMap ? `<button type="button" class="kill primary" data-cs-open-map>Open Life Map</button>` : ""}
          ${showBackfill ? `<button type="button" class="kill primary" data-cs-run-backfill ${bfRunning ? "disabled" : ""}>${bfRunning ? "Running…" : "Run Historical Analysis"}</button>` : ""}
          ${showCopy ? `<button type="button" class="kill" data-cs-copy="${esc(step.fix_cmd)}" title="${esc(step.fix_cmd)}">Copy Fix</button>` : ""}
        </span>
      </div>`;
    }).join("");

    return `<div class="cs-onb-card ${ob.ready ? "ready" : ""}" id="csOnbCard">
      <div class="cs-onb-head">
        <div class="cs-onb-head-l">
          <h2 style="margin:0">${ob.ready ? "Steady State" : "Lifeline Onboarding"}</h2>
          <span class="cs-count">${passed}/${total}</span>
        </div>
        <div class="cs-onb-head-r">
          <button type="button" class="kill" id="csOnbRecheck" ${state.onbChecking ? "disabled" : ""}>${state.onbChecking ? "Checking…" : "Recheck"}</button>
          <button type="button" class="kill" id="csOnbCollapse">Hide</button>
        </div>
      </div>
      <div class="cs-onb-track" role="progressbar" aria-valuemin="0" aria-valuemax="${total}" aria-valuenow="${passed}">
        <div class="cs-onb-fill ${ob.ready ? "" : "partial"}" style="width:${pct}%"></div>
      </div>
      <div class="cs-onb-list">${rows}</div>
    </div>`;
  }

  function renderInspector(el, st) {
    const h = st.health || {};
    const d = st.daemon || {};
    const ob = st.onboarding;
    const issues = Array.isArray(h.issues) ? h.issues : [];
    const hasWarn = (h.unknown_effects > 0) || (h.overdue_leases > 0) || issues.length > 0;
    const lampCls = !h.ok && issues.length ? "bad" : (hasWarn || !d.running ? "busy" : "ok");
    const healthTxt = !h.ok && issues.length ? "Issues (" + issues.length + ")" : (d.running ? "Running" : "Ready");
    const openCount = Number(h.open_cases || 0);

    let onbPillHTML = "";
    if (ob && Array.isArray(ob.steps) && ob.steps.length) {
      const total = Number(ob.total) || ob.steps.length;
      const passed = Number(ob.passed) || 0;
      const expanded = state.onbExpanded !== null ? state.onbExpanded : !ob.ready;
      onbPillHTML = `<button type="button" class="cs-onb-pill ${ob.ready ? "ready" : "warn"}" id="csOnbToggle" aria-expanded="${expanded}" aria-controls="csOnbCard">
        <span class="lamp ${ob.ready ? "ok" : "busy"}"></span>
        <span>${ob.ready ? `Steady State · ${passed}/${total}` : `Onboarding · ${passed}/${total}`}</span>
      </button>`;
    }

    const subTabs = [
      { id: "queue", label: "Queue" },
      { id: "agents", label: "Agents" },
      { id: "map", label: "Life Map" },
      { id: "goals", label: "Goals" },
      { id: "cost", label: "Cost & Resources" },
      { id: "meta", label: "Meta & Facts" }
    ];

    let bodyHTML = "";
    if (state.sub === "queue") bodyHTML = renderQueueHTML();
    else if (state.sub === "agents") bodyHTML = renderAgentsHTML(st);
    else if (state.sub === "map") bodyHTML = renderLifeMapHTML();
    else if (state.sub === "goals") bodyHTML = renderGoalsHTML(st);
    else if (state.sub === "cost") bodyHTML = renderCostHTML(st);
    else if (state.sub === "meta") bodyHTML = renderMetaHTML(st);

    const notifList = Array.isArray(state.notifications) && state.notifications.length
      ? state.notifications
      : (Array.isArray(st.notifications) ? st.notifications : []);
    const notifCnt = notifList.length;

    el.innerHTML = `
      <div class="cs-bar">
        <div class="seg" role="tablist" aria-label="Lifeline views">
          ${subTabs.map((t) => `<button type="button" role="tab" aria-selected="${state.sub === t.id}" class="${state.sub === t.id ? "on" : ""}" data-cs-sub="${t.id}">${esc(t.label)}</button>`).join("")}
        </div>
        <div class="cs-bar-meta">
          ${onbPillHTML}
          <span class="cs-health" ${issues.length ? `data-tip="${esc(issues.join("; "))}"` : ""}>
            <span class="lamp ${lampCls}"></span>
            <span>${esc(healthTxt)}</span>
            <span class="dim">· ${openCount} open</span>
          </span>
          <button type="button" class="kill ${state.notifDrawerOpen ? "active" : ""}" id="csAlertsBtn">Alerts${notifCnt ? ` (${notifCnt})` : ""}</button>
          <button type="button" class="kill" id="csRefreshBtn">Refresh</button>
        </div>
      </div>
      ${renderOnboardingHTML(st)}
      <div id="csBody">${bodyHTML}</div>
    `;

    bindInspectorEvents(el);
    if (state.selectedId || state.notifDrawerOpen) renderDrawer();
  }

  function renderQueueHTML() {
    const mandates = ["all", "create", "protect", "compound"];
    const q = (state.queueQuery || "").trim().toLowerCase();
    const filtered = state.cases.filter((c) => {
      if (state.mandate !== "all" && String(c.mandate || "").toLowerCase() !== state.mandate) return false;
      if (q) {
        const h = getHuman(c);
        const hay = `${c.id || ""} ${c.title || ""} ${h.plainSummary} ${h.who} ${c.goal_id || ""} ${c.playbook_ref || ""}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });

    const buckets = { needs_you: [], working: [], scheduled: [], done: [] };
    for (const c of filtered) {
      const h = getHuman(c);
      buckets[h.uiBucket].push({ c, h });
    }

    const totalBuckets = { needs_you: 0, working: 0, scheduled: 0, done: 0 };
    for (const c of state.cases) {
      totalBuckets[getHuman(c).uiBucket]++;
    }

    const bucketDefs = [
      { key: "needs_you", label: "Waiting On You", count: totalBuckets.needs_you, cls: totalBuckets.needs_you > 0 ? "warn" : "", lamp: totalBuckets.needs_you > 0 ? "busy" : "" },
      { key: "working", label: "Working Now", count: totalBuckets.working, cls: totalBuckets.working > 0 ? "ok" : "", lamp: totalBuckets.working > 0 ? "ok" : "" },
      { key: "scheduled", label: "Scheduled", count: totalBuckets.scheduled, cls: "", lamp: "" },
      { key: "done", label: "Done", count: totalBuckets.done, cls: "", lamp: "" }
    ];

    const stripHTML = `<div class="cs-bucket-strip" role="group" aria-label="Status overview">
      ${bucketDefs.map((b) => `<button type="button" class="cs-bucket-cell ${state.bucketFilter === b.key ? "on" : ""}" data-cs-bucket="${b.key}">
        <div class="cs-bucket-lbl">${b.lamp ? `<span class="lamp ${b.lamp}" style="width:7px;height:7px"></span>` : ""}${esc(b.label)}</div>
        <div class="cs-bucket-num ${b.cls}">${fmtNum(b.count)}</div>
      </button>`).join("")}
    </div>`;

    const showBucket = (k) => state.bucketFilter === "all" || state.bucketFilter === k;
    const parts = [];

    // 1. Waiting On You (prominent cards with ntfy status, review link, 1-click Approve/Defer/Drop)
    if (showBucket("needs_you") && buckets.needs_you.length) {
      const cards = buckets.needs_you.map(({ c, h }) => {
        const urgent = String(c.priority || "").toLowerCase() === "p0_now";
        const ln = h.lastNotified;
        const revLink = ln ? safeDeepLink(ln.deep_link) : "";
        const isExt = revLink && !revLink.startsWith("#");
        const busy = state.quickBusyId === c.id;
        const delivCnt = h.deliverableFiles.length;
        const showDone = h.whatWasDone && h.whatWasDone !== h.plainSummary;
        return `<div class="cs-need-item">
          <div class="cs-need-top">
            <div class="cs-need-tags">
              <span class="cs-id">${esc(c.id)}</span>
              ${mandateBadge(c.mandate)}
              ${urgent ? `<span class="cs-badge p-urgent">P0</span>` : ""}
              ${h.preApprovalVerified ? `<span class="cs-badge s-ok">Verified</span>` : ""}
              ${delivCnt > 0 ? `<span class="cs-badge m-create">${delivCnt} ${delivCnt === 1 ? "deliverable" : "deliverables"}</span>` : ""}
              ${Number(c.value_usd) > 0 ? `<span class="cs-val">${esc(fmtUSD(c.value_usd))}</span>` : ""}
            </div>
            <div class="cs-need-ntfy">
              ${notifStatusBadge(ln, true)}
              ${revLink ? `<a class="cs-link" href="${esc(revLink)}" ${isExt ? `target="_blank" rel="noopener"` : ""}>Open review</a>` : ""}
            </div>
          </div>
          <div class="cs-need-summary">${esc(h.plainSummary)}</div>
          ${showDone ? `<div class="cs-what-done" style="margin-bottom:6px">${esc(h.whatWasDone)}</div>` : ""}
          ${h.whereWorking ? `<div class="cs-where-row" style="margin-bottom:8px"><span class="cs-where-pill" title="${esc(h.whereWorking)}">${esc(h.whereWorking)}</span></div>` : ""}
          ${h.actionNeeded ? `<div class="cs-need-action">${esc(h.actionNeeded)}</div>` : ""}
          <div class="cs-need-bar">
            <div class="cs-need-acts">
              <button type="button" class="kill primary" data-cs-quick-approve="${esc(c.id)}" ${busy ? "disabled" : ""}>${busy ? "Approving…" : "Approve"}</button>
              <button type="button" class="kill" data-cs-open-panel="${esc(c.id)}" data-panel="defer">Defer</button>
              <button type="button" class="kill danger" data-cs-open-panel="${esc(c.id)}" data-panel="drop">Drop</button>
              <button type="button" class="kill" data-cs-open="${esc(c.id)}">Details</button>
            </div>
            <span class="cs-elapsed">${esc(fmtElapsed(c.updated_at || c.created_at))}</span>
          </div>
        </div>`;
      }).join("");
      parts.push(`<div class="cs-group">
        <div class="cs-group-head">
          <span class="cs-group-title">Waiting On You</span>
          <span class="cs-count">${buckets.needs_you.length}</span>
        </div>
        <div class="cs-need-list">${cards}</div>
      </div>`);
    }

    // 2. Working Now (working_now + verifying, always displays Who + stage badge + outcome + where + elapsed)
    if (showBucket("working") && buckets.working.length) {
      const rows = buckets.working.map(({ c, h }) => {
        const sel = state.selectedId === c.id ? "selected" : "";
        const urgent = String(c.priority || "").toLowerCase() === "p0_now";
        const isVerify = h.rawBucket === "verifying";
        const isRunning = String(c.status || "").toLowerCase() === "running";
        const stageBadge = isVerify
          ? `<span class="cs-badge s-warn">Fact-checking</span>`
          : (isRunning ? `<span class="cs-badge s-ok">Working</span>` : `<span class="cs-badge s-dim">Queued</span>`);
        const elapsed = fmtElapsed(c.updated_at || c.created_at);
        const delivCnt = h.deliverableFiles.length;
        const showDone = h.whatWasDone && h.whatWasDone !== h.plainSummary;
        return `<button type="button" class="cs-work-row ${sel}" data-cs-open="${esc(c.id)}">
          <span class="cs-id">${esc(c.id)}</span>
          <span class="cs-row-stack">
            <span class="cs-row-main">
              ${stageBadge}
              ${mandateBadge(c.mandate)}
              ${urgent ? `<span class="cs-badge p-urgent">P0</span>` : ""}
              ${delivCnt > 0 ? `<span class="cs-badge m-create">${delivCnt} ${delivCnt === 1 ? "deliverable" : "deliverables"}</span>` : ""}
              <span class="cs-row-title">${esc(h.plainSummary)}</span>
            </span>
            ${showDone ? `<span class="cs-what-done">${esc(h.whatWasDone)}</span>` : ""}
            ${h.whereWorking ? `<span class="cs-where-row"><span class="cs-where-pill" title="${esc(h.whereWorking)}">${esc(h.whereWorking)}</span></span>` : ""}
          </span>
          <span class="cs-who" title="${esc(h.who)}">${esc(h.who)}</span>
          <span class="cs-row-right">
            ${Number(c.value_usd) > 0 ? `<span class="cs-val">${esc(fmtUSD(c.value_usd))}</span>` : ""}
            ${elapsed ? `<span class="cs-elapsed">${esc(elapsed)}</span>` : ""}
          </span>
        </button>`;
      }).join("");
      parts.push(`<div class="cs-group">
        <div class="cs-group-head">
          <span class="cs-group-title">Working Now</span>
          <span class="cs-count">${buckets.working.length}</span>
        </div>
        <div class="cs-list">${rows}</div>
      </div>`);
    }

    // 3. Scheduled (deferred wake date or existing-thread owner)
    if (showBucket("scheduled") && buckets.scheduled.length) {
      const rows = buckets.scheduled.map(({ c, h }) => {
        const sel = state.selectedId === c.id ? "selected" : "";
        const delivCnt = h.deliverableFiles.length;
        const showDone = h.whatWasDone && h.whatWasDone !== h.plainSummary;
        return `<button type="button" class="cs-work-row ${sel}" data-cs-open="${esc(c.id)}">
          <span class="cs-id">${esc(c.id)}</span>
          <span class="cs-row-stack">
            <span class="cs-row-main">
              ${mandateBadge(c.mandate)}
              ${delivCnt > 0 ? `<span class="cs-badge m-create">${delivCnt} ${delivCnt === 1 ? "deliverable" : "deliverables"}</span>` : ""}
              <span class="cs-row-title">${esc(h.plainSummary)}</span>
            </span>
            ${showDone ? `<span class="cs-what-done">${esc(h.whatWasDone)}</span>` : ""}
            ${h.whereWorking ? `<span class="cs-where-row"><span class="cs-where-pill" title="${esc(h.whereWorking)}">${esc(h.whereWorking)}</span></span>` : ""}
          </span>
          <span class="cs-who" title="${esc(h.who)}">${esc(h.who)}</span>
          <span class="cs-row-right">
            ${Number(c.value_usd) > 0 ? `<span class="cs-val">${esc(fmtUSD(c.value_usd))}</span>` : ""}
          </span>
        </button>`;
      }).join("");
      parts.push(`<div class="cs-group">
        <div class="cs-group-head">
          <span class="cs-group-title">Scheduled</span>
          <span class="cs-count">${buckets.scheduled.length}</span>
        </div>
        <div class="cs-list">${rows}</div>
      </div>`);
    }

    // 4. Done & Dropped (compact collapsible lower list)
    if (showBucket("done") && buckets.done.length) {
      const hasActive = buckets.needs_you.length + buckets.working.length + buckets.scheduled.length > 0;
      const expanded = state.bucketFilter === "done" ? true : (state.doneExpanded !== null ? state.doneExpanded : !hasActive);
      const rows = expanded ? buckets.done.map(({ c, h }) => {
        const sel = state.selectedId === c.id ? "selected" : "";
        const dropped = h.rawBucket === "dropped" || String(c.status || "").toLowerCase() === "dropped";
        const delivCnt = h.deliverableFiles.length;
        const showDone = h.whatWasDone && h.whatWasDone !== h.plainSummary;
        return `<button type="button" class="cs-row ${sel}" data-cs-open="${esc(c.id)}">
          <span class="cs-id">${esc(c.id)}</span>
          <span class="cs-row-stack">
            <span class="cs-row-main">
              <span class="cs-badge ${dropped ? "s-dim" : "s-ok"}">${dropped ? "Dropped" : "Done"}</span>
              ${mandateBadge(c.mandate)}
              ${delivCnt > 0 ? `<span class="cs-badge m-create">${delivCnt} ${delivCnt === 1 ? "deliverable" : "deliverables"}</span>` : ""}
              <span class="cs-row-title">${esc(h.plainSummary)}</span>
            </span>
            ${showDone ? `<span class="cs-what-done">${esc(h.whatWasDone)}</span>` : ""}
            ${h.whereWorking ? `<span class="cs-where-row"><span class="cs-where-pill" title="${esc(h.whereWorking)}">${esc(h.whereWorking)}</span></span>` : ""}
          </span>
          <span class="cs-row-right">
            ${Number(c.value_usd) > 0 ? `<span class="cs-val">${esc(fmtUSD(c.value_usd))}</span>` : ""}
          </span>
        </button>`;
      }).join("") : "";
      parts.push(`<div class="cs-group">
        <div class="cs-group-head">
          <button type="button" class="cs-group-toggle" id="csDoneToggle" aria-expanded="${expanded}">
            <span class="cs-group-title">Done &amp; Dropped</span>
            <span class="cs-count">${buckets.done.length}</span>
          </button>
          <button type="button" class="kill" id="csDoneToggleBtn">${expanded ? "Hide" : "Show"}</button>
        </div>
        ${expanded ? `<div class="cs-list">${rows}</div>` : ""}
      </div>`);
    }

    return `
      ${stripHTML}
      <div class="cs-toolbar">
        <div class="seg" role="group" aria-label="Mandate filter">
          ${mandates.map((m) => `<button type="button" class="${state.mandate === m ? "on" : ""}" data-cs-mandate="${m}">${m === "all" ? "All" : m.charAt(0).toUpperCase() + m.slice(1)}</button>`).join("")}
        </div>
        <input type="search" class="cs-search" id="csQueueSearch" value="${esc(state.queueQuery)}" placeholder="Filter cases" aria-label="Filter cases" autocomplete="off">
      </div>
      ${parts.join("") || `<div class="cs-empty-box">${state.cases.length ? "No matching cases" : "No cases yet"}</div>`}
    `;
  }

  function renderAgentsHTML(st) {
    const jobs = Array.isArray(st.jobs_summary) && st.jobs_summary.length
      ? st.jobs_summary
      : (Array.isArray(st.jobs) ? st.jobs : []);
    const activity = Array.isArray(st.recent_activity) ? st.recent_activity : [];

    const jobRows = jobs.map((j) => {
      const name = j.label || j.job_name || "";
      const subName = j.label && j.job_name && j.label !== j.job_name ? ` <span class="dim">${esc(j.job_name)}</span>` : "";
      const statusStr = j.running ? "running" : (j.last_status || "idle");
      const errTip = j.last_error ? ` title="${esc(j.last_error)}"` : "";
      return `<tr>
        <td><b>${esc(name)}</b>${subName}</td>
        <td class="num">${esc(fmtCadence(j.interval_sec))}</td>
        <td${errTip}>${statusBadge(statusStr)}</td>
        <td>${esc(j.updated_at ? fmtDT(j.updated_at) : "")}</td>
        <td>${esc(j.next_run_at ? fmtDT(j.next_run_at) : "")}</td>
      </tr>`;
    }).join("");

    const actRows = activity.map((ev) => {
      const kind = String(ev.kind || "event").replace(/_/g, " ");
      const sum = cleanText(ev.summary, cleanText(ev.case_title, ""));
      return `<div class="cs-act-row">
        <span>${ev.case_id ? `<button type="button" class="kill" data-cs-open="${esc(ev.case_id)}" style="padding:2px 6px">${esc(ev.case_id)}</button>` : ""}</span>
        <span><span class="cs-badge s-dim">${esc(kind)}</span></span>
        <span class="cs-act-sum" title="${esc(sum)}">${ev.actor ? `<b style="font:600 11.5px var(--mono);color:var(--ink)">${esc(ev.actor)}</b> · ` : ""}${esc(sum)}</span>
        <span class="cs-act-time">${esc(fmtDT(ev.created_at))}</span>
      </div>`;
    }).join("");

    return `
      <div class="card">
        <h2>Proactive Agents</h2>
        ${jobs.length ? `<table class="cs-table">
          <thead><tr><th>Agent / Job</th><th class="num">Cadence</th><th>Status</th><th>Last Run</th><th>Next Run</th></tr></thead>
          <tbody>${jobRows}</tbody>
        </table>` : `<div class="empty">No scheduled agents</div>`}
      </div>

      <div class="card">
        <h2>Recent Activity</h2>
        ${activity.length ? `<div class="cs-act-list">${actRows}</div>` : `<div class="empty">No recent activity</div>`}
      </div>
    `;
  }

  function renderLifeMapHTML() {
    if (state.mapLoading && !state.lifeMap) {
      return `<div class="card"><div class="cs-skel short"></div><div class="cs-skel med"></div><div class="cs-skel"></div></div>`;
    }
    const m = state.lifeMap || {};
    const counts = m.counts || {};
    const groups = m.groups || {};
    const errs = Array.isArray(m.errors) ? m.errors : [];
    const warns = Array.isArray(m.warnings) ? m.warnings : [];
    const hasErr = errs.length > 0 || m.exists === false;
    const isFresh = m.fresh === true && m.ready === true && !hasErr;
    const freshLamp = hasErr ? "bad" : (isFresh ? "ok" : "busy");
    let freshLabel = "Not initialized";
    if (m.exists !== false) {
      if (m.fresh && m.ready) freshLabel = "Fresh";
      else if (typeof m.stale_days === "number" && m.stale_days > 30) freshLabel = `Stale (${m.stale_days}d)`;
      else if (m.newest_updated_at) freshLabel = m.ready ? "Fresh" : "Incomplete";
      else freshLabel = "Incomplete";
    }
    const updatedTxt = m.newest_updated_at ? `Updated ${fmtD(m.newest_updated_at)}` : "";

    const q = (state.mapFilter || "").trim().toLowerCase();
    const mapGroups = [
      { key: "people", label: "People" },
      { key: "orgs", label: "Orgs" },
      { key: "projects", label: "Projects" },
      { key: "accounts", label: "Accounts" }
    ];

    const entityById = {};
    const entityByPath = {};
    for (const g of mapGroups) {
      const list = Array.isArray(groups[g.key]) ? groups[g.key] : [];
      for (const ent of list) {
        if (ent && ent.id) {
          entityById[ent.id] = ent;
          entityById[String(ent.id).toLowerCase()] = ent;
        }
        if (ent && ent.path) {
          entityByPath[ent.path] = ent;
          entityByPath[String(ent.path).toLowerCase()] = ent;
          const stem = String(ent.path).split("/").pop().replace(/\.md$/i, "").toLowerCase();
          if (stem && !entityById[stem]) entityById[stem] = ent;
        }
      }
    }

    const resolveEventEntity = (raw) => {
      const s = String(raw || "").trim();
      if (!s) return null;
      const low = s.toLowerCase();
      if (entityByPath[s] || entityByPath[low]) return entityByPath[s] || entityByPath[low];
      if (entityById[s] || entityById[low]) return entityById[s] || entityById[low];
      if (s.includes(":")) {
        const after = s.split(":").slice(1).join(":").trim();
        if (entityById[after] || entityById[after.toLowerCase()]) return entityById[after] || entityById[after.toLowerCase()];
      }
      const stem = s.split("/").pop().replace(/\.md$/i, "").toLowerCase();
      return entityById[stem] || null;
    };

    const rawEvents = Array.isArray(m.events) ? m.events : [];
    const eventsTotal = Number(m.events_count) || rawEvents.length;
    const expiredCount = typeof m.expired_events_count === "number"
      ? m.expired_events_count
      : rawEvents.filter((ev) => String(ev.state || "").toLowerCase() === "expired").length;
    const filteredEvents = q ? rawEvents.filter((ev) => {
      const ents = Array.isArray(ev.entities) ? ev.entities.join(" ") : "";
      return `${ev.title || ""} ${ev.kind || ""} ${ev.state || ""} ${ev.note || ""} ${ents} ${ev.start_date || ""} ${ev.end_date || ""}`.toLowerCase().includes(q);
    }) : rawEvents;

    const eventsBodyHTML = filteredEvents.length ? `<div class="cs-events-list">${filteredEvents.map((ev) => {
      const evState = String(ev.state || "recent").toLowerCase();
      const rangeTxt = fmtEventRange(ev.start_date, ev.end_date);
      const dateTip = ev.keep_until
        ? `${ev.start_date || ""}${ev.end_date && ev.end_date !== ev.start_date ? " .. " + ev.end_date : ""} (keep until ${ev.keep_until})`
        : `${ev.start_date || ""}${ev.end_date && ev.end_date !== ev.start_date ? " .. " + ev.end_date : ""}`;
      const kindTxt = String(ev.kind || "").trim();
      const entList = Array.isArray(ev.entities) ? ev.entities.filter(Boolean) : [];
      const entChips = entList.map((raw) => {
        const ent = resolveEventEntity(raw);
        if (ent && ent.path) {
          const on = state.mapSel === ent.path ? "on" : "";
          return `<button type="button" class="cs-ev-ent ${on}" data-map-path="${esc(ent.path)}" title="${esc(ent.path)}">${esc(ent.name || raw)}</button>`;
        }
        return `<span class="cs-ev-ent-tag">${esc(raw)}</span>`;
      }).join("");
      const noteTxt = cleanText(ev.note, "");
      return `<div class="cs-ev-row">
        <span class="cs-ev-state">${eventStateBadge(evState)}</span>
        <span class="cs-ev-dates" title="${esc(dateTip)}">${esc(rangeTxt)}</span>
        <div class="cs-ev-main">
          <div class="cs-ev-top">
            <span class="cs-ev-title">${esc(cleanText(ev.title, "Event"))}</span>
            ${kindTxt ? `<span class="cs-badge s-dim">${esc(kindTxt)}</span>` : ""}
            ${entChips}
          </div>
          ${noteTxt ? `<div class="cs-ev-note">${esc(noteTxt)}</div>` : ""}
        </div>
      </div>`;
    }).join("")}</div>` : `<div class="empty" style="padding:10px 0">${rawEvents.length ? "No matching events" : "No active or upcoming events"}</div>`;

    const eventsPanelHTML = `<div class="cs-events-card">
      <div class="cs-events-head">
        <div class="cs-events-head-l">
          <span class="cs-group-title">Now &amp; Upcoming</span>
          <span class="cs-count">${filteredEvents.length}</span>
        </div>
        <div class="cs-events-head-r">
          ${expiredCount > 0 ? `<button type="button" class="kill primary" id="csPruneEventsBtn" ${state.mapPruning ? "disabled" : ""}>${state.mapPruning ? "Pruning…" : `Prune Expired (${expiredCount})`}</button>` : ""}
        </div>
      </div>
      ${eventsBodyHTML}
    </div>`;

    const groupHTML = mapGroups.map((g) => {
      const all = Array.isArray(groups[g.key]) ? groups[g.key] : [];
      const items = q ? all.filter((e) => `${e.name || ""} ${e.id || ""} ${e.status || ""} ${e.summary || ""}`.toLowerCase().includes(q)) : all;
      const pills = items.length ? `<div class="cs-map-pills">${items.map((e) => {
        const st = String(e.status || "").toLowerCase();
        const dotCls = st === "active" ? "ok" : (st === "paused" ? "busy" : "");
        const on = state.mapSel === e.path ? "on" : "";
        return `<button type="button" class="cs-map-pill ${on}" data-map-path="${esc(e.path || "")}" title="${esc(e.summary || e.name || e.id)}">
          ${dotCls ? `<span class="lamp ${dotCls}" style="width:7px;height:7px"></span>` : ""}
          <span>${esc(e.name || e.id)}</span>
        </button>`;
      }).join("")}</div>` : `<div class="empty" style="font-size:12px">None</div>`;
      return `<div class="cs-map-sec">
        <div class="cs-map-sec-head"><span>${esc(g.label)}</span><span>${items.length}</span></div>
        ${pills}
      </div>`;
    }).join("");

    // Determine reader content
    let readerTitle = "INDEX.md";
    let readerPath = "INDEX.md";
    let readerTags = "";
    let readerMetaBar = "";
    let readerBody = "";

    if (state.mapSel === "INDEX.md") {
      readerTitle = "Index";
      readerPath = "life-map/INDEX.md";
      readerBody = m.index_md ? renderMD(m.index_md) : `<div class="empty">No INDEX.md yet</div>`;
    } else if (state.mapSel === "events.md") {
      readerTitle = "Life Events";
      readerPath = "life-map/events.md";
      const eTags = [];
      if (eventsTotal) eTags.push(`<span class="cs-badge s-dim">${fmtNum(eventsTotal)} events</span>`);
      if (expiredCount > 0) eTags.push(`<span class="cs-badge s-warn">${fmtNum(expiredCount)} expired</span>`);
      readerTags = eTags.join("");
      readerBody = m.events_md ? renderMD(m.events_md) : `<div class="empty">No events.md yet</div>`;
    } else if (state.mapSel === "decisions.md") {
      readerTitle = "Decisions";
      readerPath = "life-map/decisions.md";
      if (m.decisions_count) readerTags = `<span class="cs-badge s-dim">${fmtNum(m.decisions_count)} entries</span>`;
      readerBody = m.decisions_md ? renderMD(m.decisions_md) : `<div class="empty">No decisions.md yet</div>`;
    } else if (state.mapDocLoading) {
      readerTitle = state.mapSel.split("/").pop() || state.mapSel;
      readerPath = "life-map/" + state.mapSel;
      readerBody = `<div class="cs-skel short"></div><div class="cs-skel med"></div><div class="cs-skel"></div>`;
    } else if (state.mapDocError) {
      readerTitle = state.mapSel;
      readerPath = "life-map/" + state.mapSel;
      readerBody = `<div class="out">${errOut(state.mapDocError, { area: "cases", action: "map" })}</div>`;
    } else {
      const doc = state.mapDocs[state.mapSel] || {};
      const meta = doc.meta || {};
      readerTitle = doc.title || meta.name || state.mapSel;
      readerPath = "life-map/" + (doc.path || state.mapSel);
      const tags = [];
      if (meta.kind) tags.push(`<span class="cs-badge m-compound">${esc(meta.kind)}</span>`);
      if (meta.status) tags.push(statusBadge(meta.status));
      if (meta.updated_at) tags.push(`<span class="cs-badge s-dim">${esc(fmtD(meta.updated_at))}</span>`);
      readerTags = tags.join("");

      const rels = Array.isArray(meta.relations) ? meta.relations : [];
      const ptrs = Array.isArray(meta.pointers) ? meta.pointers : [];
      if (rels.length || ptrs.length) {
        const chips = [];
        for (const rel of rels) {
          const targetId = String(rel).includes(":") ? String(rel).split(":").slice(1).join(":") : String(rel);
          const ent = entityById[targetId];
          if (ent && ent.path) {
            chips.push(`<button type="button" class="cs-map-pill" data-map-path="${esc(ent.path)}" style="padding:2px 7px;font-size:11px"><span>${esc(rel)}</span></button>`);
          } else {
            chips.push(`<span class="cs-badge s-dim">${esc(rel)}</span>`);
          }
        }
        for (const p of ptrs) {
          chips.push(`<span class="cs-badge s-dim" style="text-transform:none;letter-spacing:0" title="${esc(p)}">${esc(p)}</span>`);
        }
        readerMetaBar = `<div class="cs-map-rel">${chips.join("")}</div>`;
      }
      readerBody = renderMD(doc.body || doc.content || "");
    }

    const lintLines = errs.concat(warns);
    const lintHTML = lintLines.length ? `<div class="cs-map-warns">${lintLines.map((w) => `<div>${esc(w)}</div>`).join("")}</div>` : "";

    return `
      <div class="cs-map-bar">
        <div class="cs-map-bar-l">
          <span class="lamp ${freshLamp}"></span>
          <b>${esc(freshLabel)}</b>
          ${updatedTxt ? `<span class="dim">· ${esc(updatedTxt)}</span>` : ""}
          <span class="dim">· ${fmtNum(eventsTotal)} ${eventsTotal === 1 ? "event" : "events"}</span>
          <span class="dim">· ${fmtNum(counts.total || 0)} ${(counts.total || 0) === 1 ? "entity" : "entities"}</span>
          ${errs.length ? `<span class="cs-badge s-bad">${errs.length} ${errs.length === 1 ? "error" : "errors"}</span>` : ""}
          ${warns.length ? `<span class="cs-badge s-warn">${warns.length} ${warns.length === 1 ? "warning" : "warnings"}</span>` : ""}
        </div>
        <div class="cs-map-bar-r">
          <button type="button" class="kill ${state.mapSel === "INDEX.md" ? "active" : ""}" data-map-path="INDEX.md">INDEX.md</button>
          <button type="button" class="kill ${state.mapSel === "events.md" ? "active" : ""}" data-map-path="events.md">events.md</button>
          <button type="button" class="kill ${state.mapSel === "decisions.md" ? "active" : ""}" data-map-path="decisions.md">decisions.md</button>
        </div>
      </div>
      ${eventsPanelHTML}
      <div class="cs-map-grid">
        <div class="cs-map-nav">
          <input type="search" class="cs-map-filter" id="csMapFilter" value="${esc(state.mapFilter)}" placeholder="Filter map" aria-label="Filter life map" autocomplete="off">
          <div class="cs-map-sec">
            <div class="cs-map-sec-head"><span>Core</span><span>3</span></div>
            <div class="cs-map-pills">
              <button type="button" class="cs-map-pill ${state.mapSel === "INDEX.md" ? "on" : ""}" data-map-path="INDEX.md"><span>INDEX.md</span></button>
              <button type="button" class="cs-map-pill ${state.mapSel === "events.md" ? "on" : ""}" data-map-path="events.md"><span>events.md</span></button>
              <button type="button" class="cs-map-pill ${state.mapSel === "decisions.md" ? "on" : ""}" data-map-path="decisions.md"><span>decisions.md</span></button>
            </div>
          </div>
          ${groupHTML}
        </div>
        <div class="cs-map-reader">
          ${lintHTML}
          <div class="cs-map-rhead">
            <div>
              <h3 class="cs-map-rtitle">${esc(readerTitle)}</h3>
              <div class="cs-map-rpath">${esc(readerPath)}</div>
            </div>
            <div class="cs-map-rtags">${readerTags}</div>
          </div>
          ${readerMetaBar}
          ${readerBody}
        </div>
      </div>
    `;
  }

  function renderGoalsHTML(st) {
    const sc = state.goalsScorecard || st.scorecard || {};
    const bm = sc.by_mandate || {};
    const bf = st.backfill || {};
    const rawBfStatus = String(bf.status || "idle").toLowerCase();
    const bfDone = rawBfStatus === "completed" || rawBfStatus === "done" || (!!bf.completed_at && (rawBfStatus === "idle" || rawBfStatus === ""));
    const bfRunning = rawBfStatus === "running" || state.backfillBusy;
    const bfLamp = bfRunning ? "busy" : bfDone ? "ok" : (rawBfStatus === "failed" || rawBfStatus === "error" ? "bad" : "");
    let bfText = "Not run";
    if (bfRunning) bfText = "Running";
    else if (bfDone) bfText = bf.completed_at ? "Completed " + fmtDT(bf.completed_at) : "Completed";
    else if (rawBfStatus === "failed" || rawBfStatus === "error") bfText = bf.last_error || "Failed";
    else if (rawBfStatus && rawBfStatus !== "idle" && rawBfStatus !== "never") bfText = rawBfStatus;

    const zeroOk = sc.zero_defect !== false && Number(sc.missed_critical_due || 0) === 0 && Number(sc.duplicate_effects || 0) === 0;
    const mandateSub = (bm.create || bm.protect || bm.compound) ? `C ${bm.create || 0} · P ${bm.protect || 0} · K ${bm.compound || 0}` : "";

    const goalsRows = state.goals.map((g) => `<tr>
      <td><b>${esc(g.id)}</b></td>
      <td>${esc(g.title || g.id)}</td>
      <td>${mandateBadge(g.mandate)}</td>
      <td>${esc(g.target || g.metric || "")}</td>
      <td class="num">${fmtNum(g.open_cases || 0)} / ${fmtNum(g.done_cases || 0)}</td>
      <td class="num">${Number(g.verified_usd) > 0 ? esc(fmtUSD(g.verified_usd)) : "$0"}</td>
      <td>${statusBadge(g.status || "active")}</td>
    </tr>`).join("");

    return `
      <div class="cs-kpi-strip">
        <div class="cs-kpi">
          <div class="cs-kpi-label">Created This Week</div>
          <div class="cs-kpi-val">${fmtNum(sc.created_this_week || 0)}</div>
          ${mandateSub ? `<div class="cs-kpi-sub">${esc(mandateSub)}</div>` : ""}
        </div>
        <div class="cs-kpi">
          <div class="cs-kpi-label">Verified Dollars</div>
          <div class="cs-kpi-val ok">${esc(fmtUSD(sc.verified_dollars || 0))}</div>
        </div>
        <div class="cs-kpi">
          <div class="cs-kpi-label">Asks / Week</div>
          <div class="cs-kpi-val">${fmtNum(sc.asks_per_week || 0)}</div>
        </div>
        <div class="cs-kpi">
          <div class="cs-kpi-label">Zero-Defect</div>
          <div class="cs-kpi-val ${zeroOk ? "ok" : "bad"}">${zeroOk ? "Pass" : "Alert"}</div>
          ${!zeroOk ? `<div class="cs-kpi-sub">${fmtNum(sc.missed_critical_due || 0)} missed · ${fmtNum(sc.duplicate_effects || 0)} dup</div>` : ""}
        </div>
      </div>

      <div class="cs-backfill-bar">
        <div class="cs-backfill-meta">
          <span class="lamp ${bfLamp}"></span>
          <b>Historical Analysis</b>
          <span class="dim">${esc(bfText)}</span>
        </div>
        <button type="button" class="btn" id="csBackfillBtn" ${bfRunning ? "disabled" : ""} style="margin-right:0">${bfRunning ? "Running…" : "Run Historical Analysis"}</button>
      </div>

      <div class="card">
        <h2>Goals</h2>
        ${state.goals.length ? `<table class="cs-table">
          <thead><tr><th>ID</th><th>Goal</th><th>Mandate</th><th>Target</th><th class="num">Open / Done</th><th class="num">Verified</th><th>Status</th></tr></thead>
          <tbody>${goalsRows}</tbody>
        </table>` : `<div class="empty">No active goals</div>`}
      </div>
    `;
  }

  function renderCostHTML(st) {
    const q = st.quota || {};
    const res = st.resources || {};
    const sum = state.runsSummary || {};

    const ramPct = Number(res.ram_used_pct);
    const ramSt = String(res.ram_status || "").toLowerCase();
    const ramKnown = ramSt && ramSt !== "unknown";
    const ramLamp = ramSt === "critical" || ramPct >= 90 ? "bad" : (ramSt === "warn" || ramPct >= 75 ? "busy" : (ramKnown || (Number.isFinite(ramPct) && ramPct > 0) ? "ok" : ""));
    const ramVal = Number.isFinite(ramPct) && ramPct > 0 ? `${Math.round(ramPct)}%` : (ramKnown ? res.ram_status : "N/A");

    const diskPct = Number(res.disk_used_pct);
    const diskFree = Number(res.disk_free_gb);
    const diskLamp = diskPct >= 90 ? "bad" : (diskPct >= 80 ? "busy" : (Number.isFinite(diskFree) && diskFree > 0 ? "ok" : ""));
    const diskVal = Number.isFinite(diskFree) && diskFree > 0 ? `${Math.round(diskFree)} GB free` : (Number.isFinite(diskPct) && diskPct > 0 ? `${Math.round(diskPct)}% used` : "N/A");

    const rawCal = res.calendar_busy_today;
    let calVal = "N/A";
    let calOk = false;
    if (rawCal !== null && rawCal !== undefined && rawCal !== "") {
      if (typeof rawCal === "number" && Number.isFinite(rawCal) && rawCal >= 0) {
        calVal = `${rawCal} ${rawCal === 1 ? "event" : "events"}`;
        calOk = true;
      } else if (typeof rawCal === "string") {
        const low = rawCal.trim().toLowerCase();
        if (low && low !== "unknown" && low !== "check_via_gcal" && low !== "n/a") {
          const parsed = Number(low);
          if (Number.isFinite(parsed) && parsed >= 0) {
            calVal = `${parsed} ${parsed === 1 ? "event" : "events"}`;
          } else {
            calVal = rawCal.trim();
          }
          calOk = true;
        }
      }
    }
    const cashVal = res.cash_summary && String(res.cash_summary).toLowerCase() !== "unknown" ? String(res.cash_summary) : "N/A";

    const harnesses = Array.isArray(q.harnesses) && q.harnesses.length ? q.harnesses : (Array.isArray(sum.by_harness) ? sum.by_harness : []);
    const quotaBars = harnesses.map((h) => {
      const name = h.name || h.harness || "Unknown";
      const rawRem = h.remaining_pct !== undefined ? h.remaining_pct
        : (h.pct_remaining !== undefined ? h.pct_remaining
        : (h.used_pct !== undefined && h.used_pct !== null ? Math.max(0, 100 - Number(h.used_pct))
        : (h.pct !== undefined ? h.pct : null)));
      const hasPct = rawRem !== null && rawRem !== undefined && rawRem !== "" && Number.isFinite(Number(rawRem)) && Number(rawRem) >= 0;
      const pct = hasPct ? Math.max(0, Math.min(100, Math.round(Number(rawRem)))) : 0;
      const cls = pct < 15 ? "bad" : (pct < 40 ? "warn" : "");
      const subVal = Number(h.est_sub_usd);
      const runCnt = Number(h.runs || h.turns || 0);
      let rightTxt = "Tracked";
      if (hasPct) {
        rightTxt = `${pct}% left` + (Number.isFinite(subVal) && subVal > 0 ? ` · ${fmtUSD(subVal)}` : "");
      } else if (Number.isFinite(subVal) && subVal > 0) {
        rightTxt = `${fmtUSD(subVal)} / wk`;
      } else if (runCnt > 0) {
        rightTxt = `${fmtNum(runCnt)} runs`;
      }
      return `<div class="cs-quota-row">
        <div class="cs-quota-top">
          <span><b>${esc(name)}</b>${h.window ? ` <span class="dim">${esc(h.window)}</span>` : ""}</span>
          <span>${esc(rightTxt)}</span>
        </div>
        ${hasPct ? `<div class="cs-quota-track"><div class="cs-quota-fill ${cls}" style="width:${pct}%"></div></div>` : ""}
      </div>`;
    }).join("");

    const burners = (Array.isArray(q.top_burners) && q.top_burners.length) ? q.top_burners : (Array.isArray(sum.top_burners) ? sum.top_burners : []);
    const burnerRows = burners.map((b) => {
      const rawLbl = String(b.label || b.name || b.role || b.thread_id || b.case_id || "unknown").replace(/\s+/g, " ").trim();
      const cnt = Number(b.runs || b.turns || 0);
      return `<tr>
        <td><div class="cs-trunc" title="${esc(rawLbl)}">${esc(rawLbl)}</div></td>
        <td>${esc(b.harness || "")}</td>
        <td class="num">${fmtNum(cnt)}</td>
        <td class="num">${esc(fmtUSD(b.api_usd || 0))}</td>
        <td class="num">${esc(fmtUSD(b.est_sub_usd || 0))}</td>
      </tr>`;
    }).join("");

    const runRows = state.runs.map((r) => `<tr>
      <td>${esc(fmtDT(r.created_at || r.started_at))}</td>
      <td>${r.case_id ? `<button type="button" class="kill" data-cs-open="${esc(r.case_id)}" style="padding:2px 6px">${esc(r.case_id)}</button>` : ""}</td>
      <td>${esc(r.role || "")}</td>
      <td>${esc(r.harness || "")}</td>
      <td>${esc(r.model_tier || "")}</td>
      <td>${statusBadge(r.exit_status || "ok")}</td>
      <td class="num">${esc(fmtUSD(r.api_usd || 0))}</td>
      <td class="num">${esc(fmtUSD(r.est_sub_usd || 0))}</td>
    </tr>`).join("");

    const apiToday = Number(q.api_today_usd || 0);
    const apiMonth = Number(q.api_month_usd || sum.api_usd || 0);
    const subWeek = Number(q.est_sub_week_usd || sum.est_sub_usd || 0);
    const dailyCap = Number(q.daily_cap_usd || 0);
    const band = q.pacing_band ? String(q.pacing_band) : "";

    return `
      <div class="cs-res-strip">
        <div class="cs-res-cell"><span class="cs-res-left"><span class="lamp ${ramLamp}"></span><span class="cs-res-name">RAM</span></span><span class="cs-res-val">${esc(ramVal)}</span></div>
        <div class="cs-res-cell"><span class="cs-res-left"><span class="lamp ${diskLamp}"></span><span class="cs-res-name">Disk</span></span><span class="cs-res-val">${esc(diskVal)}</span></div>
        <div class="cs-res-cell"><span class="cs-res-left"><span class="lamp ${calOk ? "ok" : ""}"></span><span class="cs-res-name">Calendar</span></span><span class="cs-res-val">${esc(calVal)}</span></div>
        <div class="cs-res-cell"><span class="cs-res-left"><span class="lamp ${cashVal !== "N/A" ? "ok" : ""}"></span><span class="cs-res-name">Cash</span></span><span class="cs-res-val">${esc(cashVal)}</span></div>
      </div>

      <div class="grid">
        <div class="card">
          <div class="card-head"><h2>Spend</h2>${band ? statusBadge(band) : ""}</div>
          <div class="cs-spend-pair">
            <div class="cs-spend-box">
              <div class="cs-kpi-label">Decisions API</div>
              <div class="cs-kpi-val" style="font-size:20px">${esc(fmtUSD(apiToday))}</div>
              <div class="cs-kpi-sub">${esc(fmtUSD(apiMonth))} month${dailyCap > 0 ? ` · cap ${esc(fmtUSD(dailyCap))}` : ""}</div>
            </div>
            <div class="cs-spend-box">
              <div class="cs-kpi-label">Est. Subscription</div>
              <div class="cs-kpi-val" style="font-size:20px">${esc(fmtUSD(subWeek))}</div>
              <div class="cs-kpi-sub">${fmtNum(sum.total_runs || state.runs.length)} runs</div>
            </div>
          </div>
        </div>
        <div class="card">
          <h2>Quota</h2>
          ${quotaBars || `<div class="empty">No quota telemetry</div>`}
        </div>
      </div>

      <div class="card">
        <h2>Top Quota Burners</h2>
        ${burners.length ? `<table class="cs-table">
          <thead><tr><th>Source</th><th>Harness</th><th class="num">Runs</th><th class="num">API</th><th class="num">Est. Sub</th></tr></thead>
          <tbody>${burnerRows}</tbody>
        </table>` : `<div class="empty">No burner data</div>`}
      </div>

      <div class="card">
        <h2>Recent Runs</h2>
        ${state.runs.length ? `<table class="cs-table">
          <thead><tr><th>Time</th><th>Case</th><th>Role</th><th>Harness</th><th>Tier</th><th>Exit</th><th class="num">API</th><th class="num">Est. Sub</th></tr></thead>
          <tbody>${runRows}</tbody>
        </table>` : `<div class="empty">No runs recorded</div>`}
      </div>
    `;
  }

  function renderFactsListHTML() {
    if (state.factsLoading) {
      return `<div class="cs-skel med"></div><div class="cs-skel short"></div>`;
    }
    if (!state.facts.length) {
      return `<div class="empty">${state.factsQuery ? "No matching facts" : "No facts indexed"}</div>`;
    }
    return state.facts.map((f) => `<div class="cs-fact-row">
      <div class="cs-fact-head">
        ${f.topic ? `<span class="cs-badge m-compound">${esc(f.topic)}</span>` : ""}
        ${f.kind ? `<span class="cs-badge s-dim">${esc(f.kind)}</span>` : ""}
        ${f.trust_level ? `<span class="cs-badge s-ok">${esc(f.trust_level)}</span>` : ""}
        ${f.authority ? `<span class="cs-badge s-dim">${esc(f.authority)}</span>` : ""}
      </div>
      <div class="cs-fact-text">${esc(f.fact_text || "")}</div>
      <div class="cs-fact-meta">
        ${f.source ? `<span>${esc(f.source)}</span>` : ""}
        ${f.observed_at ? `<span>${esc(fmtD(f.observed_at))}</span>` : ""}
      </div>
    </div>`).join("");
  }

  function renderFactsList() {
    const box = document.getElementById("csFactsList");
    if (box) box.innerHTML = renderFactsListHTML();
  }

  function renderMetaHTML(st) {
    const mods = st.modules || {};
    const filteredImp = state.improvements.filter((it) => {
      if (state.impScope === "all") return true;
      const sc = String(it.target_scope || "private").toLowerCase();
      return state.impScope === "infra" ? (sc === "landline_infra" || sc === "infra") : (sc !== "landline_infra" && sc !== "infra");
    });

    const impRows = filteredImp.map((it) => {
      const revCmd = it.revert_cmd || (it.id ? `landline lifeline rollback improvement ${it.id}` : "");
      return `<tr>
        <td>${esc(it.title || it.id)}</td>
        <td>${scopeBadge(it.target_scope)}</td>
        <td><span class="cs-badge s-dim">${esc(it.kind || "")}</span></td>
        <td>${statusBadge(it.status || "proposed")}</td>
        <td>${esc(it.baseline_val !== undefined && it.baseline_val !== "" ? String(it.baseline_val) : (it.metric_query || ""))}</td>
        <td>${it.git_commit ? `<code>${esc(String(it.git_commit).slice(0, 7))}</code>` : ""}</td>
        <td class="num">${revCmd ? `<button type="button" class="kill" data-cs-copy="${esc(revCmd)}" title="${esc(revCmd)}">Copy</button>` : ""}</td>
      </tr>`;
    }).join("");

    const rollbackCmds = [
      { label: "Config", cmd: "landline lifeline rollback config <commit>" },
      { label: "Database", cmd: "landline lifeline rollback db <snapshot>" },
      { label: "Gate", cmd: "landline lifeline rollback gate <version>" },
      { label: "Improvement", cmd: "landline lifeline rollback improvement <id>" }
    ];

    const jobs = Array.isArray(st.jobs) ? st.jobs : [];
    const jobsCardHTML = jobs.length ? `<div class="card">
        <h2>Scheduled Jobs</h2>
        <table class="cs-table">
          <thead><tr><th>Job</th><th class="num">Interval</th><th>Status</th><th>Next Run</th></tr></thead>
          <tbody>${jobs.map((j) => `<tr>
            <td><b>${esc(j.job_name || "")}</b></td>
            <td class="num">${j.interval_sec ? `${fmtNum(j.interval_sec)}s` : ""}</td>
            <td>${statusBadge(j.last_status || "idle")}</td>
            <td>${esc(j.next_run_at ? fmtDT(j.next_run_at) : "")}</td>
          </tr>`).join("")}</tbody>
        </table>
      </div>` : "";

    const modRows = MODULES.map((m) => {
      const on = !!mods[m.key];
      const busy = state.togglingMod === m.key;
      return `<div class="cs-mod-row">
        <span class="cs-mod-name">${esc(m.label)}</span>
        <span class="cs-mod-ctrl">
          <span class="cs-mod-state">${on ? "On" : "Off"}</span>
          <button type="button" class="sw" role="switch" aria-checked="${on}" aria-label="${esc(m.label)}" data-live-mod="${esc(m.key)}" ${busy ? "disabled" : ""}></button>
        </span>
      </div>`;
    }).join("");

    return `
      <div class="card">
        <h2>Facts</h2>
        <div class="cs-facts-bar">
          <input type="search" id="csFactsInput" value="${esc(state.factsQuery)}" placeholder="Search facts" aria-label="Search facts" autocomplete="off">
          <button type="button" class="kill" id="csFactsClear" ${state.factsQuery ? "" : "hidden"}>Clear</button>
        </div>
        <div id="csFactsList">${renderFactsListHTML()}</div>
      </div>

      <div class="card">
        <div class="card-head">
          <h2>Improvements</h2>
          <div class="seg" role="group" aria-label="Improvement scope">
            <button type="button" class="${state.impScope === "all" ? "on" : ""}" data-imp-scope="all">All</button>
            <button type="button" class="${state.impScope === "private" ? "on" : ""}" data-imp-scope="private">Private</button>
            <button type="button" class="${state.impScope === "infra" ? "on" : ""}" data-imp-scope="infra">Infra</button>
          </div>
        </div>
        ${filteredImp.length ? `<table class="cs-table">
          <thead><tr><th>Title</th><th>Scope</th><th>Kind</th><th>Status</th><th>Metric</th><th>Commit</th><th class="num">Revert</th></tr></thead>
          <tbody>${impRows}</tbody>
        </table>` : `<div class="empty">No improvements recorded</div>`}
      </div>

      <div class="card">
        <h2>Rollback CLI</h2>
        <div class="cs-rb-list">
          ${rollbackCmds.map((rb) => `<div class="cs-rb-row">
            <span class="cs-rb-lbl">${esc(rb.label)}</span>
            <code class="cs-rb-cmd">${esc(rb.cmd)}</code>
            <button type="button" class="kill" data-cs-copy="${esc(rb.cmd)}">Copy</button>
          </div>`).join("")}
        </div>
      </div>

      ${jobsCardHTML}

      <div class="card">
        <div class="card-head">
          <h2>Modules</h2>
          <span class="cs-dir" title="${esc(st.dir || "")}">${esc(st.dir || "")}</span>
        </div>
        <div class="cs-mod-list" style="margin-bottom:0">${modRows}</div>
      </div>
    `;
  }

  function renderDrawer() {
    const scrim = ensureDrawer();
    const drawer = document.getElementById("csDrawer");
    if (!state.selectedId && !state.notifDrawerOpen) {
      scrim.classList.remove("open");
      scrim.setAttribute("aria-hidden", "true");
      return;
    }
    scrim.classList.add("open");
    scrim.setAttribute("aria-hidden", "false");

    if (state.notifDrawerOpen) {
      const list = Array.isArray(state.notifications) && state.notifications.length
        ? state.notifications
        : (Array.isArray(state.status && state.status.notifications) ? state.status.notifications : []);
      drawer.innerHTML = `
        <div class="cs-drawer-head">
          <div>
            <h3 class="cs-drawer-title" style="margin:0">Notifications</h3>
          </div>
          <button type="button" class="kill" id="csDrawerClose">Close</button>
        </div>
        <div class="cs-drawer-body">
          ${list.length ? `<div class="cs-notif-list">${list.map((n) => renderNotifCardHTML(n, true)).join("")}</div>` : `<div class="empty">No notifications</div>`}
        </div>
      `;
      const closeBtn = drawer.querySelector("#csDrawerClose");
      if (closeBtn) closeBtn.onclick = closeDrawer;
      drawer.querySelectorAll("[data-cs-open]").forEach((b) => {
        b.onclick = () => openCase(b.dataset.csOpen);
      });
      return;
    }

    if (state.detailLoading && !state.detail) {
      drawer.innerHTML = `<div class="cs-drawer-head">
        <div><span class="cs-id">${esc(state.selectedId)}</span></div>
        <button type="button" class="kill" id="csDrawerClose">Close</button>
      </div>
      <div class="cs-drawer-body"><div class="cs-skel med"></div><div class="cs-skel short"></div><div class="cs-skel"></div></div>`;
      document.getElementById("csDrawerClose").onclick = closeDrawer;
      return;
    }

    const det = state.detail || {};
    const c = det.case || {};
    const h = getHuman(c);
    const events = Array.isArray(det.events) ? det.events : [];
    const effects = Array.isArray(det.effects) ? det.effects : [];
    const children = Array.isArray(det.children) ? det.children : [];
    const detNotifs = Array.isArray(det.notifications) && det.notifications.length
      ? det.notifications
      : (h.lastNotified ? [h.lastNotified] : []);
    const stLower = String(c.status || "").toLowerCase();
    const needsApprove = stLower === "proposed" || stLower === "blocked";

    const metaPairs = [
      ["Who", h.who],
      ["Where", h.whereWorking || h.workspaceRel],
      ["Goal", c.goal_id],
      ["Due", c.due_at ? fmtDT(c.due_at) : ""],
      ["Defer Until", c.defer_until ? fmtDT(c.defer_until) : ""],
      ["Wake Entity", c.wake_entity_key],
      ["Value", Number(c.value_usd) > 0 ? fmtUSD(c.value_usd) : ""],
      ["Playbook", c.playbook_ref],
      ["Attempts", c.attempts !== undefined && c.attempts !== null ? String(c.attempts) : ""]
    ].filter((pair) => pair[1]);

    let panelHTML = "";
    if (state.activePanel === "defer") {
      const tomorrow = new Date(Date.now() + 86400000).toISOString().slice(0, 10);
      panelHTML = `<div class="cs-action-panel">
        <div class="cs-action-row" style="margin-bottom:8px">
          <button type="button" class="kill" data-defer-days="1">+1d</button>
          <button type="button" class="kill" data-defer-days="3">+3d</button>
          <button type="button" class="kill" data-defer-days="7">+7d</button>
          <input type="date" id="csDeferDate" value="${tomorrow}" aria-label="Defer until date">
        </div>
        <div class="cs-action-row">
          <input type="text" id="csDeferNote" placeholder="Note or wake entity" aria-label="Defer note">
          <button type="button" class="kill primary" id="csDeferSave" ${state.busyAction ? "disabled" : ""}>Save</button>
          <button type="button" class="kill" id="csPanelCancel">Cancel</button>
        </div>
      </div>`;
    } else if (state.activePanel === "drop") {
      panelHTML = `<div class="cs-action-panel">
        <div class="cs-action-row">
          <input type="text" id="csDropNote" placeholder="Reason" aria-label="Drop reason">
          <button type="button" class="kill danger" id="csDropConfirm" ${state.busyAction ? "disabled" : ""}>Confirm Drop</button>
          <button type="button" class="kill" id="csPanelCancel">Cancel</button>
        </div>
      </div>`;
    } else if (state.activePanel === "feedback") {
      panelHTML = `<div class="cs-action-panel">
        <div class="cs-action-row" style="margin-bottom:8px">
          <div class="seg" role="group" aria-label="Feedback scope">
            <button type="button" class="${state.feedbackScope === "this_item" ? "on" : ""}" data-fb-scope="this_item">This Item</button>
            <button type="button" class="${state.feedbackScope === "durable_rule" ? "on" : ""}" data-fb-scope="durable_rule">Durable Rule</button>
          </div>
        </div>
        <div class="cs-action-row">
          <input type="text" id="csFbNote" placeholder="Feedback" aria-label="Feedback">
          <button type="button" class="kill primary" id="csFbSend" ${state.busyAction ? "disabled" : ""}>Send</button>
          <button type="button" class="kill" id="csPanelCancel">Cancel</button>
        </div>
      </div>`;
    }

    let checklist = [];
    if (Array.isArray(c.checklist)) checklist = c.checklist;
    else if (typeof c.checklist_json === "string" && c.checklist_json.trim()) {
      try {
        const parsed = JSON.parse(c.checklist_json);
        if (Array.isArray(parsed)) checklist = parsed;
      } catch (_) {}
    }
    let checklistHTML = "";
    if (checklist.length) {
      const passedCnt = checklist.filter((it) => String(it.status || "").toLowerCase() === "pass").length;
      const rows = checklist.map((it) => {
        const st = String(it.status || "pending").toLowerCase();
        const lCls = st === "pass" ? "ok" : (st === "fail" ? "bad" : (it.required !== false ? "busy" : ""));
        return `<div class="cs-chk-item">
          <span class="lamp ${lCls}" aria-label="${esc(st)}"></span>
          <div>
            <span class="cs-chk-lbl">${esc(it.label || it.id || "")}</span>
            ${it.evidence ? `<span class="cs-chk-ev">${esc(it.evidence)}</span>` : ""}
          </div>
          ${it.required === false ? `<span class="cs-badge s-dim">Optional</span>` : ""}
        </div>`;
      }).join("");
      checklistHTML = `<div class="cs-sec-head"><span>Checklist</span><span>${passedCnt}/${checklist.length}</span></div>
        <div class="cs-chk-list">${rows}</div>`;
    }

    const sum = state.detailSummary || {};
    const stateMD = String(sum.state_md || "").trim();
    const deliverables = Array.isArray(sum.deliverables) ? sum.deliverables : [];
    const proofs = Array.isArray(sum.proofs) ? sum.proofs : [];
    const logs = Array.isArray(sum.logs) ? sum.logs : [];

    const stateSectionHTML = stateMD ? `<details class="cs-fold" open>
      <summary><span>Outcome (STATE.md)</span><span class="dim" style="text-transform:none;letter-spacing:0">${esc(sum.workspace_rel || h.workspaceRel || "")}</span></summary>
      <div class="cs-fold-body">${renderMD(stateMD)}</div>
    </details>` : "";

    let delivSectionHTML = "";
    if (deliverables.length || proofs.length) {
      const delivItems = deliverables.map((d, idx) => {
        const p = String(d.path || "");
        const sz = fmtBytes(d.size_bytes);
        const prev = String(d.preview || "");
        const isMD = /\.md$/i.test(p);
        const body = prev ? (isMD ? renderMD(prev) : `<pre class="cs-log-tail">${esc(prev)}</pre>`) : `<div class="empty">No preview</div>`;
        return `<details class="cs-art-item" ${idx === 0 && deliverables.length === 1 ? "open" : ""}>
          <summary><span>${esc(p)}</span><span class="dim">${esc(sz)}</span></summary>
          <div class="cs-art-body">${body}</div>
        </details>`;
      }).join("");
      const proofItems = proofs.length ? `<div class="cs-where-row" style="margin-top:${deliverables.length ? "8px" : "0"}">${proofs.map((pr) => `<span class="cs-where-pill">${esc(pr.path || "")}${pr.size_bytes ? ` (${esc(fmtBytes(pr.size_bytes))})` : ""}</span>`).join("")}</div>` : "";
      delivSectionHTML = `<details class="cs-fold" ${deliverables.length ? "open" : ""}>
        <summary><span>Deliverables &amp; Drafts</span><span>${deliverables.length + proofs.length}</span></summary>
        <div class="cs-fold-body">${delivItems}${proofItems}</div>
      </details>`;
    }

    const logsSectionHTML = logs.length ? `<details class="cs-fold">
      <summary><span>Agent Log</span><span>${logs.length}</span></summary>
      <div class="cs-fold-body">${logs.map((lg) => `<div class="cs-log-block">
        <div class="cs-log-name">${esc(lg.name || "log")}</div>
        <pre class="cs-log-tail">${esc(lg.tail || "")}</pre>
      </div>`).join("")}</div>
    </details>` : "";

    const effectsHTML = effects.length ? `<table class="cs-table">
      <thead><tr><th>Operation</th><th>Target</th><th>State</th><th>Ref</th></tr></thead>
      <tbody>${effects.map((ef) => `<tr>
        <td>${esc(ef.operation || "")}</td>
        <td>${esc(ef.target || ef.account || "")}</td>
        <td>${statusBadge(ef.state || "")}</td>
        <td>${esc(ef.provider_ref || "")}</td>
      </tr>`).join("")}</tbody>
    </table>` : `<div class="empty">No effects</div>`;

    const childrenHTML = children.length ? `<div class="cs-sec-head"><span>Sub-cases</span><span>${children.length}</span></div>
      <div class="cs-list">${children.map((ch) => `<button type="button" class="cs-row" data-cs-open="${esc(ch.id)}" style="padding:8px 10px">
        <span class="cs-id">${esc(ch.id)}</span>
        <span class="cs-row-main">${statusBadge(ch.status)}<span class="cs-row-title">${esc(ch.title || ch.id)}</span></span>
        <span class="cs-row-right"></span>
      </button>`).join("")}</div>` : "";

    const walHTML = events.length ? `<div class="cs-wal">${events.map((ev) => {
      const kind = ev.kind || ev.event_type || ev.type || "event";
      const summary = ev.summary || ev.note || ev.detail || "";
      const rawDet = ev.detail_json && ev.detail_json !== "{}" ? ev.detail_json : "";
      const note = summary || rawDet;
      return `<div class="cs-wal-item">
        <div class="cs-wal-top">
          <span class="cs-wal-type">${esc(kind.replace(/_/g, " "))}${ev.actor ? ` · ${esc(ev.actor)}` : ""}</span>
          <span>${esc(fmtDT(ev.created_at || ev.at))}</span>
        </div>
        ${note ? `<div class="cs-wal-note">${esc(typeof note === "string" ? note : JSON.stringify(note))}</div>` : ""}
      </div>`;
    }).join("")}</div>` : `<div class="empty">No events</div>`;

    drawer.innerHTML = `
      <div class="cs-drawer-head">
        <div>
          <div class="cs-drawer-tags">
            <span class="cs-id">${esc(c.id || state.selectedId)}</span>
            ${statusBadge(c.status || "")}
            ${mandateBadge(c.mandate)}
            ${c.priority ? `<span class="cs-badge ${String(c.priority).toLowerCase() === "p0_now" ? "p-urgent" : "s-dim"}">${esc(c.priority)}</span>` : ""}
          </div>
          <h3 class="cs-drawer-title">${esc(c.title || state.selectedId)}</h3>
        </div>
        <button type="button" class="kill" id="csDrawerClose">Close</button>
      </div>
      <div class="cs-drawer-body">
        ${state.detailError ? `<div class="out" style="margin-bottom:12px">${errOut(state.detailError, { area: "cases", target: state.selectedId })}</div>` : ""}
        <div class="cs-actions">
          ${needsApprove ? `<button type="button" class="kill primary" id="csActApprove" ${state.busyAction ? "disabled" : ""}>Approve</button>` : ""}
          <button type="button" class="kill ${state.activePanel === "defer" ? "active" : ""}" id="csActDefer" ${state.busyAction ? "disabled" : ""}>Defer</button>
          <button type="button" class="kill" id="csActRetry" ${state.busyAction ? "disabled" : ""}>Retry</button>
          <button type="button" class="kill ${state.activePanel === "feedback" ? "active" : ""}" id="csActFeedback" ${state.busyAction ? "disabled" : ""}>Feedback</button>
          <button type="button" class="kill danger ${state.activePanel === "drop" ? "on" : ""}" id="csActDrop" ${state.busyAction ? "disabled" : ""}>Drop</button>
        </div>
        ${panelHTML}
        ${metaPairs.length ? `<div class="cs-meta-grid">${metaPairs.map(([k, v]) => `<div><span class="cs-meta-k">${esc(k)}</span><span class="cs-meta-v">${esc(v)}</span></div>`).join("")}</div>` : ""}
        ${h.plainSummary && h.plainSummary !== cleanText(c.title) ? `<div class="cs-sec-head"><span>Summary</span></div><div class="cs-wal-note" style="margin-bottom:12px">${esc(h.plainSummary)}</div>` : ""}
        ${h.actionNeeded && h.uiBucket === "needs_you" ? `<div class="cs-sec-head"><span>Action Needed</span></div><div class="cs-need-action">${esc(h.actionNeeded)}</div>` : ""}
        ${detNotifs.length ? `<div class="cs-sec-head"><span>Notifications</span><span>${detNotifs.length}</span></div>${detNotifs.map((n) => renderNotifCardHTML(n, false)).join("")}` : ""}
        ${stateSectionHTML}
        ${delivSectionHTML}
        ${logsSectionHTML}
        ${c.done_criteria ? `<div class="cs-sec-head"><span>Done Criteria</span></div><div class="cs-wal-note" style="margin-bottom:12px">${esc(c.done_criteria)}</div>` : ""}
        ${checklistHTML}
        <div class="cs-sec-head"><span>Effects</span><span>${effects.length}</span></div>
        ${effectsHTML}
        ${childrenHTML}
        <div class="cs-sec-head"><span>Event Log</span><span>${events.length}</span></div>
        ${walHTML}
      </div>
    `;

    bindDrawerEvents(drawer, c.id || state.selectedId);
  }

  function bindDrawerEvents(drawer, id) {
    const closeBtn = drawer.querySelector("#csDrawerClose");
    if (closeBtn) closeBtn.onclick = closeDrawer;

    const cancelBtn = drawer.querySelector("#csPanelCancel");
    if (cancelBtn) cancelBtn.onclick = () => { state.activePanel = ""; renderDrawer(); };

    const appBtn = drawer.querySelector("#csActApprove");
    if (appBtn) appBtn.onclick = () => runCaseAction(id, { action: "approve" }, "Approved");

    const retBtn = drawer.querySelector("#csActRetry");
    if (retBtn) retBtn.onclick = () => runCaseAction(id, { action: "retry" }, "Queued for retry");

    const defBtn = drawer.querySelector("#csActDefer");
    if (defBtn) defBtn.onclick = () => { state.activePanel = state.activePanel === "defer" ? "" : "defer"; renderDrawer(); };

    const dropBtn = drawer.querySelector("#csActDrop");
    if (dropBtn) dropBtn.onclick = () => { state.activePanel = state.activePanel === "drop" ? "" : "drop"; renderDrawer(); };

    const fbBtn = drawer.querySelector("#csActFeedback");
    if (fbBtn) fbBtn.onclick = () => { state.activePanel = state.activePanel === "feedback" ? "" : "feedback"; renderDrawer(); };

    drawer.querySelectorAll("[data-defer-days]").forEach((b) => {
      b.onclick = () => {
        const days = Number(b.dataset.deferDays) || 1;
        const dt = new Date(Date.now() + days * 86400000).toISOString().slice(0, 10);
        const inp = drawer.querySelector("#csDeferDate");
        if (inp) inp.value = dt;
      };
    });

    const defSave = drawer.querySelector("#csDeferSave");
    if (defSave) {
      defSave.onclick = () => {
        const dt = (drawer.querySelector("#csDeferDate") || {}).value || "";
        const note = ((drawer.querySelector("#csDeferNote") || {}).value || "").trim();
        const iso = dt ? (dt.includes("T") ? dt : dt + "T09:00:00Z") : "";
        runCaseAction(id, { action: "defer", defer_until: iso, note }, "Deferred");
      };
    }

    const dropConfirm = drawer.querySelector("#csDropConfirm");
    if (dropConfirm) {
      dropConfirm.onclick = () => {
        const note = ((drawer.querySelector("#csDropNote") || {}).value || "").trim();
        runCaseAction(id, { action: "drop", note }, "Dropped");
      };
    }

    drawer.querySelectorAll("[data-fb-scope]").forEach((b) => {
      b.onclick = () => { state.feedbackScope = b.dataset.fbScope; renderDrawer(); };
    });

    const fbSend = drawer.querySelector("#csFbSend");
    if (fbSend) {
      fbSend.onclick = () => {
        const note = ((drawer.querySelector("#csFbNote") || {}).value || "").trim();
        if (!note) return;
        runCaseAction(id, { action: "feedback", note, scope: state.feedbackScope }, "Feedback recorded");
      };
    }

    drawer.querySelectorAll("[data-cs-open]").forEach((b) => {
      b.onclick = () => openCase(b.dataset.csOpen);
    });
  }

  function bindInspectorEvents(el) {
    el.querySelectorAll("[data-cs-sub]").forEach((btn) => {
      btn.onclick = () => {
        const next = btn.dataset.csSub;
        if (next === state.sub) return;
        state.sub = next;
        render();
        loadSubData(next, false);
      };
    });

    const refBtn = el.querySelector("#csRefreshBtn");
    if (refBtn) {
      refBtn.onclick = async () => {
        refBtn.disabled = true;
        await loadStatus(true);
        if (refBtn.isConnected) refBtn.disabled = false;
      };
    }

    const alertsBtn = el.querySelector("#csAlertsBtn");
    if (alertsBtn) {
      alertsBtn.onclick = () => {
        if (state.notifDrawerOpen) closeDrawer();
        else openNotifDrawer();
      };
    }

    el.querySelectorAll("[data-cs-bucket]").forEach((btn) => {
      btn.onclick = () => {
        const k = btn.dataset.csBucket;
        state.bucketFilter = state.bucketFilter === k ? "all" : k;
        render();
      };
    });

    const dt1 = el.querySelector("#csDoneToggle");
    const dt2 = el.querySelector("#csDoneToggleBtn");
    const toggleDone = () => {
      const cur = dt1 ? dt1.getAttribute("aria-expanded") === "true" : !!state.doneExpanded;
      state.doneExpanded = !cur;
      render();
    };
    if (dt1) dt1.onclick = toggleDone;
    if (dt2) dt2.onclick = toggleDone;

    el.querySelectorAll("[data-cs-quick-approve]").forEach((btn) => {
      btn.onclick = () => runQuickApprove(btn.dataset.csQuickApprove);
    });

    el.querySelectorAll("[data-cs-open-panel]").forEach((btn) => {
      btn.onclick = () => openCase(btn.dataset.csOpenPanel, btn.dataset.panel || "");
    });

    el.querySelectorAll("[data-cs-mandate]").forEach((btn) => {
      btn.onclick = () => {
        state.mandate = btn.dataset.csMandate;
        render();
      };
    });

    const qSearch = el.querySelector("#csQueueSearch");
    if (qSearch) {
      qSearch.oninput = (e) => {
        state.queueQuery = e.target.value;
        const pos = e.target.selectionStart;
        render();
        const nextInp = document.getElementById("csQueueSearch");
        if (nextInp) {
          nextInp.focus();
          if (pos !== null) nextInp.setSelectionRange(pos, pos);
        }
      };
    }

    el.querySelectorAll("[data-cs-open]").forEach((btn) => {
      btn.onclick = () => openCase(btn.dataset.csOpen);
    });

    const triggerBackfill = async () => {
      if (state.backfillBusy) return;
      state.backfillBusy = true;
      render();
      try {
        const r = await api("/v1/cases/backfill/start", "POST", { months: 12, max_usd: 2.0 });
        toast(r.note || (r.started ? "Historical analysis started" : "Historical analysis queued"));
        state.backfillBusy = false;
        await loadStatus(true);
      } catch (err) {
        state.backfillBusy = false;
        toast(err.message || "Could not start historical analysis", "fail");
        render();
      }
    };

    const bfBtn = el.querySelector("#csBackfillBtn");
    if (bfBtn) bfBtn.onclick = triggerBackfill;
    el.querySelectorAll("[data-cs-run-backfill]").forEach((btn) => {
      btn.onclick = triggerBackfill;
    });
    el.querySelectorAll("[data-cs-open-map]").forEach((btn) => {
      btn.onclick = () => {
        state.sub = "map";
        render();
        loadSubData("map", false);
      };
    });
    el.querySelectorAll("[data-map-path]").forEach((btn) => {
      btn.onclick = () => loadMapDoc(btn.dataset.mapPath);
    });
    const pruneBtn = el.querySelector("#csPruneEventsBtn");
    if (pruneBtn) {
      pruneBtn.onclick = async () => {
        if (state.mapPruning) return;
        state.mapPruning = true;
        render();
        try {
          const res = await api("/v1/lifeline/map/prune", "POST", {});
          const n = Number(res && res.pruned) || 0;
          if (res && res.map) state.lifeMap = res.map;
          state.mapPruning = false;
          toast(n > 0 ? `Archived ${n} expired ${n === 1 ? "event" : "events"}` : "No expired events");
          render();
          await Promise.all([loadSubData("map", true), loadStatus(true)]);
        } catch (err) {
          state.mapPruning = false;
          toast(err.message || "Prune failed", "fail");
          render();
        }
      };
    }
    const mapFilter = el.querySelector("#csMapFilter");
    if (mapFilter) {
      mapFilter.oninput = (e) => {
        state.mapFilter = e.target.value;
        const pos = e.target.selectionStart;
        render();
        const nextInp = document.getElementById("csMapFilter");
        if (nextInp) {
          nextInp.focus();
          if (pos !== null) nextInp.setSelectionRange(pos, pos);
        }
      };
    }

    const onbToggle = el.querySelector("#csOnbToggle");
    if (onbToggle) {
      onbToggle.onclick = () => {
        const ob = state.status && state.status.onboarding;
        const cur = state.onbExpanded !== null ? state.onbExpanded : !(ob && ob.ready);
        state.onbExpanded = !cur;
        render();
      };
    }
    const onbCollapse = el.querySelector("#csOnbCollapse");
    if (onbCollapse) {
      onbCollapse.onclick = () => {
        state.onbExpanded = false;
        render();
      };
    }
    const onbRecheck = el.querySelector("#csOnbRecheck");
    if (onbRecheck) {
      onbRecheck.onclick = async () => {
        if (state.onbChecking) return;
        state.onbChecking = true;
        render();
        try {
          const ob = await api("/v1/cases/onboarding");
          if (state.status) state.status.onboarding = ob;
          state.onbChecking = false;
          render();
          await loadStatus(true);
        } catch (err) {
          state.onbChecking = false;
          toast(err.message || "Recheck failed", "fail");
          render();
        }
      };
    }

    const factsInp = el.querySelector("#csFactsInput");
    const factsClr = el.querySelector("#csFactsClear");
    if (factsInp) {
      factsInp.oninput = (e) => {
        const val = e.target.value;
        if (factsClr) factsClr.hidden = !val;
        clearTimeout(factsTimer);
        factsTimer = setTimeout(() => searchFacts(val), 180);
      };
    }
    if (factsClr) {
      factsClr.onclick = () => {
        state.factsQuery = "";
        if (factsInp) factsInp.value = "";
        factsClr.hidden = true;
        searchFacts("");
      };
    }

    el.querySelectorAll("[data-imp-scope]").forEach((btn) => {
      btn.onclick = () => {
        state.impScope = btn.dataset.impScope;
        render();
      };
    });

    el.querySelectorAll("[data-cs-copy]").forEach((btn) => {
      btn.onclick = async () => {
        const text = btn.dataset.csCopy || "";
        let ok = false;
        try {
          await navigator.clipboard.writeText(text);
          ok = true;
        } catch (e) {
          const ta = document.createElement("textarea");
          ta.value = text;
          ta.style.cssText = "position:fixed;opacity:0";
          document.body.appendChild(ta);
          ta.select();
          try { ok = document.execCommand("copy"); } catch (_) {}
          ta.remove();
        }
        const orig = btn.textContent;
        btn.textContent = ok ? "Copied" : "Failed";
        if (ok) toast("Copied");
        setTimeout(() => { if (btn.isConnected) btn.textContent = orig; }, 1400);
      };
    });

    el.querySelectorAll("[data-live-mod]").forEach((btn) => {
      btn.onclick = async () => {
        const k = btn.dataset.liveMod;
        if (state.togglingMod) return;
        const cur = Object.assign({}, (state.status && state.status.modules) || {});
        cur[k] = !cur[k];
        state.togglingMod = k;
        render();
        try {
          const next = await api("/v1/cases/enable", "POST", {
            enabled: true,
            dir: state.status && state.status.dir,
            modules: cur
          });
          state.status = next;
          state.togglingMod = "";
          toast("Saved");
          render();
        } catch (err) {
          state.togglingMod = "";
          toast(err.message || "Update failed", "fail");
          render();
        }
      };
    });
  }

  function maybeOpenHashCase() {
    const m = location.hash.match(/^#(?:lifeline|cases)\/([^/?#]+)/i);
    if (m && m[1]) {
      const id = decodeURIComponent(m[1]);
      if (id && state.selectedId !== id) openCase(id);
    }
  }

  window.addEventListener("hashchange", () => {
    if (state.status && state.status.enabled) maybeOpenHashCase();
  });

  window.LLCases = {
    async onShow() {
      await loadStatus(state.loaded);
      if (state.status && state.status.enabled) maybeOpenHashCase();
    },
    async onRefresh() {
      if (refreshBusy || state.enabling || state.busyAction) return;
      // Avoid clobbering active typing in search or drawer action panels
      const active = document.activeElement;
      if (active && (active.id === "csFactsInput" || active.id === "csQueueSearch" || active.id === "csDirInput" || active.id === "csMapFilter" || state.activePanel)) {
        return;
      }
      refreshBusy = true;
      try {
        await loadStatus(true);
      } finally {
        refreshBusy = false;
      }
    }
  };
  window.LLLifeline = window.LLCases;
})();
