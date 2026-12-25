const $ = (s, el = document) => el.querySelector(s);
const root = $("#root");

const THEME_KEY = "pp-theme";
function currentTheme() { return localStorage.getItem(THEME_KEY) === "dark" ? "dark" : "light"; }
function applyTheme(theme) {
  const t = theme === "dark" ? "dark" : "light";
  document.documentElement.dataset.theme = t;
  document.documentElement.style.colorScheme = t;
  const meta = document.querySelector('meta[name="color-scheme"]');
  if (meta) meta.content = t;
  localStorage.setItem(THEME_KEY, t);
  document.querySelectorAll("[data-theme-toggle]").forEach((b) => {
    b.innerHTML = t === 'dark' ? `<svg xmlns='http://www.w3.org/2000/svg' width='20' height='20' viewBox='0 0 24 24' fill='none' stroke='currentColor' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'><circle cx='12' cy='12' r='5'/><path d='M12 1v2M12 21v2M4.22 4.22l1.42 1.42M18.36 18.36l1.42 1.42M1 12h2M21 12h2M4.22 19.78l1.42-1.42M18.36 5.64l1.42-1.42'/></svg>` : `<svg xmlns='http://www.w3.org/2000/svg' width='20' height='20' viewBox='0 0 24 24' fill='none' stroke='currentColor' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'><path d='M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z'></path></svg>`;
    b.setAttribute("aria-label", t === "dark" ? "切换到浅色" : "切换到深色");
  });
  if (typeof window.__airRedrawCharts === "function") {
    try { window.__airRedrawCharts(); } catch {}
  }
}
function toggleTheme() { applyTheme(currentTheme() === "dark" ? "light" : "dark"); }
function themeBtn() { return `<button type="button" class="btn btn-ghost btn-sm" data-theme-toggle></button>`; }
document.addEventListener("click", (e) => { if (e.target.closest("[data-theme-toggle]")) toggleTheme(); });
applyTheme(currentTheme());


function updateAppTitle(title) {
  const displayTitle = title || "PandaSpool";
  document.title = displayTitle;
  const brandEl = document.getElementById("brand");
  if (brandEl) brandEl.innerText = displayTitle;
}
async function api(path, opts = {}) {
  const res = await fetch(path, {
    credentials: "include",
    headers: { "Content-Type": "application/json", ...(opts.headers || {}) },
    ...opts,
    body: opts.body && typeof opts.body !== "string" ? JSON.stringify(opts.body) : opts.body,
  });
  const txt = await res.text();
  let data = {};
  try { data = txt ? JSON.parse(txt) : {}; } catch { data = { error: txt }; }
  if (!res.ok) throw new Error(data.error || txt || res.statusText);
  return data;
}

function h(html) { const t = document.createElement("template"); t.innerHTML = html.trim(); return t.content; }
function val(form, name) { return form.elements[name]?.value ?? ""; }
function route() { return location.hash.replace(/^#/, "") || "/"; }
function esc(s) { return String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c])); }

function toastHost() {
  let host = $("#pp-toast");
  if (host) return host;
  host = document.createElement("div");
  host.id = "pp-toast";
  host.className = "pp-toast-host";
  host.setAttribute("aria-live", "polite");
  host.setAttribute("aria-relevant", "additions");
  document.body.appendChild(host);
  return host;
}

function toast(text, kind = "info", opts = {}) {
  const host = toastHost();
  if (opts.id) host.querySelector(`[data-toast="${opts.id}"]`)?.remove();
  while (host.children.length >= 3) host.firstElementChild.remove();
  const el = document.createElement("div");
  const cls = { error: "alert-error", success: "alert-success", warning: "alert-warning", info: "alert-info" }[kind] || "alert-info";
  el.className = `alert ${cls} shadow-lg pp-toast`;
  if (opts.id) el.dataset.toast = opts.id;
  if (kind === "error") el.setAttribute("role", "alert");
  const spin = opts.sticky ? `<span class="loading loading-spinner loading-xs"></span>` : "";
  el.innerHTML = `${spin}<span>${esc(String(text ?? ""))}</span><button type="button" class="btn btn-ghost btn-xs btn-circle" aria-label="关闭">×</button>`;
  el.querySelector("button").onclick = () => el.remove();
  host.appendChild(el);
  if (!opts.sticky && kind !== "error") {
    setTimeout(() => { if (el.isConnected) el.remove(); }, kind === "success" ? 3200 : 4500);
  }
  return el;
}

document.addEventListener("keydown", (e) => {
  if (e.key !== "Escape") return;
  const host = $("#pp-toast");
  const last = host?.lastElementChild;
  if (last) last.remove();
});

async function busy(btn, fn, id) {
  if (btn?.dataset.busy) return;
  const html = btn ? btn.innerHTML : "";
  if (btn) {
    btn.dataset.busy = "1";
    btn.classList.add("btn-disabled");
    btn.setAttribute("aria-busy", "true");
    btn.innerHTML = `<span class="loading loading-spinner loading-xs"></span> ${esc(btn.textContent.trim())}`;
  }
  try {
    await fn();
  } catch (ex) {
    toast(ex.message || String(ex), "error", { id });
  } finally {
    if (btn) {
      delete btn.dataset.busy;
      btn.classList.remove("btn-disabled");
      btn.removeAttribute("aria-busy");
      btn.innerHTML = html;
    }
  }
}

function pageError(ex) {
  const msg = ex?.message || String(ex);
  toast(msg, "error");
  if ($("#page")) $("#page").innerHTML = card(`<p class="text-error">${esc(msg)}</p>`);
}

function pageLoading(text) {
  if ($("#page")) $("#page").innerHTML = card(`<p class="muted"><span class="loading loading-spinner loading-sm"></span> ${esc(text || "加载中…")}</p>`);
}

function describeStatus(st) {
  if (st == null) return { t: "完成", k: "success" };
  if (typeof st === "string") return { t: st, k: "info" };
  if (st.error) return { t: String(st.error), k: "error" };
  if (st.hint) return { t: String(st.hint), k: "success" };
  if (st.connected) return { t: "拓竹 MQTT 已连接", k: "success" };
  if (st.need_code) return { t: "需要验证码，先点发送", k: "warning" };
  if (st.ok && st.token_len) return { t: `萤石可用（token ${st.token_len}）`, k: "success" };
  if (st.ok && Array.isArray(st.devices)) return { t: `已登录，拉到 ${st.devices.length} 台设备`, k: "success" };
  if (st.ok) return { t: "完成", k: "success" };
  if (st.has_token) return { t: "已有 token，MQTT 尚未连上", k: "warning" };
  return { t: "未连接", k: "warning" };
}

function field(label, control) {
  return `<label class="form-control w-full">
    <div class="label py-1"><span class="label-text">${esc(label)}</span></div>
    ${control}
  </label>`;
}
function inputEl(id, extra = "") {
  return `<input id="${id}" class="input input-bordered w-full" ${extra}>`;
}
function selectEl(id, options, extra = "") {
  return `<select id="${id}" class="select select-bordered w-full" ${extra}>${options}</select>`;
}
function textareaEl(id, value = "", extra = "") {
  return `<textarea id="${id}" class="textarea textarea-bordered w-full" ${extra}>${esc(value)}</textarea>`;
}
function card(inner, extraCls = "") {
  return `<section class="card bg-base-100 shadow-sm border border-base-300 masonry-item ${extraCls}">${inner.includes("card-body") ? inner : `<div class="card-body p-4 sm:p-6">${inner}</div>`}</section>`;
}
async function boot() {
  const b = await api("/api/bootstrap");
  if (b.needs_setup) return renderSetup();
  try {
    const me = await api("/api/me");
    renderApp(me);
  } catch {
    renderLogin();
  }
}

function renderSetup() {
  root.innerHTML = "";
  root.append(h(`<div class="auth min-h-screen bg-base-200"><div class="auth-tools">${themeBtn()}</div>
    ${card(`
      <h1 class="card-title">初始化这台 PandaSpool</h1>
      <p class="muted">用户名密码只存在本机数据目录，之后在设置页改。拷给第二个人也是先走这一步。</p>
      <form id="f" class="flex flex-col gap-2">
        ${field("站点名称", `<input name="title" class="input input-bordered w-full" value="PandaSpool">`)}
        ${field("管理员", `<input name="username" class="input input-bordered w-full" value="admin">`)}
        ${field("密码（≥6 位）", `<input name="password" type="password" class="input input-bordered w-full">`)}
        <p class="text-error" id="err"></p>
        <div class="card-actions"><button class="btn btn-primary" type="submit">开始使用</button></div>
      </form>
    `)}
  </div>`));
  $("#f").onsubmit = async (e) => {
    e.preventDefault();
    try {
      await api("/api/setup", { method: "POST", body: { title: val($("#f"), "title"), username: val($("#f"), "username"), password: val($("#f"), "password") } });
      location.reload();
    } catch (ex) { $("#err").textContent = ex.message; }
  };
  applyTheme(currentTheme());
}

function renderLogin() {
  root.innerHTML = "";
  root.append(h(`<div class="auth min-h-screen bg-base-200"><div class="auth-tools">${themeBtn()}</div>
    ${card(`
      <div class="auth-brand">P</div>
      <h1 class="card-title justify-center">PandaSpool</h1>
      <p class="text-center muted text-sm mb-2 -mt-1">自托管拓竹打印中控</p>
      <form id="f" class="flex flex-col gap-2">
        ${field("用户名", `<input name="username" class="input input-bordered w-full" autocomplete="username">`)}
        ${field("密码", `<input name="password" type="password" class="input input-bordered w-full" autocomplete="current-password">`)}
        <p class="text-error" id="err"></p>
        <div class="card-actions"><button class="btn btn-primary w-full" type="submit">进入</button></div>
      </form>
    `)}
  </div>`));
  $("#f").onsubmit = async (e) => {
    e.preventDefault();
    try {
      await api("/api/login", { method: "POST", body: { username: val($("#f"), "username"), password: val($("#f"), "password") } });
      boot();
    } catch (ex) { $("#err").textContent = ex.message; }
  };
  applyTheme(currentTheme());
}

function ppIcon(name, cls = "pp-icon", size) {
  const icons = {
    home: `<path d="m3 9 9-7 9 7v11a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/><polyline points="9 22 9 12 15 12 15 22"/>`,
    printer: `<polyline points="6 9 6 2 18 2 18 9"/><path d="M6 18H4a2 2 0 0 1-2-2v-5a2 2 0 0 1 2-2h16a2 2 0 0 1 2 2v5a2 2 0 0 1-2 2h-2"/><rect width="12" height="8" x="6" y="14"/>`,
    spool: `<circle cx="12" cy="12" r="10"/><circle cx="12" cy="12" r="3"/><path d="M12 2a10 10 0 0 1 10 10"/>`,
    flask: `<path d="M10 2v7.31M14 2v7.31m4.44 10.35A2 2 0 0 1 16.66 22H7.34a2 2 0 0 1-1.78-2.34L8 10h8l2.44 9.66zM8.5 15h7"/>`,
    matrix: `<rect width="7" height="7" x="3" y="3" rx="1"/><rect width="7" height="7" x="14" y="3" rx="1"/><rect width="7" height="7" x="14" y="14" rx="1"/><rect width="7" height="7" x="3" y="14" rx="1"/>`,
    flame: `<path d="M8.5 14.5A2.5 2.5 0 0 0 11 12c0-1.38-.5-2-1-3-1.072-2.143-.224-4.054 2-6 .5 2.5 2 4.9 4 6.5 2 1.6 3 3.5 3 5.5a7 7 0 1 1-14 0c0-1.153.433-2.294 1-3a2.5 2.5 0 0 0 2.5 2.5z"/>`,
    leaf: `<path d="M11 20A7 7 0 0 1 9.8 6.1C15.5 5 17 4.48 19 2c1 2 2 4.18 2 8 0 5.5-4.78 10-10 10Z"/><path d="M2 21c0-3 1.85-5.36 5.08-6C9.5 14.52 12 13 13 12"/>`,
    wind: `<path d="M17.7 7.7a2.5 2.5 0 1 1 1.8 4.3H2"/><path d="M9.6 4.6A2 2 0 1 1 11 8H2"/><path d="M12.6 19.4A2 2 0 1 0 14 16H2"/>`,
    cog: `<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 0 1 0 2.83 2 2 0 0 1-2.83 0l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-2 2 2 2 0 0 1-2-2v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 0 1-2.83 0 2 2 0 0 1 0-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1-2-2 2 2 0 0 1 2-2h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 0 1 0-2.83 2 2 0 0 1 2.83 0l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 2-2 2 2 0 0 1 2 2v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 0 1 2.83 0 2 2 0 0 1 0 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 2 2 2 2 0 0 1-2 2h-.09a1.65 1.65 0 0 0-1.51 1z"/>`,
    exit: `<path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/><polyline points="16 17 21 12 16 7"/><line x1="21" x2="9" y1="12" y2="12"/>`
  };
  const body = icons[name];
  if (!body) return "";
  let s = parseInt(size, 10);
  if (!s) {
    if (cls.includes("w-6") || cls.includes("h-6") || cls.includes("pp-icon-title")) s = 24;
    else if (cls.includes("w-5") || cls.includes("h-5") || cls.includes("pp-icon-card")) s = 20;
    else if (cls.includes("w-3.5") || cls.includes("h-3.5") || cls.includes("pp-icon-xs")) s = 14;
    else if (cls.includes("w-4") || cls.includes("h-4") || cls.includes("pp-icon-sm")) s = 16;
    else s = 18;
  }
  return `<svg class="pp-icon ${cls}" width="${s}" height="${s}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" style="width:${s}px;height:${s}px;max-width:${s}px;max-height:${s}px;flex-shrink:0;display:inline-block;vertical-align:middle;">${body}</svg>`;
}

function renderApp(me) {
  root.innerHTML = "";
  root.append(h(`<div class="shell bg-base-200 min-h-screen flex flex-col">
    <header class="topbar">
      <div class="topbar-inner">
        <!-- Mobile Nav Toggle -->
        <div class="dropdown nav-mobile">
          <div tabindex="0" role="button" class="btn btn-ghost btn-sm p-1" aria-label="打开导航菜单">
            <svg xmlns="http://www.w3.org/2000/svg" class="h-5 w-5" fill="none" viewBox="0 0 24 24" stroke="currentColor"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M4 6h16M4 12h8m-8 6h16" /></svg>
          </div>
          <ul tabindex="0" class="menu menu-sm dropdown-content mt-3 z-[50] p-2 shadow-xl bg-base-100 rounded-2xl w-56 border border-base-300 whitespace-nowrap">
            <li><a href="#/machine" data-p="/machine" class="whitespace-nowrap">${ppIcon("printer")}<span>机台</span></a></li>
            <li><a href="#/air" data-p="/air" class="whitespace-nowrap">${ppIcon("leaf")}<span>空气</span></a></li>
            <li><a href="#/settings" data-p="/settings" class="whitespace-nowrap">${ppIcon("cog")}<span>设置</span></a></li>
          </ul>
        </div>
        
        <!-- Brand -->
        <div class="flex items-center gap-2.5 px-1 py-0.5 cursor-pointer select-none shrink-0" id="brand-wrap" onclick="location.hash='#/machine'">
          <div class="w-8 h-8 rounded-xl bg-primary/15 text-primary flex items-center justify-center font-black text-base shadow-sm border border-primary/20">
            🐼
          </div>
          <div class="flex flex-col">
            <span class="text-base font-bold tracking-tight text-base-content leading-none" id="brand">${esc(me.title || "PandaSpool")}</span>
            <span class="text-[9px] font-bold text-primary uppercase tracking-wider mt-0.5">Control Hub</span>
          </div>
        </div>
        
        <!-- Desktop Pill Nav：机台 / 空气 / 设置 三块 -->
        <nav class="nav-desktop items-center gap-1 bg-base-100/70 p-1 rounded-full border border-base-content/5 shadow-inner">
          <a href="#/machine" data-p="/machine" data-group="machine" class="nav-pill">${ppIcon("printer")}<span>机台</span></a>
          <a href="#/air" data-p="/air" data-group="air" class="nav-pill">${ppIcon("leaf")}<span>空气</span></a>
          <a href="#/settings" data-p="/settings" data-group="settings" class="nav-pill">${ppIcon("cog")}<span>设置</span></a>
        </nav>
        
        <div class="grow"></div>
        
        <!-- Right User / Theme Area -->
        <div class="flex items-center gap-2 shrink-0">
          ${themeBtn()}
          <button class="btn btn-ghost btn-sm text-xs opacity-75 hover:opacity-100 gap-1" id="out" title="退出系统">
            ${ppIcon("exit")}<span>退出</span>
          </button>
        </div>
      </div>
    </header>

    <main class="page flex-1 w-full" id="page"></main>
  </div>`));
  $("#out").onclick = async () => {
    stopMachineLive();
    stopAirLive();
    stopSettingsLive();
    window.__lastRoute = null;
    await api("/api/logout", { method: "POST", body: {} });
    boot();
  };
  const mobileNav = $(".nav-mobile");
  if (mobileNav) {
    mobileNav.addEventListener("click", (e) => {
      const link = e.target.closest("a");
      if (!link) return;
      link.blur();
      mobileNav.querySelector(".dropdown-content")?.blur();
      document.activeElement?.blur();
      requestAnimationFrame(() => {
        const focused = mobileNav.querySelector(":focus");
        if (focused && typeof focused.blur === "function") focused.blur();
      });
    });
  }
  window.onhashchange = () => paint(me);
  applyTheme(currentTheme());
  paint(me);
}

function stopMachineLive() {
  if (window.__machTimer) {
    clearInterval(window.__machTimer);
    window.__machTimer = null;
  }
  if (window.__pomoTimer) {
    clearInterval(window.__pomoTimer);
    window.__pomoTimer = null;
  }
  if (window.__pomoRefetchTimer) {
    clearTimeout(window.__pomoRefetchTimer);
    window.__pomoRefetchTimer = null;
  }
  window.__pomoRefetching = false;
  if (window.__a1camTimer) {
    clearInterval(window.__a1camTimer);
    window.__a1camTimer = null;
  }
  window.__a1camPlaying = false;
  const a1Img = document.getElementById("a1cam");
  if (a1Img && a1Img.__lastURL) {
    try { URL.revokeObjectURL(a1Img.__lastURL); } catch {}
    a1Img.__lastURL = null;
  }
  if (Array.isArray(window.__ezSizeTimers)) {
    window.__ezSizeTimers.forEach((t) => clearTimeout(t));
    window.__ezSizeTimers = [];
  }
  if (window.__ez) {
    try { window.__ez.stop?.(); } catch { /* kit 版本不一 */ }
    try { window.__ez.destroy?.(); } catch { /* ignore */ }
    window.__ez = null;
  }
}

function stopSettingsLive() {
  if (window.__ewStatTimer) {
    clearInterval(window.__ewStatTimer);
    window.__ewStatTimer = null;
  }
  if (window.__ewRefreshTimeout) {
    clearTimeout(window.__ewRefreshTimeout);
    window.__ewRefreshTimeout = null;
  }
  document.querySelectorAll("#page dialog[open]").forEach((dlg) => {
    try { dlg.close(); } catch {}
  });
}

function airAgeText(ts, refNowSec) {
  let n = Number(ts);
  if (!n) return "";
  if (n > 1e12) n = Math.round(n / 1000);
  const now = Number(refNowSec) > 0 ? Math.round(Number(refNowSec)) : Math.round(Date.now() / 1000);
  const age = now - n;
  if (age < 0) return "刚刚";
  if (age < 90) return "刚刚";
  if (age < 3600) return `${Math.round(age / 60)} 分钟前`;
  if (age < 86400) return `${Math.round(age / 3600)} 小时前`;
  return `${Math.round(age / 86400)} 天前`;
}

const AIR_FRESH_SECONDS = 5 * 60; // 与后端 AirFreshThresholdSec 对齐：5 分钟无上报即离线

function getProbeFreshness(ts, opts = {}) {
  let n = Number(ts);
  if (!n) {
    return { isOnline: false, isLive: false, label: "探头离线", badgeCls: "badge-ghost", textCls: "text-base-content/50", ageSec: null, ageText: "无采样记录" };
  }
  if (n > 1e12) n = Math.round(n / 1000);
  const now = Number(opts.serverNow) > 0 ? Math.floor(Number(opts.serverNow)) : Math.floor(Date.now() / 1000);
  const ageSec = opts.ageSec != null && !Number.isNaN(Number(opts.ageSec)) ? Math.max(0, Math.floor(Number(opts.ageSec))) : Math.max(0, now - n);
  const ageText = airAgeText(n, now) || "刚刚";

  const isOnline = typeof opts.online === "boolean"
    ? opts.online
    : (typeof opts.isStale === "boolean" ? !opts.isStale : ageSec <= AIR_FRESH_SECONDS);

  if (isOnline) {
    const isLive = ageSec < 90;
    const label = isLive ? "探头在线" : `探头在线 · ${Math.max(1, Math.floor(ageSec / 60))} 分钟前`;
    return { isOnline: true, isLive, label, badgeCls: "badge-success", textCls: "text-success", ageSec, ageText };
  }
  return { isOnline: false, isLive: false, label: "探头离线 · 超过 5 分钟未更新", badgeCls: "badge-warning", textCls: "text-warning", ageSec, ageText };
}

function navGroup(p) {
  if (p === "/air") return "air";
  if (p === "/settings") return "settings";
  return "machine"; // 默认落在机台
}

function paint(me) {
  let p = route();
  if (p !== "/machine" && p !== "/air" && p !== "/settings") {
    history.replaceState(null, "", "#/machine");
    p = "/machine";
  }
  const navFocused = document.querySelector(".nav-mobile :focus");
  if (navFocused && typeof navFocused.blur === "function") navFocused.blur();

  if (window.__lastRoute !== p) {
    window.__lastRoute = p;
    window.scrollTo(0, 0);
  }

  const group = navGroup(p);
  document.querySelectorAll(".nav-desktop a").forEach((a) => {
    const on = a.dataset.group === group;
    a.classList.toggle("active", on);
  });
  document.querySelectorAll(".nav-mobile a").forEach((a) => {
    const on = p === a.dataset.p;
    a.classList.toggle("active", on);
    a.classList.toggle("menu-active", on);
  });

  $("#page")?.classList.remove("page-wide");
  if (p !== "/machine") stopMachineLive();
  if (p !== "/air") stopAirLive();
  if (p !== "/settings") stopSettingsLive();

  const gen = (window.__routeGen = (window.__routeGen || 0) + 1);
  const run = () => {
    if (p === "/machine") return viewMachine(gen);
    if (p === "/air") return viewAir(gen);
    if (p === "/settings") return viewSettings(me, gen);
    return viewMachine(gen);
  };
  Promise.resolve(run()).catch(pageError);
}

