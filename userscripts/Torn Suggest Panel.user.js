// ==UserScript==
// @name         Torn Suggest Panel
// @namespace    http://tampermonkey.net/
// @version      1.1.0
// @description  Left overlay for bazaar price suggestions and market data. Reads http://127.0.0.1:8787. Does not save prices in Torn.
// @author       tornsuggest
// @match        https://www.torn.com/*
// @grant        GM_xmlhttpRequest
// @grant        GM_addStyle
// @grant        GM_getValue
// @grant        GM_setValue
// @connect      127.0.0.1
// @connect      localhost
// ==/UserScript==

(function () {
  "use strict";

  const API_BASE = "http://127.0.0.1:8787";
  const STORAGE_OPEN = "torn_suggest_panel_open";
  const STORAGE_TAB = "torn_suggest_panel_tab";
  const RELOAD_MS = 30000;

  let latestData = null;
  let marketData = null;
  let panelEl = null;
  let statusEl = null;
  let bodyEl = null;
  let activeTab = "suggestions";
  let reloadTimer = null;

  GM_addStyle(`
    #tsp-toggle {
      position: fixed;
      left: 0;
      top: 40%;
      z-index: 100000;
      writing-mode: vertical-rl;
      transform: rotate(180deg);
      padding: 10px 6px;
      border: 1px solid #555;
      border-left: none;
      border-radius: 0 6px 6px 0;
      background: #1c1f24;
      color: #eee;
      cursor: pointer;
      font: 12px/1.2 system-ui, sans-serif;
      box-shadow: 2px 2px 8px rgba(0,0,0,.35);
    }
    body:not(.dark-mode) #tsp-toggle {
      background: #f3f3f3;
      color: #222;
      border-color: #ccc;
    }
    #tsp-panel {
      position: fixed;
      left: 0;
      top: 0;
      bottom: 0;
      width: 380px;
      z-index: 99999;
      display: flex;
      flex-direction: column;
      background: #15181d;
      color: #e8eaed;
      border-right: 1px solid #333;
      box-shadow: 4px 0 16px rgba(0,0,0,.4);
      font: 13px/1.4 system-ui, -apple-system, sans-serif;
      transform: translateX(-100%);
      transition: transform .18s ease;
    }
    #tsp-panel.tsp-open { transform: translateX(0); }
    body:not(.dark-mode) #tsp-panel {
      background: #fafafa;
      color: #1a1a1a;
      border-right-color: #ddd;
    }
    #tsp-header {
      padding: 12px 12px 8px;
      border-bottom: 1px solid #333;
      flex-shrink: 0;
    }
    body:not(.dark-mode) #tsp-header { border-bottom-color: #ddd; }
    #tsp-header h2 { margin: 0 0 8px; font-size: 15px; font-weight: 700; }
    #tsp-tabs { display: flex; gap: 4px; margin-bottom: 8px; }
    #tsp-tabs button {
      flex: 1;
      cursor: pointer;
      border: 1px solid #555;
      background: #222831;
      color: #bbb;
      border-radius: 4px;
      padding: 6px 8px;
      font-size: 12px;
    }
    #tsp-tabs button.tsp-tab-active {
      background: #2a3038;
      color: #eee;
      border-color: #888;
      font-weight: 650;
    }
    body:not(.dark-mode) #tsp-tabs button {
      background: #eee;
      color: #555;
      border-color: #ccc;
    }
    body:not(.dark-mode) #tsp-tabs button.tsp-tab-active {
      background: #fff;
      color: #111;
      border-color: #999;
    }
    #tsp-meta { font-size: 11px; opacity: .8; }
    #tsp-actions { margin-top: 8px; }
    #tsp-suggest-btn {
      cursor: pointer;
      border: 1px solid #555;
      background: #2a3038;
      color: #eee;
      border-radius: 4px;
      padding: 6px 10px;
      font-size: 12px;
    }
    #tsp-suggest-btn:disabled { opacity: .55; cursor: default; }
    body:not(.dark-mode) #tsp-suggest-btn {
      background: #fff;
      color: #222;
      border-color: #bbb;
    }
    #tsp-status {
      padding: 6px 12px;
      font-size: 11px;
      min-height: 1.2em;
      flex-shrink: 0;
    }
    #tsp-body { overflow: auto; padding: 8px 12px 24px; flex: 1; }
    .tsp-card {
      border: 1px solid #333;
      border-radius: 6px;
      padding: 8px 10px;
      margin-bottom: 8px;
      background: #1c2128;
    }
    body:not(.dark-mode) .tsp-card { background: #fff; border-color: #ddd; }
    .tsp-card-title { font-weight: 650; margin-bottom: 4px; }
    .tsp-card-cat { font-size: 10px; opacity: .65; font-weight: 500; margin-left: 6px; }
    .tsp-row { font-size: 12px; margin: 2px 0; }
    .tsp-reason { font-size: 11px; opacity: .85; margin-top: 4px; }
    .tsp-changed {
      outline: 2px solid #3ecf8e !important;
      outline-offset: 2px;
    }
    .tsp-already {
      outline: 2px solid #3d8bfd !important;
      outline-offset: 2px;
    }
    #tsp-bazaar-wrap {
      display: flex;
      align-items: center;
      gap: 8px;
      margin: 8px 0;
      flex-wrap: wrap;
    }
    #tsp-bazaar-btn {
      cursor: pointer;
      border: 1px solid #555;
      background: #2a3038;
      color: #eee;
      border-radius: 4px;
      padding: 6px 10px;
      font-size: 12px;
    }
    body:not(.dark-mode) #tsp-bazaar-btn {
      background: #fff;
      color: #222;
      border-color: #bbb;
    }
    #tsp-bazaar-status { font-size: 12px; opacity: .9; }
  `);

  function fmtMoney(n) {
    if (n == null || Number.isNaN(Number(n))) return "—";
    return "$" + Number(n).toLocaleString("en-US");
  }

  function fmtTime(iso) {
    if (!iso) return "—";
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return String(iso);
    return d.toLocaleString();
  }

  function fmtAge(iso) {
    if (!iso) return "";
    const sec = Math.max(0, Math.floor((Date.now() - new Date(iso).getTime()) / 1000));
    if (sec < 60) return sec + "s";
    if (sec < 3600) return Math.floor(sec / 60) + "m";
    if (sec < 86400) return Math.floor(sec / 3600) + "h";
    return Math.floor(sec / 86400) + "d";
  }

  function escapeHtml(s) {
    return String(s)
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;");
  }

  function setStatus(msg) {
    if (statusEl) statusEl.textContent = msg || "";
  }

  function gmRequest(method, path, timeoutMs) {
    return new Promise((resolve, reject) => {
      GM_xmlhttpRequest({
        method: method,
        url: API_BASE + path,
        timeout: timeoutMs || 15000,
        onload(res) { resolve(res); },
        onerror() { reject(new Error("daemon not reachable at " + API_BASE)); },
        ontimeout() { reject(new Error("request timed out")); },
      });
    });
  }

  function gmGet(path) {
    return gmRequest("GET", path, 15000);
  }

  async function enqueueSuggest() {
    const btn = panelEl && panelEl.querySelector("#tsp-suggest-btn");
    if (btn) btn.disabled = true;
    try {
      const res = await gmRequest("POST", "/suggest", 15000);
      if (res.status === 202) {
        setStatus("Suggest queued");
        return;
      }
      if (res.status === 409) {
        setStatus("Suggest already running");
        return;
      }
      throw new Error("suggest HTTP " + res.status);
    } catch (e) {
      setStatus(String(e.message || e));
    } finally {
      if (btn) btn.disabled = false;
    }
  }

  function getTab() {
    const t = GM_getValue(STORAGE_TAB, "suggestions");
    return t === "market" ? "market" : "suggestions";
  }

  function renderActiveTab() {
    if (activeTab === "market") renderMarket(marketData);
    else renderSuggestions(latestData);
  }

  function renderSuggestions(data) {
    if (!bodyEl) return;
    const meta = panelEl && panelEl.querySelector("#tsp-meta");
    if (!data) {
      bodyEl.innerHTML = "<p>No suggestions yet.</p>";
      if (meta) meta.textContent = "";
      return;
    }
    if (meta) {
      meta.innerHTML =
        "Received: " + escapeHtml(fmtTime(data.received_at)) + "<br>" +
        "Context as of: " + escapeHtml(fmtTime(data.context_as_of)) + "<br>" +
        "Model: " + escapeHtml(data.model || "—");
    }
    const rows = data.suggestions || [];
    let html = "";
    if (!rows.length) html = "<p>No suggestions yet.</p>";
    for (const s of rows) {
      const name = escapeHtml(s.item_name || "#" + s.item_id);
      let body = "";
      if (s.kind === "omitted") {
        body = '<div class="tsp-row">omitted</div>';
      } else if (s.kind === "unchanged") {
        body = '<div class="tsp-row">' + fmtMoney(s.new_price != null ? s.new_price : s.previous_price) + "</div>";
      } else {
        body =
          '<div class="tsp-row">' + fmtMoney(s.previous_price) + " → " + fmtMoney(s.new_price) + "</div>";
      }
      html +=
        '<div class="tsp-card"><div class="tsp-card-title">' + name + "</div>" +
        body +
        '<div class="tsp-reason">' + escapeHtml(s.reason || "") + "</div></div>";
    }
    bodyEl.innerHTML = html;
  }

  function sourceLines(title, price, qty, fetchedAt, sourceAt) {
    if (!fetchedAt) {
      return '<div class="tsp-row">' + title + ": no successful response</div>";
    }
    const priceLine = price == null ? "—" : fmtMoney(price) + " × " + (qty == null ? "—" : qty);
    const source = sourceAt
      ? fmtTime(sourceAt) + " (" + fmtAge(sourceAt) + " old)"
      : "—";
    return (
      '<div class="tsp-row">' + title + ": " + priceLine + "</div>" +
      '<div class="tsp-row">Fetched ' + escapeHtml(fmtTime(fetchedAt)) + " (" + fmtAge(fetchedAt) + " ago)</div>" +
      '<div class="tsp-row">Source ' + escapeHtml(source) + "</div>"
    );
  }

  function renderMarket(data) {
    if (!bodyEl) return;
    const meta = panelEl && panelEl.querySelector("#tsp-meta");
    if (!data) {
      bodyEl.innerHTML = "<p>No market data yet.</p>";
      if (meta) meta.textContent = "";
      return;
    }
    if (meta) meta.textContent = "As of " + fmtTime(data.as_of);
    const items = data.items || [];
    let html = "";
    if (!items.length) html = "<p>No tracked items.</p>";
    for (const it of items) {
      html +=
        '<div class="tsp-card"><div class="tsp-card-title">' +
        escapeHtml(it.name || "#" + it.item_id) +
        '<span class="tsp-card-cat">' + escapeHtml(it.category || "") + "</span></div>" +
        sourceLines("Weav3r", it.bazaar_best_ask, it.bazaar_best_qty, it.weav3r_fetched_at, it.weav3r_source_at) +
        (it.bazaar_median != null ? '<div class="tsp-row">Median ' + fmtMoney(it.bazaar_median) + "</div>" : "") +
        sourceLines("Torn", it.market_best_ask, it.market_best_qty, it.torn_fetched_at, it.torn_source_at) +
        "</div>";
    }
    bodyEl.innerHTML = html;
  }

  async function reloadBoth() {
    const [sug, mkt] = await Promise.allSettled([gmGet("/gemini_response.json"), gmGet("/market.json")]);
    if (sug.status === "fulfilled") {
      if (sug.value.status === 404) {
        latestData = null;
      } else if (sug.value.status >= 200 && sug.value.status < 300) {
        latestData = JSON.parse(sug.value.responseText);
      } else {
        throw new Error("suggestions HTTP " + sug.value.status);
      }
    }
    if (mkt.status === "fulfilled") {
      if (mkt.value.status >= 200 && mkt.value.status < 300) {
        marketData = JSON.parse(mkt.value.responseText);
      } else {
        throw new Error("market HTTP " + mkt.value.status);
      }
    }
    renderActiveTab();
    if (sug.status === "rejected" || mkt.status === "rejected") {
      const err = (sug.status === "rejected" && sug.reason) || (mkt.status === "rejected" && mkt.reason);
      setStatus(String(err && err.message ? err.message : err));
      return;
    }
    const n = latestData && latestData.suggestions ? latestData.suggestions.length : 0;
    setStatus(n + " suggestions · " + ((marketData && marketData.items) || []).length + " market items");
  }

  function startReload() {
    stopReload();
    reloadBoth().catch((e) => setStatus(String(e.message || e)));
    reloadTimer = setInterval(() => {
      reloadBoth().catch((e) => setStatus(String(e.message || e)));
    }, RELOAD_MS);
  }

  function stopReload() {
    if (reloadTimer) clearInterval(reloadTimer);
    reloadTimer = null;
  }

  function setOpen(open) {
    GM_setValue(STORAGE_OPEN, !!open);
    if (panelEl) panelEl.classList.toggle("tsp-open", !!open);
    if (open) startReload();
    else stopReload();
  }

  function setTab(tab) {
    activeTab = tab === "market" ? "market" : "suggestions";
    GM_setValue(STORAGE_TAB, activeTab);
    if (!panelEl) return;
    panelEl.querySelectorAll("#tsp-tabs button").forEach((btn) => {
      btn.classList.toggle("tsp-tab-active", btn.dataset.tab === activeTab);
    });
    renderActiveTab();
  }

  function ensurePanel() {
    if (document.getElementById("tsp-panel")) return;
    const toggle = document.createElement("button");
    toggle.id = "tsp-toggle";
    toggle.type = "button";
    toggle.textContent = "Suggest";
    toggle.addEventListener("click", () => {
      setOpen(!panelEl.classList.contains("tsp-open"));
    });
    document.documentElement.appendChild(toggle);

    panelEl = document.createElement("div");
    panelEl.id = "tsp-panel";
    panelEl.innerHTML = `
      <div id="tsp-header">
        <h2>Torn Suggest</h2>
        <div id="tsp-tabs">
          <button type="button" data-tab="suggestions">Suggestions</button>
          <button type="button" data-tab="market">Market data</button>
        </div>
        <div id="tsp-meta"></div>
        <div id="tsp-actions">
          <button type="button" id="tsp-suggest-btn">Suggest</button>
        </div>
      </div>
      <div id="tsp-status"></div>
      <div id="tsp-body"></div>
    `;
    document.documentElement.appendChild(panelEl);
    statusEl = panelEl.querySelector("#tsp-status");
    bodyEl = panelEl.querySelector("#tsp-body");
    panelEl.querySelector("#tsp-suggest-btn").addEventListener("click", () => {
      enqueueSuggest();
    });
    panelEl.querySelectorAll("#tsp-tabs button").forEach((btn) => {
      btn.addEventListener("click", () => setTab(btn.dataset.tab));
    });
    activeTab = getTab();
    setTab(activeTab);
    if (GM_getValue(STORAGE_OPEN, false)) setOpen(true);
  }

  function onManagePage() {
    return location.pathname.includes("bazaar.php") && location.hash.startsWith("#/manage");
  }

  function setNativeInputValue(input, value) {
    const str = String(value);
    const desc = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, "value");
    if (desc && desc.set) desc.set.call(input, str);
    else input.value = str;
    input.dispatchEvent(new Event("input", { bubbles: true }));
    input.dispatchEvent(new Event("change", { bubbles: true }));
    input.dispatchEvent(new Event("keyup", { bubbles: true }));
  }

  function parsePrice(raw) {
    if (raw == null) return null;
    const n = Number(String(raw).replace(/,/g, "").replace(/[^\d.]/g, ""));
    return Number.isFinite(n) ? n : null;
  }

  function findItemId(row) {
    const img = row.querySelector('img[src*="/images/items/"]');
    if (img && img.src) {
      const m = img.src.match(/\/images\/items\/(\d+)\//i);
      if (m) return Number(m[1]);
    }
    return null;
  }

  function findItemName(row) {
    const el =
      row.querySelector(".name-wrap span.t-overflow") ||
      row.querySelector('[class*="name___"]') ||
      row.querySelector(".name");
    return (el && el.textContent.trim()) || "";
  }

  function findPriceInput(row) {
    return (
      row.querySelector('[class*="price___"] .input-money-group input.input-money') ||
      row.querySelector(".price input") ||
      row.querySelector("input.input-money")
    );
  }

  async function ensureRowsLoaded() {
    const root = document.getElementById("bazaarRoot") || document.body;
    const step = Math.max(300, Math.floor(window.innerHeight * 0.7));
    let lastCount = -1;
    for (let i = 0; i < 25; i++) {
      const rows = root.querySelectorAll('[class*="item___"]');
      if (rows.length === lastCount && i > 3) break;
      lastCount = rows.length;
      root.scrollTop += step;
      window.scrollBy(0, step);
      await new Promise((r) => setTimeout(r, 120));
    }
    root.scrollTop = 0;
    window.scrollTo(0, 0);
    await new Promise((r) => setTimeout(r, 150));
  }

  async function applySuggestedPrices() {
    const status = document.getElementById("tsp-bazaar-status");
    const setMsg = (m) => { if (status) status.textContent = m; };
    try {
      if (!latestData) {
        const res = await gmGet("/gemini_response.json");
        if (res.status === 404) {
          setMsg("No suggestions loaded");
          return;
        }
        if (res.status < 200 || res.status >= 300) throw new Error("HTTP " + res.status);
        latestData = JSON.parse(res.responseText);
      }
    } catch (e) {
      setMsg(String(e.message || e));
      return;
    }
    if (!latestData) {
      setMsg("No suggestions loaded");
      return;
    }

    const byId = new Map();
    const byName = new Map();
    for (const s of latestData.suggestions || []) {
      if (s.kind === "omitted" || s.new_price == null) continue;
      byId.set(Number(s.item_id), Number(s.new_price));
      if (s.item_name) byName.set(String(s.item_name).trim().toLowerCase(), Number(s.new_price));
    }
    if (!byId.size) {
      setMsg("No suggested prices");
      return;
    }

    setMsg("Scanning manage rows…");
    document.querySelectorAll(".tsp-changed, .tsp-already").forEach((el) => {
      el.classList.remove("tsp-changed", "tsp-already");
    });
    await ensureRowsLoaded();

    const root = document.getElementById("bazaarRoot") || document.body;
    const rows = Array.from(root.querySelectorAll('[class*="item___"]'));
    let filled = 0;
    let already = 0;
    const matchedIds = new Set();

    for (const row of rows) {
      let id = findItemId(row);
      let price = id != null ? byId.get(id) : undefined;
      if (price == null) {
        const name = findItemName(row).toLowerCase();
        if (name && byName.has(name)) {
          price = byName.get(name);
          for (const s of latestData.suggestions || []) {
            if (s.item_name && s.item_name.trim().toLowerCase() === name && s.new_price != null) {
              id = s.item_id;
              break;
            }
          }
        }
      }
      if (price == null) continue;
      const input = findPriceInput(row);
      if (!input) continue;
      const current = parsePrice(input.value);
      if (current != null && current === price) {
        row.classList.add("tsp-already");
        already++;
        if (id != null) matchedIds.add(Number(id));
        continue;
      }
      setNativeInputValue(input, price);
      row.classList.add("tsp-changed");
      filled++;
      if (id != null) matchedIds.add(Number(id));
    }

    let missing = 0;
    for (const id of byId.keys()) {
      if (!matchedIds.has(id)) missing++;
    }
    setMsg(filled + " filled, " + already + " already matched, " + missing + " suggestions with no matching row");
  }

  function ensureBazaarButton() {
    if (!onManagePage()) {
      const wrap = document.getElementById("tsp-bazaar-wrap");
      if (wrap) wrap.remove();
      return;
    }
    if (document.getElementById("tsp-bazaar-wrap")) return;
    const wrap = document.createElement("div");
    wrap.id = "tsp-bazaar-wrap";
    const btn = document.createElement("button");
    btn.id = "tsp-bazaar-btn";
    btn.type = "button";
    btn.textContent = "Set suggested prices";
    btn.addEventListener("click", () => applySuggestedPrices());
    const st = document.createElement("span");
    st.id = "tsp-bazaar-status";
    wrap.appendChild(btn);
    wrap.appendChild(st);
    const root = document.getElementById("bazaarRoot");
    if (root && root.parentElement) root.parentElement.insertBefore(wrap, root);
    else document.body.prepend(wrap);
  }

  function boot() {
    ensurePanel();
    ensureBazaarButton();
  }

  boot();
  window.addEventListener("hashchange", () => ensureBazaarButton());
  new MutationObserver(() => ensureBazaarButton()).observe(document.documentElement, {
    childList: true,
    subtree: true,
  });
})();
