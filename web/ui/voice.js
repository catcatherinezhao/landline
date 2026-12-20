// Landline iPhone & Voice tab — QR pairing, STT provider config, inspectable/resettable vocabulary loop, and voice dispatches.
(function () {
  let state = null;
  let pairInfo = null;
  let editingId = null;
  let threadFilter = "all";

  const esc = (s) => (window.LL ? window.LL.esc(s) : String(s ?? ""));
  const api = (p, m, b) => window.LL.api(p, m, b);
  const toast = (m) => window.LL && window.LL.toast(m);

  function fmtMs(ms) {
    if (!ms || ms <= 0) return "";
    return ms >= 1000 ? (ms / 1000).toFixed(2) + "s" : Math.round(ms) + "ms";
  }

  function harnessGroup(h) {
    const s = String(h || "").toLowerCase();
    if (s.startsWith("antigravity")) return "antigravity";
    if (s.startsWith("codex")) return "codex";
    if (s.startsWith("claude")) return "claude-code";
    return s || "other";
  }

  function harnessLabel(h) {
    const g = harnessGroup(h);
    if (g === "antigravity") return "Antigravity";
    if (g === "codex") return "Codex";
    if (g === "claude-code") return "Claude Code";
    return h || "Local";
  }

  function folderName(ws) {
    const s = String(ws || "").replace(/["'\[\]]+/g, "").replace(/\/+$/, "").trim();
    if (!s) return "";
    const parts = s.split("/");
    return parts[parts.length - 1] || s;
  }

  async function loadVoiceTab(silent) {
    const root = document.getElementById("v-voice");
    if (!root) return;
    if (!state && !silent) {
      root.innerHTML = `<div class="card"><h2>iPhone</h2><div class="dim">Loading...</div></div>`;
    }
    try {
      const [st, voc, tgts] = await Promise.all([
        api("/v1/voice/status"),
        api("/v1/voice/vocab"),
        api("/v1/voice/targets").catch(() => ({ threads: [], agents: [], inbox_agent: null })),
      ]);
      state = { status: st, vocab: voc, targets: tgts };
      render();
    } catch (e) {
      if (!silent) {
        const isOnb = !!(window.LL && window.LL.isOnboarding && window.LL.isOnboarding());
        root.innerHTML = `<div class="card"><h2>iPhone</h2><div class="out">${window.LL.errOut(e)}</div></div>${isOnb ? `<div class="next"><button type="button" class="btn" data-go="power">Next: Keep awake</button></div>` : ""}`;
      }
    }
  }

  function render() {
    const root = document.getElementById("v-voice");
    if (!root || !state) return;
    const st = state.status || {};
    const voc = state.vocab || { terms: [], corrections: [], stats: {} };
    const tgts = state.targets || { threads: [], agents: [], inbox_agent: null };
    const cfg = st.config || {};
    const providers = st.providers || [];
    const devices = st.paired_devices || [];
    const dispatches = st.recent_dispatches || [];
    const activeThreads = tgts.threads || [];
    const agents = tgts.agents || [];
    const inboxAgent = st.inbox_agent || tgts.inbox_agent || null;
    const routingMode = cfg.routing_mode === "direct" ? "direct" : "inbox";
    const isOnboarding = !!(window.LL && window.LL.isOnboarding && window.LL.isOnboarding());
    if (window.LL && window.LL.setVoicePaired) window.LL.setVoicePaired(devices.length);

    const tfUrl = (st.ios_update && st.ios_update.testflight_url) || "https://testflight.apple.com/join/DXfap1Ku";
    const onboardIntro = (isOnboarding || !devices.length)
      ? `<div class="card" style="margin-bottom:14px">
          <div class="card-head">
            <h2>Install the iPhone app <span class="rec" style="margin-left:6px">Recommended</span></h2>
            <a class="btn sm" target="_blank" rel="noopener" href="${esc(tfUrl)}">Install via TestFlight</a>
          </div>
          <div style="font-size:13.5px;line-height:1.55">
            <div style="margin-bottom:8px">Speak, type, or share photos, links, and files to your Mac agents from anywhere — even while your iPhone is locked.</div>
            <div style="display:grid;gap:6px">
              <div><strong>Instant voice or type capture:</strong> Trigger <strong>Quick Record</strong> or <strong>Quick Type</strong> from the Action Button, Lock Screen, Control Center, Home Screen widget, or Siri.</div>
              <div><strong>iOS Share Sheet:</strong> Share links, screenshots, photos, audio, or files from any iOS app straight into Landline.</div>
              <div><strong>Self-learning transcription:</strong> Uses Deepgram Nova-3 (recommended) or Apple on-device speech and learns your names and terms automatically. No VPN or Tailnet app required on iPhone.</div>
            </div>
          </div>
        </div>`
      : "";

    const inboxOpts = [
      `<option value="" ${!cfg.default_agent ? "selected" : ""}>Auto${inboxAgent ? " (" + esc(inboxAgent.name || inboxAgent.id) + ")" : ""}</option>`,
      ...agents.map((a) => `<option value="${esc(a.id)}" ${cfg.default_agent === a.id ? "selected" : ""}>${esc(a.name || a.id)} (${esc(a.kind)})</option>`),
    ].join("");

    const presentGroups = [];
    activeThreads.forEach((t) => {
      const g = harnessGroup(t.harness);
      if (!presentGroups.includes(g)) presentGroups.push(g);
    });
    if (threadFilter !== "all" && !presentGroups.includes(threadFilter)) {
      threadFilter = "all";
    }
    const filteredThreads = threadFilter === "all"
      ? activeThreads
      : activeThreads.filter((t) => harnessGroup(t.harness) === threadFilter);

    const filterPills = presentGroups.length > 1
      ? `<div style="display:flex;gap:6px;flex-wrap:wrap;margin-bottom:10px">` +
        [{ id: "all", label: `All (${activeThreads.length})` }, ...presentGroups.map((g) => ({
          id: g,
          label: `${harnessLabel(g)} (${activeThreads.filter((t) => harnessGroup(t.harness) === g).length})`,
        }))].map((p) => `<button type="button" class="btn sm ${threadFilter === p.id ? "" : "ghost"} vThreadFilter" data-group="${esc(p.id)}">${esc(p.label)}</button>`).join("") +
        `</div>`
      : "";

    const threadRows = filteredThreads.length
      ? filteredThreads.slice(0, 20).map((t) => {
          const ws = folderName(t.workspace);
          const ts = t.last_message_at || t.updated_at || "";
          return `
            <div class="row" style="align-items:center;gap:10px">
              <div style="min-width:0;flex:1">
                <div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap">
                  <span class="tag ready">${esc(harnessLabel(t.harness))}</span>
                  <strong style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap">${esc(t.title || t.id)}</strong>
                  ${ws ? `<span class="mono dim" style="font-size:11px">${esc(ws)}</span>` : ""}
                </div>
              </div>
              <span class="mono dim" style="font-size:11px;white-space:nowrap">${ts ? esc(window.LL.fmtDateTime(ts)) : ""}</span>
            </div>`;
        }).join("")
      : `<div class="dim" style="padding:6px 0">No recent threads found across Antigravity, Codex, or Claude Code.</div>`;

    const connBadge = st.has_public_url
      ? `<span class="tag acked">Public HTTPS</span> <code class="mono" style="font-size:12px">${esc(st.public_url)}</code>`
      : `<span class="tag ready">LAN only</span> <code class="mono" style="font-size:12px">${esc(st.server_url || "")}</code>`;

    const pairBlock = pairInfo
      ? `<div style="display:flex;gap:18px;align-items:center;flex-wrap:wrap;margin-top:14px;padding:14px;border:1px solid var(--rule2);background:var(--paper)">
          ${pairInfo.qr_png ? `<img src="${esc(pairInfo.qr_png)}" alt="Pairing QR code" style="width:148px;height:148px;border:1px solid var(--rule2);background:#fff;padding:6px">` : ""}
          <div style="flex:1;min-width:220px">
            <div style="font:600 11px var(--mono);letter-spacing:.08em;text-transform:uppercase;color:var(--dim)">Pairing code</div>
            <div style="font:700 28px var(--mono);letter-spacing:.18em;margin:4px 0 10px">${esc(pairInfo.code.slice(0, 3) + " " + pairInfo.code.slice(3))}</div>
            <div class="mono" style="font-size:12px;word-break:break-all;margin-bottom:10px">${esc(pairInfo.url)}</div>
            <div style="display:flex;gap:8px;flex-wrap:wrap">
              <button type="button" class="btn sm" id="vCopyLink">Copy pair link</button>
              <button type="button" class="btn sm ghost" id="vNewPair">New code</button>
            </div>
          </div>
        </div>`
      : "";

    const deviceRows = devices.length
      ? devices.map((d) => `
          <div class="row" style="align-items:center">
            <div>
              <strong>${esc(d.name)}</strong>
              <span class="tag waiting" style="margin-left:8px">${esc(d.agent_id)}</span>
            </div>
            <div style="display:flex;gap:10px;align-items:center">
              <span class="mono dim" style="font-size:12px">${d.last_seen ? esc(window.LL.fmtDateTime(d.last_seen)) : ""}</span>
              <button type="button" class="btn sm ghost vRevokeDev" data-id="${esc(d.id)}">Revoke</button>
            </div>
          </div>`).join("")
      : `<div class="dim" style="padding:6px 0">No iPhone paired yet.</div>`;

    const providerOpts = [
      `<option value="auto" ${cfg.provider === "auto" || !cfg.provider ? "selected" : ""}>Auto (${esc(st.effective_provider || "deepgram-nova3")})</option>`,
      ...providers.map((p) => {
        const tag = p.recommended ? " (Recommended)" : (!p.configured ? " (No key)" : "");
        return `<option value="${esc(p.id)}" ${cfg.provider === p.id ? "selected" : ""}>${esc(p.label + tag)}</option>`;
      }),
    ].join("");

    const keyFamilies = providers
      .filter((p) => p.id !== "apple-on-device")
      .reduce((acc, p) => {
        const fam = p.id.startsWith("deepgram") ? "deepgram" : p.id.startsWith("openai") ? "openai" : "gemini";
        if (!acc.some((x) => x.fam === fam)) acc.push({ fam, ok: p.configured });
        return acc;
      }, []);
    const hasAnyCloudKey = keyFamilies.some((k) => k.ok);
    const keyPills = keyFamilies
      .map((k) => `<span class="tag ${k.ok ? "acked" : "waiting"}">${esc(k.fam)}: ${k.ok ? "ready" : "missing"}</span>`)
      .join(" ");

    const corrRows = (voc.corrections || []).length
      ? voc.corrections.map((c) => `
          <div class="row" style="align-items:center">
            <div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap">
              <code class="mono">${esc(c.heard)}</code>
              <span>&rarr;</span>
              <strong>${esc(c.intended)}</strong>
              <span class="tag waiting">${esc(c.source)}</span>
              <span class="mono dim" style="font-size:11px">${c.hits}x</span>
            </div>
            <button type="button" class="btn sm ghost vDelCorr" data-id="${esc(c.id)}">Remove</button>
          </div>`).join("")
      : `<div class="dim" style="padding:6px 0">No learned corrections yet.</div>`;

    const termPills = (voc.terms || []).length
      ? `<div style="display:flex;gap:6px;flex-wrap:wrap;margin-top:8px">` +
        voc.terms.map((t) => `
          <span class="tag waiting" style="gap:6px;padding:3px 8px;text-transform:none;letter-spacing:0">
            <strong style="color:var(--ink)">${esc(t.term)}</strong>
            <span class="mono dim" style="font-size:10px">${t.hits}x</span>
            <button type="button" class="vDelTerm" data-id="${esc(t.id)}" aria-label="Remove ${esc(t.term)}" style="border:0;background:transparent;cursor:pointer;color:var(--dim);padding:0 2px;font-weight:700">&times;</button>
          </span>`).join("") + `</div>`
      : `<div class="dim" style="padding:6px 0">No vocabulary terms yet.</div>`;

    const dispRows = dispatches.length
      ? dispatches.map((d) => {
          const isEdit = editingId === d.id;
          const targetLabel = d.target && d.target.title ? d.target.title : (d.target && (d.target.agent_id || d.target.thread_id) || "Inbox");
          const appliedBadge = (d.applied_corrections && d.applied_corrections.length)
            ? `<span class="tag acked">${d.applied_corrections.length} auto-fixed</span>`
            : "";
          const latParts = [];
          if (d.latency && d.latency.stt_ms) latParts.push("STT " + fmtMs(d.latency.stt_ms));
          if (d.latency && d.latency.route_ms) latParts.push("Route " + fmtMs(d.latency.route_ms));
          const latText = latParts.join(" · ");
          return `
            <div class="row" style="flex-direction:column;align-items:stretch;gap:6px">
              <div style="display:flex;justify-content:space-between;align-items:center;gap:8px;flex-wrap:wrap">
                <div style="display:flex;gap:6px;align-items:center;flex-wrap:wrap">
                  <span class="tag ${d.status === "failed" ? "failed" : "acked"}">${esc(d.status)}</span>
                  <strong>${esc(targetLabel)}</strong>
                  ${appliedBadge}
                </div>
                <div style="display:flex;gap:8px;align-items:center">
                  <span class="mono dim" style="font-size:11px">${esc(latText)}</span>
                  <span class="mono dim" style="font-size:11px">${esc(window.LL.fmtDateTime(d.created_at))}</span>
                  <button type="button" class="btn sm ghost vEditDisp" data-id="${esc(d.id)}">${isEdit ? "Cancel" : "Correct"}</button>
                </div>
              </div>
              ${isEdit ? `
                <div style="display:flex;gap:8px;align-items:center;margin-top:4px">
                  <input type="text" class="vEditInput" data-id="${esc(d.id)}" value="${esc(d.transcript)}" style="flex:1">
                  <button type="button" class="btn sm vSaveEdit" data-id="${esc(d.id)}">Save &amp; learn</button>
                </div>
              ` : `<div style="font-size:14px;line-height:1.45">${esc(d.transcript)}</div>`}
            </div>`;
        }).join("")
      : `<div class="dim" style="padding:6px 0">No voice dispatches yet.</div>`;

    root.innerHTML = `
      ${onboardIntro}
      <div class="grid">
        <div class="card">
          <div class="card-head">
            <h2>Pair iPhone</h2>
            <button type="button" class="btn sm" id="vStartPair">Pair iPhone</button>
          </div>
          <div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap;margin-bottom:10px">${connBadge}</div>
          ${pairBlock}
          <div style="margin-top:12px">${deviceRows}</div>
          <details class="pr-fixed" style="margin-top:10px">
            <summary>Install or update iOS app</summary>
            <div style="margin-top:8px;font-size:13px;line-height:1.5">
              <div style="margin-bottom:8px"><a class="btn sm" target="_blank" rel="noopener" href="${esc(tfUrl)}">Install via TestFlight</a> <span class="dim" style="margin-left:6px">Auto-updates on iPhone</span></div>
              <div>Or build from source:</div>
              <div>1. Open <code class="mono">ios/LandlineVoice.xcodeproj</code> in Xcode (run <code class="mono">cd ios &amp;&amp; xcodegen generate</code> if needed).</div>
              <div>2. Pick your Apple Developer Team under Signing &amp; Capabilities for both targets.</div>
              <div>3. Select your iPhone, press <strong>Cmd+R</strong>, then tap <strong>Pair iPhone</strong> above.</div>
              <div style="display:flex;gap:8px;flex-wrap:wrap;margin-top:8px">
                ${st.ios_install && st.ios_install.has_local_config ? `<button type="button" class="btn sm" id="vInstallIOS" ${(st.ios_install.state === "building" || st.ios_install.state === "installing") ? "disabled" : ""}>${(st.ios_install.state === "building" || st.ios_install.state === "installing") ? esc(st.ios_install.detail || "Updating iPhone…") : "Update iPhone app"}</button>` : ""}
                ${st.has_ios_project ? `<button type="button" class="btn sm ghost" id="vOpenXcode">Open in Xcode</button>` : ""}
              </div>
              ${st.ios_install && st.ios_install.state === "done" ? `<div class="dim" style="margin-top:6px">${esc(st.ios_install.detail)}</div>` : ""}
              ${st.ios_install && st.ios_install.error ? `<div class="out" style="margin-top:6px">${window.LL.line("warn", st.ios_install.error)}</div>` : ""}
            </div>
          </details>
          <div class="out" id="vPairOut" style="margin-top:8px"></div>
        </div>

        <div class="card">
          <h2>Transcription &amp; routing</h2>
          <div class="row" style="align-items:center">
            <label for="vProvider"><strong>Model</strong></label>
            <select id="vProvider" style="max-width:260px">${providerOpts}</select>
          </div>
          <div class="row" style="align-items:center">
            <label for="vRoutingMode"><strong>Routing</strong></label>
            <select id="vRoutingMode" style="max-width:260px">
              <option value="inbox" ${routingMode === "inbox" ? "selected" : ""}>Landline inbox (USER_PROMPT)</option>
              <option value="direct" ${routingMode === "direct" ? "selected" : ""}>Direct fast router</option>
            </select>
          </div>
          <div class="row" style="align-items:center">
            <label for="vInboxAgent"><strong>Inbox agent</strong></label>
            <select id="vInboxAgent" style="max-width:260px">${inboxOpts}</select>
          </div>
          <div class="row" style="align-items:center">
            <label for="vHarness"><strong>New thread target</strong></label>
            <select id="vHarness" style="max-width:200px">
              <option value="antigravity-app" ${cfg.default_harness === "antigravity-app" ? "selected" : ""}>Antigravity</option>
              <option value="codex" ${cfg.default_harness === "codex" ? "selected" : ""}>Codex</option>
              <option value="claude-code" ${cfg.default_harness === "claude-code" ? "selected" : ""}>Claude Code</option>
            </select>
          </div>
          <div class="row" style="align-items:center">
            <label for="vAutoLearn"><strong>Self-learning loop</strong></label>
            <input type="checkbox" id="vAutoLearn" ${cfg.auto_learn ? "checked" : ""}>
          </div>
          <div style="margin-top:10px;display:flex;gap:6px;flex-wrap:wrap;align-items:center">${keyPills}</div>
          <details class="pr-fixed" style="margin-top:10px" ${hasAnyCloudKey ? "" : "open"}>
            <summary>Speech-to-text API key (macOS Keychain)</summary>
            <div style="font-size:12.5px;color:var(--dim);margin-top:6px;line-height:1.45">
              <strong>Deepgram Nova-3 (Recommended)</strong> gives the fastest live streaming and vocabulary learning (<a target="_blank" rel="noopener" href="https://console.deepgram.com/">Get Deepgram key</a>). OpenAI, Gemini, or free Apple On-Device also work. Keys save directly to macOS Keychain.
            </div>
            <div style="display:flex;gap:8px;margin-top:8px;flex-wrap:wrap">
              <select id="vKeyProv" style="width:200px">
                <option value="deepgram">Deepgram Nova-3 (Recommended)</option>
                <option value="openai">OpenAI (GPT-4o Transcribe)</option>
                <option value="gemini">Gemini (2.5 Flash)</option>
              </select>
              <input type="password" id="vKeyVal" placeholder="Paste API key" autocomplete="off" style="flex:1;min-width:160px">
              <button type="button" class="btn sm" id="vSaveKey">Save to Keychain</button>
            </div>
          </details>
          <div class="out" id="vCfgOut" style="margin-top:8px"></div>
        </div>
      </div>

      <div class="card">
        <div class="card-head">
          <h2>Learned vocabulary &amp; corrections</h2>
          <div style="display:flex;gap:8px">
            <button type="button" class="btn sm ghost" id="vResetLearned">Reset learned</button>
            <button type="button" class="btn sm ghost" id="vResetAll">Reset all</button>
          </div>
        </div>
        <div class="grid" style="margin-top:8px">
          <div>
            <div style="font:600 11px var(--mono);letter-spacing:.08em;text-transform:uppercase;color:var(--dim);margin-bottom:6px">Corrections (${(voc.corrections || []).length})</div>
            <div>${corrRows}</div>
            <form id="vAddCorrForm" style="display:flex;gap:6px;margin-top:10px;flex-wrap:wrap">
              <input type="text" id="vHeard" placeholder="Misheard" required style="flex:1;min-width:110px">
              <input type="text" id="vIntended" placeholder="Intended" required style="flex:1;min-width:110px">
              <button type="submit" class="btn sm">Add</button>
            </form>
          </div>
          <div>
            <div style="font:600 11px var(--mono);letter-spacing:.08em;text-transform:uppercase;color:var(--dim);margin-bottom:6px">Vocabulary (${(voc.terms || []).length})</div>
            <div>${termPills}</div>
            <form id="vAddTermForm" style="display:flex;gap:6px;margin-top:10px">
              <input type="text" id="vTerm" placeholder="Add term or name" required style="flex:1">
              <button type="submit" class="btn sm">Add</button>
            </form>
          </div>
        </div>
      </div>

      <div class="card">
        <div class="card-head">
          <h2>Active threads across apps</h2>
          <button type="button" class="btn sm ghost" id="vRefreshThreads">Refresh</button>
        </div>
        ${filterPills}
        <div>${threadRows}</div>
      </div>

      <div class="card">
        <div class="card-head">
          <h2>Recent voice dispatches</h2>
          <button type="button" class="btn sm ghost" id="vRefreshDisp">Refresh</button>
        </div>
        <div>${dispRows}</div>
      </div>
      ${isOnboarding ? `<div class="next"><button type="button" class="btn" id="vNextPower">Next: Keep awake</button></div>` : ""}
    `;

    wireEvents();
  }

  function wireEvents() {
    const nextPower = document.getElementById("vNextPower");
    if (nextPower && window.LL && window.LL.go) {
      nextPower.onclick = () => window.LL.go("power");
    }
    const startPair = async () => {
      const out = document.getElementById("vPairOut");
      try {
        pairInfo = await api("/v1/voice/pair/start", "POST", {});
        render();
      } catch (e) {
        if (out) out.innerHTML = window.LL.errOut(e);
      }
    };
    const btnStart = document.getElementById("vStartPair");
    if (btnStart) btnStart.onclick = startPair;
    const btnNew = document.getElementById("vNewPair");
    if (btnNew) btnNew.onclick = startPair;
    const btnCopy = document.getElementById("vCopyLink");
    if (btnCopy && pairInfo) {
      btnCopy.onclick = async () => {
        const ok = window.LL && window.LL.copyText ? await window.LL.copyText(pairInfo.deep_link) : false;
        toast(ok ? "Copied pair link" : "Copy failed", ok ? "ok" : "fail");
      };
    }

    const btnInstallIOS = document.getElementById("vInstallIOS");
    if (btnInstallIOS) {
      btnInstallIOS.onclick = async () => {
        const out = document.getElementById("vPairOut");
        if (out) out.innerHTML = window.LL.busyLine("Building and installing on your paired iPhone…");
        btnInstallIOS.disabled = true;
        try {
          await api("/v1/voice/install-ios", "POST", {});
          const poll = async () => {
            const res = await api("/v1/voice/install-ios");
            const ins = res && res.install;
            if (!ins) return;
            if (ins.state === "building" || ins.state === "installing") {
              if (out) out.innerHTML = window.LL.busyLine(ins.detail || "Updating iPhone…");
              setTimeout(poll, 2000);
            } else if (ins.state === "done") {
              if (out) out.innerHTML = window.LL.line("ok", ins.detail || "Installed on iPhone");
              toast("iPhone app updated");
              loadVoiceTab(true);
            } else {
              if (out) out.innerHTML = window.LL.line("warn", ins.error || "iPhone install failed");
              loadVoiceTab(true);
            }
          };
          setTimeout(poll, 1500);
        } catch (e) {
          if (out) out.innerHTML = window.LL.errOut(e);
          loadVoiceTab(true);
        }
      };
    }

    const btnOpenXcode = document.getElementById("vOpenXcode");
    if (btnOpenXcode) {
      btnOpenXcode.onclick = async () => {
        const out = document.getElementById("vPairOut");
        try {
          await api("/v1/voice/open-xcode", "POST", {});
          toast("Opened LandlineVoice.xcodeproj in Xcode");
        } catch (e) {
          if (out) out.innerHTML = window.LL.errOut(e);
        }
      };
    }

    document.querySelectorAll(".vRevokeDev").forEach((b) => {
      b.onclick = async () => {
        await api("/v1/voice/devices/" + encodeURIComponent(b.dataset.id), "DELETE");
        toast("Device revoked");
        loadVoiceTab(true);
      };
    });

    const saveCfg = async () => {
      const out = document.getElementById("vCfgOut");
      try {
        await api("/v1/voice/config", "PUT", {
          provider: document.getElementById("vProvider").value,
          routing_mode: document.getElementById("vRoutingMode").value,
          default_agent: document.getElementById("vInboxAgent").value,
          default_harness: document.getElementById("vHarness").value,
          auto_learn: document.getElementById("vAutoLearn").checked,
        });
        toast("Voice settings saved");
        loadVoiceTab(true);
      } catch (e) {
        if (out) out.innerHTML = window.LL.errOut(e);
      }
    };
    ["vProvider", "vRoutingMode", "vInboxAgent", "vHarness", "vAutoLearn"].forEach((id) => {
      const el = document.getElementById(id);
      if (el) el.onchange = saveCfg;
    });

    document.querySelectorAll(".vThreadFilter").forEach((b) => {
      b.onclick = () => {
        threadFilter = b.dataset.group || "all";
        render();
      };
    });
    const refreshThreadsBtn = document.getElementById("vRefreshThreads");
    if (refreshThreadsBtn) refreshThreadsBtn.onclick = () => loadVoiceTab(true);

    const btnKey = document.getElementById("vSaveKey");
    if (btnKey) {
      btnKey.onclick = async () => {
        const out = document.getElementById("vCfgOut");
        const kp = document.getElementById("vKeyProv").value;
        const val = document.getElementById("vKeyVal").value.trim();
        if (!val) return;
        try {
          await api("/v1/voice/config", "PUT", { key_provider: kp, api_key: val });
          document.getElementById("vKeyVal").value = "";
          toast("Saved " + kp + " API key");
          loadVoiceTab(true);
        } catch (e) {
          if (out) out.innerHTML = window.LL.errOut(e);
        }
      };
    }

    const addCorr = document.getElementById("vAddCorrForm");
    if (addCorr) {
      addCorr.onsubmit = async (e) => {
        e.preventDefault();
        const heard = document.getElementById("vHeard").value.trim();
        const intended = document.getElementById("vIntended").value.trim();
        if (!heard || !intended) return;
        await api("/v1/voice/vocab/correction", "POST", { heard, intended, source: "manual" });
        toast("Correction added");
        loadVoiceTab(true);
      };
    }

    const addTerm = document.getElementById("vAddTermForm");
    if (addTerm) {
      addTerm.onsubmit = async (e) => {
        e.preventDefault();
        const term = document.getElementById("vTerm").value.trim();
        if (!term) return;
        await api("/v1/voice/vocab/term", "POST", { term, category: "manual", source: "manual" });
        toast("Term added");
        loadVoiceTab(true);
      };
    }

    document.querySelectorAll(".vDelCorr").forEach((b) => {
      b.onclick = async () => {
        await api("/v1/voice/vocab/correction/" + encodeURIComponent(b.dataset.id), "DELETE");
        loadVoiceTab(true);
      };
    });
    document.querySelectorAll(".vDelTerm").forEach((b) => {
      b.onclick = async () => {
        await api("/v1/voice/vocab/term/" + encodeURIComponent(b.dataset.id), "DELETE");
        loadVoiceTab(true);
      };
    });

    const resetLearned = document.getElementById("vResetLearned");
    if (resetLearned) {
      resetLearned.onclick = async () => {
        await api("/v1/voice/vocab/reset", "POST", { scope: "learned" });
        toast("Learned vocabulary cleared");
        loadVoiceTab(true);
      };
    }
    const resetAll = document.getElementById("vResetAll");
    if (resetAll) {
      resetAll.onclick = async () => {
        await api("/v1/voice/vocab/reset", "POST", { scope: "all" });
        toast("All vocabulary cleared");
        loadVoiceTab(true);
      };
    }

    const refreshBtn = document.getElementById("vRefreshDisp");
    if (refreshBtn) refreshBtn.onclick = () => loadVoiceTab(true);

    document.querySelectorAll(".vEditDisp").forEach((b) => {
      b.onclick = () => {
        editingId = editingId === b.dataset.id ? null : b.dataset.id;
        render();
      };
    });
    document.querySelectorAll(".vSaveEdit").forEach((b) => {
      b.onclick = async () => {
        const id = b.dataset.id;
        const inp = document.querySelector(`.vEditInput[data-id="${CSS.escape(id)}"]`);
        if (!inp || !inp.value.trim()) return;
        const r = await api("/v1/voice/dispatches/" + encodeURIComponent(id) + "/correct", "POST", {
          corrected_text: inp.value.trim(),
        });
        editingId = null;
        const n = (r.learned_corrections || []).length;
        toast(n > 0 ? `Learned ${n} correction${n === 1 ? "" : "s"}` : "Transcript updated");
        loadVoiceTab(true);
      };
    });
  }

  window.LLVoice = { load: loadVoiceTab };
})();