function gcodeLabel(s) {
  const k = String(s || "").toUpperCase();
  const map = {
    RUNNING: "打印中", PRINTING: "打印中", PAUSE: "已暂停", PAUSED: "已暂停",
    SLICING: "切片中", PREPARE: "准备中", PREPARING: "准备中",
    FINISH: "已完成", FINISHED: "已完成", FAILED: "已失败", IDLE: "空闲",
  };
  return map[k] || (k || "空闲");
}
function isIdleGcode(s) {
  return ["IDLE", "FINISH", "FINISHED", "FAILED"].includes(String(s || "").toUpperCase());
}
function fmtTemp1(t) {
  const n = Number(t);
  if (t == null || Number.isNaN(n)) return "—";
  return String(Math.round(n * 10) / 10);
}
// 床温冷却判定（>38℃ 视为仍在降温）：首页与机台页共用，避免文案口径不一致
function bedCooling(t) {
  const n = Number(t);
  return !isNaN(n) && n > 38;
}
function bedStateText(t) {
  return bedCooling(t) ? `热床降温中 (${fmtTemp1(t)}°C) · 待降温后再取件` : `${fmtTemp1(t)}°C · 已安全降温`;
}
function fmtLocalMinute(iso) {
  if (!iso) return "";
  const d = new Date(iso);
  if (isNaN(d)) return String(iso).replace("T", " ").slice(0, 16);
  const p = (n) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`;
}
// 萤石竖屏机（源 1080×1920）：按裁剪百分比算出裁剪后显示比例，占位黑框与播放框共用
function ezvizDisplayAspect(ez) {
  const cropVals = (String(ez?.crop || "0,0,0,0")).split(",").map((x) => Number(x) || 0);
  const cl = (v) => Math.max(0, Math.min(99, v || 0));
  const fW = Math.max(0.05, 1 - (cl(cropVals[2]) + cl(cropVals[3])) / 100);
  const fH = Math.max(0.05, 1 - (cl(cropVals[0]) + cl(cropVals[1])) / 100);
  return (9 / 16) * (fW / fH);
}
function dedupeName(n) {
  const p = String(n || "").trim().split(/\s+/).filter(Boolean);
  return p.filter((t, i) => i === 0 || t !== p[i - 1]).join(" ");
}
function zoneLabel(z) {
  const k = String(z || "").toLowerCase();
  const map = { room: "房间", chamber: "仓内", enclosure: "仓内" };
  return map[k] || (z || "—");
}
// ===== Global Micro-Chart & Card Helpers (真实数据原则：无历史遥测时不伪造假曲线) =====
function sparklineSvg() { return ""; }
function sparkbarsSvg() { return ""; }

function statCard({
  icon = "",
  title,
  status = "",
  statusCls = "",
  val,
  valBadge = null,
  unit = "",
  sub = "",
  aux = [],
  meta = "",
  href = "",
  badge = "",
  active = false,
}) {
  let auxHtml = "";
  if (Array.isArray(aux) && aux.length > 0) {
    auxHtml = `
      <div class="pp-kpi-aux">
        ${aux.map(row => {
          if (Array.isArray(row)) {
            return `<div class="pp-kpi-aux-row"><span class="opacity-65">${esc(row[0])}</span><span class="font-medium">${esc(row[1])}</span></div>`;
          }
          return `<div class="pp-kpi-aux-row">${row}</div>`;
        }).join("")}
      </div>
    `;
  } else if (sub) {
    auxHtml = `<div class="pp-kpi-aux"><div class="pp-kpi-aux-row"><span class="truncate">${esc(sub)}</span></div></div>`;
  }

  let footerHtml = "";
  if (meta) {
    footerHtml = `<div class="pp-kpi-footer"><span class="truncate">${esc(meta)}</span></div>`;
  }

  const inner = `
    <div class="pp-kpi-card ${href ? 'cursor-pointer' : ''} ${active ? 'is-active' : ''}">
      <div>
        <div class="pp-kpi-header">
          <span class="pp-kpi-title">${icon ? `<span class="opacity-80 inline-flex items-center">${icon}</span>` : ""}<span>${esc(title)}</span></span>
          ${badge ? `<span class="badge badge-xs ${badge.cls || 'badge-ghost'} font-medium">${esc(badge.text)}</span>` : ""}
        </div>
        ${status ? `<div class="pp-kpi-status ${statusCls}">${esc(status)}</div>` : ""}
        <div class="pp-kpi-body">
          <span class="pp-kpi-value text-base-content">${esc(val)}${valBadge ? ` <span class="badge ${valBadge.cls || 'badge-warning badge-outline'} badge-xs font-normal align-middle">${esc(valBadge.text || valBadge)}</span>` : ""}</span>
          ${unit ? `<span class="pp-kpi-unit">${esc(unit)}</span>` : ""}
        </div>
      </div>
      <div>
        ${auxHtml}
        ${footerHtml}
      </div>
    </div>
  `;
  return href ? `<a href="${href}" class="block no-underline">${inner}</a>` : inner;
}


function sizeEzStage() {
  const ezStage = document.getElementById("ezviz");
  const cfg = window.__ezCfg;
  if (!ezStage || !ezStage.isConnected || !cfg) return;
  const a = ezvizDisplayAspect(cfg);
  ["position", "left", "top", "margin"].forEach((p) => ezStage.style.removeProperty(p));
  ezStage.style.width = "100%";
  ezStage.style.height = "auto";
  ezStage.style.aspectRatio = String(Math.round(a * 10000) / 10000);
  ezStage.style.maxHeight = "none";
}

async function viewMachine(gen) {
  if (!$("#mach")) pageLoading("正在连接机台…");
  // 视频栏显示什么：萤石（设置里可关）+ A1 局域网摄像头；两者都没有就整栏去掉，主栏占满
  const shellFlags = (d) => ({ ez: !!(d?.ezviz?.enabled && d?.ezviz?.configured), a1: !!(d?.bambu?.lan) });
  let curFlags = null;
  const ensureShell = (d) => {
    const f = shellFlags(d);
    if ($("#mach")) {
      if (curFlags && curFlags.ez === f.ez && curFlags.a1 === f.a1) return;
      $("#mach").remove(); // 布局开关变了（如在设置里关掉萤石）：重建壳，会停掉正在播的视频
      if (window.__ez) { try { window.__ez.stop(); } catch {} window.__ez = null; }
      if (window.__a1camTimer) { clearInterval(window.__a1camTimer); window.__a1camTimer = null; }
      window.__a1camPlaying = false;
    }
    curFlags = f;
    $("#page").innerHTML = `<div id="mach">
      <div class="mach-flex">
      <!-- 右栏：视频监控（DOM 在前 = 手机端置顶；桌面端 order 靠右整栏） -->
      <aside class="mach-video-col">
        <!-- A1 内置摄像头（局域网直连）：位于监控栏顶部，1536:1080 真实比例 -->
        <div id="a1cam-wrap" style="display:none">
          ${card(`
            <div class="flex flex-wrap items-center justify-between gap-2 border-b border-base-300/60 pb-3 mb-3">
              <h2 class="card-title text-base flex items-center gap-2">
                <span>📷</span><span>A1 内置摄像头 (局域网)</span>
              </h2>
              <div class="flex items-center gap-2">
                <span class="badge badge-xs badge-ghost">快照 2.5s</span>
                <span class="badge badge-xs" id="a1cam-light">内置灯 --</span>
                <button type="button" class="btn btn-xs btn-primary gap-1" id="a1cam-play">▶ 播放快照</button>
                <button type="button" class="btn btn-xs btn-ghost" id="a1cam-stop" style="display:none">停止</button>
              </div>
            </div>
            <div class="rounded-xl overflow-hidden border border-base-300/60 bg-base-300/30 relative flex items-center justify-center w-full shadow-inner" style="aspect-ratio: 64/45;">
              <img id="a1cam" class="w-full h-full object-contain block" alt="A1 camera" style="display:none">
              <div id="a1cam-ph" class="w-full h-full flex flex-col items-center justify-center py-6 gap-2 cursor-pointer hover:scale-105 transition-transform" onclick="document.getElementById('a1cam-play')?.click()">
                <div class="w-11 h-11 rounded-full bg-base-100 shadow-md flex items-center justify-center text-lg text-primary">
                  ▶
                </div>
                <div class="font-medium text-xs text-base-content/75">A1 机内快照未播放</div>
                <div class="text-[11px] text-base-content/40">点击「播放快照」拉取局域网画面</div>
              </div>
            </div>
          `)}
        </div>

        <!-- 萤石实时视频监控：位于监控栏下方 -->
        ${card(`
          <div class="flex flex-wrap items-center justify-between gap-2 border-b border-base-300/60 pb-3 mb-3">
            <h2 class="card-title text-base flex items-center gap-2">
              <span>📹</span><span>萤石实时视频监控</span>
            </h2>
            <div class="flex items-center gap-2">
              <button type="button" class="btn btn-xs btn-primary gap-1" id="ez-play">▶ 播放视频</button>
              <button type="button" class="btn btn-xs btn-ghost border border-base-content/15 gap-1" id="ez-stop">■ 停止</button>
            </div>
          </div>
          <div id="ezviz" class="pp-video-stage border border-base-300/80 rounded-xl overflow-hidden shadow-inner flex flex-col items-center justify-center text-sm gap-2 w-full" style="aspect-ratio: 16/9;">
            <div class="flex items-center gap-2 px-3 py-1 rounded-full bg-base-100/10 border border-white/10 text-slate-300 text-xs font-mono">
              <span class="w-2 h-2 rounded-full bg-primary animate-pulse"></span>
              <span>萤石实时视频流 · 监控就绪</span>
            </div>
            <button type="button" class="btn btn-sm btn-primary gap-2 mt-1 shadow-md" onclick="document.getElementById('ez-play')?.click()">
              <span>▶</span><span>开始监控视频推流</span>
            </button>
            <div class="text-[11px] text-slate-400">720P 低延迟 HLS/FLV · 默认待机节约带宽</div>
          </div>
        `)}
      </aside>

      <!-- 左栏：机台全部信息卡 -->
      <div class="mach-main-col">
      <div id="mach-top-card"></div>
      <div id="mach-ew-alert"></div>

      <!-- 左栏中部：空气探头 + 插座联动（左栏较窄，上下堆叠保证磁贴不挤） -->
      <div class="space-y-5">
        ${card(`
          <div class="flex items-center justify-between border-b border-base-300/60 pb-3 mb-3">
            <h2 class="card-title text-base flex items-center gap-2">
              <span>🌿</span><span>车间环境空气探头</span>
            </h2>
            <a href="#/air" class="text-xs text-primary hover:underline flex items-center gap-0.5">
              <span>历史趋势</span><span>→</span>
            </a>
          </div>
          <div id="mach-air"></div>
        `)}

        ${card(`
          <div class="flex items-center justify-between border-b border-base-300/60 pb-3 mb-3">
            <h2 class="card-title text-base flex items-center gap-2">
              <span>⚡</span><span>智能插座与环境联动</span>
            </h2>
            <div class="flex items-center gap-1.5 flex-wrap justify-end">
              <span id="mach-weather" class="text-xs"></span>
              <span class="badge badge-ghost badge-sm text-xs">易微联通道</span>
            </div>
          </div>
          <div class="space-y-1" id="mach-acts"></div>
        `)}
      </div>

      ${card(`
        <div class="flex items-center justify-between border-b border-base-300/60 pb-3 mb-3">
          <h2 class="card-title text-base flex items-center gap-2">
            <span>🍅</span><span>番茄钟</span>
          </h2>
          <span id="mach-pomo-badge" class="badge badge-ghost badge-sm text-xs">待开始</span>
        </div>
        <div id="mach-pomo"></div>
      `)}

      ${card(`
            <div class="flex items-center justify-between border-b border-base-300/60 pb-3 mb-3">
              <h2 class="card-title text-base flex items-center gap-2">
                <span>💡</span><span>外接机箱照明（易微联）</span>
              </h2>
              <span class="badge badge-ghost badge-sm text-xs">易微联继电器</span>
            </div>
            <div class="py-1" id="mach-light"></div>
            <div id="mach-comms" class="space-y-2 mt-2"></div>
          `)}
      </div>
      </div>
    </div>`;

    if (!f.a1) $("#a1cam-wrap")?.remove();
    if (!f.ez) $("#ezviz")?.closest("section")?.remove();
    if (!f.ez && !f.a1) $("#mach .mach-video-col")?.remove();
    $("#mach").onchange = async (e) => {
      const act = e.target.closest("[data-act]");
      if (act) {
        const on = act.checked;
        act.disabled = true;
        try {
          await api("/api/actuators/" + encodeURIComponent(act.dataset.act), { method: "POST", body: { on } });
          toast(on ? "已开（服务端回执成功）" : "已关（服务端回执成功）", "success", { id: "mach" });
        } catch (ex) {
          toast(ex.message, "error", { id: "mach" });
          act.checked = !on;
        } finally {
          act.disabled = false;
        }
        return;
      }
      const t = e.target.closest("[data-t]");
      if (!t) return;
      const role = t.dataset.t;
      const on = t.checked;
      t.disabled = true;
      try {
        await api("/api/actuators/" + role, { method: "POST", body: { on } });
        toast("已发送控制指令", "success", { id: "mach" });
      } catch (ex) {
        toast(ex.message, "error", { id: "mach" });
        t.checked = !on;
      } finally {
        t.disabled = false;
      }
    };
  };

  const draw = async () => {
    let d;
    try { d = await api("/api/machine"); }
    catch (ex) {
      if (gen && gen !== window.__routeGen) return;
      toast(ex.message, "error", { id: "mach" });
      if (!$("#mach")) pageError(ex);
      return;
    }
    if ((gen && gen !== window.__routeGen) || route() !== "/machine") return;
    ensureShell(d);
    const b = d.bambu || {};
    const air = d.air || {};
    const ez = d.ezviz || {};
    const wx = d.weather || {};
    const timings = d.timings || {};
    const isCold = !!wx.cold;
    const coldMin = timings.cold_boost_minutes ?? 20;
    const printMin = timings.print_boost_minutes ?? 10;

    // 易微联执行器：按设置页的执行器表渲染；低温模式时动态反映 box_print 策略
    const boxPrintLabel = isCold
      ? `低温联动（打印中关 · 结束后排风 ${coldMin} 分钟）`
      : `打印联动（打印中开 · 结束后延时 ${printMin} 分钟关）`;
    const EW_ROLES = {
      light: "外接机箱照明",
      box_always: "常开（一直开）",
      box_print: boxPrintLabel,
      room: "仓外·有人感应开",
    };
    const DEFAULT_BOX_PRINT_NAME = "打印联动（打印中开 · 结束后延时关）";
    const acts = Array.isArray(d.actuators) ? d.actuators : [];
    const actRow = (a) => {
      const dispName = (a.role === "box_print" && a.name === DEFAULT_BOX_PRINT_NAME) ? "仓内联动排风" : (a.name || "执行器");
      const st = a.unbound ? '<span class="badge badge-warning badge-xs">未绑定</span>'
        : a.missing ? `<span class="badge badge-warning badge-xs">${d.ewelink?.logged_in ? "账号里找不到" : "未登录"}</span>`
        : a.online ? `<span class="badge ${a.on ? "badge-primary" : "badge-ghost"} badge-xs">${a.on ? "开" : "关"}</span>`
        : '<span class="badge badge-error badge-outline badge-xs">离线</span>';
      const roleCls = (a.role === "box_print" && isCold) ? "badge-info badge-outline" : "badge-ghost";
      const role = (a.role && dispName !== EW_ROLES[a.role])
        ? `<span class="badge ${roleCls} badge-xs">${esc(EW_ROLES[a.role] || a.role)}</span>`
        : "";
      return `<div class="form-control mb-1.5 p-2 rounded-lg bg-base-200/40 border border-base-300">
        <label class="label cursor-pointer p-0 w-full flex justify-between items-center gap-2">
          <span class="label-text text-sm font-medium flex items-center gap-1.5 flex-wrap min-w-0"><span>${esc(a.icon || "🔌")}</span><span>${esc(dispName)}</span>${role}${st}</span>
          <input type="checkbox" class="toggle toggle-primary toggle-sm shrink-0" aria-label="切换 ${esc(dispName)}" data-act="${esc(a.id)}" ${a.on ? "checked" : ""} ${a.unbound || a.missing ? "disabled" : ""}>
        </label>
      </div>`;
    };
    const actsBox = document.getElementById("mach-acts");
    if (actsBox) {
      const rows = acts.filter((a) => a.role !== "light");
      actsBox.innerHTML = rows.length ? rows.map(actRow).join("")
        : '<p class="muted text-xs">还没有执行器。到 <a href="#/settings" class="link link-hover">设置 → 易微联</a> 里绑定设备和通道。</p>';
    }
    const lightBox = document.getElementById("mach-light");
    if (lightBox) {
      const light = acts.filter((a) => a.role === "light");
      lightBox.innerHTML = light.length ? light.map(actRow).join("")
        : '<p class="muted text-xs">外接机箱照明（易微联）还没绑定：与打印机内置补光灯独立，可到 <a href="#/settings" class="link link-hover text-primary">设置 → 易微联</a> 新增一个角色为「补光灯」的执行器。</p>';
    }

    // 中枢通讯链路与提示：动态反映真实配置（萤石开关 + 拓竹 LAN/云端状态）
    const commsBox = document.getElementById("mach-comms");
    if (commsBox) {
      const bambuLinkText = b.lan
        ? (b.connected ? "局域网 MQTT 8883 直连" : "局域网 MQTT 直连（未连接）")
        : (b.connected ? "拓竹云端 MQTT" : "未连接");
      const ezEnabled = !!ez.enabled;
      const ezConfigured = !!ez.configured;
      const ezLabel = !ezEnabled ? "萤石视频监控:" : (ezConfigured ? "视频推流鉴权:" : "萤石视频监控:");
      const ezVal = !ezEnabled ? "已关闭（单栏布局）" : (ezConfigured ? "萤石 OpenCloud" : "未配置密钥");
      const linkOnline = !!b.connected;
      const tips = [
        `<div class="font-medium text-base-content/75">• 首层排查：开启机箱照明可消除喷嘴与首层阴影。</div>`,
      ];
      if (ezEnabled && ezConfigured) {
        tips.push(`<div class="font-medium text-base-content/75">• 延时说明：萤石推流采用 HLS/FLV 低延时协议，默认待机节约带宽。</div>`);
      } else if (b.lan) {
        tips.push(`<div class="font-medium text-base-content/75">• 局域网画面：A1 内置摄像头支持按需拉取 2.5 秒间隔实时快照。</div>`);
      }
      commsBox.innerHTML = `
        <div class="p-3 bg-base-200/50 rounded-xl border border-base-300/60 text-xs space-y-2">
          <div class="font-semibold text-base-content flex items-center justify-between gap-2">
            <span class="flex items-center gap-1"><span>📡</span><span>中枢通讯链路</span></span>
            <span class="badge ${linkOnline ? "badge-success" : "badge-warning"} badge-xs">${linkOnline ? "在线" : "待连接"}</span>
          </div>
          <div class="grid grid-cols-1 sm:grid-cols-2 gap-2 pt-1 border-t border-base-300/50 text-[11px]">
            <div>
              <span class="text-base-content/50 block">拓竹通讯链路:</span>
              <span class="font-mono font-medium text-base-content/80">${esc(bambuLinkText)}</span>
            </div>
            <div>
              <span class="text-base-content/50 block">${esc(ezLabel)}</span>
              <span class="font-mono font-medium text-base-content/80">${esc(ezVal)}</span>
            </div>
          </div>
        </div>
        <div class="p-3 bg-base-200/30 rounded-xl border border-base-300/40 text-[11px] text-base-content/60 space-y-1">
          ${tips.join("")}
        </div>`;
    }

    const alertBox = document.getElementById("mach-ew-alert");
    if (alertBox) {
      const ew = d.ewelink || {};
      let html = "";
      if (ew.configured && ew.error) {
        html = `<div role="alert" class="alert alert-error mb-4 text-sm"><span>⚠️ 易微联：${esc(ew.error)}</span><a href="#/settings" class="btn btn-xs btn-outline ml-auto shrink-0">去处理</a></div>`;
      } else if (ew.configured && !ew.logged_in) {
        html = `<div role="alert" class="alert alert-warning mb-4 text-sm"><span>易微联还没有可用令牌，插座开关不会动。</span><a href="#/settings" class="btn btn-xs btn-outline ml-auto shrink-0">去登录</a></div>`;
      } else if (ew.logged_in && !ew.ws_connected && (ew.ws_down_sec || 0) > 60) {
        const mins = Math.round((ew.ws_down_sec || 0) / 60);
        html = `<div role="alert" class="alert alert-info mb-4 text-xs"><span>易微联实时连接已断开约 ${mins} 分钟，正在自动重连；期间状态可能不是最新。</span></div>`;
      }
      alertBox.innerHTML = html;
    }
    // 天气模式角标：室外气温 + 当前净化策略
    const wxBox = document.getElementById("mach-weather");
    if (wxBox) {
      wxBox.innerHTML = (wx.configured && wx.temp != null)
        ? `<span class="badge ${wx.cold ? "badge-info" : "badge-ghost"} badge-xs" title="${esc(wx.mode || "")}">🌤 ${Number(wx.temp).toFixed(1)}°C · ${wx.cold ? "低温模式" : "常温"}</span>`
        : "";
    }
    renderPomo(d.pomodoro);

    if (document.querySelector("[data-t]")) {
      const qs = (sel) => document.querySelector(sel);
      qs("[data-t='light']") && (qs("[data-t='light']").checked = !!air.light);
      qs("[data-t='box_always']") && (qs("[data-t='box_always']").checked = !!air.box_always);
      qs("[data-t='box_print']") && (qs("[data-t='box_print']").checked = !!air.box_print);
      qs("[data-t='room']") && (qs("[data-t='room']").checked = !!air.room);
    }

    const printing = !!d.printing;
    // A1 内置摄像头段：仅在配置了局域网直连的环境显示
    const a1wrap = document.getElementById("a1cam-wrap");
    if (a1wrap) a1wrap.style.display = (d.bambu && d.bambu.lan) ? "" : "none";
    const lightBadge = document.getElementById("a1cam-light");
    if (lightBadge && d.bambu) {
      const cl = d.bambu.chamber_light;
      if (cl === undefined || cl === null) {
        lightBadge.textContent = "内置灯 --";
        lightBadge.className = "badge badge-xs badge-ghost";
      } else if (cl) {
        lightBadge.textContent = "内置灯 开";
        lightBadge.className = "badge badge-xs badge-success";
      } else {
        lightBadge.textContent = "内置灯 关";
        lightBadge.className = "badge badge-xs badge-ghost";
      }
    }
    // A1 内置摄像头快照轮询（按需手动播放，离开页面后自动停止）
    const a1PlayBtn = document.getElementById("a1cam-play");
    const a1StopBtn = document.getElementById("a1cam-stop");

    const stopA1Cam = () => {
      if (window.__a1camTimer) { clearInterval(window.__a1camTimer); window.__a1camTimer = null; }
      window.__a1camPlaying = false;
      const img = document.getElementById("a1cam");
      const ph = document.getElementById("a1cam-ph");
      if (img) img.style.display = "none";
      if (ph) {
        ph.style.display = "flex";
        ph.innerHTML = `
          <div class="w-12 h-12 rounded-full bg-base-100 shadow-md flex items-center justify-center text-xl text-primary">
            ▶
          </div>
          <div class="font-medium text-xs text-base-content/75">A1 机内快照未播放</div>
          <div class="text-[11px] text-base-content/40">点击「播放快照」按需拉取局域网实时画面</div>
        `;
      }
      if (a1PlayBtn) { a1PlayBtn.style.display = ""; a1PlayBtn.textContent = "▶ 播放快照"; a1PlayBtn.disabled = false; }
      if (a1StopBtn) a1StopBtn.style.display = "none";
    };

    const camTick = async () => {
      const img = document.getElementById("a1cam");
      const wrapEl = document.getElementById("a1cam-wrap");
      if (!img || !img.isConnected || (wrapEl && wrapEl.style.display === "none") || !window.__a1camPlaying) {
        stopA1Cam();
        return;
      }
      try {
        const r = await fetch("/api/camera/a1.jpeg?t=" + Date.now(), { credentials: "include" });
        if (!r.ok) throw new Error("http " + r.status);
        const blob = await r.blob();
        if (img.__lastURL) URL.revokeObjectURL(img.__lastURL);
        img.__lastURL = URL.createObjectURL(blob);
        img.src = img.__lastURL;
        camOk();
      } catch (e) {
        camFail(e.message);
      }
    };

    const camFail = (msg) => {
      const img = document.getElementById("a1cam");
      const ph = document.getElementById("a1cam-ph");
      window.__a1camFails = (window.__a1camFails || 0) + 1;
      if (window.__a1camFails >= 4) {
        stopA1Cam();
        if (ph) {
          ph.innerHTML = `
            <div class="font-medium text-xs text-error">摄像头获取失败 (${esc(msg || "离线")})</div>
            <div class="text-[11px] text-base-content/40">请检查 A1 局域网连接，点击重试</div>
          `;
        }
        return;
      }
      if (img) img.style.display = "none";
      if (ph) ph.style.display = "flex";
    };

    const camOk = () => {
      window.__a1camFails = 0;
      const img = document.getElementById("a1cam");
      const ph = document.getElementById("a1cam-ph");
      if (img) img.style.display = "block";
      if (ph) ph.style.display = "none";
    };

    const startA1Cam = () => {
      if (window.__a1camPlaying) return;
      window.__a1camPlaying = true;
      window.__a1camFails = 0;
      if (a1PlayBtn) { a1PlayBtn.style.display = "none"; }
      if (a1StopBtn) { a1StopBtn.style.display = ""; }
      const ph = document.getElementById("a1cam-ph");
      if (ph) {
        ph.innerHTML = `<span class="loading loading-spinner loading-sm text-primary"></span><div class="text-xs text-base-content/60">正在拉取 A1 快照…</div>`;
      }
      camTick();
      if (window.__a1camTimer) clearInterval(window.__a1camTimer);
      window.__a1camTimer = setInterval(camTick, 2500);
    };

    if (a1PlayBtn) a1PlayBtn.onclick = startA1Cam;
    if (a1StopBtn) a1StopBtn.onclick = stopA1Cam;

    if (!window.__a1camPlaying && window.__a1camTimer) {
      stopA1Cam();
    }

    // 萤石监控舞台宽高比自适应真实画面（按旋转与裁剪计算）
    window.__ezCfg = d.ezviz;
    if (Array.isArray(window.__ezSizeTimers)) {
      window.__ezSizeTimers.forEach((t) => clearTimeout(t));
    }
    sizeEzStage();
    requestAnimationFrame(() => sizeEzStage());
    window.__ezSizeTimers = [
      setTimeout(() => sizeEzStage(), 400),
      setTimeout(() => sizeEzStage(), 1200),
    ];
    if (!window.__machResizeHooked) {
      window.__machResizeHooked = true;
      window.addEventListener("resize", () => { sizeEzStage(); });
    }
    let spdStr = "";
    if (b.spd_lvl != null && String(b.spd_lvl) !== "2") {
        const lvlMap = {"1": "静音 50%", "3": "狂暴 124%", "4": "荒野狂飙 166%"};
        spdStr = lvlMap[String(b.spd_lvl)] || "";
    }

    const formatTemp = (t) => t != null ? Math.round(Number(t)) : "—";
    const formatTime = (mins) => {
        if (mins == null) return "—";
        const m = parseInt(mins, 10);
        if (isNaN(m)) return "—";
        if (m < 60) return `${m} 分钟`;
        return `${Math.floor(m/60)}小时${m%60}分钟`;
    };
    const calcEnd = (mins) => {
        if (mins == null) return "";
        const m = parseInt(mins, 10);
        if (isNaN(m) || m <= 0) return "";
        const now = new Date();
        const end = new Date(now.getTime() + m * 60000);
        const pad = (n) => n.toString().padStart(2, "0");
        const isNextDay = end.getDate() !== now.getDate();
        return `<span class="opacity-70 ml-2">预计 ${isNextDay ? "次日 " : ""}${pad(end.getHours())}:${pad(end.getMinutes())} 结束</span>`;
    };

    const gcode = String(b.gcode_state || "").toUpperCase();
    const isPrinting = printing && !isIdleGcode(gcode);
    const isFinished = ["FINISH", "FINISHED"].includes(gcode) || (!isPrinting && (Number(b.progress) === 100 || (b.print_ended_at && (Date.now() - new Date(b.print_ended_at).getTime() < 6 * 3600 * 1000))));
    const isPaused = ["PAUSE", "PAUSED"].includes(gcode);
    const isFailed = ["FAILED"].includes(gcode);

    let statTitle = "状态";
    let statDesc = "";
    if (isPrinting) {
      statTitle = "打印中";
      statDesc = `剩余 ${formatTime(b.remaining)}${calcEnd(b.remaining)}`;
    } else if (isFinished) {
      if (bedCooling(b.bed_temp)) {
        statTitle = "任务完成";
        statDesc = `热床降温中 (${fmtTemp1(b.bed_temp)}°C) · 待降温后再取件`;
      } else {
        statTitle = "已完成";
        statDesc = "打印圆满结束，底板已降温";
      }
    } else if (isPaused) {
      statTitle = "已暂停";
      statDesc = `进度 ${esc(b.progress ?? "—")}% · 剩余 ${formatTime(b.remaining)}`;
    } else if (isFailed) {
      statTitle = "异常中断";
      statDesc = "打印中止或发生故障";
    } else {
      statTitle = "待机就绪";
      statDesc = "设备就绪 · 随时可开印";
    }
    const prog = Math.min(100, Math.max(0, Number(b.progress) || 0));

    $("#mach-top-card").innerHTML = `
      <div class="card bg-base-100 shadow-sm border border-base-300/80 p-5">
        <div class="flex flex-wrap items-center justify-between gap-3 border-b border-base-300/60 pb-3 mb-4">
          <div class="flex items-center gap-3">
            <div class="w-10 h-10 rounded-xl bg-primary/10 text-primary flex items-center justify-center text-xl font-bold border border-primary/20">
              🖨️
            </div>
            <div>
              <h1 class="text-xl font-bold tracking-tight text-base-content flex flex-wrap items-center gap-2">
                <span>拓竹 Bambu Lab A1</span>
                <span class="badge badge-primary badge-outline badge-sm">A1 Series</span>
              </h1>
              <div class="flex flex-wrap items-center gap-2 text-xs text-base-content/60 mt-0.5">
                ${b.connected ? '<span class="text-success flex items-center gap-1"><span class="pulse-dot bg-success"></span>MQTT 已连接</span>' : '<span class="text-error flex items-center gap-1">○ 未连接</span>'}
                <span>·</span>
                <span>${statTitle}</span>
                ${b.print_boost_active ? (statTitle.includes("完成") ? `<span>·</span><span class="text-info font-medium">🌪️ 仓内${esc(isCold ? coldMin : printMin)}分钟空气循环中</span>` : '<span>·</span><span class="text-warning">🌪️ 强化排风开启</span>') : ''}
                ${b.chamber_light === undefined || b.chamber_light === null ? '' : (b.chamber_light
                  ? '<span>·</span><span class="text-amber-400">💡 内置补光灯 开</span>'
                  : '<span>·</span><span class="text-base-content/40">💡 内置补光灯 关</span>')}
              </div>
            </div>
          </div>
        </div>

        <div class="grid grid-cols-1 md:grid-cols-12 gap-5 items-center">
          <!-- 任务信息与进度 (7 cols) -->
          <div class="md:col-span-7 space-y-3 min-w-0">
            <div>
              <div class="text-xs text-base-content/50 font-medium">当前打印任务</div>
              <div class="text-base sm:text-lg font-bold text-base-content truncate mt-0.5" title="${esc(b.subtask || b.job || '待机中')}">
                📄 ${esc(b.subtask || b.job || "无活动任务 · 设备就绪")}
              </div>
              ${b.loaded_filament ? `<div class="text-xs text-primary font-medium mt-1 flex items-center gap-1"><span>🧵</span> 耗材：${esc(b.loaded_filament)}</div>` : ''}
            </div>

            <div class="space-y-1.5 bg-base-200/50 p-3 rounded-xl border border-base-300/60">
              <div class="flex flex-wrap justify-between items-center gap-1 text-xs font-semibold">
                <span class="text-primary font-mono">${prog}% 完成</span>
                <span class="text-base-content/60 font-mono">${statDesc}</span>
              </div>
              <div class="progress-hardware">
                <div class="progress-hardware-fill" style="width: ${prog}%"></div>
              </div>
              <div class="text-[11px] text-base-content/50 pt-1 flex items-center justify-between">
                <span>层数：${esc(b.layer ?? "—")} / ${esc(b.total_layer ?? "—")}</span>
                <span>速度模式：${esc(spdStr || "标准 100%")}</span>
              </div>
            </div>
          </div>

          <!-- 双温工况卡片 (5 cols) -->
          <div class="md:col-span-5 grid grid-cols-2 gap-3">
            <div class="metric-tile text-center flex flex-col justify-center py-3">
              <div class="text-xs text-base-content/60 font-medium">喷嘴温度</div>
              <div class="metric-val-big text-base-content my-1">
                ${formatTemp(b.nozzle_temp)}<span class="metric-val-unit">°C</span>
              </div>
              <div class="text-[11px] text-base-content/50 font-mono">目标 ${formatTemp(b.nozzle_target)}°C</div>
            </div>

            <div class="metric-tile text-center flex flex-col justify-center py-3">
              <div class="text-xs text-base-content/60 font-medium">热床温度</div>
              <div class="metric-val-big text-primary my-1">
                ${formatTemp(b.bed_temp)}<span class="metric-val-unit">°C</span>
              </div>
              <div class="text-[11px] text-base-content/50 font-mono">目标 ${formatTemp(b.bed_target)}°C</div>
            </div>
          </div>
        </div>
      </div>
    `;

    const airFresh = getProbeFreshness(air.ts, {
      serverNow: d.server_time,
      ageSec: air.age_sec,
      online: air.online,
      isStale: air.is_stale,
    });
    const airPm = air.pm25 != null && !Number.isNaN(Number(air.pm25)) ? Number(air.pm25) : null;
    const airFooterHtml = !air.ts
      ? "暂无探头数据"
      : (airFresh.isOnline
          ? `● 探头在线 · 更新于 ${esc(airFresh.ageText)}`
          : `○ 探头离线 · 最后上报 ${esc(airFresh.ageText)}（超过 5 分钟未更新）`);

    $("#mach-air").innerHTML = `
      <div class="grid grid-cols-1 sm:grid-cols-3 gap-2.5 my-1">
        <div class="metric-tile text-center flex flex-col justify-between py-2.5">
          <div class="text-[11px] text-base-content/60 font-medium">💨 PM2.5</div>
          <div class="metric-val-big ${airPm != null ? (airPm <= 35 ? 'text-success' : (airPm <= 75 ? 'text-warning' : 'text-error')) : 'text-base-content'} my-1">${esc(air.pm25 ?? "—")}<span class="metric-val-unit">µg/m³</span></div>
          <div class="text-[10px] text-base-content/50">${airPm != null ? (airPm <= 35 ? '优良状态' : (airPm <= 75 ? '高于自定提醒值' : '颗粒物超标')) : (airFresh.isOnline ? '等待遥测' : '探头离线')}</div>
        </div>
        <div class="metric-tile text-center flex flex-col justify-between py-2.5">
          <div class="text-[11px] text-base-content/60 font-medium">🌡️ 车间温湿度</div>
          <div class="metric-val-big text-base-content my-1">${esc(air.t_c ?? "—")}<span class="metric-val-unit">℃</span></div>
          <div class="text-[10px] text-base-content/50 font-mono">相对湿度 ${esc(air.rh ?? "—")}%</div>
        </div>
        <div class="metric-tile text-center flex flex-col justify-between py-2.5">
          <div class="text-[11px] text-base-content/60 font-medium">👤 毫米波雷达</div>
          <div class="my-1 py-0.5">${air.presence == null ? '<span class="text-base-content/40 text-lg font-bold">—</span>' : (air.presence ? '<span class="text-success text-sm sm:text-base font-bold flex items-center justify-center gap-1.5"><span class="pulse-dot bg-success"></span>有人在场</span>' : '<span class="text-base-content/50 text-sm font-bold">无人静止</span>')}</div>
          <div class="text-[10px] text-base-content/50 font-mono">动态感应</div>
        </div>
      </div>
      <div class="text-xs ${!air.ts ? "text-base-content/50" : (airFresh.isOnline ? "text-base-content/50" : "text-warning")} mt-2 text-right">${airFooterHtml}</div>
    `;

    if (d.ezviz?.enabled && d.ezviz?.configured && $("#ezviz")) {
      const playBtn = $("#ez-play");
      const stopBtn = $("#ez-stop");
      if (playBtn && !playBtn.onclick) {
        playBtn.onclick = async () => {
          if (window.__ez) return;
          try {
            playBtn.disabled = true;
            playBtn.textContent = "正在获取视频流...";
            const cam = await api("/api/camera");
            const ezvizDiv = document.getElementById("ezviz");
            const ezW = ezvizDiv.clientWidth;
            const curEz = window.__ezCfg || d.ezviz || {};
            const rot = curEz.rotation || "0";
            const isPortrait = (rot === "90" || rot === "-90");
            
            const cropVals = (curEz.crop || "0,0,0,0").split(",").map(x => Number(x) || 0);
            const cT = Math.max(0, Math.min(99, cropVals[0]));
            const cB = Math.max(0, Math.min(99, cropVals[1]));
            const cL = Math.max(0, Math.min(99, cropVals[2]));
            const cR = Math.max(0, Math.min(99, cropVals[3]));
            const fW = Math.max(0.05, 1 - (cL + cR) / 100);
            const fH = Math.max(0.05, 1 - (cT + cB) / 100);
            
            const displayH = ezvizDiv.clientHeight;
            ezvizDiv.style.overflow = "hidden";
            
            const cropWrapper = document.createElement("div");
            cropWrapper.style.position = "absolute";
            const uncroppedW = ezW / fW;
            const uncroppedH = displayH / fH;
            cropWrapper.style.width = uncroppedW + "px";
            cropWrapper.style.height = uncroppedH + "px";
            cropWrapper.style.left = - (cL / 100 * uncroppedW) + "px";
            cropWrapper.style.top = - (cT / 100 * uncroppedH) + "px";
            ezvizDiv.appendChild(cropWrapper);
            
            const rotWrapper = document.createElement("div");
            rotWrapper.style.position = "absolute";
            cropWrapper.appendChild(rotWrapper);
            
            const sub = document.createElement("div");
            sub.id = "ezviz-sub";
            sub.style.width = "100%";
            sub.style.height = "100%";
            rotWrapper.appendChild(sub);
            
            const playerW = isPortrait ? uncroppedH : uncroppedW;
            const playerH = isPortrait ? uncroppedW : uncroppedH;
            
            if (rot === "90") {
               rotWrapper.style.transform = "rotate(90deg)";
               rotWrapper.style.transformOrigin = "top left";
               rotWrapper.style.width = playerW + "px";
               rotWrapper.style.height = playerH + "px";
               rotWrapper.style.left = uncroppedW + "px";
               rotWrapper.style.top = "0";
            } else if (rot === "-90") {
               rotWrapper.style.transform = "rotate(-90deg)";
               rotWrapper.style.transformOrigin = "top left";
               rotWrapper.style.width = playerW + "px";
               rotWrapper.style.height = playerH + "px";
               rotWrapper.style.top = uncroppedH + "px";
               rotWrapper.style.left = "0";
            } else if (rot === "180") {
               rotWrapper.style.transform = "rotate(180deg)";
               rotWrapper.style.transformOrigin = "center center";
               rotWrapper.style.width = "100%";
               rotWrapper.style.height = "100%";
               rotWrapper.style.left = "0";
               rotWrapper.style.top = "0";
            } else {
               rotWrapper.style.width = "100%";
               rotWrapper.style.height = "100%";
               rotWrapper.style.left = "0";
               rotWrapper.style.top = "0";
            }
            
            const iframeSrc = `https://open.ys7.com/ezopen/h5/iframe?url=${encodeURIComponent(cam.url)}&accessToken=${encodeURIComponent(cam.accessToken)}&autoplay=1&audio=0`;
            $("#ezviz-sub").innerHTML = `<iframe src="${iframeSrc}" width="100%" height="100%" frameborder="0" allowfullscreen></iframe>`;
            window.__ez = { stop: () => { if ($("#ezviz-sub")) $("#ezviz-sub").innerHTML = ""; } };
            
            playBtn.textContent = "▶ 播放中";
            playBtn.disabled = false;
          } catch (e) { 
            toast(e.message, "error", { id: "mach" }); 
            playBtn.textContent = "▶ 播放失败";
            playBtn.disabled = false;
          }
        };
        stopBtn.onclick = () => {
          if (window.__ez) {
            window.__ez.stop();
            window.__ez = null;
            $("#ezviz").innerHTML = `
              <div class="w-12 h-12 rounded-full bg-base-100 shadow-md flex items-center justify-center text-xl text-primary cursor-pointer hover:scale-105 transition-transform" onclick="document.getElementById('ez-play')?.click()">
                ▶
              </div>
              <div class="font-medium text-xs text-base-content/75">监控视频未播放</div>
              <div class="text-[11px] text-base-content/40">点击「播放视频」加载实时画面（HLS/FLV 低延时流）</div>
            `;
            $("#ezviz").style.height = "";
            if (playBtn) playBtn.textContent = "▶ 播放视频";
          }
        };
      }
    }
  };

  await draw();
  if ((gen && gen !== window.__routeGen) || route() !== "/machine") return;
  if (window.__machTimer) clearInterval(window.__machTimer);
  window.__machTimer = setInterval(() => {
    if (route() !== "/machine" || document.hidden) return;
    draw();
  }, 15000);
  if (window.__pomoTimer) clearInterval(window.__pomoTimer);
  window.__pomoTimer = setInterval(pomoTick, 1000);
}

// ===== 番茄钟：中枢跑状态机，页面只负责走秒和按钮 =====
// p = /api/machine 的 pomodoro：{phase, paused, ends_at, remaining, total, server_time, round, done_today, ...}
function pomoRemain(p) {
  if (!p || !p.phase || p.phase === "idle") return 0;
  if (p.paused) return Math.max(0, Number(p.remaining) || 0);
  if (!Number(p.ends_at)) return Math.max(0, Number(p.remaining) || 0);
  const hasCal = Number(p.server_time) > 0 && Number(window.__pomoLocalTs) > 0;
  const offset = hasCal ? (Number(p.server_time) - window.__pomoLocalTs) : 0; // 服务器时间 - 本地时间
  const nowSrv = Date.now() / 1000 + offset;
  return Math.max(0, Math.round(Number(p.ends_at) - nowSrv));
}
function pomoFmt(sec) {
  sec = Math.max(0, sec | 0);
  return String(Math.floor(sec / 60)).padStart(2, "0") + ":" + String(sec % 60).padStart(2, "0");
}
const POMO_STYLE = {
  work: { label: "专注", badge: "badge-error", prog: "progress-error" },
  break: { label: "短休息", badge: "badge-success", prog: "progress-success" },
  long_break: { label: "长休息", badge: "badge-info", prog: "progress-info" },
  idle: { label: "待开始", badge: "badge-ghost", prog: "progress-primary" },
};
function renderPomo(p) {
  const box = document.getElementById("mach-pomo");
  if (!box) return;
  if (p) {
    window.__pomo = p;
    window.__pomoLocalTs = Date.now() / 1000;
  }
  p = window.__pomo || { phase: "idle" };
  const st = POMO_STYLE[p.phase] || POMO_STYLE.idle;
  const remain = pomoRemain(p);
  if (p) window.__pomoLastSec = remain;
  const total = Math.max(1, Number(p.total) || 1);
  const pct = p.phase === "idle" ? 0 : Math.min(100, Math.max(0, Math.round((1 - remain / total) * 100)));
  const badge = document.getElementById("mach-pomo-badge");
  if (badge) {
    badge.className = `badge badge-sm text-xs ${p.paused ? "badge-warning" : st.badge}`;
    badge.textContent = p.paused ? "已暂停" : st.label;
  }
  const running = !!p.phase && p.phase !== "idle";
  const mainAct = !running ? "start" : p.paused ? "resume" : "pause";
  const mainLabel = !running ? "开始专注" : p.paused ? "继续" : "暂停";
  box.innerHTML = `
    <div class="flex flex-wrap sm:flex-nowrap items-center gap-3 sm:gap-4">
      <div class="text-4xl sm:text-5xl font-black tabular-nums tracking-tight ${p.phase === "work" ? "text-error" : p.phase === "idle" ? "" : "text-success"}">${pomoFmt(remain)}</div>
      <div class="flex-1 min-w-0">
        <div class="text-xs text-base-content/60">${running ? `${esc(st.label)} · ${pomoFmt(total)}` : `下一个：专注 ${esc(p.work_min || 25)} 分钟`}</div>
        <div class="text-xs text-base-content/60 mt-0.5">第 ${esc(p.round || 1)} 轮 · 今日完成 ${esc(p.done_today || 0)} 个 · 每 ${esc(p.long_every || 4)} 个长休息 ${esc(p.long_break_min || 15)} 分钟</div>
      </div>
    </div>
    <progress class="progress ${st.prog} w-full mt-3" value="${pct}" max="100"></progress>
    <div class="card-actions flex-wrap mt-2">
      <button type="button" class="btn btn-primary btn-sm" data-pomo="${mainAct}">${mainLabel}</button>
      <button type="button" class="btn btn-ghost btn-sm" data-pomo="skip" ${running ? "" : "disabled"}>跳过</button>
      <button type="button" class="btn btn-ghost btn-sm" data-pomo="reset" ${running ? "" : "disabled"}>重置</button>
    </div>`;
}
async function pomoAction(action) {
  const r = await api("/api/pomodoro/action", { method: "POST", body: { action } });
  renderPomo(r);
  toast({ start: "🍅 开始专注", pause: "已暂停", resume: "继续", skip: "已跳过", reset: "已重置" }[action] || "已更新", "info", { id: "pomo" });
}
function pomoTick() {
  if (route() !== "/machine" || !document.getElementById("mach-pomo")) return;
  const p = window.__pomo;
  if (!p) return;
  const before = pomoRemain(p);
  // 只在秒数变化时重绘，别每帧动 DOM
  if (before !== window.__pomoLastSec) {
    window.__pomoLastSec = before;
    renderPomo(null);
  }
  // 本地走到 0：中枢每 10 秒巡检切换阶段，主动拉取最新番茄状态
  if (before <= 0 && p.phase && p.phase !== "idle" && !p.paused && !window.__pomoRefetching) {
    window.__pomoRefetching = true;
    const pollPhaseChange = async (retry) => {
      window.__pomoRefetchTimer = null;
      if (route() !== "/machine" || !document.getElementById("mach-pomo")) {
        window.__pomoRefetching = false;
        return;
      }
      try {
        const next = await api("/api/pomodoro");
        renderPomo(next);
        if (retry && next && next.phase === p.phase && pomoRemain(next) <= 0) {
          window.__pomoRefetchTimer = setTimeout(() => pollPhaseChange(false), 7500);
          return;
        }
      } catch { /* 下次轮询再说 */ }
      window.__pomoRefetching = false;
    };
    window.__pomoRefetchTimer = setTimeout(() => pollPhaseChange(true), 3000);
  }
}
document.addEventListener("click", (e) => {
  const b = e.target.closest("[data-pomo]");
  if (!b || b.disabled) return;
  b.disabled = true;
  pomoAction(b.dataset.pomo).catch((ex) => toast(ex.message, "error", { id: "pomo" })).finally(() => { b.disabled = false; });
});

// ===== 空气看板（环境观察：四层结构 + ECharts）=====

function disposeAirChartsOnly() {
  if (window.__airChart) {
    try { window.__airChart.dispose(); } catch {}
    window.__airChart = null;
  }
  if (window.__airCharts && Array.isArray(window.__airCharts)) {
    window.__airCharts.forEach((c) => {
      try {
        if (c && typeof c.dispose === "function" && !c.isDisposed()) {
          c.dispose();
        }
      } catch {}
    });
    window.__airCharts = [];
  }
  ["air-chart-pm", "air-chart-tvoc", "air-chart-mob", "air-chart-env"].forEach((id) => {
    const el = document.getElementById(id);
    if (el && window.echarts && typeof window.echarts.dispose === "function") {
      try { window.echarts.dispose(el); } catch {}
    }
  });
}

function stopAirLive() {
  if (window.__airTimer) {
    clearInterval(window.__airTimer);
    window.__airTimer = null;
  }
  window.__airRedrawCharts = null;
  window.__airState = null;
  disposeAirChartsOnly();
}

function calculateRecentTrend(points, maxWindowSec = 1800, threshold = 3) {
  if (!points || points.length < 3) return { text: "平稳", detail: "近期样本不足", windowDesc: "近30分钟" };
  const lastTs = points[points.length - 1][0];
  const windowStart = lastTs - maxWindowSec * 1000;
  const recent = points.filter((p) => p[0] >= windowStart && p[1] != null);
  if (recent.length < 3) {
    return { text: "样本稀疏", detail: "近30分钟无密集样本", windowDesc: "近30分钟" };
  }
  const mid = Math.floor(recent.length / 2);
  const firstHalf = recent.slice(0, mid);
  const secondHalf = recent.slice(mid);
  const avg1 = firstHalf.reduce((a, b) => a + b[1], 0) / firstHalf.length;
  const avg2 = secondHalf.reduce((a, b) => a + b[1], 0) / secondHalf.length;
  const delta = avg2 - avg1;
  if (delta > threshold) {
    return { text: "上升", detail: `较半小时前 +${delta.toFixed(1)}`, windowDesc: "近30分钟" };
  }
  if (delta < -threshold) {
    return { text: "回落", detail: `较半小时前 -${Math.abs(delta).toFixed(1)}`, windowDesc: "近30分钟" };
  }
  return { text: "平稳", detail: `波动在 ±${threshold} 以内`, windowDesc: "近30分钟" };
}

function parseAirTelemetry(desk, rows) {
  const srvNow = Number(desk?.server_time) > 0 ? Math.floor(Number(desk.server_time)) : Math.floor(Date.now() / 1000);
  const now = srvNow;
  const air = desk.air || {};
  const mobile = desk.mobile || {};
  const bambu = desk.bambu || {};

  // 机台状态归一化
  const gcode = String(bambu.gcode_state || "").toUpperCase();
  const isPrinting = (gcode === "RUNNING" || gcode === "PREPARE" || (bambu.progress > 0 && bambu.progress < 100)) && !["IDLE", "FINISH", "FINISHED", "FAILED"].includes(gcode);
  let printerText = "拓竹 A1 待机就绪";
  let printerBadge = "badge-ghost";
  if (isPrinting) {
    printerText = `拓竹 A1 打印中 (${bambu.progress ?? 0}%)`;
    printerBadge = "badge-success text-white";
  } else if (gcode === "FINISH" || bambu.progress === 100) {
    printerText = "拓竹 A1 待机 (任务已完成)";
    printerBadge = "badge-ghost";
  } else if (gcode) {
    printerText = `拓竹 A1 ${gcodeLabel(gcode)}`;
  }
  const loadedFilament = bambu.loaded_filament || "";

  // 统一时长格式化与取整
  const formatAge = (sec) => {
    if (sec == null) return "无采样记录";
    if (sec < 60) return `${sec} 秒前`;
    if (sec < 3600) return `${Math.floor(sec / 60)} 分钟前`;
    if (sec < 86400) return `约 ${Math.floor(sec / 3600)} 小时前`;
    return `约 ${Math.floor(sec / 86400)} 天前`;
  };

  // 1. 打印房间 A (Node A - PMS5003 + SHT31)
  const roomEntry = rows.find((r) => r.zone === "room" || !r.zone);
  const roomData = roomEntry?.data || air;
  const roomTs = roomEntry?.ts || air.ts;
  const roomFreshInfo = getProbeFreshness(roomTs, {
    serverNow: srvNow,
    online: (!roomEntry || roomEntry.ts === air.ts) ? air.online : undefined,
    isStale: (!roomEntry || roomEntry.ts === air.ts) ? air.is_stale : undefined,
  });
  const roomAge = roomFreshInfo.ageSec;
  const roomFresh = roomFreshInfo.isOnline;
  const roomOnline = roomFreshInfo.isOnline;
  const roomHasCache = false;
  const roomHours = roomAge && roomAge >= 3600 ? Math.floor(roomAge / 3600) : null;

  const pm25 = roomOnline && roomData.pm25 != null && !isNaN(Number(roomData.pm25)) ? Number(roomData.pm25) : null;
  const pm1 = roomOnline ? (roomData.pm1 ?? roomData.pm1_0) : null;
  const pm10 = roomOnline ? roomData.pm10 : null;
  const room_t = roomOnline ? (roomData.t_c ?? roomData.temp) : null;
  const room_rh = roomOnline ? (roomData.rh ?? roomData.humidity) : null;
  const presence = roomOnline && (roomData.presence === true || roomData.presence === 1 || roomData.human_occupied === true);

  let roomStatus = "等待采样";
  let roomStatusCls = "text-base-content/50";
  let roomDiffStr = "暂无对比";
  if (!roomOnline) {
    roomStatus = roomAge != null ? `探头离线（${formatAge(roomAge)}）` : "探头离线";
    roomStatusCls = "text-base-content/50 font-medium";
  } else if (pm25 != null) {
    if (pm25 > 35) {
      roomStatus = "高于自定提醒值 (35)";
      roomStatusCls = "text-warning font-semibold";
      roomDiffStr = `提醒 35，高出 ${Math.round(pm25 - 35)} µg/m³`;
    } else {
      roomStatus = "低于自定提醒值 (35)";
      roomStatusCls = "text-base-content/80 font-medium";
      roomDiffStr = `提醒 35，距提醒线 ${Math.round(35 - pm25)} µg/m³`;
    }
  }

  // 2. 移动测点 B (Node B - S3 + ENS160 + AHT20)
  const mobEntry = rows.find((r) => r.zone === "mobile");
  const mobData = mobEntry?.data || mobile;
  const mobTs = mobEntry?.ts || mobile.ts;
  const mobAge = mobTs ? Math.max(0, now - mobTs) : null;
  const mobFresh = mobAge !== null && mobAge <= AIR_FRESH_SECONDS; // 5分钟内视为在线
  const mobHours = mobAge && mobAge >= 3600 ? Math.floor(mobAge / 3600) : null;

  const mobLocation = mobData.location || "工作台";
  const mob_tvoc_raw = mobData.tvoc != null && !isNaN(Number(mobData.tvoc)) ? Number(mobData.tvoc) : null;
  const mob_eco2 = mobData.eco2 != null ? Number(mobData.eco2) : null;
  const mob_aqi = mobData.aqi != null ? Number(mobData.aqi) : null;
  const mob_pm25 = mobData.pm25 != null && !isNaN(Number(mobData.pm25)) ? Number(mobData.pm25) : null;
  const mob_pm10 = mobData.pm10 != null && !isNaN(Number(mobData.pm10)) ? Number(mobData.pm10) : null;
  const mob_pm1 = mobData.pm1 != null && !isNaN(Number(mobData.pm1)) ? Number(mobData.pm1) : null;
  const mob_t = mobData.t_c ?? mobData.temp;
  const mob_rh = mobData.rh ?? mobData.humidity;

  let mobStatus = "等待读数";
  let mobStatusCls = "text-base-content/50";
  if (!mobFresh) {
    mobStatus = mobAge != null ? `未更新（${formatAge(mobAge)}）` : "未更新";
    mobStatusCls = "text-base-content/50 font-medium";
  } else if (mob_tvoc_raw != null) {
    if (mob_tvoc_raw > 220) {
      mobStatus = "高于自定提醒值 (220)";
      mobStatusCls = "text-warning font-semibold";
    } else {
      mobStatus = "低于自定提醒值 (220)";
      mobStatusCls = "text-base-content/80 font-medium";
    }
  } else if (mob_pm25 != null) {
    if (mob_pm25 > 35) {
      mobStatus = `轻度起伏 (${mob_pm25} µg/m³) · 建议通风`;
      mobStatusCls = "text-warning font-semibold";
    } else {
      mobStatus = `优良水平 (${mob_pm25} µg/m³) · 室内安全`;
      mobStatusCls = "text-success font-semibold";
    }
  }

  // 3. 打印仓内 A (Node A - ESP32-C3 探头)
  const ch_t = roomOnline ? (roomData.chamber_t_c ?? roomData.chamber_temp) : null;
  const ch_rh = roomOnline ? (roomData.chamber_rh ?? roomData.chamber_humidity) : null;
  const ch_tvoc = roomOnline ? (roomData.chamber_tvoc ?? roomData.tvoc) : null;
  const ch_eco2 = roomOnline ? (roomData.chamber_eco2 ?? roomData.eco2) : null;
  const exhaustOn = !!air.exhaust;

  let chamberStatus = "等待读数";
  let chamberStatusCls = "text-base-content/50 font-medium";
  if (!roomOnline) {
    chamberStatus = roomHours != null ? `探头离线 (未更新约 ${roomHours} 小时)` : "探头离线";
    chamberStatusCls = "text-base-content/50 font-medium";
  } else if (exhaustOn) {
    chamberStatus = "排风/循环运行中";
    chamberStatusCls = "text-info font-semibold";
  } else if (ch_t != null && ch_t > 45) {
    chamberStatus = "高温预警 (>45℃)";
    chamberStatusCls = "text-warning font-semibold";
  } else if (ch_t != null) {
    chamberStatus = `当前仓温 ${ch_t} ℃`;
    chamberStatusCls = "text-base-content/80 font-medium";
  } else if (ch_tvoc != null) {
    if (ch_tvoc > 300) {
      chamberStatus = `气相关注 (${ch_tvoc} ppb) · 仓温待加装SHT`;
      chamberStatusCls = "text-warning font-semibold";
    } else {
      chamberStatus = `气相良好 (${ch_tvoc} ppb) · 仓温待加装SHT`;
      chamberStatusCls = "text-success font-semibold";
    }
  }

  return {
    now,
    formatAge,
    printer: {
      text: printerText,
      badge: printerBadge,
      isPrinting,
      loadedFilament,
      gcode,
    },
    room: {
      name: "打印房间",
      node: "Node A",
      online: roomOnline,
      fresh: roomFresh,
      isOnline: roomOnline,
      hasCache: roomHasCache,
      ageSec: roomAge,
      ageStr: roomFreshInfo.ageText,
      hours: roomHours,
      ts: roomTs,
      status: roomStatus,
      statusCls: roomStatusCls,
      diffStr: roomDiffStr,
      pm25,
      pm1,
      pm10,
      t_c: room_t != null ? Number(room_t) : null,
      rh: room_rh != null ? Number(room_rh) : null,
      presence,
    },
    mobile: {
      name: "移动测点",
      node: "Node B",
      online: mobFresh,
      fresh: mobFresh,
      ageSec: mobAge,
      ageStr: formatAge(mobAge),
      hours: mobHours,
      ts: mobTs,
      location: mobLocation,
      status: mobStatus,
      statusCls: mobStatusCls,
      tvoc: mob_tvoc_raw,
      eco2: mob_eco2,
      aqi: mob_aqi,
      pm25: mob_pm25,
      pm10: mob_pm10,
      pm1: mob_pm1,
      t_c: mob_t != null ? Number(mob_t) : null,
      rh: mob_rh != null ? Number(mob_rh) : null,
    },
    chamber: {
      name: "打印仓内",
      node: "Node A",
      online: roomFresh,
      fresh: roomFresh,
      hasCache: roomHasCache,
      ageSec: roomAge,
      ageStr: formatAge(roomAge),
      ts: roomTs,
      status: chamberStatus,
      statusCls: chamberStatusCls,
      t_c: ch_t != null ? Number(ch_t) : null,
      rh: ch_rh != null ? Number(ch_rh) : null,
      tvoc: ch_tvoc != null ? Number(ch_tvoc) : null,
      eco2: ch_eco2 != null ? Number(ch_eco2) : null,
      exhaustOn,
    },
  };
}

function prepareSeriesWithGaps(points, maxGapSec = 180) {
  if (!points || !points.length) return [];
  const sorted = points.slice().sort((a, b) => a[0] - b[0]);
  const out = [];
  for (let i = 0; i < sorted.length; i++) {
    if (i > 0 && sorted[i][0] - sorted[i - 1][0] > maxGapSec * 1000) {
      out.push([sorted[i - 1][0] + 1000, null]);
    }
    out.push(sorted[i]);
  }
  return out;
}

function extractPrintIntervals(asc, minMs, maxMs) {
  const rows = asc
    .filter((r) => r.ts * 1000 >= minMs - 300000 && r.ts * 1000 <= maxMs)
    .sort((a, b) => a.ts - b.ts);

  const intervals = [];
  let cur = null;

  for (let i = 0; i < rows.length; i++) {
    const r = rows[i];
    const ts = r.ts * 1000;
    const isP = !!(r.data && r.data.printing);
    // 进料耗材取打印时段内样本上盖的章（入库时刻记录），首条为准
    const fil = String((r.data && r.data.filament) || "").replace(" (最近装载)", "");
    const filColor = String((r.data && r.data.filament_color) || "");

    if (isP) {
      if (!cur) {
        cur = { start: ts, end: ts, fil, filColor };
      } else {
        if (ts - cur.end <= 240 * 1000) {
          cur.end = ts;
          if (!cur.fil && fil) { cur.fil = fil; cur.filColor = filColor; }
        } else {
          if (cur.end > cur.start) intervals.push(cur);
          else intervals.push({ start: cur.start, end: cur.start + 60000, fil: cur.fil, filColor: cur.filColor });
          cur = { start: ts, end: ts, fil, filColor };
        }
      }
    } else {
      if (cur) {
        if (cur.end > cur.start) intervals.push(cur);
        else intervals.push({ start: cur.start, end: cur.start + 60000, fil: cur.fil, filColor: cur.filColor });
        cur = null;
      }
    }
  }

  if (cur) {
    if (cur.end > cur.start) intervals.push(cur);
    else intervals.push({ start: cur.start, end: Math.min(maxMs, cur.start + 60000), fil: cur.fil, filColor: cur.filColor });
  }

  return intervals
    .map((it) => ({
      start: Math.max(minMs, it.start),
      end: Math.min(maxMs, it.end),
      fil: it.fil || "",
      filColor: it.filColor || "",
    }))
    .filter((it) => it.end > it.start);
}

function extractPresenceIntervals(asc, minMs, maxMs) {
  // 只过滤房间测点 A 的上报，B 没有雷达传感器绝不能用来代表房间无人
  const rows = asc
    .filter((r) => (r.zone === "room" || !r.zone) && r.ts * 1000 >= minMs - 300000 && r.ts * 1000 <= maxMs)
    .sort((a, b) => a.ts - b.ts);

  const hasField = rows.some((r) => r.data && (r.data.presence !== undefined || r.data.human_occupied !== undefined));
  if (!hasField) {
    return { intervals: [], hasHistory: false };
  }

  const intervals = [];
  let cur = null;

  for (let i = 0; i < rows.length; i++) {
    const r = rows[i];
    const ts = r.ts * 1000;
    const isPres = !!(r.data && (r.data.presence === true || r.data.presence === 1 || r.data.human_occupied === true));

    if (isPres) {
      if (!cur) {
        cur = { start: ts, end: ts };
      } else {
        if (ts - cur.end <= 240 * 1000) {
          cur.end = ts;
        } else {
          if (cur.end > cur.start) intervals.push(cur);
          else intervals.push({ start: cur.start, end: cur.start + 60000 });
          cur = { start: ts, end: ts };
        }
      }
    } else {
      if (cur) {
        if (cur.end > cur.start) intervals.push(cur);
        else intervals.push({ start: cur.start, end: cur.start + 60000 });
        cur = null;
      }
    }
  }

  if (cur) {
    if (cur.end > cur.start) intervals.push(cur);
    else intervals.push({ start: cur.start, end: Math.min(maxMs, cur.start + 60000) });
  }

  const clipped = intervals
    .map((it) => ({
      start: Math.max(minMs, it.start),
      end: Math.min(maxMs, it.end),
    }))
    .filter((it) => it.end > it.start);

  return { intervals: clipped, hasHistory: true };
}

function findPeak(points) {
  if (!points || !points.length) return null;
  let max = null;
  for (const p of points) {
    if (!p || p[1] == null || isNaN(p[1])) continue;
    if (!max || p[1] > max.val) {
      max = { ts: p[0], val: p[1] };
    }
  }
  return max;
}

function calculate30MinTrend(points, nowMs, isFresh, unit = "") {
  if (!isFresh) {
    return { text: "近 30 分钟无新样本", cls: "text-base-content/40", diffStr: "" };
  }
  if (!points || !points.length) {
    return { text: "近 30 分钟无新样本", cls: "text-base-content/40", diffStr: "无样本" };
  }
  const halfHourAgo = nowMs - 30 * 60 * 1000;
  const recent = points.filter((p) => p && p[1] != null && p[0] >= halfHourAgo);
  if (recent.length < 2) {
    return { text: "近 30 分钟无新样本", cls: "text-base-content/40", diffStr: "样本不足" };
  }
  const first = recent[0][1];
  const last = recent[recent.length - 1][1];
  const diff = Math.round((last - first) * 10) / 10;
  const absDiff = Math.abs(diff);

  if (absDiff < 0.5) {
    return { text: "平稳 ±0", cls: "text-base-content/70", diffStr: `波动 < 0.5 ${unit}` };
  }
  if (diff > 0) {
    return { text: `上升 +${diff} ${unit} ↑`, cls: "text-warning font-semibold", diffStr: `从 ${first} 升至 ${last}` };
  }
  return { text: `下降 ${diff} ${unit} ↓`, cls: "text-success font-semibold", diffStr: `从 ${first} 降至 ${last}` };
}

function formatTime(tsMs) {
  if (!tsMs) return "—";
  const d = new Date(tsMs);
  const hh = String(d.getHours()).padStart(2, "0");
  const mm = String(d.getMinutes()).padStart(2, "0");
  return `${hh}:${mm}`;
}

function formatAirXAxis(value, rangeMin) {
  const d = new Date(value);
  const hh = String(d.getHours()).padStart(2, "0");
  const mm = String(d.getMinutes()).padStart(2, "0");
  const timeStr = `${hh}:${mm}`;

  if (rangeMin > 720) {
    if (d.getHours() === 0 && d.getMinutes() === 0) {
      return `${d.getMonth() + 1}/${d.getDate()} 00:00`;
    }
  }
  return timeStr;
}

function buildAirTooltip(dark, printIntervals, presenceRes) {
  return {
    trigger: "axis",
    axisPointer: {
      type: "cross",
      label: { backgroundColor: dark ? "#333" : "#6a7985" },
    },
    formatter: function (params) {
      if (!params || !params.length) return "";
      const timeMs = params[0].value ? params[0].value[0] : params[0].axisValue;
      const d = new Date(timeMs);
      const hh = String(d.getHours()).padStart(2, "0");
      const mm = String(d.getMinutes()).padStart(2, "0");
      const ss = String(d.getSeconds()).padStart(2, "0");
      let html = `<div class="font-mono text-xs pb-1 mb-1 border-b border-base-content/10 font-bold">${hh}:${mm}:${ss}</div>`;

      // 提示背景事件
      const hitP = printIntervals.find((it) => timeMs >= it.start && timeMs <= it.end);
      if (hitP) {
        const dotColor = hitP.filColor ? esc(hitP.filColor) : "#10b981";
        html += `<div class="text-[11px] font-semibold mb-0.5 flex items-center gap-1.5"><span class="inline-block w-2.5 h-2.5 rounded-full border border-base-content/25 flex-shrink-0" style="background-color:${dotColor}"></span><span class="text-emerald-500 font-semibold">打印区活动中 (A1)</span>${hitP.fil ? `<span class="opacity-80">· ${esc(hitP.fil)}</span>` : ""}</div>`;
      }
      if (presenceRes && presenceRes.hasHistory) {
        const isPres = presenceRes.intervals.some((it) => timeMs >= it.start && timeMs <= it.end);
        if (isPres) {
          html += `<div class="text-[11px] text-pink-500 font-semibold mb-1">● 打印房间有人在场</div>`;
        }
      }

      params.forEach((p) => {
        if (p.value && p.value[1] != null) {
          const unit = p.seriesName.includes("温度") || p.seriesName.includes("仓温")
            ? "℃"
            : (p.seriesName.includes("湿度") ? "%" : (p.seriesName.includes("TVOC") ? "ppb" : "µg/m³"));
          html += `<div class="text-xs flex items-center justify-between gap-4">
            <span style="color:${esc(p.color)}">● ${esc(p.seriesName)}:</span>
            <b class="font-mono">${esc(p.value[1])} ${esc(unit)}</b>
          </div>`;
        }
      });
      return html;
    },
  };
}

function parseHexRgb(hex) {
  const c = String(hex || "").replace("#", "");
  if (c.length < 6) return null;
  const r = parseInt(c.slice(0, 2), 16), g = parseInt(c.slice(2, 4), 16), b = parseInt(c.slice(4, 6), 16);
  if ([r, g, b].some((v) => isNaN(v))) return null;
  return { r, g, b };
}

function hexRgba(hex, alpha) {
  const rgb = parseHexRgb(hex);
  if (!rgb) return "";
  return `rgba(${rgb.r}, ${rgb.g}, ${rgb.b}, ${alpha})`;
}

// A1 打印时段背景带：按该时段进料耗材着色并标注名称（解决纯白/超浅色及深色耗材在亮暗主题下的对比度缺失问题）
function printMarkAreaData(printIntervals, dark) {
  const data = [];
  (printIntervals || []).forEach((it) => {
    const filName = it.fil ? it.fil.trim() : "A1 打印";
    const rgb = parseHexRgb(it.filColor);

    let bgTint = "rgba(34, 197, 94, 0.16)";
    let borderTint = "rgba(34, 197, 94, 0.50)";
    let textCol = dark ? "#4ade80" : "#15803d";
    let prefix = "● ";

    if (rgb) {
      const lum = 0.299 * rgb.r + 0.587 * rgb.g + 0.114 * rgb.b;
      if (lum >= 200) {
        // 白色 / 极浅色耗材（如余兄弟 PETG Basic #FFFFFF）
        prefix = "⚪ ";
        if (dark) {
          bgTint = "rgba(255, 255, 255, 0.22)";
          borderTint = "rgba(255, 255, 255, 0.65)";
          textCol = "#ffffff";
        } else {
          // 浅色模式折线图为白底，使用温润浅石板灰衬托白耗材，边框用清晰深灰虚线
          bgTint = "rgba(203, 213, 225, 0.50)";
          borderTint = "rgba(100, 116, 139, 0.75)";
          textCol = "#1e293b";
        }
      } else if (lum <= 40) {
        // 黑色 / 极深色耗材
        prefix = "⚫ ";
        if (dark) {
          bgTint = "rgba(0, 0, 0, 0.45)";
          borderTint = "rgba(148, 163, 184, 0.60)";
          textCol = "#e2e8f0";
        } else {
          bgTint = "rgba(15, 23, 42, 0.20)";
          borderTint = "rgba(15, 23, 42, 0.55)";
          textCol = "#0f172a";
        }
      } else {
        // 彩色耗材（红/蓝/绿/橙/黄/紫等）：使用耗材真实颜色并添加清晰边框
        bgTint = `rgba(${rgb.r}, ${rgb.g}, ${rgb.b}, ${dark ? 0.24 : 0.18})`;
        borderTint = `rgba(${rgb.r}, ${rgb.g}, ${rgb.b}, 0.70)`;
        textCol = dark ? (lum < 100 ? "#93c5fd" : `rgb(${Math.min(255, rgb.r + 40)}, ${Math.min(255, rgb.g + 40)}, ${Math.min(255, rgb.b + 40)})`)
                       : (lum > 160 ? "#0f172a" : `rgb(${Math.max(0, rgb.r - 30)}, ${Math.max(0, rgb.g - 30)}, ${Math.max(0, rgb.b - 30)})`);
      }
    }

    data.push([
      {
        name: prefix + filName,
        xAxis: it.start,
        itemStyle: {
          color: bgTint,
          borderColor: borderTint,
          borderWidth: 1.5,
          borderType: "dashed",
        },
        label: {
          show: true,
          position: "insideTop",
          formatter: prefix + filName,
          color: textCol,
          fontSize: 10,
          fontWeight: 600,
        },
      },
      { xAxis: it.end },
    ]);
  });
  return data;
}

function buildPmChartOption(rangeMin, asc, dark, options = {}) {
  const txt = dark ? "#a0aec0" : "#4a5568";
  const split = dark ? "rgba(255,255,255,0.08)" : "rgba(0,0,0,0.06)";
  const nowMs = Date.now();
  const minTime = nowMs - rangeMin * 60 * 1000;

  const printIntervals = extractPrintIntervals(asc, minTime, nowMs);
  const presenceRes = extractPresenceIntervals(asc, minTime, nowMs);

  const markAreaData = [];
  if (options.showBgPrint !== false && printIntervals.length > 0) {
    markAreaData.push(...printMarkAreaData(printIntervals, dark));
  }
  if (options.showBgPresence !== false && presenceRes.hasHistory && presenceRes.intervals.length > 0) {
    presenceRes.intervals.forEach((it) => {
      markAreaData.push([
        { name: "有人活动", xAxis: it.start, itemStyle: { color: "rgba(236, 72, 153, 0.12)" }, label: { show: false } },
        { xAxis: it.end },
      ]);
    });
  }

  const pm25Points = asc
    .filter((r) => (r.zone === "room" || !r.zone) && r.data?.pm25 != null)
    .map((r) => [r.ts * 1000, Number(r.data.pm25)]);

  const pm1Points = asc
    .filter((r) => (r.zone === "room" || !r.zone) && (r.data?.pm1 != null || r.data?.pm1_0 != null))
    .map((r) => [r.ts * 1000, Number(r.data.pm1 ?? r.data.pm1_0)]);

  const pm10Points = asc
    .filter((r) => (r.zone === "room" || !r.zone) && r.data?.pm10 != null)
    .map((r) => [r.ts * 1000, Number(r.data.pm10)]);

  // 严格从有效真实样本取峰值
  const validPm25 = pm25Points.filter((p) => p && p[1] != null && p[0] >= minTime);
  const peakPm25 = findPeak(validPm25);

  const series = [
    {
      name: "PM2.5",
      type: "line",
      data: prepareSeriesWithGaps(pm25Points, 180),
      showSymbol: false,
      connectNulls: false,
      smooth: true,
      lineStyle: { width: 2.5, color: "#10b981" },
      itemStyle: { color: "#10b981" },
      markLine: {
        symbol: "none",
        silent: true,
        data: [{
          yAxis: 35,
          lineStyle: { color: "#f59e0b", type: "dashed", width: 1.5 },
          label: { position: "end", formatter: "提醒 35 µg/m³", color: "#f59e0b", fontSize: 11 },
        }],
      },
      markPoint: peakPm25 ? {
        data: [{ coord: [peakPm25.ts, peakPm25.val], value: peakPm25.val }],
        symbolSize: 32,
        itemStyle: { color: "#10b981" },
        label: { fontSize: 10, color: "#fff" },
      } : undefined,
      markArea: markAreaData.length > 0 ? {
        silent: true,
        data: markAreaData,
      } : undefined,
    },
  ];

  if (options.showPm1) {
    series.push({
      name: "PM1.0",
      type: "line",
      data: prepareSeriesWithGaps(pm1Points, 180),
      showSymbol: false,
      connectNulls: false,
      smooth: true,
      lineStyle: { width: 1.2, color: "#94a3b8" },
      itemStyle: { color: "#94a3b8" },
    });
  }

  if (options.showPm10) {
    series.push({
      name: "PM10",
      type: "line",
      data: prepareSeriesWithGaps(pm10Points, 180),
      showSymbol: false,
      connectNulls: false,
      smooth: true,
      lineStyle: { width: 1.2, color: "#f97316" },
      itemStyle: { color: "#f97316" },
    });
  }

  return {
    backgroundColor: "transparent",
    legend: { right: 16, top: 0, textStyle: { color: txt, fontSize: 12 }, icon: "round", itemWidth: 12, itemHeight: 4 },
    tooltip: buildAirTooltip(dark, printIntervals, presenceRes),
    // 严格统一绘图区宽度，左75px 右65px，保证三图上下时刻绝对对齐
    grid: [{ left: 75, right: 65, top: 25, bottom: 28, containLabel: false }],
    xAxis: [{
      type: "time",
      min: minTime,
      max: nowMs,
      axisLabel: { color: txt, hideOverlap: true, fontSize: 11, formatter: (val) => formatAirXAxis(val, rangeMin) },
      axisLine: { lineStyle: { color: split } },
      splitLine: { show: false },
    }],
    yAxis: [{
      type: "value",
      min: 0,
      max: (v) => Math.max(40, Math.ceil(((Number.isFinite(v.max) ? v.max : 0) * 1.1) / 5) * 5),
      position: "left",
      axisLabel: { color: txt, formatter: "{value} µg/m³", fontSize: 11 },
      splitLine: { lineStyle: { color: split } },
    }],
    series,
  };
}

function buildTvocChartOption(rangeMin, asc, dark, options = {}) {
  const txt = dark ? "#a0aec0" : "#4a5568";
  const split = dark ? "rgba(255,255,255,0.08)" : "rgba(0,0,0,0.06)";
  const nowMs = Date.now();
  const minTime = nowMs - rangeMin * 60 * 1000;

  const printIntervals = extractPrintIntervals(asc, minTime, nowMs);
  const presenceRes = extractPresenceIntervals(asc, minTime, nowMs);

  const markAreaData = [];
  if (options.showBgPrint !== false && printIntervals.length > 0) {
    markAreaData.push(...printMarkAreaData(printIntervals, dark));
  }
  if (options.showBgPresence !== false && presenceRes.hasHistory && presenceRes.intervals.length > 0) {
    presenceRes.intervals.forEach((it) => {
      markAreaData.push([
        { name: "有人活动", xAxis: it.start, itemStyle: { color: "rgba(236, 72, 153, 0.12)" }, label: { show: false } },
        { xAxis: it.end },
      ]);
    });
  }

  const chPoints = asc
    .filter((r) => (r.zone === "room" || !r.zone) && (r.data?.chamber_tvoc != null || r.data?.tvoc != null))
    .map((r) => [r.ts * 1000, Number(r.data.chamber_tvoc ?? r.data.tvoc)]);

  // 移动测点 B TVOC：严格断线切断，不跨地点串线
  const validCh = chPoints.filter((p) => p && p[1] != null && p[0] >= minTime);
  const peakCh = findPeak(validCh);

  const series = [
    {
      name: "打印仓内 TVOC (Node A)",
      type: "line",
      data: prepareSeriesWithGaps(chPoints, 180),
      showSymbol: false,
      connectNulls: false,
      smooth: true,
      lineStyle: { width: 2.2, color: "#a855f7" },
      itemStyle: { color: "#a855f7" },
      markLine: {
        symbol: "none",
        silent: true,
        data: [{
          yAxis: 220,
          lineStyle: { color: "#f43f5e", type: "dashed", width: 1.5 },
          label: { position: "end", formatter: "提醒 220 ppb", color: "#f43f5e", fontSize: 11 },
        }],
      },
      markPoint: peakCh ? {
        data: [{ coord: [peakCh.ts, peakCh.val], value: peakCh.val }],
        symbolSize: 32,
        itemStyle: { color: "#a855f7" },
        label: { fontSize: 10, color: "#fff" },
      } : undefined,
      markArea: markAreaData.length > 0 ? {
        silent: true,
        data: markAreaData,
      } : undefined,
    },
  ];

  return {
    backgroundColor: "transparent",
    legend: { right: 16, top: 0, textStyle: { color: txt, fontSize: 12 }, icon: "round", itemWidth: 12, itemHeight: 4 },
    tooltip: buildAirTooltip(dark, printIntervals, presenceRes),
    // 严格对齐左75px 右65px
    grid: [{ left: 75, right: 65, top: 25, bottom: 28, containLabel: false }],
    xAxis: [{
      type: "time",
      min: minTime,
      max: nowMs,
      axisLabel: { color: txt, hideOverlap: true, fontSize: 11, formatter: (val) => formatAirXAxis(val, rangeMin) },
      axisLine: { lineStyle: { color: split } },
      splitLine: { show: false },
    }],
    yAxis: [{
      type: "value",
      min: 0,
      max: (v) => Math.max(240, Math.ceil(((Number.isFinite(v.max) ? v.max : 0) * 1.1) / 20) * 20),
      position: "left",
      axisLabel: { color: txt, formatter: "{value} ppb", fontSize: 11 },
      splitLine: { lineStyle: { color: split } },
    }],
    series,
  };
}

// 移动测点 B：TVOC 与温湿度同图，无打印/人员事件背景（事件只代表打印区，与测点 B 位置无关）
function buildMobAirChartOption(rangeMin, asc, dark, options = {}) {
  const txt = dark ? "#a0aec0" : "#4a5568";
  const split = dark ? "rgba(255,255,255,0.08)" : "rgba(0,0,0,0.06)";
  const nowMs = Date.now();
  const minTime = nowMs - rangeMin * 60 * 1000;

  // 移动测点换地点时严格断线，不跨地点串线
  const cutSeries = (pick) => {
    const rows = asc.filter((r) => r.zone === "mobile" && pick(r.data) != null);
    const pts = [];
    let lastLoc = null;
    for (const r of rows) {
      const loc = r.data?.location || "地点未指定";
      const tsMs = r.ts * 1000;
      if (lastLoc !== null && lastLoc !== loc) pts.push([tsMs - 1000, null]);
      pts.push([tsMs, Number(pick(r.data))]);
      lastLoc = loc;
    }
    return pts;
  };

  const mobTvoc = cutSeries((d) => d?.tvoc);
  const mobTemp = cutSeries((d) => d?.t_c);
  const mobRh = cutSeries((d) => d?.rh);

  const series = [
    {
      name: "移动测点 TVOC",
      type: "line",
      yAxisIndex: 0,
      data: prepareSeriesWithGaps(mobTvoc, 180),
      showSymbol: false,
      connectNulls: false,
      smooth: true,
      lineStyle: { width: 2, type: "solid", color: "#06b6d4" },
      itemStyle: { color: "#06b6d4" },
    },
    {
      name: "移动测点 温度",
      type: "line",
      yAxisIndex: 1,
      data: prepareSeriesWithGaps(mobTemp, 180),
      showSymbol: false,
      connectNulls: false,
      smooth: true,
      lineStyle: { width: 1.5, type: "solid", color: "#f59e0b" },
      itemStyle: { color: "#f59e0b" },
    },
    {
      name: "移动测点 湿度",
      type: "line",
      yAxisIndex: 1,
      data: prepareSeriesWithGaps(mobRh, 180),
      showSymbol: false,
      connectNulls: false,
      smooth: true,
      lineStyle: { width: 1.5, type: "dashed", color: "#3b82f6" },
      itemStyle: { color: "#3b82f6" },
    },
  ];

  return {
    backgroundColor: "transparent",
    legend: { right: 16, top: 0, textStyle: { color: txt, fontSize: 12 }, icon: "round", itemWidth: 12, itemHeight: 4 },
    tooltip: buildAirTooltip(dark, [], { intervals: [], hasHistory: false }),
    grid: [{ left: 75, right: 65, top: 25, bottom: 28, containLabel: false }],
    xAxis: [{
      type: "time",
      min: minTime,
      max: nowMs,
      axisLabel: { color: txt, hideOverlap: true, fontSize: 11, formatter: (val) => formatAirXAxis(val, rangeMin) },
      axisLine: { lineStyle: { color: split } },
      splitLine: { show: false },
    }],
    yAxis: [
      {
        type: "value",
        min: 0,
        position: "left",
        axisLabel: { color: txt, formatter: "{value} ppb", fontSize: 11 },
        splitLine: { lineStyle: { color: split } },
      },
      {
        type: "value",
        min: 0,
        max: 100,
        position: "right",
        axisLabel: { color: txt, formatter: "{value}", fontSize: 11 },
        splitLine: { show: false },
      },
    ],
    series,
  };
}

function buildEnvChartOption(rangeMin, asc, dark, options = {}) {
  const txt = dark ? "#a0aec0" : "#4a5568";
  const split = dark ? "rgba(255,255,255,0.08)" : "rgba(0,0,0,0.06)";
  const nowMs = Date.now();
  const minTime = nowMs - rangeMin * 60 * 1000;

  const printIntervals = extractPrintIntervals(asc, minTime, nowMs);
  const presenceRes = extractPresenceIntervals(asc, minTime, nowMs);

  const chTemp = asc
    .filter((r) => (r.zone === "room" || !r.zone) && r.data?.chamber_t_c != null)
    .map((r) => [r.ts * 1000, Number(r.data.chamber_t_c)]);
  const rmTemp = asc
    .filter((r) => (r.zone === "room" || !r.zone) && r.data?.t_c != null)
    .map((r) => [r.ts * 1000, Number(r.data.t_c)]);

  const chRh = asc
    .filter((r) => (r.zone === "room" || !r.zone) && r.data?.chamber_rh != null)
    .map((r) => [r.ts * 1000, Number(r.data.chamber_rh)]);
  const rmRh = asc
    .filter((r) => (r.zone === "room" || !r.zone) && r.data?.rh != null)
    .map((r) => [r.ts * 1000, Number(r.data.rh)]);

  const validChT = chTemp.filter((p) => p && p[1] != null && p[0] >= minTime);
  const peakChT = findPeak(validChT);

  const markAreaData = [];
  if (options.showBgPrint !== false && printIntervals.length > 0) {
    markAreaData.push(...printMarkAreaData(printIntervals, dark));
  }
  if (options.showBgPresence !== false && presenceRes.hasHistory && presenceRes.intervals.length > 0) {
    presenceRes.intervals.forEach((it) => {
      markAreaData.push([
        { name: "有人活动", xAxis: it.start, itemStyle: { color: "rgba(236, 72, 153, 0.12)" }, label: { show: false } },
        { xAxis: it.end },
      ]);
    });
  }

  const series = [
    {
      name: "仓内温度",
      type: "line",
      yAxisIndex: 0,
      data: prepareSeriesWithGaps(chTemp, 180),
      showSymbol: false,
      connectNulls: false,
      smooth: true,
      lineStyle: { width: 2.2, color: "#f59e0b", type: "solid" },
      itemStyle: { color: "#f59e0b" },
      markPoint: peakChT ? {
        data: [{ coord: [peakChT.ts, peakChT.val], value: peakChT.val }],
        symbolSize: 32,
        itemStyle: { color: "#f59e0b" },
        label: { fontSize: 10, color: "#fff" },
      } : undefined,
      markArea: markAreaData.length > 0 ? {
        silent: true,
        data: markAreaData,
      } : undefined,
    },
    {
      name: "房间温度",
      type: "line",
      yAxisIndex: 0,
      data: prepareSeriesWithGaps(rmTemp, 180),
      showSymbol: false,
      connectNulls: false,
      smooth: true,
      lineStyle: { width: 1.5, color: "#ea580c", type: "solid" },
      itemStyle: { color: "#ea580c" },
    },
    {
      name: "仓内湿度",
      type: "line",
      yAxisIndex: 1,
      data: prepareSeriesWithGaps(chRh, 180),
      showSymbol: false,
      connectNulls: false,
      smooth: true,
      lineStyle: { width: 2, color: "#06b6d4", type: "dashed" },
      itemStyle: { color: "#06b6d4" },
    },
    {
      name: "房间湿度",
      type: "line",
      yAxisIndex: 1,
      data: prepareSeriesWithGaps(rmRh, 180),
      showSymbol: false,
      connectNulls: false,
      smooth: true,
      lineStyle: { width: 1.5, color: "#3b82f6", type: "dashed" },
      itemStyle: { color: "#3b82f6" },
    },
  ];

  return {
    backgroundColor: "transparent",
    legend: { right: 16, top: 0, textStyle: { color: txt, fontSize: 12 }, icon: "round", itemWidth: 12, itemHeight: 4 },
    tooltip: buildAirTooltip(dark, printIntervals, presenceRes),
    // 严格对齐左75px 右65px
    grid: [{ left: 75, right: 65, top: 25, bottom: 28, containLabel: false }],
    xAxis: [{
      type: "time",
      min: minTime,
      max: nowMs,
      axisLabel: { color: txt, hideOverlap: true, fontSize: 11, formatter: (val) => formatAirXAxis(val, rangeMin) },
      axisLine: { lineStyle: { color: split } },
      splitLine: { show: false },
    }],
    yAxis: [
      {
        type: "value",
        scale: true,
        position: "left",
        min: (value) => {
          if (!Number.isFinite(value.min) || !Number.isFinite(value.max)) return 0;
          const span = value.max - value.min;
          if (span < 2.0) {
            const mid = (value.max + value.min) / 2;
            return Math.floor((mid - 1.0) * 10) / 10;
          }
          return Math.floor((value.min - 0.5) * 10) / 10;
        },
        max: (value) => {
          if (!Number.isFinite(value.min) || !Number.isFinite(value.max)) return 40;
          const span = value.max - value.min;
          if (span < 2.0) {
            const mid = (value.max + value.min) / 2;
            return Math.ceil((mid + 1.0) * 10) / 10;
          }
          return Math.ceil((value.max + 0.5) * 10) / 10;
        },
        axisLabel: { color: txt, formatter: "{value} ℃", fontSize: 11 },
        splitLine: { lineStyle: { color: split } },
      },
      {
        type: "value",
        min: 0,
        max: 100,
        position: "right",
        axisLabel: { color: txt, formatter: "{value} %", fontSize: 11 },
        splitLine: { show: false },
      },
    ],
    series,
  };
}

async function viewAir(gen) {
  disposeAirChartsOnly();
  pageLoading("正在同步环境观察遥测…");

  let range = Number(localStorage.getItem("pp-air-range")) || 360;
  let showPm1 = localStorage.getItem("pp-air-pm1") === "true";
  let showPm10 = localStorage.getItem("pp-air-pm10") === "true";
  let showBgPrint = localStorage.getItem("pp-air-bg-print") !== "false";
  let showBgPresence = localStorage.getItem("pp-air-bg-pres") !== "false";

  let allRows = [];
  let desk = {};
  try {
    const [rData, dData] = await Promise.all([
      api("/api/air?limit=" + range).catch(() => []),
      api("/api/desk").catch(() => ({})),
    ]);
    allRows = Array.isArray(rData) ? rData : [];
    desk = dData || {};
  } catch (ex) {
    if (gen && gen !== window.__routeGen) return;
    pageError(ex);
    return;
  }
  if ((gen && gen !== window.__routeGen) || route() !== "/air") return;

  const state = {
    rows: allRows,
    desk,
    loadedLimit: range,
    inFlightLimit: 0,
    charts: {},
  };
  window.__airState = state;

  const renderAirView = () => {
    if ((gen && gen !== window.__routeGen) || route() !== "/air" || window.__airState !== state) return;
    disposeAirChartsOnly();

    const rows = state.rows.slice(0, range);
    const telem = parseAirTelemetry(state.desk, rows);
    const asc = rows.slice().reverse();

    const nowMs = Date.now();
    const minMs = nowMs - range * 60 * 1000;

    // 1. 打印房间 PM2.5 统计（仅当前对象、当前指标、选定时间窗）
    const roomPmPoints = asc
      .filter((r) => (r.zone === "room" || !r.zone) && r.data?.pm25 != null && r.ts * 1000 >= minMs)
      .map((r) => [r.ts * 1000, Number(r.data.pm25)]);
    const roomPmPeak = findPeak(roomPmPoints);
    const roomPmTrend = calculate30MinTrend(roomPmPoints, nowMs, telem.room.fresh, "µg/m³");
    const roomPmAvg = roomPmPoints.length ? Math.round(roomPmPoints.reduce((s, p) => s + p[1], 0) / roomPmPoints.length) : null;

    // 2. 移动测点 B TVOC 统计（仅当前对象、当前指标、选定时间窗）
    const mobTvocPoints = asc
      .filter((r) => r.zone === "mobile" && r.data?.tvoc != null && r.ts * 1000 >= minMs)
      .map((r) => [r.ts * 1000, Number(r.data.tvoc)]);
    const mobTvocPeak = findPeak(mobTvocPoints);
    const mobTvocTrend = calculate30MinTrend(mobTvocPoints, nowMs, telem.mobile.fresh, "ppb");

    // 3. 打印仓内温度统计（仅当前对象、当前指标、选定时间窗）
    const chamberTempPoints = asc
      .filter((r) => (r.zone === "room" || !r.zone) && r.data?.chamber_t_c != null && r.ts * 1000 >= minMs)
      .map((r) => [r.ts * 1000, Number(r.data.chamber_t_c)]);
    const chamberTempPeak = findPeak(chamberTempPoints);
    const chamberTempTrend = calculate30MinTrend(chamberTempPoints, nowMs, telem.chamber.fresh, "℃");
    const chamberTempAvg = chamberTempPoints.length ? (chamberTempPoints.reduce((s, p) => s + p[1], 0) / chamberTempPoints.length).toFixed(1) : null;

    const chamberTvocPoints = asc
      .filter((r) => (r.zone === "room" || !r.zone) && (r.data?.chamber_tvoc != null || r.data?.tvoc != null) && r.ts * 1000 >= minMs)
      .map((r) => [r.ts * 1000, Number(r.data.chamber_tvoc ?? r.data.tvoc)]);
    const chamberTvocPeak = findPeak(chamberTvocPoints);

    // 顶层 Header
    const headerHtml = `
      <div class="flex flex-wrap justify-between items-center gap-3 border-b border-base-300/60 pb-3 mb-8">
        <div>
          <h1 class="text-2xl font-bold tracking-tight mb-0.5 flex items-center gap-2">
            ${ppIcon("wind", "w-6 h-6 text-primary")}
            <span>环境观察</span>
          </h1>
          <div class="flex flex-wrap items-center gap-2 mt-1">
            ${telem.room.isOnline
              ? (telem.room.ageSec != null && telem.room.ageSec < 90
                  ? '<span class="badge badge-success badge-sm gap-1 font-medium">● 探头 A 在线</span>'
                  : `<span class="badge badge-success badge-sm gap-1 font-medium">● 探头 A 在线 · ${Math.max(1, Math.floor((telem.room.ageSec || 0) / 60))} 分钟前</span>`)
              : `<span class="badge badge-warning badge-sm gap-1 font-medium">○ 探头 A 离线 · ${esc(telem.room.ageStr)}</span>`}
            ${telem.printer.isPrinting
              ? '<span class="badge badge-primary badge-sm gap-1 font-medium">● 打印机工作中</span>'
              : '<span class="badge badge-ghost badge-sm gap-1 font-medium">○ 打印机待机</span>'}
            ${telem.chamber.exhaustOn
              ? '<span class="badge badge-info badge-sm gap-1 font-medium">● 智能排风开</span>'
              : '<span class="badge badge-ghost badge-sm gap-1 font-medium">○ 智能排风关</span>'}
          </div>
        </div>
        <div class="flex items-center gap-1.5 bg-base-200/80 p-1 rounded-xl border border-base-300/60 shadow-sm" id="air-range-group">
          <button type="button" class="btn btn-xs ${range === 60 ? 'btn-primary shadow-xs' : 'btn-ghost'}" data-air-range="60" aria-pressed="${range === 60 ? 'true' : 'false'}">1 小时</button>
          <button type="button" class="btn btn-xs ${range === 360 ? 'btn-primary shadow-xs' : 'btn-ghost'}" data-air-range="360" aria-pressed="${range === 360 ? 'true' : 'false'}">6 小时</button>
          <button type="button" class="btn btn-xs ${range === 1440 ? 'btn-primary shadow-xs' : 'btn-ghost'}" data-air-range="1440" aria-pressed="${range === 1440 ? 'true' : 'false'}">24 小时</button>
        </div>
      </div>
    `;

    // 观察对象一：打印房间 A (PMS5003 + SHT31)
    const roomCardHtml = statCard({
      icon: ppIcon("flask", "w-3.5 h-3.5 text-primary"),
      title: "打印房间 A",
      status: telem.room.status,
      statusCls: telem.room.statusCls,
      val: telem.room.pm25 != null ? telem.room.pm25 : "—",
      unit: "µg/m³ PM2.5",
      aux: [
        ["提醒差值", telem.room.diffStr],
        ["室温 / 湿度", telem.room.t_c != null ? `${telem.room.t_c} ℃ · ${telem.room.rh} %` : "—"],
        ["人员状态", telem.room.isOnline ? (telem.room.presence ? "有人活动" : "未检出人员") : "探头离线"],
      ],
      meta: `最新采样：${telem.room.ageStr}`,
      badge: { text: "测点 A (PMS5003)", cls: "badge-primary badge-outline" },
    });

    // 观察对象二：移动测点 B (S3 + ENS160 + AHT20 / PMS5003)
    const mobHasTvoc = telem.mobile.tvoc != null;
    const mobHasPm = telem.mobile.pm25 != null;
    const mobCardHtml = statCard({
      icon: ppIcon("wind", "w-3.5 h-3.5 text-secondary"),
      title: "移动测点 B",
      status: telem.mobile.status,
      statusCls: telem.mobile.statusCls,
      val: mobHasTvoc ? telem.mobile.tvoc : (mobHasPm ? telem.mobile.pm25 : "—"),
      valBadge: !telem.mobile.fresh ? { text: "历史", cls: "badge-warning badge-outline" } : null,
      unit: mobHasTvoc ? "ppb TVOC" : (mobHasPm ? "µg/m³ PM2.5" : "—"),
      aux: [
        ["当前位置", telem.mobile.location],
        ["测点颗粒物", mobHasPm ? `${telem.mobile.pm25} µg/m³ (PM10: ${telem.mobile.pm10 ?? '—'})` : (mobHasTvoc ? "未接颗粒传感器" : "—")],
        ["测点温湿", `${telem.mobile.t_c != null ? `${telem.mobile.t_c} ℃ · ${telem.mobile.rh} %` : "—"}${!telem.mobile.fresh ? " (历史)" : ""}`],
        ["数据状态", telem.mobile.fresh ? "实时在线采集中" : "移动端未更新 · 保留最后有效值"],
      ],
      meta: `最后采样：${telem.mobile.ageStr}`,
      badge: { text: "测点 B (便携S3)", cls: "badge-secondary badge-outline" },
    });

    // 观察对象三：打印仓内 A (ESP32-C3 仓内探头)
    const chHasTemp = telem.chamber.t_c != null;
    const chHasTvoc = telem.chamber.tvoc != null;
    const chamberCardHtml = statCard({
      icon: ppIcon("spool", "w-3.5 h-3.5 text-accent"),
      title: "打印仓内 A",
      status: telem.chamber.status,
      statusCls: telem.chamber.statusCls,
      val: chHasTemp ? telem.chamber.t_c : (chHasTvoc ? telem.chamber.tvoc : "—"),
      unit: chHasTemp ? "℃ 仓温" : (chHasTvoc ? "ppb TVOC" : "—"),
      aux: chHasTemp ? [
        ["仓内湿度", telem.chamber.rh != null ? `${telem.chamber.rh} %` : "—"],
        ["仓内 TVOC", telem.chamber.tvoc != null ? `${telem.chamber.tvoc} ppb` : "—"],
        ["关联机台", telem.printer.isPrinting ? "打印中 · Bambu A1" : "空闲待机"],
      ] : [
        ["仓内气相", chHasTvoc ? `${telem.chamber.tvoc} ppb (eCO2: ${telem.chamber.eco2 ?? '—'})` : "—"],
        ["仓内温湿", "待加装 SHT40 并联"],
        ["关联机台", telem.printer.isPrinting ? "打印中 · Bambu A1" : "空闲待机"],
      ],
      meta: `最新采样：${telem.chamber.ageStr}`,
      badge: { text: chHasTemp ? "仓内探头 (SHT40)" : "仓内气相 (ENS160)", cls: "badge-accent badge-outline" },
    });

    // 3 列紧凑指标汇总横条
    const chSummaryTitle = chHasTemp ? "1. 打印仓内温度" : "1. 打印仓内气相 (TVOC)";
    const chValStr = chHasTemp
      ? `${telem.chamber.t_c != null ? esc(telem.chamber.t_c) : '—'} <span class="text-xs font-normal text-base-content/60">℃</span>`
      : (chHasTvoc ? `${esc(telem.chamber.tvoc)} <span class="text-xs font-normal text-base-content/60">ppb</span>` : '—');
    const chPeakStr = chHasTemp
      ? (chamberTempPeak ? `${esc(chamberTempPeak.val)} <span class="text-xs font-normal text-base-content/60">℃</span>` : '—')
      : (chamberTvocPeak ? `${esc(chamberTvocPeak.val)} <span class="text-xs font-normal text-base-content/60">ppb</span>` : '—');
    const chPeakSub = chHasTemp
      ? (chamberTempPeak ? `发生于 ${formatTime(chamberTempPeak.ts)}` : '无峰值')
      : (chamberTvocPeak ? `发生于 ${formatTime(chamberTvocPeak.ts)}` : '选区无数据');
    const chTrend = chHasTemp
      ? chamberTempTrend
      : calculate30MinTrend(chamberTvocPoints, nowMs, telem.chamber.fresh, "ppb");

    const summaryStripHtml = `
      <div class="pp-air-summary-strip">
        <!-- 1. 打印仓内指标 -->
        <div class="pp-air-summary-col">
          <div class="pp-air-summary-col-head">
            <span class="pp-air-summary-col-title">${ppIcon("spool", "w-3.5 h-3.5 text-accent")} ${chSummaryTitle}</span>
            <span class="badge badge-xs ${telem.chamber.exhaustOn ? 'badge-info' : 'badge-ghost'}">${telem.chamber.exhaustOn ? '排风开启' : '排风待机'}</span>
          </div>
          <div class="pp-air-summary-cells">
            <div class="pp-air-cell">
              <span class="pp-air-cell-label">最新采样</span>
              <span class="pp-air-cell-val font-mono text-accent">${chValStr}</span>
              <span class="pp-air-cell-sub">${esc(telem.chamber.ageStr)} · ${telem.room.fresh ? '实时' : '历史'}</span>
            </div>
            <div class="pp-air-cell">
              <span class="pp-air-cell-label">区间峰值</span>
              <span class="pp-air-cell-val font-mono text-accent">${chPeakStr}</span>
              <span class="pp-air-cell-sub">${esc(chPeakSub)}</span>
            </div>
            <div class="pp-air-cell">
              <span class="pp-air-cell-label">近30分钟变化</span>
              <span class="pp-air-cell-val text-sm font-semibold ${chTrend.cls}">${esc(chTrend.text)}</span>
              <span class="pp-air-cell-sub">${esc(chTrend.diffStr || '30分钟窗口')}</span>
            </div>
          </div>
        </div>
        <!-- 2. 打印房间 PM2.5 -->
        <div class="pp-air-summary-col">
          <div class="pp-air-summary-col-head">
            <span class="pp-air-summary-col-title">${ppIcon("flask", "w-3.5 h-3.5 text-primary")} 2. 打印房间 PM2.5</span>
            <span class="badge badge-xs ${telem.room.fresh ? 'badge-success badge-outline' : 'badge-warning badge-outline'}">${telem.room.fresh ? '实时' : '历史'}</span>
          </div>
          <div class="pp-air-summary-cells">
            <div class="pp-air-cell">
              <span class="pp-air-cell-label">最新采样</span>
              <span class="pp-air-cell-val font-mono ${telem.room.pm25 && telem.room.pm25 > 35 ? 'text-warning' : 'text-success'}">${telem.room.pm25 != null ? esc(telem.room.pm25) : '—'} <span class="text-xs font-normal text-base-content/60">µg/m³</span></span>
              <span class="pp-air-cell-sub">${esc(telem.room.ageStr)} · ${telem.room.fresh ? '实时' : '历史'}</span>
            </div>
            <div class="pp-air-cell">
              <span class="pp-air-cell-label">区间峰值</span>
              <span class="pp-air-cell-val font-mono text-warning">${roomPmPeak ? esc(roomPmPeak.val) : '—'} <span class="text-xs font-normal text-base-content/60">µg/m³</span></span>
              <span class="pp-air-cell-sub">${roomPmPeak ? `发生于 ${formatTime(roomPmPeak.ts)}` : '无峰值'}</span>
            </div>
            <div class="pp-air-cell">
              <span class="pp-air-cell-label">近30分钟变化</span>
              <span class="pp-air-cell-val text-sm font-semibold ${roomPmTrend.cls}">${esc(roomPmTrend.text)}</span>
              <span class="pp-air-cell-sub">${esc(roomPmTrend.diffStr || '30分钟窗口')}</span>
            </div>
          </div>
        </div>

        <!-- 3. 移动测点 B TVOC -->
        <div class="pp-air-summary-col">
          <div class="pp-air-summary-col-head">
            <span class="pp-air-summary-col-title">${ppIcon("wind", "w-3.5 h-3.5 text-secondary")} 3. 移动测点 B TVOC</span>
            <span class="badge badge-xs ${telem.mobile.fresh ? 'badge-secondary badge-outline' : 'badge-ghost'}">${telem.mobile.fresh ? '实时' : '未更新'}</span>
          </div>
          <div class="pp-air-summary-cells">
            <div class="pp-air-cell">
              <span class="pp-air-cell-label">最新采样</span>
              <span class="pp-air-cell-val font-mono ${telem.mobile.fresh ? 'text-secondary' : 'text-base-content/60'}">${telem.mobile.tvoc != null ? esc(telem.mobile.tvoc) : '—'} <span class="text-xs font-normal text-base-content/60">ppb</span></span>
              <span class="pp-air-cell-sub">${esc(telem.mobile.ageStr)} · ${telem.mobile.fresh ? '实时' : '历史'}</span>
            </div>
            <div class="pp-air-cell">
              <span class="pp-air-cell-label">区间峰值</span>
              <span class="pp-air-cell-val font-mono text-secondary">${mobTvocPeak ? esc(mobTvocPeak.val) : '—'} <span class="text-xs font-normal text-base-content/60">ppb</span></span>
              <span class="pp-air-cell-sub">${mobTvocPeak ? `发生于 ${formatTime(mobTvocPeak.ts)}` : '选区无数据'}</span>
            </div>
            <div class="pp-air-cell">
              <span class="pp-air-cell-label">近30分钟变化</span>
              <span class="pp-air-cell-val text-sm font-semibold ${mobTvocTrend.cls}">${esc(mobTvocTrend.text)}</span>
              <span class="pp-air-cell-sub">${esc(mobTvocTrend.diffStr || '30分钟窗口')}</span>
            </div>
          </div>
        </div>
      </div>
    `;

    // 共享背景染色控制 HTML
    const bgControlsHtml = `
      <div class="flex items-center gap-2 flex-wrap">
        <label class="cursor-pointer inline-flex items-center gap-1.5 px-2 py-0.5 bg-base-200/50 rounded-lg text-xs hover:bg-base-200 select-none">
          <input type="checkbox" class="checkbox checkbox-xs text-emerald-500 rounded chk-bg-print" aria-label="显示 A1 打印时段背景" ${showBgPrint ? 'checked' : ''} />
          <span class="inline-block w-2.5 h-2.5 rounded bg-emerald-500/25 border border-emerald-500/50"></span>
          <span class="text-base-content/75 text-[11px]">A1 打印时段 (按进料耗材着色)</span>
        </label>
        <label class="cursor-pointer inline-flex items-center gap-1.5 px-2 py-0.5 bg-base-200/50 rounded-lg text-xs hover:bg-base-200 select-none">
          <input type="checkbox" class="checkbox checkbox-xs text-pink-500 rounded chk-bg-pres" aria-label="显示人员在场背景" ${showBgPresence ? 'checked' : ''} />
          <span class="inline-block w-2.5 h-2.5 rounded bg-pink-500/25 border border-pink-500/50"></span>
          <span class="text-base-content/75 text-[11px]">人员在场 (浅粉)</span>
        </label>
      </div>
    `;

    // 模块一：颗粒物观察 (PM 模块)
    const modulePmHtml = `
      <div class="pp-air-module-card">
        <div class="pp-air-module-head">
          <div>
            <div class="pp-air-module-title">
              ${ppIcon("flask", "w-4 h-4 text-primary")}
              <span>颗粒物监测 · 打印房间 (PMS5003)</span>
            </div>
            <div class="text-[11px] text-base-content/50 mt-0.5">
              观察打印活动、人员存在与颗粒物读数的时间对应关系
            </div>
          </div>
          <div class="flex items-center gap-3 flex-wrap">
            <div class="flex items-center gap-2.5 text-xs">
              <label class="cursor-pointer flex items-center gap-1">
                <input type="checkbox" id="chk-pm1" class="checkbox checkbox-xs rounded" ${showPm1 ? 'checked' : ''} />
                <span class="text-base-content/70 text-[11px]">PM1.0</span>
              </label>
              <label class="cursor-pointer flex items-center gap-1">
                <input type="checkbox" id="chk-pm10" class="checkbox checkbox-xs rounded" ${showPm10 ? 'checked' : ''} />
                <span class="text-base-content/70 text-[11px]">PM10</span>
              </label>
            </div>
            ${bgControlsHtml}
            <span class="text-[11px] text-amber-500 font-mono">--- 35 µg/m³ 自定提醒</span>
          </div>
        </div>
        <div id="air-chart-pm" style="height: 320px; width: 100%;"></div>
        <details class="mt-2 text-xs text-base-content/60">
          <summary class="cursor-pointer select-none text-[11px] opacity-75 hover:opacity-100 flex items-center gap-1">
            <span>统计详情（均值 / 样本数 / 阈值）▼</span>
          </summary>
          <div class="p-2.5 mt-1 bg-base-200/40 rounded-xl flex items-center gap-6 flex-wrap font-mono text-[11px]">
            <span>区间均值: <b>${roomPmAvg != null ? `${roomPmAvg} µg/m³` : '—'}</b></span>
            <span>有效样本: <b>${roomPmPoints.length} 笔</b></span>
            <span>自定提醒线: <b>35 µg/m³</b></span>
          </div>
        </details>
      </div>
    `;

    // 模块二：气相物观察 (TVOC 模块)
    const moduleTvocHtml = `
      <div class="pp-air-module-card">
        <div class="pp-air-module-head">
          <div>
            <div class="pp-air-module-title">
              ${ppIcon("wind", "w-4 h-4 text-purple-500")}
              <span>气相物监测 · 打印仓内 (C3)</span>
            </div>
            <div class="text-[11px] text-base-content/50 mt-0.5">
              背景标示打印区事件（A1 打印时段 / 人员在场），观察打印活动对仓内 TVOC 的影响
            </div>
          </div>
          <div class="flex items-center gap-3 flex-wrap">
            ${bgControlsHtml}
            <span class="text-[11px] text-rose-500 font-mono">--- 220 ppb 自定提醒</span>
          </div>
        </div>
        <div id="air-chart-tvoc" style="height: 300px; width: 100%;"></div>
        <details class="mt-2 text-xs text-base-content/60">
          <summary class="cursor-pointer select-none text-[11px] opacity-75 hover:opacity-100 flex items-center gap-1">
            <span>统计详情（仓内均值 / 样本数）▼</span>
          </summary>
          <div class="p-2.5 mt-1 bg-base-200/40 rounded-xl flex items-center gap-6 flex-wrap font-mono text-[11px]">
            <span>仓内 TVOC 均值: <b>${chamberTvocPoints.length ? Math.round(chamberTvocPoints.reduce((s, p) => s + p[1], 0) / chamberTvocPoints.length) : '—'} ppb</b> (${chamberTvocPoints.length} 笔)</span>
            <span>自定提醒线: <b>220 ppb</b></span>
          </div>
        </details>
      </div>

      <div class="pp-air-module-card">
        <div class="pp-air-module-head">
          <div>
            <div class="pp-air-module-title">
              ${ppIcon("wind", "w-4 h-4 text-secondary")}
              <span>气相物监测 · 移动测点 B (${esc(telem.mobile.location)})</span>
            </div>
            <div class="text-[11px] text-base-content/50 mt-0.5">
              左轴 TVOC (ppb) · 右轴温度 (℃) 与相对湿度 (%) 共轴 · 离线期间断线保持真实间隙
            </div>
          </div>
          <span class="text-[11px] text-base-content/40 font-mono">无事件背景标示</span>
        </div>
        <div id="air-chart-mob" style="height: 300px; width: 100%;"></div>
        <details class="mt-2 text-xs text-base-content/60">
          <summary class="cursor-pointer select-none text-[11px] opacity-75 hover:opacity-100 flex items-center gap-1">
            <span>统计详情（移动测点样本）▼</span>
          </summary>
          <div class="p-2.5 mt-1 bg-base-200/40 rounded-xl flex items-center gap-6 flex-wrap font-mono text-[11px]">
            <span>移动测点有效样本: <b>${mobTvocPoints.length} 笔</b> (${telem.mobile.fresh ? '实时' : esc(telem.mobile.status)})</span>
            <span>TVOC 区间均值: <b>${mobTvocPoints.length ? Math.round(mobTvocPoints.reduce((s, p) => s + p[1], 0) / mobTvocPoints.length) : '—'} ppb</b></span>
          </div>
        </details>
      </div>
    `;

    // 模块三：温湿度与机箱工况 (环境模块)
    const moduleEnvHtml = `
      <div class="pp-air-module-card">
        <div class="pp-air-module-head">
          <div>
            <div class="pp-air-module-title">
              ${ppIcon("flame", "w-4 h-4 text-amber-500")}
              <span>温湿度与环境平衡 · 仓内 vs 房间</span>
            </div>
            <div class="text-[11px] text-base-content/50 mt-0.5">
              左轴温度 (实线 · ℃) · 右轴相对湿度 (虚线 · %) · 观察加热与通风状态下的温湿平衡
            </div>
          </div>
          <div class="flex items-center gap-3 flex-wrap">
            ${bgControlsHtml}
          </div>
        </div>
        <div id="air-chart-env" style="height: 320px; width: 100%;"></div>
        <details class="mt-2 text-xs text-base-content/60">
          <summary class="cursor-pointer select-none text-[11px] opacity-75 hover:opacity-100 flex items-center gap-1">
            <span>统计详情（温湿度均值明细）▼</span>
          </summary>
          <div class="p-2.5 mt-1 bg-base-200/40 rounded-xl flex items-center gap-6 flex-wrap font-mono text-[11px]">
            <span>仓内均温: <b>${chamberTempAvg != null ? `${chamberTempAvg} ℃` : '—'}</b></span>
            <span>仓内样本: <b>${chamberTempPoints.length} 笔</b></span>
          </div>
        </details>
      </div>
    `;

    // 模块四：折叠原始明细
    const rawTableHtml = `
      <details class="card bg-base-100 border border-base-300/80 p-4 shadow-sm rounded-2xl mb-8">
        <summary class="flex items-center justify-between cursor-pointer select-none font-semibold text-sm">
          <div class="flex flex-wrap items-center gap-2">
            <span>📋</span>
            <span>传感器采样流水明细</span>
            <span class="text-xs text-base-content/50 font-mono font-normal">（默认折叠 · 显示最近 20 笔记录 · 共 ${rows.length} 条）</span>
          </div>
          <span class="text-xs text-primary font-normal whitespace-nowrap">展开/收起 ▼</span>
        </summary>
        <div class="overflow-x-auto mt-3 pt-3 border-t border-base-200" tabindex="0" role="region" aria-label="传感器采样流水明细">
          <table class="table table-zebra table-sm w-full font-mono text-xs">
            <thead>
              <tr class="text-base-content/70">
                <th class="whitespace-nowrap">时间</th>
                <th class="whitespace-nowrap">测点区域</th>
                <th class="whitespace-nowrap">地点</th>
                <th class="whitespace-nowrap">仓内温湿</th>
                <th class="whitespace-nowrap">房间温湿</th>
                <th class="whitespace-nowrap">PM2.5</th>
                <th class="whitespace-nowrap">PM1/10</th>
                <th class="whitespace-nowrap">TVOC</th>
                <th class="whitespace-nowrap">eCO₂等效</th>
                <th class="whitespace-nowrap">机台状态</th>
              </tr>
            </thead>
            <tbody>
              ${rows.slice(0, 20).map((r) => {
                const x = r.data || {};
                const pr = x.printing == null ? "—" : (x.printing ? '<span class="badge badge-success badge-xs">打印中</span>' : '<span class="badge badge-ghost badge-xs">空闲</span>');
                const zLabel = r.zone === "mobile" ? "移动测点B" : (r.zone === "room" ? "打印房间A" : (r.zone || "—"));
                return `<tr>
                  <td class="whitespace-nowrap">${esc(new Date(r.ts * 1000).toLocaleTimeString())}</td>
                  <td class="whitespace-nowrap"><span class="badge ${r.zone === "mobile" ? "badge-primary badge-outline" : "badge-ghost"} badge-xs">${esc(zLabel)}</span></td>
                  <td class="whitespace-nowrap">${esc(x.location || "—")}</td>
                  <td class="whitespace-nowrap">${x.chamber_t_c != null ? `${esc(x.chamber_t_c)}℃ / ${esc(x.chamber_rh ?? "—")}%` : "—"}</td>
                  <td class="whitespace-nowrap">${x.t_c != null ? `${esc(x.t_c)}℃ / ${esc(x.rh ?? "—")}%` : "—"}</td>
                  <td class="whitespace-nowrap font-bold ${x.pm25 && Number(x.pm25) > 35 ? "text-warning" : "text-success"}">${esc(x.pm25 ?? "—")}</td>
                  <td class="whitespace-nowrap">${x.pm1 != null ? `${esc(x.pm1)}/${esc(x.pm10 ?? "—")}` : "—"}</td>
                  <td class="whitespace-nowrap">${x.tvoc != null ? `${esc(x.tvoc)} ppb` : "—"}</td>
                  <td class="whitespace-nowrap">${x.eco2 != null ? `${esc(x.eco2)} ppm` : "—"}</td>
                  <td class="whitespace-nowrap">${pr}${x.filament ? ` <span class="text-base-content/50">${esc(x.filament)}</span>` : ""}</td>
                </tr>`;
              }).join("")}
            </tbody>
          </table>
        </div>
      </details>
    `;

    // 拼接全页 HTML
    $("#page").innerHTML = `
      <div class="pp-air-container">
        ${headerHtml}
        <div class="grid grid-cols-1 md:grid-cols-3 gap-4 mb-5">
          ${chamberCardHtml}
          ${roomCardHtml}
          ${mobCardHtml}
        </div>
        ${summaryStripHtml}
        ${modulePmHtml}
        ${moduleTvocHtml}
        ${moduleEnvHtml}
        ${rawTableHtml}
      </div>
    `;

    const applyChartsOptions = () => {
      if (!window.echarts) return;
      const dark = document.documentElement.getAttribute("data-theme") === "dark";
      if (state.charts.pm && !state.charts.pm.isDisposed()) {
        state.charts.pm.setOption(buildPmChartOption(range, asc, dark, { showPm1, showPm10, showBgPrint, showBgPresence }), true);
      }
      if (state.charts.tvoc && !state.charts.tvoc.isDisposed()) {
        state.charts.tvoc.setOption(buildTvocChartOption(range, asc, dark, { mobLocation: telem.mobile.location, showBgPrint, showBgPresence }), true);
      }
      if (state.charts.mob && !state.charts.mob.isDisposed()) {
        state.charts.mob.setOption(buildMobAirChartOption(range, asc, dark, { mobLocation: telem.mobile.location }), true);
      }
      if (state.charts.env && !state.charts.env.isDisposed()) {
        state.charts.env.setOption(buildEnvChartOption(range, asc, dark, { showBgPrint, showBgPresence }), true);
      }
    };
    window.__airRedrawCharts = applyChartsOptions;

    // 绑定时间跨度按钮 (1h / 6h / 24h)：防重复请求，已覆盖时间窗零请求重绘
    document.querySelectorAll("[data-air-range]").forEach((b) => {
      b.onclick = async () => {
        const nextRange = Number(b.dataset.airRange);
        if (!nextRange || nextRange === range || state.inFlightLimit === nextRange) return;
        localStorage.setItem("pp-air-range", String(nextRange));
        if (nextRange <= state.loadedLimit) {
          range = nextRange;
          renderAirView();
          return;
        }
        state.inFlightLimit = nextRange;
        b.classList.add("btn-disabled");
        try {
          const rData = await api("/api/air?limit=" + nextRange);
          if ((gen && gen !== window.__routeGen) || route() !== "/air" || window.__airState !== state) return;
          if (Array.isArray(rData)) {
            state.rows = rData;
            state.loadedLimit = Math.max(state.loadedLimit, nextRange);
          }
          range = nextRange;
          renderAirView();
        } catch (ex) {
          toast(ex.message || String(ex), "error");
        } finally {
          state.inFlightLimit = 0;
          b.classList.remove("btn-disabled");
        }
      };
    });

    // 绑定颗粒子开关 (PM1 / PM10)：原地刷新图表，不重复拉取 /api/air
    const chk1 = document.getElementById("chk-pm1");
    const chk10 = document.getElementById("chk-pm10");
    if (chk1) {
      chk1.onchange = () => {
        showPm1 = chk1.checked;
        localStorage.setItem("pp-air-pm1", showPm1 ? "true" : "false");
        applyChartsOptions();
      };
    }
    if (chk10) {
      chk10.onchange = () => {
        showPm10 = chk10.checked;
        localStorage.setItem("pp-air-pm10", showPm10 ? "true" : "false");
        applyChartsOptions();
      };
    }

    // 绑定背景图例开关：三卡同步状态并原地更新图表，零网络请求
    document.querySelectorAll(".chk-bg-print").forEach((chk) => {
      chk.onchange = () => {
        showBgPrint = chk.checked;
        localStorage.setItem("pp-air-bg-print", showBgPrint ? "true" : "false");
        document.querySelectorAll(".chk-bg-print").forEach((el) => { el.checked = showBgPrint; });
        applyChartsOptions();
      };
    });
    document.querySelectorAll(".chk-bg-pres").forEach((chk) => {
      chk.onchange = () => {
        showBgPresence = chk.checked;
        localStorage.setItem("pp-air-bg-pres", showBgPresence ? "true" : "false");
        document.querySelectorAll(".chk-bg-pres").forEach((el) => { el.checked = showBgPresence; });
        applyChartsOptions();
      };
    });

    // 初始化模块图表并统一联动
    if (window.echarts) {
      window.__airCharts = [];
      state.charts = {};
      const elPm = document.getElementById("air-chart-pm");
      const elTvoc = document.getElementById("air-chart-tvoc");
      const elMob = document.getElementById("air-chart-mob");
      const elEnv = document.getElementById("air-chart-env");

      if (elPm) { state.charts.pm = echarts.init(elPm); window.__airCharts.push(state.charts.pm); }
      if (elTvoc) { state.charts.tvoc = echarts.init(elTvoc); window.__airCharts.push(state.charts.tvoc); }
      if (elMob) { state.charts.mob = echarts.init(elMob); window.__airCharts.push(state.charts.mob); }
      if (elEnv) { state.charts.env = echarts.init(elEnv); window.__airCharts.push(state.charts.env); }

      applyChartsOptions();

      if (window.__airCharts.length > 1) {
        try { echarts.connect(window.__airCharts); } catch {}
      }

      if (!window.__airResizeHooked) {
        window.__airResizeHooked = true;
        window.addEventListener("resize", () => {
          if (window.__airCharts && Array.isArray(window.__airCharts)) {
            window.__airCharts.forEach((c) => { try { c.resize(); } catch {} });
          }
        });
      }
    }
  };

  renderAirView();
}


async function resolveServerIp(onLateIp) {
  const parseValidIp = (raw) => {
    if (!raw) return "";
    let s = String(raw).trim();
    if (s.startsWith("{")) {
      try {
        const j = JSON.parse(s);
        s = String(j.ip || j.address || j.data || "").trim();
      } catch {}
    }
    if (/^(?:\d{1,3}\.){3}\d{1,3}$/.test(s)) return s;
    if (/^[0-9a-fA-F:]{3,45}$/.test(s) && s.includes(":")) return s;
    return "";
  };

  const host = String(window.location.hostname || "").trim();
  const isLocalHost = !host || host === "localhost" || host === "127.0.0.1" || host === "::1" || host.endsWith(".local");
  const hostAsIp = !isLocalHost ? parseValidIp(host) : "";

  const fromApi = fetch("/api/server-ip", { credentials: "include" })
    .then((r) => (r.ok ? r.text() : ""))
    .then(parseValidIp)
    .catch(() => "");

  fromApi.then((apiIp) => {
    if (apiIp) {
      window.__cachedServerIp = apiIp;
      if (typeof onLateIp === "function") onLateIp(apiIp);
    }
  });

  if (window.__cachedServerIp) return window.__cachedServerIp;

  const fromDoh = (!isLocalHost && !hostAsIp)
    ? fetch("https://dns.alidns.com/resolve?name=" + encodeURIComponent(host) + "&type=1")
        .then((r) => (r.ok ? r.json() : null))
        .then((j) => {
          const ans = Array.isArray(j?.Answer) ? j.Answer.find((a) => a && a.type === 1 && parseValidIp(a.data)) : null;
          return ans ? parseValidIp(ans.data) : "";
        })
        .catch(() => "")
    : Promise.resolve("");

  fromDoh.then((dohIp) => {
    if (dohIp && !window.__cachedServerIp) {
      window.__cachedServerIp = dohIp;
      if (typeof onLateIp === "function") onLateIp(dohIp);
    }
  });

  const ip = await Promise.race([
    fromApi.then((v) => v || hostAsIp || fromDoh),
    new Promise((resolve) => setTimeout(async () => resolve(window.__cachedServerIp || hostAsIp || (await fromDoh) || ""), 1200)),
  ]);
  if (ip && !window.__cachedServerIp) window.__cachedServerIp = ip;
  return ip || window.__cachedServerIp || "";
}

async function viewSettings(me, gen) {
  $("#page").classList.add("page-wide");
  pageLoading("正在打开设置…");

  const updateWecomIpDom = (ip) => {
    if (!ip || (gen && gen !== window.__routeGen) || route() !== "/settings") return;
    const el = document.getElementById("wecom-server-ip");
    if (el) el.textContent = ip;
  };
  const ipFlow = resolveServerIp(updateWecomIpDom);

  let s;
  try {
    s = await api("/api/settings");
  } catch (ex) {
    if (gen && gen !== window.__routeGen) return;
    pageError(ex);
    return;
  }
  if ((gen && gen !== window.__routeGen) || route() !== "/settings") return;

  const hookUrl = window.location.protocol + "//" + window.location.host + "/api/wecom/verify";
  const serverIp = (await ipFlow) || window.__cachedServerIp || "你的服务器公网IP";

  // 提前初始化可变状态，确保 collect() 在任意时刻被任何卡片按钮调用都 100% 完整无丢字段
  let ewActs = Array.isArray(s.ewelink?.actuators) ? s.ewelink.actuators.map((a) => ({ ...a })) : [];
  window.__ewActs = ewActs;
  let wPlace = (s.weather?.lat || s.weather?.lon || s.weather?.name)
    ? { name: s.weather.name || "", lat: s.weather.lat || 0, lon: s.weather.lon || 0 }
    : null;

  const cardSite = card(`
      <h2 class="card-title text-base font-bold flex items-center gap-1.5 mb-2">
        <span>🌐</span> 站点与管理员账号
      </h2>
      <div class="row cols-2">
        ${field("站点名称", inputEl("st", `value="${esc(s.site.title)}"`))}
        ${field("用户名", inputEl("su", `value="${esc(me.username)}"`))}
        ${field("原密码", inputEl("so", `type="password" placeholder="改密码时必填"`))}
        ${field("新密码", inputEl("sn", `type="password" placeholder="留空不改密码"`))}
      </div>
      <div class="card-actions mt-3">
        <button type="button" class="btn btn-primary btn-sm" id="ssite">保存站点名称</button>
        <button type="button" class="btn btn-ghost btn-sm" id="spw">修改用户名密码</button>
      </div>
    `, "setcat-site");

  const cardBambu = card(`
      <h2 class="card-title text-base font-bold flex items-center gap-1.5 mb-1">
        <span>🖨️</span> 拓竹云账号 (Bambu Cloud)
      </h2>
      <p class="muted text-xs mb-2">拓竹云账号：用于云端状态与识别当前装载的耗材。登录三步：<b>① 保存账号 → ② 发送验证码 → ③ 验证码登录</b>，成功后记住 token，之后免验证。</p>
      <div class="row cols-2">
        ${field("地区", inputEl("br", `value="${esc(s.bambu.region)}"`))}
        ${field("打印机 SN", inputEl("bsn", `value="${esc(s.bambu.printer_sn)}"`))}
        ${field("账号（手机或邮箱）", inputEl("ba", `value="${esc(s.bambu.account)}"`))}
        ${field("密码", inputEl("bp", `type="password" placeholder="不改请留空"`))}
        ${field("短信/邮箱验证码", inputEl("bc", `placeholder="6 位"`))}
        ${field("或粘贴 accessToken", inputEl("btok", `type="password" placeholder="可选，高级用法"`))}
      </div>
      <div class="mt-2 pt-2 border-t border-base-300/50 text-xs muted">局域网直连（打印机与中枢同网段时填写，填了就走本地 8883 不依赖拓竹云）</div>
      <div class="row cols-2 mt-1">
        ${field("打印机局域网 IP", inputEl("blip", `value="${esc(s.bambu.lan_host || "")}" placeholder="如 192.168.1.202，留空走云端"`))}
        ${field("局域网访问码", inputEl("blcode", `type="password" value="${esc(s.bambu.lan_code || "")}" placeholder="打印机屏幕上的访问码，留空保留"`))}
      </div>
      <div class="card-actions flex-wrap mt-3">
        <button type="button" class="btn btn-ghost btn-sm" id="tb">① 保存账号</button>
        <button type="button" class="btn btn-ghost btn-sm" id="bcode">② 发送验证码</button>
        <button type="button" class="btn btn-primary btn-sm" id="bver">③ 验证码登录</button>
        <button type="button" class="btn btn-ghost btn-outline btn-sm" id="btoken">用 Token 登录（备用）</button>
      </div>
    `, "setcat-bambu");

  const cardWeather = card(`
      <h2 class="card-title text-base font-bold flex items-center gap-1.5 mb-1"><span>🌤</span> 天气与温度联动</h2>
      <p class="text-xs muted mb-2">选一个地区，中枢每 15 分钟取一次室外气温（Open-Meteo，免密钥）。室外低于阈值时进入<strong>低温模式</strong>：仓内出风净化器在打印中保持关闭，打印结束后再开启一段时间排气；常温时打印中就开、结束后延时关闭。</p>
      <div class="flex gap-2 mb-2">
        ${inputEl("wq", `placeholder="输入城市 / 区县名，如 深圳、杭州西湖" aria-label="搜索城市或区县名称"`)}
        <button type="button" class="btn btn-primary btn-sm shrink-0" id="wsearch">搜索地区</button>
      </div>
      <div id="wresults" class="mb-2"></div>
      <div id="wstat" class="p-3 rounded-lg bg-base-200/50 border border-base-300/60 text-sm mb-2"></div>
      <div class="row cols-3">
        ${field("低温阈值（°C，低于即低温模式）", inputEl("wcold", `type="number" step="0.5" value="${s.weather?.cold_threshold_c ?? 5}"`))}
        ${field("低温时：打印结束后开启（分钟）", inputEl("wcoldmin", `type="number" value="${s.automations.cold_boost_minutes ?? 20}"`))}
        ${field("常温时：打印结束后延时关闭（分钟）", inputEl("emin", `type="number" value="${s.automations.print_boost_minutes ?? 10}"`))}
      </div>
      <div class="card-actions flex-wrap mt-2">
        <button type="button" class="btn btn-primary btn-sm" id="wsave">保存天气设置</button>
        <button type="button" class="btn btn-ghost btn-sm" id="wtest">立即刷新气温</button>
      </div>
    `, "setcat-weather");

  const cardAI = card(`
      <h2 class="card-title text-base font-bold flex items-center gap-1.5 mb-1">
          <span>🤖</span> 打印异常视觉识别 (Vision API)
      </h2>
      <p class="muted text-xs mb-2">打印中每 20 分钟抓拍一次与上一张对比，由视觉大模型判断是否异常并推送企业微信。支持 OpenAI 兼容格式（ChatGPT、通义千问、SiliconFlow、DeepSeek 等）或 Gemini。</p>
      <div class="row cols-2">
        ${field("接口地址 (Base URL)", inputEl("ai_endpoint", `value="${esc(s.ai?.endpoint || "")}" placeholder="默认: https://api.openai.com/v1"`))}
        ${field("视觉模型名称 (Model)", inputEl("ai_model", `value="${esc(s.ai?.model || "")}" placeholder="默认: gpt-4o-mini 或 qwen-vl-plus / gemini-1.5-flash"`))}
      </div>
      <div class="row cols-2">
        ${field("API Key", inputEl("ai_key", `type="password" value="${esc(s.ai?.api_key || "")}" placeholder="输入视觉模型 API Key (如 sk-...)"`))}
        ${field("AI 令牌（外部系统接入）", inputEl("ait", `value="${esc(s.ai?.token || "")}" placeholder="留空表示保留原值"`))}
      </div>
      <div class="card-actions mt-3">
        <button type="button" class="btn btn-primary btn-sm" id="saveai">保存 AI 设置</button>
        <button type="button" class="btn btn-outline btn-sm" id="ai-mon-test">🖨️ 测试打印监控识别</button>
      </div>
    `, "setcat-ai");

  const cardToken = card(`
      <h2 class="card-title text-base font-bold flex items-center gap-1.5 mb-1">
        <span>🔑</span> 硬件与桌面端令牌
      </h2>
      <p class="muted text-xs mb-2">空气探头（ESP32）与桌面观察端（DeskBadges）各自独立的访问密钥，已脱敏显示——留空保存表示保留原值。</p>
      <div class="space-y-2">
        <div class="flex flex-wrap items-end gap-2">
          <div class="grow min-w-[220px]">${field("空气令牌（ESP32 探头）", inputEl("at", `value="${esc(s.air.token)}" placeholder="留空表示保留原值"`))}</div>
          <button type="button" class="btn btn-xs btn-ghost border border-base-content/15 gap-1 mb-1" id="gen-at">🎲 生成</button>
          <button type="button" class="btn btn-xs btn-primary gap-1 mb-1" id="sv-at">保存</button>
        </div>
        <div class="flex flex-wrap items-end gap-2">
          <div class="grow min-w-[220px]">${field("DeskBadges 令牌（桌面观察端）", inputEl("dt", `value="${esc(s.desk?.token || "")}" placeholder="留空表示保留原值"`))}</div>
          <button type="button" class="btn btn-xs btn-ghost border border-base-content/15 gap-1 mb-1" id="gen-dt">🎲 生成</button>
          <button type="button" class="btn btn-xs btn-primary gap-1 mb-1" id="sv-dt">保存</button>
        </div>
      </div>
    `, "setcat-token");

  const cardPomodoro = card(`
      <h2 class="card-title text-base font-bold flex items-center gap-1.5 mb-1"><span>🍅</span> 番茄钟</h2>
      <p class="text-xs muted mb-2">计时跑在中枢，机台页、手机、Node B 桌面屏幕（第 4 个标签页）都能看和控。阶段结束可推企业微信。</p>
      <div class="row cols-4">
        ${field("专注（分钟）", inputEl("pm_work", `type="number" min="1" value="${s.pomodoro?.work_min ?? 25}"`))}
        ${field("短休息（分钟）", inputEl("pm_break", `type="number" min="1" value="${s.pomodoro?.break_min ?? 5}"`))}
        ${field("长休息（分钟）", inputEl("pm_long", `type="number" min="1" value="${s.pomodoro?.long_break_min ?? 15}"`))}
        ${field("每几个长休息", inputEl("pm_every", `type="number" min="1" value="${s.pomodoro?.long_every ?? 4}"`))}
      </div>
      <label class="label cursor-pointer justify-start gap-2 p-0 mt-1">
        <input type="checkbox" class="toggle toggle-primary toggle-sm" id="pm_notify" ${s.pomodoro?.notify !== false ? "checked" : ""}>
        <span class="label-text text-sm">阶段结束推企业微信（🍅 番茄完成 / ☕ 休息结束）</span>
      </label>
      <div class="card-actions mt-3">
        <button type="button" class="btn btn-primary btn-sm" id="pmsave">保存番茄钟设置</button>
      </div>
    `, "setcat-pomodoro");

  const cardEwelink = card(`
      <h2 class="card-title text-base font-bold flex items-center gap-1.5 mb-1">
        <span>🔌</span> 易微联智能插座 (eWeLink)
      </h2>
      <p class="muted text-xs mb-2">补光灯、净化器等云插座的控制通道，手机 App 不受影响。状态靠实时连接秒级同步；令牌到期自动续期，不用每月重登。</p>
      <div id="ewstat" class="mb-3"></div>
      <div class="row cols-2">
        ${field("地区（中国填 cn）", inputEl("er", `value="${esc(s.ewelink.region)}"`))}
        ${field("手机或邮箱", inputEl("ea", `value="${esc(s.ewelink.account)}" placeholder="138xxxx 或邮箱"`))}
        ${field("密码", inputEl("ep", `type="password" placeholder="已保存则留空"`))}
        ${field("手动改完后自动化让路（分钟，0 = 不让）", inputEl("emin2", `type="number" min="0" value="${s.automations.manual_override_minutes ?? 30}"`))}
        ${field("或粘贴 Access Token（没密码时用）", inputEl("etok", `type="password" placeholder="从 web.ewelink.cc 复制 Bearer 后面那段"`))}
      </div>
      <div class="collapse collapse-arrow bg-base-200 border border-base-300 my-2">
        <input type="checkbox" aria-label="展开高级自备 APPID 设置" />
        <div class="collapse-title text-xs font-semibold">高级：自备 APPID（一般必须留空）</div>
        <div class="collapse-content">
          <div class="row cols-2">
            ${field("APPID", inputEl("eid", `value="${esc(s.ewelink.app_id || "")}" placeholder="留空"`))}
            ${field("APPSECRET", inputEl("es", `type="password" value="${esc(s.ewelink.app_secret || "")}" placeholder="留空"`))}
          </div>
          <p class="muted text-xs">开发者中心的官方 APPID 走账号密码会报 407。这里留空，用内置凭证。</p>
        </div>
      </div>
      <div class="card-actions flex-wrap mt-2">
        <button type="button" class="btn btn-primary btn-sm" id="te">连接并拉取设备</button>
        <button type="button" class="btn btn-ghost btn-sm" id="ewsave">只保存账号</button>
        <button type="button" class="btn btn-ghost btn-outline btn-sm" id="ewtok">用 Token 登录（备用）</button>
      </div>
      <div class="flex items-center justify-between gap-2 border-b border-base-300/60 pb-2 mt-4 mb-2">
        <span class="font-bold text-sm">执行器 <span class="muted text-xs font-normal">（名字 + 角色 + 绑定通道，机台页按这张表显示）</span></span>
        <button type="button" class="btn btn-xs btn-outline whitespace-nowrap shrink-0" id="ewact-new">＋ 新增执行器</button>
      </div>
      <div id="ewacts"></div>
      <div class="flex items-center justify-between gap-2 border-b border-base-300/60 pb-2 mt-4 mb-2">
        <span class="font-bold text-sm">账号下的设备 / 通道</span>
        <button type="button" class="btn btn-xs btn-ghost whitespace-nowrap shrink-0" id="ewrefresh">刷新列表</button>
      </div>
      <div id="elist"></div>
      <dialog id="ewpick" class="modal">
        <div class="modal-box max-w-lg">
          <h3 class="font-bold text-base mb-3" id="ewpick-title">新增执行器</h3>
          <div class="row cols-2">
            ${field("名字", inputEl("ewpick-name", `placeholder="例如：常开（一直开）"`))}
            ${field("图标（一个 emoji）", inputEl("ewpick-icon", `value="🔌"`))}
          </div>
          ${field("角色（自动化按角色找通道）", selectEl("ewpick-role", `<option value="">仅手动</option>` + Object.entries({ light: "补光灯", box_always: "常开（一直开）", box_print: "打印联动（打印中开 · 结束后延时关）", room: "仓外·有人感应开" }).map(([k, l]) => `<option value="${k}">${l}</option>`).join("")))}
          <div class="label py-1"><span class="label-text">绑定到哪个通道</span></div>
          <div id="ewpick-chans" class="max-h-60 overflow-y-auto border border-base-300 rounded-lg p-2 space-y-1 text-sm"></div>
          <div class="modal-action">
            <button type="button" class="btn btn-ghost" id="ewpick-cancel">取消</button>
            <button type="button" class="btn btn-primary" id="ewpick-ok">保存</button>
          </div>
        </div>
        <form method="dialog" class="modal-backdrop"><button>close</button></form>
      </dialog>
    `, "setcat-ewelink");

  const cardEzviz = card(`
      <div class="flex items-start justify-between gap-3 border-b border-base-300/60 pb-3 mb-3">
        <div class="min-w-0">
          <h2 class="card-title text-base font-bold flex items-center gap-1.5 mb-1">
            <span>📹</span> 萤石摄像头监控 (EZVIZ)
          </h2>
          <p class="text-xs muted">关闭后机台页不再显示视频监控卡片并自动改为单栏布局；打印异常抓拍监控同时停用。</p>
        </div>
        <label class="label cursor-pointer gap-2 p-0 shrink-0 pt-1">
          <span class="label-text text-sm ${s.ezviz.enabled ? "" : "muted"}">${s.ezviz.enabled ? "已启用" : "已关闭"}</span>
          <input type="checkbox" class="toggle toggle-primary toggle-sm" id="ezon" ${s.ezviz.enabled ? "checked" : ""}>
        </label>
      </div>
      <p class="text-sm muted mb-2">
        <a href="https://open.ys7.com/console/application.html" target="_blank" rel="noopener" class="link link-hover">获取 AppKey / Secret</a>
        <span class="mx-1 opacity-40">·</span>
        <a href="https://open.ys7.com/console/device.html" target="_blank" rel="noopener" class="link link-hover">查看设备序列号</a>
        <span class="mx-1 opacity-40">·</span>
        首次需在开放平台创建应用并配置后才能取到密钥
      </p>
      <div class="row cols-2">
        ${field("AppKey", inputEl("zk", `value="${esc(s.ezviz.app_key)}"`))}
        ${field("Secret", inputEl("zs", `type="password" placeholder="不改请留空"`))}
        ${field("设备序列号", inputEl("zd", `value="${esc(s.ezviz.device_serial)}"`))}
        ${field("通道", inputEl("zc", `value="${esc(s.ezviz.channel)}"`))}
        ${field("设备验证码", inputEl("zvc", `value="${esc(s.ezviz.verify_code || "")}" type="password" placeholder="设备底部的6位大写字母"`))}
        ${field("画面旋转", `<select id="zr" class="select select-bordered w-full">
          <option value="" ${!s.ezviz.rotation || s.ezviz.rotation === "" || s.ezviz.rotation === "0" ? "selected" : ""}>正常</option>
          <option value="90" ${s.ezviz.rotation === "90" ? "selected" : ""}>向右旋转 90°</option>
          <option value="-90" ${s.ezviz.rotation === "-90" ? "selected" : ""}>向左旋转 90°</option>
          <option value="180" ${s.ezviz.rotation === "180" ? "selected" : ""}>旋转 180°</option>
        </select>`)}
      </div>
      <div class="row cols-4 mt-2">
        ${(() => {
          const _c = (s.ezviz.crop || "0,0,0,0").split(",");
          return field("截上(%)", inputEl("zc_t", `type="number" value="${esc(_c[0]||"0")}"`)) +
                 field("截下(%)", inputEl("zc_b", `type="number" value="${esc(_c[1]||"0")}"`)) +
                 field("截左(%)", inputEl("zc_l", `type="number" value="${esc(_c[2]||"0")}"`)) +
                 field("截右(%)", inputEl("zc_r", `type="number" value="${esc(_c[3]||"0")}"`));
        })()}
      </div>
      <div class="card-actions mt-3"><button type="button" class="btn btn-primary btn-sm" id="tz">保存并测试画面</button></div>
    `, "setcat-ezviz");

  const cardWecom = card(`
      <h2 class="card-title text-base font-bold flex items-center gap-1.5 mb-1"><span>💬</span> 消息通知（企业微信）</h2>
      <p class="text-sm muted">打印完成 <span id="wndelay-txt" class="font-bold text-primary">${esc(s.automations.notify_delay_minutes ?? 15)}</span> 分钟后自动推送到微信（无配图），免费。</p>
      <div class="mt-2">
        <div class="font-bold border-b border-base-300 pb-1 mb-2">首次接入步骤</div>
        <ol class="text-xs mb-3 space-y-1" style="line-height:1.85;padding-left:1.25em;list-style:decimal">
          <li><a href="https://work.weixin.qq.com" target="_blank" rel="noopener" class="link link-primary font-medium">注册/登录企业微信后台</a> → 应用管理 → 创建应用</li>
          <li>在应用「接收消息」处填写 URL：<code id="wecom-webhook-url">${esc(hookUrl)}</code>，记下 Token 和 EncodingAESKey</li>
          <li>将 企业ID / Secret / AgentID / AESKey 填入下方，点「保存通知设置」</li>
          <li>回到企业微信页面点保存；最后把「企业可信IP」设为 <code id="wecom-server-ip">${esc(serverIp)}</code></li>
        </ol>
        <div class="row cols-3 mb-2">
          ${field("企业ID (CorpID)", inputEl("wcCorp", `value="${esc(s.automations.wecom_corpid || "")}" placeholder="ww..."`))}
          ${field("应用Secret", inputEl("wcSec", `type="password" value="${esc(s.automations.wecom_secret || "")}" placeholder="留空不改"`))}
          ${field("应用 AgentID", inputEl("wcAgent", `value="${esc(s.automations.wecom_agentid || "")}" placeholder="1000002"`))}
        </div>
        <div class="row cols-2 mb-3">
          ${field("EncodingAESKey", inputEl("wcAES", `type="password" value="${esc(s.automations.wecom_aeskey || "")}" placeholder="用于过检URL验证"`))}
          ${field("接收人（留空发全体）", inputEl("wcTo", `value="${esc(s.automations.wecom_touser || "")}" placeholder="@all 或 账号ID"`))}
        </div>
        ${field("打印完成多久后通知（分钟）", inputEl("wndelay", `type="number" min="1" value="${s.automations.notify_delay_minutes ?? 15}"`))}
      </div>
      <div class="card-actions mt-3">
        <button type="button" class="btn btn-primary btn-sm" id="savewh">保存通知设置</button>
        <button type="button" class="btn btn-outline btn-sm" id="testwh">发送测试推送</button>
      </div>
    `, "card-wide setcat-wecom");

  $("#page").innerHTML = `
    <div class="flex flex-wrap items-center justify-between gap-3 border-b border-base-300/60 pb-3 mb-4">
      <div>
        <h1 class="text-2xl font-bold tracking-tight mb-0.5 flex items-center gap-2">
          ${ppIcon("cog", "w-6 h-6 text-primary")}
          <span>系统设置与集成中枢</span>
        </h1>
        <p class="text-xs muted">集中管理拓竹云、天气联动、萤石监控、易微联智能插座、打印异常识别及企业微信通知。</p>
      </div>
      <button type="button" class="btn btn-primary btn-sm gap-1 shadow-sm" id="sa">
        <span>💾</span> 保存全部设置
      </button>
    </div>

    <div class="pp-settings-layout" id="settings-cards">
      <div class="pp-settings-cols">
        <div class="pp-settings-col" id="settings-col-left">
          ${cardSite}
          ${cardBambu}
          ${cardWeather}
          ${cardAI}
          ${cardToken}
          ${cardPomodoro}
        </div>
        <div class="pp-settings-col" id="settings-col-right">
          ${cardEwelink}
          ${cardEzviz}
        </div>
      </div>
      <div class="pp-settings-wide">
        ${cardWecom}
      </div>
    </div>`;

  // 桌面双列自适应平衡：生产环境（易微联有设备列表）左右列预设已齐平（差距 < 100px）；
  // 若空库/设备数量变化导致左右列高度差超过末尾卡片高度，自动将高列末尾卡片移至短列（聚焦输入时不移动）。
  const rebalanceSettingsCols = () => {
    if (window.innerWidth <= 900) return;
    const left = document.getElementById("settings-col-left");
    const right = document.getElementById("settings-col-right");
    const host = document.getElementById("settings-cards");
    if (!left || !right || !host) return;
    const active = document.activeElement;
    if (active && active !== document.body && host.contains(active)) return;
    if (document.querySelector("#page dialog[open]")) return;

    for (let step = 0; step < 3; step++) {
      const lh = left.offsetHeight;
      const rh = right.offsetHeight;
      const taller = lh > rh ? left : right;
      const shorter = lh > rh ? right : left;
      if (taller.children.length <= 1) break;
      const lastCard = taller.lastElementChild;
      if (!lastCard || lastCard.classList.contains("setcat-ewelink") || lastCard.classList.contains("setcat-site")) break;
      const cardH = lastCard.offsetHeight + 20;
      const curDiff = Math.abs(lh - rh);
      const nextDiff = Math.abs(curDiff - 2 * cardH);
      if (curDiff > 220 && nextDiff + 80 < curDiff) {
        shorter.appendChild(lastCard);
      } else {
        break;
      }
    }
  };
  requestAnimationFrame(rebalanceSettingsCols);

  const intOr = (sel, fallback, minVal = null) => {
    const raw = $(sel)?.value;
    if (raw === undefined || raw === null || String(raw).trim() === "") return fallback;
    const n = Math.round(Number(raw));
    if (Number.isNaN(n)) return fallback;
    return minVal != null ? Math.max(minVal, n) : n;
  };
  const floatOr = (sel, fallback) => {
    const raw = $(sel)?.value;
    if (raw === undefined || raw === null || String(raw).trim() === "") return fallback;
    const n = Number(raw);
    return Number.isNaN(n) ? fallback : n;
  };

  // collect() 严格对齐 internal/store/store.go Settings 结构体，100% 保留全部字段与脱敏密钥
  const collect = () => ({
    site: {
      title: ($("#st")?.value?.trim()) || s.site?.title || "PandaSpool",
    },
    bambu: {
      region: $("#br")?.value?.trim() || s.bambu?.region || "cn",
      account: $("#ba")?.value?.trim() ?? "",
      password: $("#bp")?.value ?? "",
      printer_sn: $("#bsn")?.value?.trim() ?? "",
      access_token: $("#btok")?.value?.trim() || "",
      lan_host: $("#blip")?.value?.trim() || "",
      lan_code: $("#blcode")?.value || "",
    },
    ewelink: {
      region: $("#er")?.value?.trim() || s.ewelink?.region || "cn",
      account: $("#ea")?.value?.trim() ?? "",
      password: $("#ep")?.value ?? "",
      app_id: $("#eid")?.value?.trim() ?? "",
      app_secret: $("#es")?.value ?? "",
      actuators: (window.__ewActs || ewActs || []).map((a) => ({
        id: a.id || "",
        name: a.name || "",
        ref: a.ref || "",
        icon: a.icon || "🔌",
        role: a.role || "",
      })),
    },
    ezviz: {
      enabled: $("#ezon") ? $("#ezon").checked : Boolean(s.ezviz?.enabled ?? true),
      app_key: $("#zk")?.value?.trim() ?? "",
      app_secret: $("#zs")?.value ?? "",
      device_serial: $("#zd")?.value?.trim() ?? "",
      channel: $("#zc")?.value?.trim() || "1",
      verify_code: $("#zvc")?.value || "",
      rotation: $("#zr")?.value ?? "",
      crop: `${intOr("#zc_t", 0, 0)},${intOr("#zc_b", 0, 0)},${intOr("#zc_l", 0, 0)},${intOr("#zc_r", 0, 0)}`,
    },
    weather: {
      name: wPlace ? wPlace.name : (s.weather?.name || ""),
      lat: wPlace ? wPlace.lat : (s.weather?.lat ?? 0),
      lon: wPlace ? wPlace.lon : (s.weather?.lon ?? 0),
      cold_threshold_c: floatOr("#wcold", s.weather?.cold_threshold_c ?? 5),
    },
    pomodoro: {
      work_min: intOr("#pm_work", s.pomodoro?.work_min ?? 25, 1),
      break_min: intOr("#pm_break", s.pomodoro?.break_min ?? 5, 1),
      long_break_min: intOr("#pm_long", s.pomodoro?.long_break_min ?? 15, 1),
      long_every: intOr("#pm_every", s.pomodoro?.long_every ?? 4, 1),
      notify: $("#pm_notify") ? $("#pm_notify").checked : (s.pomodoro?.notify ?? true),
    },
    air: { token: $("#at")?.value?.trim() ?? "" },
    desk: { token: $("#dt")?.value?.trim() ?? "" },
    ai: {
      token: $("#ait")?.value?.trim() ?? "",
      endpoint: $("#ai_endpoint")?.value?.trim() ?? "",
      api_key: $("#ai_key")?.value?.trim() ?? "",
      model: $("#ai_model")?.value?.trim() ?? "",
      provider: s.ai?.provider || "",
    },
    automations: {
      box_always_on: s.automations?.box_always_on ?? true,
      print_boost_minutes: intOr("#emin", s.automations?.print_boost_minutes ?? 10, 1),
      room_on_presence: s.automations?.room_on_presence ?? true,
      manual_override_minutes: intOr("#emin2", s.automations?.manual_override_minutes ?? 30, 0),
      cold_boost_minutes: intOr("#wcoldmin", s.automations?.cold_boost_minutes ?? 20, 1),
      notify_delay_minutes: intOr("#wndelay", s.automations?.notify_delay_minutes ?? 15, 1),
      lark_webhook: s.automations?.lark_webhook || "",
      pushplus_token: s.automations?.pushplus_token || "",
      wxpusher_app_token: s.automations?.wxpusher_app_token || "",
      wxpusher_uid: s.automations?.wxpusher_uid || "",
      wecom_corpid: $("#wcCorp")?.value?.trim() ?? "",
      wecom_secret: $("#wcSec")?.value ?? "",
      wecom_agentid: $("#wcAgent")?.value?.trim() ?? "",
      wecom_aeskey: $("#wcAES")?.value ?? "",
      wecom_touser: $("#wcTo")?.value?.trim() ?? "",
    },
  });

  if ($("#pmsave")) $("#pmsave").onclick = (e) => busy(e.currentTarget, async () => {
    await api("/api/settings", { method: "PUT", body: collect() });
    toast("番茄钟设置已保存", "success", { id: "pomo-set" });
  }, "pomo-set");

  if ($("#saveai")) $("#saveai").onclick = (e) => busy(e.currentTarget, async () => {
    await api("/api/settings", { method: "PUT", body: collect() });
    toast("AI 设置已保存", "success", { id: "set" });
  }, "set");
  if ($("#ai-mon-test")) $("#ai-mon-test").onclick = (e) => busy(e.currentTarget, async () => {
    await api("/api/settings", { method: "PUT", body: collect() });
    toast("正在抓拍并调用视觉模型对比…", "info", { sticky: true, id: "mon" });
    const d = await api("/api/monitor/test", { method: "POST", body: {} });
    if (d.ok) {
      toast(d.anomaly ? "⚠️ 判定异常（" + d.level + "）: " + d.desc : "✅ 判定无异常: " + d.desc, d.anomaly ? "warning" : "success", { id: "mon" });
    } else if (d.error === "baseline") {
      toast(d.hint, "info", { id: "mon" });
    } else {
      toast(d.hint || d.error || "测试失败", "error", { id: "mon" });
    }
  }, "mon");

  // 访问令牌：生成（本地随机 32 位 hex）+ 单独保存
  const genToken = () => Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, "0")).join("");
  const bindToken = (inp, genId, svId) => {
    const gen = $(genId);
    if (gen) gen.onclick = () => { $(inp).value = genToken(); toast("已生成新令牌，点「保存」后生效", "info", { id: "set" }); };
    const sv = $(svId);
    if (sv) sv.onclick = (e) => busy(e.currentTarget, async () => {
      await api("/api/settings", { method: "PUT", body: collect() });
      toast("令牌已保存，即刻生效", "success", { id: "set" });
    }, "set");
  };
  bindToken("#at", "#gen-at", "#sv-at");
  bindToken("#dt", "#gen-dt", "#sv-dt");

  const saveSite = async () => {
    const payload = collect();
    await api("/api/settings", { method: "PUT", body: payload });
    updateAppTitle(payload.site.title);
    toast("全部设置已保存", "success", { id: "set" });
  };
  $("#ssite").onclick = (e) => busy(e.currentTarget, async () => {
    const title = $("#st").value.trim() || "PandaSpool";
    $("#st").value = title;
    await api("/api/settings", { method: "PUT", body: collect() });
    updateAppTitle(title);
    toast("站点名称已生效", "success", { id: "set" });
  }, "set");
  $("#savewh").onclick = (e) => busy(e.currentTarget, async () => {
    await api("/api/settings", { method: "PUT", body: collect() });
    const d = await api("/api/settings/test/wecom", { method: "POST", body: {} });
    toast(d.hint || "通知设置已保存", "success", { id: "set" });
  }, "set");
  $("#testwh").onclick = (e) => busy(e.currentTarget, async () => {
    await api("/api/settings", { method: "PUT", body: collect() });
    await api("/api/notify/test", { method: "POST" });
    toast("测试推送已下发，请看手机企业微信", "success", { id: "set" });
  }, "set");
  $("#sa").onclick = (e) => busy(e.currentTarget, saveSite, "set");
  $("#spw").onclick = (e) => busy(e.currentTarget, async () => {
    await api("/api/settings/password", { method: "POST", body: { username: $("#su").value, old_password: $("#so").value, new_password: $("#sn").value } });
    toast("登录已更新", "success", { id: "set" });
  }, "set");
  $("#tb").onclick = (e) => busy(e.currentTarget, async () => {
    toast("正在保存并尝试登录拓竹…", "info", { sticky: true, id: "bambu" });
    await api("/api/settings", { method: "PUT", body: collect() });
    const d = describeStatus(await api("/api/settings/test/bambu", { method: "POST", body: {} }));
    toast(d.t, d.k, { id: "bambu" });
  }, "bambu");
  $("#bcode").onclick = (e) => busy(e.currentTarget, async () => {
    toast("正在发送验证码…", "info", { sticky: true, id: "bambu" });
    await api("/api/settings", { method: "PUT", body: collect() });
    const r = await api("/api/settings/bambu/send-code", { method: "POST", body: {} });
    if (r.error) throw new Error(r.error);
    toast(r.hint || "验证码已发送", "success", { id: "bambu" });
  }, "bambu");
  $("#bver").onclick = (e) => busy(e.currentTarget, async () => {
    toast("正在用验证码登录…", "info", { sticky: true, id: "bambu" });
    await api("/api/settings", { method: "PUT", body: collect() });
    const d = describeStatus(await api("/api/settings/bambu/verify-code", { method: "POST", body: { code: $("#bc").value } }));
    toast(d.t, d.k, { id: "bambu" });
  }, "bambu");
  $("#btoken").onclick = (e) => busy(e.currentTarget, async () => {
    toast("正在用 Token 登录…", "info", { sticky: true, id: "bambu" });
    await api("/api/settings", { method: "PUT", body: collect() });
    const d = describeStatus(await api("/api/settings/bambu/token", { method: "POST", body: { access_token: $("#btok").value } }));
    toast(d.t, d.k, { id: "bambu" });
  }, "bambu");

  // ===== 易微联：状态卡 / 执行器表 / 设备列表 =====
  const EW_ROLES = { light: "补光灯", box_always: "常开（一直开）", box_print: "打印联动（打印中开 · 结束后延时关）", room: "仓外·有人感应开" };
  let ewDevs = [];
  let ewSt = null;
  let ewPickIdx = -1;
  const devByRef = (ref) => ewDevs.find((d) => d.id === ref);
  const fmtAgo = (ts) => {
    if (!ts) return "—";
    const m = Math.round((Date.now() / 1000 - ts) / 60);
    if (m < 1) return "刚刚";
    if (m < 60) return m + " 分钟前";
    const h = Math.round(m / 60);
    return h < 48 ? h + " 小时前" : Math.round(h / 24) + " 天前";
  };
  const renderEwStatus = () => {
    const el = $("#ewstat");
    if (!el || !ewSt) return;
    const badges = [];
    if (!ewSt.configured) badges.push(`<span class="badge badge-warning badge-sm">未配置</span>`);
    else if (!ewSt.logged_in) badges.push(`<span class="badge badge-error badge-sm">未登录</span>`);
    else {
      badges.push(`<span class="badge badge-success badge-sm">已登录</span>`);
      const d = ewSt.token_age_days;
      badges.push(`<span class="badge badge-ghost badge-sm">令牌 ${d >= 0 ? Math.floor(d) + " 天" : "年龄未知"} · 满 20 天自动续期</span>`);
    }
    badges.push(ewSt.ws_connected
      ? `<span class="badge badge-success badge-sm" title="酷宅目前不向第三方应用推送状态，改为每 20 秒主动查询一次；自己下发的指令 1 秒内回读">实时连接已建立 · 状态每 20 秒同步</span>`
      : `<span class="badge badge-ghost badge-sm">实时连接未建立</span>`);
    if (ewSt.has_refresh) badges.push(`<span class="badge badge-ghost badge-sm">有续期令牌</span>`);
    if (ewSt.last_ok_at) badges.push(`<span class="muted text-xs">最近成功 ${fmtAgo(ewSt.last_ok_at)}</span>`);
    let err = "";
    if (ewSt.error) err = `<div role="alert" class="alert alert-error py-2 px-3 mt-2 text-xs"><span>${esc(ewSt.error)}</span></div>`;
    else if (ewSt.configured && !ewSt.logged_in) err = `<div role="alert" class="alert alert-warning py-2 px-3 mt-2 text-xs"><span>还没有可用令牌：点「连接并拉取设备」。</span></div>`;
    el.innerHTML = `<div class="flex flex-wrap gap-1.5 items-center">${badges.join("")}</div>${err}`;
  };
  const loadEwStatus = async () => {
    if ((gen && gen !== window.__routeGen) || route() !== "/settings") return;
    try { ewSt = await api("/api/ewelink/status"); renderEwStatus(); } catch { /* 静默：状态卡只是辅助 */ }
  };
  const renderActs = () => {
    const el = $("#ewacts");
    if (!el) return;
    if (!ewActs.length) {
      el.innerHTML = `<p class="muted text-xs">还没有执行器。下面设备列表里选「➕ 新建执行器绑这个通道」，或点右上角「新增执行器」。</p>`;
      return;
    }
    el.innerHTML = `<div class="space-y-1.5">${ewActs.map((a, i) => {
      const d = a.ref ? devByRef(a.ref) : null;
      const st = !a.ref ? `<span class="badge badge-warning badge-xs">未绑定</span>`
        : !d ? `<span class="badge badge-warning badge-xs">${ewSt?.logged_in ? "账号里找不到" : "未登录"}</span>`
        : d.online ? `<span class="badge badge-success badge-xs">在线</span><span class="badge ${d.on ? "badge-primary" : "badge-ghost"} badge-xs">${d.on === null || d.on === undefined ? "—" : d.on ? "开" : "关"}</span>`
        : `<span class="badge badge-error badge-outline badge-xs">离线</span>`;
      const bound = a.ref ? `${d ? `<span class="text-xs">${esc(d.name)}</span> ` : ""}<code class="text-[11px] opacity-70">${esc(a.ref)}</code>` : `<span class="muted text-xs">点「编辑」选通道</span>`;
      return `<div class="flex flex-wrap sm:flex-nowrap items-center justify-between gap-2 p-2 rounded-lg bg-base-200/40 border border-base-300">
        <div class="min-w-0 flex-1">
          <div class="flex items-center gap-1.5 flex-wrap"><span>${esc(a.icon || "🔌")}</span><span class="font-medium text-sm">${esc(a.name)}</span>
            <span class="badge badge-ghost badge-xs">${a.role ? esc(EW_ROLES[a.role] || a.role) : "仅手动"}</span>${st}</div>
          <div class="text-xs mt-0.5 truncate">${bound}</div>
        </div>
        <div class="flex items-center gap-1 shrink-0 whitespace-nowrap ml-auto">
          <span class="join whitespace-nowrap">
            <button type="button" class="btn btn-xs join-item whitespace-nowrap ${d?.on ? "btn-primary" : "btn-ghost"}" data-sw="${esc(a.ref)}" data-on="1" ${a.ref ? "" : "disabled"} aria-pressed="${d?.on ? "true" : "false"}" title="${d?.on ? "当前已开" : "点击开启"}">开</button>
            <button type="button" class="btn btn-xs join-item whitespace-nowrap ${d && d.on === false ? "btn-primary" : "btn-ghost"}" data-sw="${esc(a.ref)}" data-on="0" ${a.ref ? "" : "disabled"} aria-pressed="${d && d.on === false ? "true" : "false"}" title="${d && d.on === false ? "当前已关" : "点击关闭"}">关</button>
          </span>
          <button type="button" class="btn btn-xs btn-ghost whitespace-nowrap" data-edit="${i}">编辑</button>
          <button type="button" class="btn btn-xs btn-ghost text-error whitespace-nowrap" data-del="${i}">删</button>
        </div>
      </div>`;
    }).join("")}</div>`;
  };
  const renderDevices = () => {
    const el = $("#elist");
    if (!el) return;
    if (!ewDevs.length) {
      el.innerHTML = `<p class="muted text-xs">${ewSt?.logged_in ? "账号下没有设备。先在手机易微联 App 里配网，再点「刷新列表」。" : "登录后这里列出账号下的设备和通道。"}</p>`;
      return;
    }
    el.innerHTML = `<div class="overflow-x-auto" tabindex="0" role="region" aria-label="账号下的设备与通道列表"><table class="table table-zebra table-sm w-full">
      <thead><tr><th class="whitespace-nowrap">设备 / 通道</th><th class="whitespace-nowrap">状态</th><th class="whitespace-nowrap">绑到哪个执行器</th><th class="whitespace-nowrap">试一下</th></tr></thead>
      <tbody>${ewDevs.map((d) => {
        const onTxt = d.on === true ? "开" : d.on === false ? "关" : "—";
        const opts = [`<option value="">不绑定</option>`]
          .concat(ewActs.map((a, i) => `<option value="${i}" ${a.ref === d.id ? "selected" : ""}>${esc(a.icon || "🔌")} ${esc(a.name)}</option>`))
          .concat([`<option value="new">➕ 新建执行器绑这个通道</option>`]);
        return `<tr>
          <td class="min-w-[8.5rem]"><div class="font-medium text-xs">${esc(d.name)}</div><div class="muted text-[11px]"><code>${esc(d.id)}</code>${d.model ? " · " + esc(d.model) : ""}</div></td>
          <td class="whitespace-nowrap">${d.online ? '<span class="badge badge-success badge-xs">在线</span>' : '<span class="badge badge-error badge-outline badge-xs">离线</span>'} <span class="text-xs whitespace-nowrap">${onTxt}</span></td>
          <td class="whitespace-nowrap"><select class="select select-bordered select-xs min-w-[7.5rem] max-w-[11rem]" aria-label="将 ${esc(d.name || d.id)} 绑定到执行器" data-assign="${esc(d.id)}">${opts.join("")}</select></td>
          <td class="whitespace-nowrap"><span class="join whitespace-nowrap">
            <button type="button" class="btn btn-xs join-item whitespace-nowrap ${d.on ? "btn-primary" : "btn-ghost"}" data-sw="${esc(d.id)}" data-on="1" aria-pressed="${d.on ? "true" : "false"}" title="${d.on ? "当前已开" : "点击开启"}">开</button>
            <button type="button" class="btn btn-xs join-item whitespace-nowrap ${d.on === false ? "btn-primary" : "btn-ghost"}" data-sw="${esc(d.id)}" data-on="0" aria-pressed="${d.on === false ? "true" : "false"}" title="${d.on === false ? "当前已关" : "点击关闭"}">关</button>
          </span></td>
        </tr>`;
      }).join("")}</tbody></table></div>`;
  };
  const saveActs = async () => {
    await api("/api/settings", { method: "PUT", body: collect() });
    const r = await api("/api/settings");
    s = r;
    ewActs = Array.isArray(r.ewelink?.actuators) ? r.ewelink.actuators.map((a) => ({ ...a })) : [];
    window.__ewActs = ewActs;
    renderActs();
    renderDevices();
  };
  const ewSwitch = async (ref, on) => {
    const r = await api("/api/ewelink/switch", { method: "POST", body: { id: ref, on } });
    toast(`${on ? "已开" : "已关"}（服务端回执成功，${r.ms ?? "?"} ms）`, "success", { id: "ew" });
    const d = devByRef(ref);
    if (d) d.on = on;
    renderActs();
    renderDevices();
    if (window.__ewRefreshTimeout) clearTimeout(window.__ewRefreshTimeout);
    window.__ewRefreshTimeout = setTimeout(() => {
      window.__ewRefreshTimeout = null;
      refreshEwAll();
    }, 1500);
  };
  const refreshEwAll = async () => {
    if ((gen && gen !== window.__routeGen) || route() !== "/settings") return;
    try {
      const r = await api("/api/ewelink/status");
      if ((gen && gen !== window.__routeGen) || route() !== "/settings") return;
      ewSt = r;
      if (Array.isArray(r.devices) && r.devices.length) ewDevs = r.devices;
      renderActs(); renderDevices(); renderEwStatus();
    } catch { /* 静默 */ }
  };
  const openPick = (idx, preRef) => {
    ewPickIdx = idx;
    const a = idx >= 0 ? ewActs[idx] : { name: "", icon: "🔌", role: "", ref: preRef || "" };
    $("#ewpick-title").textContent = idx >= 0 ? "编辑执行器" : "新增执行器";
    $("#ewpick-name").value = a.name || "";
    $("#ewpick-icon").value = a.icon || "🔌";
    $("#ewpick-role").innerHTML = `<option value="">仅手动</option>` + Object.entries(EW_ROLES).map(([k, l]) => `<option value="${k}" ${a.role === k ? "selected" : ""}>${l}</option>`).join("");
    const chans = ewDevs.map((d) => `<label class="flex items-center gap-2 cursor-pointer p-1 rounded hover:bg-base-200">
        <input type="radio" name="ewpick-chan" value="${esc(d.id)}" ${a.ref === d.id ? "checked" : ""} class="radio radio-xs">
        <span>${esc(d.name)}</span><span class="muted text-[11px]"><code>${esc(d.id)}</code> ${d.online ? "在线" : "离线"}</span>
      </label>`).join("");
    $("#ewpick-chans").innerHTML = `<label class="flex items-center gap-2 cursor-pointer p-1 rounded hover:bg-base-200">
        <input type="radio" name="ewpick-chan" value="" ${!a.ref ? "checked" : ""} class="radio radio-xs"><span class="muted">暂不绑定</span>
      </label>` + (chans || `<p class="muted text-xs p-1">设备列表是空的：先点「连接并拉取设备」。</p>`);
    $("#ewpick").showModal();
  };
  $("#ewpick-cancel").onclick = () => $("#ewpick").close();
  $("#ewpick-ok").onclick = (e) => busy(e.currentTarget, async () => {
    const ref = document.querySelector('input[name="ewpick-chan"]:checked')?.value || "";
    const name = $("#ewpick-name").value.trim();
    if (!name) throw new Error("请填名字");
    ewActs.forEach((x) => { if (ref && x.ref === ref) x.ref = ""; });
    const a = { name, icon: $("#ewpick-icon").value.trim() || "🔌", role: $("#ewpick-role").value, ref };
    if (ewPickIdx >= 0) ewActs[ewPickIdx] = { ...ewActs[ewPickIdx], ...a };
    else ewActs.push({ id: "", ...a });
    window.__ewActs = ewActs;
    $("#ewpick").close();
    await saveActs();
    toast("执行器已保存", "success", { id: "ew" });
  }, "ew");
  $("#ewact-new").onclick = () => openPick(-1, "");
  $("#ewacts").onclick = async (e) => {
    const sw = e.target.closest("[data-sw]"), ed = e.target.closest("[data-edit]"), del = e.target.closest("[data-del]");
    if (ed) return openPick(Number(ed.dataset.edit));
    if (del) {
      const i = Number(del.dataset.del);
      const a = ewActs[i];
      const d = document.createElement("dialog");
      d.id = "ewdelpick";
      d.className = "modal";
      d.innerHTML = `<div class="modal-box max-w-sm"><h3 class="font-bold text-base mb-2">删除执行器</h3>
        <p class="text-sm">确定删除「${esc(a.icon || "🔌")} ${esc(a.name)}」？只是解除绑定，不影响设备本身。</p>
        <div class="modal-action"><button type="button" class="btn btn-ghost" id="ewdel-no">取消</button><button type="button" class="btn btn-error" id="ewdel-yes">删除</button></div></div>
        <form method="dialog" class="modal-backdrop"><button>close</button></form>`;
      document.getElementById("page").appendChild(d);
      d.showModal();
      d.querySelector("#ewdel-no").onclick = () => { d.close(); d.remove(); };
      d.querySelector("#ewdel-yes").onclick = async () => {
        d.close(); d.remove();
        ewActs.splice(i, 1);
        window.__ewActs = ewActs;
        await busy(null, saveActs, "ew");
        toast("已删除", "success", { id: "ew" });
      };
      return;
    }
    if (sw && sw.dataset.sw) await busy(sw, async () => { await ewSwitch(sw.dataset.sw, sw.dataset.on === "1"); }, "ew");
  };
  $("#elist").onclick = async (e) => {
    const sw = e.target.closest("[data-sw]");
    if (sw) await busy(sw, async () => { await ewSwitch(sw.dataset.sw, sw.dataset.on === "1"); }, "ew");
  };
  $("#elist").onchange = async (e) => {
    const sel = e.target.closest("[data-assign]");
    if (!sel) return;
    const ref = sel.dataset.assign, v = sel.value;
    if (v === "new") return openPick(-1, ref);
    ewActs.forEach((a) => { if (a.ref === ref) a.ref = ""; });
    if (v !== "") ewActs[Number(v)].ref = ref;
    window.__ewActs = ewActs;
    await busy(null, async () => { await saveActs(); toast("绑定已保存", "success", { id: "ew" }); }, "ew");
  };
  $("#ewrefresh").onclick = (e) => busy(e.currentTarget, async () => {
    const r = await api("/api/ewelink/devices?refresh=1");
    ewDevs = r.devices || [];
    ewSt = r.status || ewSt;
    renderDevices(); renderActs(); renderEwStatus();
    requestAnimationFrame(rebalanceSettingsCols);
  }, "ew");
  $("#ewsave").onclick = (e) => busy(e.currentTarget, async () => {
    await saveActs();
    toast("账号与绑定已保存", "success", { id: "ew" });
  }, "ew");
  const afterConnect = (r, what) => {
    ewDevs = r.devices || [];
    ewSt = r.status || ewSt;
    renderDevices(); renderActs(); renderEwStatus();
    requestAnimationFrame(rebalanceSettingsCols);
    toast(`${what}成功：拉到 ${ewDevs.length} 个通道。`, "success", { id: "ew" });
  };
  $("#ewtok").onclick = (e) => busy(e.currentTarget, async () => {
    toast("正在用 token 登录…", "info", { sticky: true, id: "ew" });
    await api("/api/settings", { method: "PUT", body: collect() });
    const r = await api("/api/settings/ewelink/token", { method: "POST", body: { access_token: $("#etok").value } });
    afterConnect(r, "Token 登录");
  }, "ew");
  $("#te").onclick = (e) => busy(e.currentTarget, async () => {
    toast("正在连接易微联…", "info", { sticky: true, id: "ew" });
    await api("/api/settings", { method: "PUT", body: collect() });
    const r = await api("/api/settings/test/ewelink", { method: "POST", body: {} });
    afterConnect(r, "连接");
  }, "ew");
  // 状态卡每 10 秒刷一次（只读内存，不打云端）；离开设置页由 stopSettingsLive 立即清理
  if (window.__ewStatTimer) clearInterval(window.__ewStatTimer);
  window.__ewStatTimer = setInterval(() => {
    if (!$("#ewstat") || route() !== "/settings") { stopSettingsLive(); return; }
    loadEwStatus();
  }, 10000);
  loadEwStatus();
  api("/api/ewelink/devices").then((r) => {
    if ((gen && gen !== window.__routeGen) || route() !== "/settings") return;
    ewDevs = r.devices || [];
    ewSt = r.status || ewSt;
    renderDevices(); renderActs(); renderEwStatus();
    requestAnimationFrame(rebalanceSettingsCols);
  }).catch(() => {
    if ((gen && gen !== window.__routeGen) || route() !== "/settings") return;
    renderDevices(); renderActs();
    requestAnimationFrame(rebalanceSettingsCols);
  });

  $("#tz").onclick = (e) => busy(e.currentTarget, async () => {
    toast("正在测试萤石…", "info", { sticky: true, id: "ez" });
    await api("/api/settings", { method: "PUT", body: collect() });
    const d = describeStatus(await api("/api/settings/test/ezviz", { method: "POST", body: {} }));
    toast(d.t, d.k, { id: "ez" });
  }, "ez");
  // 萤石开关：一拨就保存，不用再点"保存全部"
  if ($("#ezon")) $("#ezon").onchange = (e) => busy(null, async () => {
    const on = e.target.checked;
    await api("/api/settings", { method: "PUT", body: collect() });
    const lbl = e.target.closest("label").querySelector(".label-text");
    lbl.textContent = on ? "已启用" : "已关闭";
    lbl.classList.toggle("muted", !on);
    toast(on ? "萤石监控已启用" : "萤石监控已关闭：机台页改为单栏布局", "success", { id: "ez" });
  }, "ez");
  // 通知延时：改数字时同步说明文字
  if ($("#wndelay")) $("#wndelay").oninput = (e) => { const t = $("#wndelay-txt"); if (t) t.textContent = e.target.value || "15"; };

  // ===== 天气：地区搜索 / 选择 / 刷新 =====
  const renderWStat = (st) => {
    const el = $("#wstat");
    if (!el) return;
    if (!st) { el.innerHTML = `<span class="muted text-xs">尚未选择地区。</span>`; return; }
    const when = st.updated_at ? `更新于 ${fmtAgo(st.updated_at)}` : "";
    if (st.temp == null) {
      el.innerHTML = `<div class="flex items-center gap-2 flex-wrap"><span class="font-medium">${esc(st.name || wPlace?.name || "未选择地区")}</span><span class="badge badge-warning badge-xs">${esc(st.error || "还没有气温数据")}</span></div>`;
      return;
    }
    el.innerHTML = `<div class="flex items-center gap-2 flex-wrap">
      <span class="font-medium">${esc(st.name || wPlace?.name || "")}</span>
      <span class="text-lg font-bold">${Number(st.temp).toFixed(1)}°C</span>
      <span class="badge ${st.cold ? "badge-info" : "badge-success"} badge-xs">${st.cold ? `低温模式（<${Number(st.cold_threshold_c ?? 5)}°C）` : "常温模式"}</span>
      <span class="muted text-xs">${when}</span>
    </div>
    <div class="text-xs muted mt-1">${st.cold ? "打印中保持关闭出风净化器，打印结束后开启排气。" : "打印中开启出风净化器，结束后延时关闭。"}</div>`;
  };
  const loadWStat = async () => {
    if ((gen && gen !== window.__routeGen) || route() !== "/settings") return;
    try { renderWStat(await api("/api/weather")); } catch { /* 静默 */ }
  };
  if ($("#wsearch")) $("#wsearch").onclick = (e) => busy(e.currentTarget, async () => {
    const r = await api("/api/weather/search?q=" + encodeURIComponent($("#wq").value.trim()));
    const places = r.places || [];
    $("#wresults").innerHTML = places.length
      ? `<div class="flex flex-wrap gap-1.5">${places.map((p, i) => `<button type="button" class="btn btn-xs btn-outline gap-1" data-pick="${i}"><span class="font-medium">${esc(p.name)}</span><span class="muted text-[11px]">${esc([p.admin, p.country].filter(Boolean).join(" · "))}</span></button>`).join("")}</div>`
      : `<p class="muted text-xs">没找到这个地区，换个写法试试（支持中文）。</p>`;
    $("#wresults").onclick = async (ev) => {
      const b = ev.target.closest("[data-pick]");
      if (!b) return;
      wPlace = places[Number(b.dataset.pick)];
      $("#wq").value = wPlace.name;
      $("#wresults").innerHTML = "";
      await busy(null, async () => {
        await api("/api/settings", { method: "PUT", body: collect() });
        const r2 = await api("/api/settings/test/weather", { method: "POST", body: {} });
        renderWStat({ ...r2, name: wPlace.name });
        toast(r2.hint || "已更新", "success", { id: "wx" });
      }, "wx");
    };
  }, "wx");
  if ($("#wsave")) $("#wsave").onclick = (e) => busy(e.currentTarget, async () => {
    await api("/api/settings", { method: "PUT", body: collect() });
    toast("天气设置已保存", "success", { id: "wx" });
    loadWStat();
  }, "wx");
  if ($("#wtest")) $("#wtest").onclick = (e) => busy(e.currentTarget, async () => {
    await api("/api/settings", { method: "PUT", body: collect() });
    const r = await api("/api/settings/test/weather", { method: "POST", body: {} });
    renderWStat({ ...r, name: wPlace?.name || s.weather?.name });
    toast(r.hint || "已更新", "success", { id: "wx" });
  }, "wx");
  renderWStat(null);
  loadWStat();
}

boot().catch((e) => { root.textContent = e.message; });
