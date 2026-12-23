"use strict";
// Strings and t() come from i18n.js (loaded first).

// ---------- Bridge to Go ----------
// In the launcher, Go injects window.__rpc. Opened as a plain file in a browser
// (for UI work), a small mock answers instead. Go answers with Msg {code, args}
// objects, which t() translates.
const rpc = (() => {
  if (!window.__rpc) return mockCall;
  let seq = 0;
  const pending = {};
  window.__rpcDone = (id, r) => {
    const p = pending[id];
    delete pending[id];
    if (p) r.ok ? p.resolve(r.value) : p.reject(Object.assign(new Error(t(r.value)), { msg: r.value }));
  };
  return (method, args = null) => {
    if (method.startsWith("win.")) { window.__rpc(0, method, args); return Promise.resolve(); }
    return new Promise((resolve, reject) => {
      const id = ++seq;
      pending[id] = { resolve, reject };
      window.__rpc(id, method, args);
    });
  };
})();

const call = rpc;

const $ = (s) => document.querySelector(s);
const $$ = (s) => [...document.querySelectorAll(s)];
// The shell and every app page that is open, for what must work in all of them.
const docs = [document];
const $all = (s) => docs.flatMap((d) => [...d.querySelectorAll(s)]);
const esc = (s) => String(s).replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));
// Saved settings: Go keeps them in r2_saved_settings.yaml next to the exe (settings.go).
// Changes are written after a short pause, so typing doesn't write on every key.
const store = {
  data: { ...window.__settings }, changed: {}, timer: 0, failed: false,
  get(k, d) { return this.data[k] ?? d; },
  set(k, v) {
    if (this.data[k] === String(v)) return;
    this.data[k] = this.changed[k] = String(v);
    clearTimeout(this.timer);
    this.timer = setTimeout(() => this.flush(), 300);
  },
  flush() {
    if (!this.timer) return;
    clearTimeout(this.timer);
    this.timer = 0;
    rpc("settings.save", this.changed).catch((e) => this.fail(e)); // Go merges them into the file
    this.changed = {};
  },
  fail(e) { if (!this.failed) logErr(e); this.failed = true; }, // say it once
};
window.__settingsFailed = (msg) => store.fail(new Error(t(msg))); // Go: the window position couldn't be saved
const root = document.documentElement;

// Like document.addEventListener, but also hears events inside the app pages (iframes).
const everywhere = [];
function onAll(type, fn) {
  everywhere.push([type, fn]);
  docs.forEach((d) => d.addEventListener(type, fn));
}

// ---------- Language ----------
// Values that only exist at runtime but appear inside translated hints.
const htmlVars = { path: "hosts" };

function applyI18n() {
  docs.forEach((d) => Object.assign(d.documentElement, { lang: LANG, dir: LANG === "he" ? "rtl" : "ltr" }));
  $all("[data-i18n]").forEach((el) => (el.textContent = t(el.dataset.i18n)));
  $all("[data-i18n-title]").forEach((el) => (el.title = t(el.dataset.i18nTitle)));
  // Text with {placeholders} that become <code> (paths, file names stay LTR).
  $all("[data-i18n-html]").forEach((el) => {
    const vars = { ...htmlVars, ...JSON.parse(el.dataset.vars || "{}") };
    const raw = I18N[LANG][el.dataset.i18nHtml] ?? I18N.en[el.dataset.i18nHtml];
    el.innerHTML = esc(raw).replace(/\{(\w+)\}/g, (m, k) => (k in vars ? `<code>${esc(vars[k])}</code>` : m));
  });
  $("#langCode").textContent = LANG.toUpperCase();
  $("#langName").textContent = t("lang." + LANG);
  $("#langBar").title = t("lang.tip");
  $$("#langMenu [data-lang]").forEach((b) => b.setAttribute("aria-checked", b.dataset.lang === LANG));
  renderWho(); renderHostsPill(); renderLinksPill(); tick();
  if (currentInfo) showInfo(currentInfo, false);
}

function setLang(lang) {
  LANG = lang;
  store.set("lang", lang);
  applyI18n();
  log(t("con.lang"));
}
// Language bar menu: opens above the taskbar, closes on pick, outside click or Esc.
const langMenu = $("#langMenu");
function langMenuOpen(open) {
  langMenu.hidden = !open;
  $("#langBar").setAttribute("aria-expanded", open);
  if (open) langMenu.querySelector(`[data-lang="${LANG}"]`).focus();
}
$("#langBar").onclick = () => langMenuOpen(langMenu.hidden);
$$("#langMenu [data-lang]").forEach((b) => (b.onclick = () => {
  langMenuOpen(false);
  if (b.dataset.lang !== LANG) setLang(b.dataset.lang);
}));
onAll("mousedown", (e) => { if (!e.target.closest?.(".langwrap")) langMenuOpen(false); });
onAll("keydown", (e) => { if (e.key === "Escape") langMenuOpen(false); });

// ---------- Hacker console (Terminal app) ----------
// Lines with a kind (ok, warn, err) also pop up as a balloon if the Terminal isn't open.
const consoleEl = $("#console");
let typing = Promise.resolve();
function log(text, kind = "") {
  if (kind && $("#app-terminal").classList.contains("minimized")) balloon(text);
  typing = typing.then(() => new Promise((done) => {
    $$(".console .cursor").forEach((c) => c.classList.remove("cursor"));
    const line = document.createElement("div");
    line.className = kind + " cursor";
    consoleEl.append(line);
    while (consoleEl.children.length > 200) consoleEl.firstChild.remove();
    const full = "> " + text;
    let i = 0;
    const step = () => {
      i = Math.min(full.length, i + 3);
      line.textContent = full.slice(0, i);
      consoleEl.scrollTop = consoleEl.scrollHeight;
      i < full.length ? setTimeout(step, 12) : done();
    };
    step();
  }));
}
let balloonTimer = 0;
function balloon(text) {
  const b = $("#balloon");
  b.hidden = !text;
  b.textContent = text;
  clearTimeout(balloonTimer);
  balloonTimer = setTimeout(() => (b.hidden = true), 8000);
}
$("#balloon").onclick = () => setApp("app-terminal");
const logErr = (e) => log(t("con.error", { err: e.message }), "err");

// Run an action with a busy button and console output. fn may return a Go Msg.
async function run(btn, label, fn) {
  btn.disabled = true;
  btn.classList.add("busy");
  log(label + " …");
  try {
    const msg = await fn();
    if (msg) log(t(msg), typeof msg === "object" ? "ok" : ""); // Go answers with a Msg object
    return true;
  } catch (e) {
    logErr(e);
    return false;
  } finally {
    btn.disabled = false;
    btn.classList.remove("busy");
  }
}

// ---------- Window chrome ----------
// The page fills the whole window, so it finds the edge under the mouse itself and
// asks Windows to start a native resize (or a move, from the title bar).
const EDGE = 6;
function edgeAt(e) {
  const v = e.clientY < EDGE ? "t" : e.clientY >= innerHeight - EDGE ? "b" : "";
  const h = e.clientX < EDGE ? "l" : e.clientX >= innerWidth - EDGE ? "r" : "";
  return v + h;
}
document.addEventListener("mousemove", (e) => {
  const edge = e.buttons ? "" : edgeAt(e);
  if (root.dataset.edge !== edge) root.dataset.edge = edge;
});
document.addEventListener("mouseleave", () => (root.dataset.edge = ""));
document.addEventListener("mousedown", (e) => {
  if (e.button !== 0) return;
  const edge = edgeAt(e);
  if (edge) { e.preventDefault(); call("win.drag", edge); return; }
  if (e.target.closest("#titlebar") && !e.target.closest("button")) call("win.drag", "move");
});
$("#btnMin").onclick = () => call("win.minimize");
const exitBox = $("#exitBox");
$("#btnClose").onclick = () => exitBox.showModal(); // Esc or No closes it
$("#exitNo").onclick = () => exitBox.close();
$("#exitYes").onclick = () => { store.flush(); call("win.close"); };
onAll("contextmenu", (e) => e.preventDefault());

// Text size: CSS zoom re-flows the layout (unlike transform: scale). Applies to the apps
// and taskbar; the title bar stays put.
const BASE_ZOOM = 1.1; // what the user sees as 100%
const ZOOMS = [0.8, 0.9, 1, 1.1, 1.25, 1.4, 1.6];
let zoomIdx = ZOOMS.indexOf(parseFloat(store.get("zoom", "1")));
if (zoomIdx < 0) zoomIdx = ZOOMS.indexOf(1);
function setZoom(i, announce = true) {
  zoomIdx = Math.min(ZOOMS.length - 1, Math.max(0, i));
  root.style.setProperty("--zoom", ZOOMS[zoomIdx] * BASE_ZOOM);
  $("#btnZoomOut").disabled = zoomIdx === 0;
  $("#btnZoomIn").disabled = zoomIdx === ZOOMS.length - 1;
  if (!announce) return;
  store.set("zoom", ZOOMS[zoomIdx]);
  log(t("con.zoom", { pct: Math.round(ZOOMS[zoomIdx] * 100) }));
}
$("#btnZoomOut").onclick = () => setZoom(zoomIdx - 1);
$("#btnZoomIn").onclick = () => setZoom(zoomIdx + 1);
onAll("keydown", (e) => {
  if (!e.ctrlKey) return;
  const step = { "=": 1, "+": 1, "-": -1, "0": 0 }[e.key];
  if (step === undefined) return;
  e.preventDefault();
  setZoom(step === 0 ? ZOOMS.indexOf(1) : zoomIdx + step);
});
setZoom(zoomIdx, false);

// Any element with data-url opens in the default browser.
onAll("click", (e) => {
  const a = e.target.closest("[data-url]");
  if (!a) return;
  e.preventDefault();
  if (e.detail > 1) return; // a double click opens it once
  call("open.url", a.dataset.url).catch(logErr);
});

// Any element with data-app opens that app, and data-msg (JSON) is handed to it: see openApp.
onAll("click", (e) => {
  const a = e.target.closest("[data-app]");
  if (!a) return;
  e.preventDefault();
  openApp(a.dataset.app, a.dataset.msg && JSON.parse(a.dataset.msg));
});

// Ripple on every button.
onAll("pointerdown", (e) => {
  const b = e.target.closest(".btn, .nav, .tab");
  if (!b || b.disabled) return;
  const r = b.getBoundingClientRect();
  const size = Math.max(r.width, r.height) * 2.2;
  const s = document.createElement("span");
  s.className = "ripple";
  s.style.cssText = `width:${size}px;height:${size}px;left:${e.clientX - r.left - size / 2}px;top:${e.clientY - r.top - size / 2}px`;
  b.append(s);
  s.addEventListener("animationend", () => s.remove());
});

// ---------- Matrix rain in the title bar ----------
(function matrix() {
  const cv = $("#matrix");
  const ctx = cv.getContext("2d");
  const glyphs = "ｱｲｳｴｵｶｷｸｹｺｻｼｽｾｿﾀﾁﾂﾃﾄ0123456789RISNGEAL2אבגדהוזחטיכלמנסעפצקרשת";
  const fs = 10;
  let drops = [];
  function resize() {
    cv.width = cv.clientWidth;
    cv.height = cv.clientHeight;
    drops = Array.from({ length: Math.ceil(cv.width / fs) }, () => Math.random() * -20);
  }
  resize();
  addEventListener("resize", resize);
  setInterval(() => {
    ctx.globalCompositeOperation = "destination-out";
    ctx.fillStyle = "rgba(0,0,0,.18)";
    ctx.fillRect(0, 0, cv.width, cv.height);
    ctx.globalCompositeOperation = "source-over";
    ctx.font = fs + "px Consolas, monospace";
    drops.forEach((y, i) => {
      if (y > 0) {
        ctx.fillStyle = Math.random() < 0.08 ? "#dfffe6" : "#3cff6b";
        ctx.fillText(glyphs[(Math.random() * glyphs.length) | 0], i * fs, y * fs);
      }
      drops[i] = y * fs > cv.height && Math.random() > 0.9 ? Math.random() * -8 : y + 1;
    });
  }, 70);
})();

// ---------- Taskbar ----------
// One app at a time. A desktop icon makes its app the current one; the task button
// minimizes and restores whichever app is current. Minimized apps keep their state.
// At start no app is open and there is no task button.
// An app is either a panel in index.html (its id), or has a page of its own in ui/apps/,
// shown in an iframe that loads the first time the app is opened. With a url it is only
// a link: the icon opens it in the default browser.
const APPS = [
  { id: "app-rising2", ico: "icons/Rising2.ico", name: "task.rising2", page: "apps/rising2/index.html" },
  { id: "discord", ico: "icons/discord.ico", name: "task.discord", url: "https://discord.gg/aABJeW3SUH" },
  { id: "app-packages", ico: "icons/package.ico", name: "sample.packages", page: "apps/packages/index.html" },
  { id: "app-servers", ico: "icons/server.ico", name: "sample.servers", page: "apps/servers/index.html" },
  { id: "app-reutils", ico: "icons/RE2_Utils.ico", name: "task.reutils", onOpen: (m) => show(m.page) }, // openApp("app-reutils", { page: "dup" })
  { id: "app-terminal", ico: "icons/terminal.ico", name: "task.terminal" },
];
const task = $("#task");
const icoHtml = (a) => `<img src="${a.ico}" alt="" draggable="false">`;
$("#icons").innerHTML = APPS.map((a) => `<button class="icon" ${a.url ? `data-url="${a.url}"` : `data-open="${a.id}"`}>
  <span class="icon-pic" aria-hidden="true">${icoHtml(a)}</span><span class="icon-name" data-i18n="${a.name}">${t(a.name)}</span></button>`).join("");

// What app pages can use: const { call, log } = parent.launcher;
window.launcher = {
  call, log, logErr, run, t, store, open: openApp,
  // An app's own texts: addStrings({ he: { "my.key": "…" }, en: { … } }), then data-i18n or t() finds them.
  addStrings(s) { for (const lang in s) Object.assign(I18N[lang], s[lang]); },
};
APPS.filter((a) => a.page).forEach((a) => {
  const el = document.createElement("div");
  el.className = "body app minimized";
  el.id = a.id;
  $("#app-terminal").before(el);
});
function loadPage(app) {
  const el = document.getElementById(app.id);
  if (!app.page || el.firstChild) return;
  const frame = document.createElement("iframe");
  frame.src = app.page;
  let doc = null, loaded;
  app.ready = new Promise((done) => (loaded = done));
  frame.onload = () => { // runs again if the page reloads, with a new document
    if (doc) docs.splice(docs.indexOf(doc), 1);
    docs.push((doc = frame.contentDocument));
    everywhere.forEach(([type, fn]) => doc.addEventListener(type, fn));
    applyI18n();
    loaded();
  };
  el.append(frame);
}
// Open an app and, if there is a msg, hand it over: the app's page gets it in its own
// function onOpen(msg), once it has loaded. What a msg can hold is up to that app.
async function openApp(id, msg) {
  const app = APPS.find((a) => a.id === id);
  setApp(id);
  if (!msg) return;
  await app.ready;
  const onOpen = app.page ? document.getElementById(id).firstChild.contentWindow.onOpen : app.onOpen;
  onOpen?.(msg);
}

function setApp(id, open = true) {
  const cur = APPS.find((a) => a.id === id);
  if (open) loadPage(cur);
  $$(".app").forEach((el) => el.classList.toggle("minimized", !(open && el.id === id)));
  $$(".icon").forEach((el) => el.classList.toggle("selected", el.dataset.open === id));
  if (open && id === "app-terminal") balloon("");
  task.hidden = false;
  task.dataset.current = id;
  task.classList.toggle("active", open);
  task.querySelector(".task-ico").innerHTML = icoHtml(cur);
  const name = task.querySelector(".task-name");
  name.dataset.i18n = task.dataset.i18nTitle = cur.name; // so a language change updates it too
  name.textContent = task.title = t(cur.name);
}
$$(".icon[data-open]").forEach((b) => (b.onclick = () => setApp(b.dataset.open)));
task.onclick = () => setApp(task.dataset.current, !task.classList.contains("active"));

// Tray: the network icon is only decoration, a random other frame every second.
// The images are kept, so changing them never reloads or flickers.
const netFrames = [3048, 3049, 3050, 3051, 3052, 3053, 3057, 3058].map((n) => {
  const img = new Image();
  img.src = `icons/mini_net_anim/pnidui_${n}.ico`;
  return img;
});
function netStep() {
  const others = netFrames.filter((f) => !f.isConnected);
  $("#trayNet").replaceChildren(others[Math.floor(Math.random() * others.length)]);
}
netStep();
setInterval(netStep, 1000);

// The clock is stuck in November 2007 (time is real).
function tick() {
  const now = new Date();
  const then = new Date(2007, 10, Math.min(now.getDate(), 30), now.getHours(), now.getMinutes());
  const loc = LANG === "he" ? "he-IL" : "en-US";
  $("#clockTime").textContent = then.toLocaleTimeString(loc, { hour: "numeric", minute: "2-digit" });
  $("#clockDate").textContent = then.toLocaleDateString(loc);
  $("#clock").title = then.toLocaleDateString(loc, { weekday: "long", year: "numeric", month: "long", day: "numeric" });
}
setInterval(tick, 5000);

// ---------- Navigation ----------
function show(page) {
  if (!document.getElementById("page-" + page)) page = "hosts";
  $$(".nav").forEach((n) => n.classList.toggle("active", n.dataset.page === page));
  $$(".page").forEach((p) => p.classList.toggle("active", p.id === "page-" + page));
  if (page === "links" && !linksState) loadLinks();
}
$$(".nav").forEach((n) => (n.onclick = () => { show(n.dataset.page); store.set("page", n.dataset.page); }));

let boot = null; // app.boot answer
function renderWho() {
  if (!boot) return;
  $("#who").innerHTML = t(boot.elevated ? "who.admin" : "who.user") +
    "<br>" + esc(t("who.webview", { v: boot.webview || "?" })) +
    "<br>" + esc(t("who.launcher", { v: boot.version }));
}

// ---------- 1] Hosts ----------
let defaultDomains = [];
const ipInput = $("#customIP");
const ipMode = () => $("input[name=ipmode]:checked").value;
function syncIP() { ipInput.classList.toggle("on", ipMode() === "custom"); }
$$("input[name=ipmode]").forEach((r) => (r.onchange = () => { syncIP(); store.set("ipmode", ipMode()); }));
ipInput.addEventListener("input", () => {
  $("input[value=custom]").checked = true;
  syncIP();
  store.set("ip", ipInput.value.trim());
  store.set("ipmode", "custom");
});
$("#domains").addEventListener("input", (e) => store.set("domains", e.target.value));
$("#resetDomains").onclick = (e) => {
  e.preventDefault();
  $("#domains").value = defaultDomains.join("\n");
  store.set("domains", "");
  log(t("hosts.resetDone", { n: defaultDomains.length }));
};

let hostsLines = null; // null = checking, Error = can't read
function renderHostsPill() {
  const pill = $("#hostsState");
  if (hostsLines === null) { pill.className = "pill"; pill.textContent = t("hosts.checking"); pill.title = ""; return; }
  if (hostsLines instanceof Error) {
    pill.className = "pill warn"; pill.textContent = t("hosts.cantRead"); pill.title = hostsLines.message; return;
  }
  pill.className = "pill " + (hostsLines.length ? "ok" : "warn");
  pill.textContent = hostsLines.length
    ? t("hosts.active", { n: hostsLines.length, ip: hostsLines[0].split(/\s+/)[0] })
    : t("hosts.none");
  pill.title = hostsLines.join("\n");
}
async function hostsStatus() {
  try { hostsLines = await call("hosts.status"); } catch (e) { hostsLines = e; }
  renderHostsPill();
}

$("#btnHostsApply").onclick = (e) => {
  const ip = ipMode() === "local" ? "127.0.0.1" : ipInput.value.trim();
  if (!ip) { log(t("hosts.needIP"), "warn"); ipInput.focus(); return; }
  const domains = $("#domains").value.split(/\s+/).filter(Boolean);
  run(e.currentTarget, t("hosts.applying", { n: domains.length, ip }),
    () => call("hosts.apply", { ip, domains })).then(hostsStatus);
};
$("#btnHostsRemove").onclick = (e) => {
  const domains = $("#domains").value.split(/\s+/).filter(Boolean);
  run(e.currentTarget, t("hosts.removing"), () => call("hosts.apply", { ip: "", domains })).then(hostsStatus);
};

// ---------- 2] Duplicate client ----------
const dupExe = $("#dupExe");
dupExe.addEventListener("input", () => store.set("exe", dupExe.value.trim()));
$("#btnPick").onclick = async () => {
  const p = await call("exe.pick", dupExe.value.trim());
  if (p) { dupExe.value = p; store.set("exe", p); }
};
// Drag & drop from Explorer. The browser would download the file, so stop that
// everywhere. A page only knows a file's name; Go reads the full path from the File
// object (filedrop_windows.go) and calls window.__dropped(path).
let dropPage = null; // the page under the mouse, if it takes files
function dragOver(page) {
  dropPage = page;
  $$(".dropzone").forEach((p) => p.classList.toggle("dropping", p === page));
}
onAll("dragover", (e) => {
  e.preventDefault();
  dragOver(e.target.closest(".dropzone"));
  e.dataTransfer.dropEffect = dropPage ? "copy" : "none";
});
document.addEventListener("dragleave", (e) => { if (!e.relatedTarget) dragOver(null); });
onAll("drop", (e) => {
  e.preventDefault();
  dragOver(null);
  dropPage = e.target.closest(".dropzone");
  const file = e.dataTransfer.files[0];
  if (!file || !dropPage) return;
  if (window.chrome?.webview?.postMessageWithAdditionalObjects) {
    window.chrome.webview.postMessageWithAdditionalObjects("rising2:drop", [file]);
  } else {
    log(t("dup.dropNoPath", { name: file.name }), "warn"); // browser preview / very old WebView2
  }
});
window.__dropped = (path) => {
  const patching = dropPage?.id === "page-patch"; // it checks the content, so any name is fine
  if (!patching && !/\.exe$/i.test(path)) { log(t("dup.dropNotExe", { name: path.split("\\").pop() }), "warn"); return; }
  const input = patching ? patchExe : dupExe;
  input.value = path;
  input.classList.remove("flash"); void input.offsetWidth; input.classList.add("flash");
  log(t("dup.dropped", { path }));
  patching ? inspectExe() : store.set("exe", path);
};

$("#btnDup").onclick = (e) => {
  const req = { exe: dupExe.value.trim(), count: parseInt($("#dupCount").value, 10) || 0 };
  if (!req.exe) { log(t("dup.needExe"), "warn"); return; }
  run(e.currentTarget, t("dup.creating", { n: req.count }), () => call("dup.create", req));
};

// ---------- 3] EXE Patch ----------
// What each patch does to the bytes is in exepatch.go. Go says which ones an exe has.
const PATCHES = ["noupdate", "domain", "http", "nosign", "crc", "sameip", "oneplayer"];
const patchExe = $("#patchExe");
let exeInfo = null; // Go's answer: {path, type, patches}
$("#patchList").innerHTML = PATCHES.map((id) => `<div class="patch" data-patch="${id}">
  <label><input type="checkbox"> <span><span data-i18n="patch.${id}"></span>${id === "domain" ? ' <input type="text" id="patchDomain" value="rising2.net" maxlength="11" spellcheck="false" dir="ltr">' : ""} <span class="req" data-i18n="patch.officialOnly"></span></span></label>
  <small data-i18n="patch.${id}.tip"></small></div>`).join("");
const patchCheck = (id) => $(`[data-patch=${id}] input[type=checkbox]`);
const patchDomain = $("#patchDomain");

function renderExe() {
  ["#patchType", "#patchBox", "#patchSaveRow"].forEach((s) => ($(s).hidden = !exeInfo));
  if (!exeInfo) return;
  $("#patchType img").src = exeInfo.type === "client" ? "icons/Rising2.ico" : "icons/server.ico";
  const name = $("#patchType b");
  name.dataset.i18n = "patch.type." + exeInfo.type; // so a language change updates it too
  name.textContent = t(name.dataset.i18n);
  PATCHES.forEach((id) => {
    // One that doesn't fit this exe stays visible, grayed out and tagged. Only the official server has extras.
    $(`[data-patch=${id}]`).classList.toggle("off", !exeInfo.patches.includes(id));
    patchCheck(id).disabled = !exeInfo.patches.includes(id);
    patchCheck(id).checked = false;
  });
  syncPatches();
}
function syncPatches() {
  // A lone player can only be counted without the address rule.
  const alone = patchCheck("oneplayer").checked;
  patchCheck("sameip").disabled = alone || !exeInfo.patches.includes("sameip");
  if (alone) patchCheck("sameip").checked = true;
  const bad = patchCheck("domain").checked && !/^(?=.{11}$)([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z0-9]+$/i.test(patchDomain.value.trim());
  patchDomain.classList.toggle("bad", bad);
  $("#patchSave").disabled = bad;
}
$("#patchList").addEventListener("change", (e) => {
  // Another server has no GameSpy certificate, so a new domain needs these two as well.
  if (e.target === patchCheck("domain") && e.target.checked) ["http", "nosign"].forEach((id) => (patchCheck(id).checked = true));
  syncPatches();
});
patchDomain.addEventListener("input", syncPatches);

async function inspectExe() {
  const path = patchExe.value.trim();
  let info = null;
  try { info = path && await call("exe.inspect", path); } catch (e) { logErr(e); }
  if (path !== patchExe.value.trim()) return; // another file was chosen meanwhile
  exeInfo = info;
  renderExe();
}
patchExe.addEventListener("change", inspectExe);
$("#patchPick").onclick = async () => {
  const p = await call("exe.pick", patchExe.value.trim());
  if (p) { patchExe.value = p; inspectExe(); }
};
$("#patchSave").onclick = (e) => {
  const patches = exeInfo.patches.filter((id) => patchCheck(id).checked);
  run(e.currentTarget, t("patch.saving"), () => call("exe.save", { exe: exeInfo.path, patches, domain: patchDomain.value.trim() }));
};

// ---------- 4] Info ----------
// Minimal RTF -> HTML for the notes written in WordPad: colors, highlight, bold,
// italic, underline and fonts. Paragraph layout and font sizes are ignored.
const BS = "\\";
function rtfToHtml(rtf) {
  const colors = [null];
  const ct = /\{\\colortbl\s*;?([^}]*)\}/.exec(rtf);
  if (ct) ct[1].split(";").slice(0, -1).forEach((c) => {
    const n = (k) => +((new RegExp("\\\\" + k + "(\\d+)").exec(c) || [0, 0])[1]);
    colors.push(`rgb(${n("red")},${n("green")},${n("blue")})`);
  });
  const fonts = {};
  for (const m of rtf.matchAll(/\{\\f(\d+)(?:\\[a-z]+-?\d*)*\s+([^;}]*);\}/g)) fonts[m[1]] = m[2].trim();
  const cp1252 = new TextDecoder("windows-1252");
  const SKIP = new Set(["fonttbl", "colortbl", "stylesheet", "info", "generator", "pict", "header", "footer"]);

  let st = { b: 0, i: 0, u: 0, fg: 0, bg: 0, f: "0", skip: false };
  const stack = [];
  let html = "", run = "";
  const flush = () => {
    if (!run) return;
    const css = [];
    if (st.b) css.push("font-weight:bold");
    if (st.i) css.push("font-style:italic");
    if (st.u) css.push("text-decoration:underline");
    if (colors[st.fg]) css.push("color:" + colors[st.fg]);
    if (colors[st.bg]) css.push("background:" + colors[st.bg]);
    const font = fonts[st.f];
    if (font) css.push(`font-family:'${font}',${/courier|consol|mono/i.test(font) ? "monospace" : "Tahoma,sans-serif"}`);
    html += css.length ? `<span style="${css.join(";")}">${esc(run)}</span>` : esc(run);
    run = "";
  };
  const text = (s) => { if (!st.skip) run += s; };
  const set = (k, v) => { if (st[k] !== v) { flush(); st[k] = v; } };

  let i = 0;
  while (i < rtf.length) {
    const c = rtf[i];
    if (c === "{") { stack.push({ ...st }); i++; continue; }
    if (c === "}") { flush(); st = stack.pop() || st; i++; continue; }
    if (c === "\r" || c === "\n") { i++; continue; }
    if (c !== BS) { text(c); i++; continue; }
    const nx = rtf[i + 1];
    if (nx === BS || nx === "{" || nx === "}") { text(nx); i += 2; continue; }
    if (nx === "~") { text("\u00a0"); i += 2; continue; }
    if (nx === "*") { st.skip = true; i += 2; continue; }
    if (nx === "'") {
      const code = parseInt(rtf.substr(i + 2, 2), 16);
      text(fonts[st.f] === "Symbol" && code === 0xb7 ? "•" : cp1252.decode(Uint8Array.of(code)));
      i += 4; continue;
    }
    const m = /^\\([a-z]+)(-?\d+)? ?/.exec(rtf.slice(i, i + 40));
    if (!m) { i += 2; continue; }
    i += m[0].length;
    const w = m[1], n = m[2] === undefined ? 1 : +m[2];
    if (SKIP.has(w)) st.skip = true;
    else if (w === "par" || w === "line") text("\n");
    else if (w === "tab") text("\t");
    else if (w === "b") set("b", n);
    else if (w === "i") set("i", n);
    else if (w === "ul") set("u", n);
    else if (w === "ulnone") set("u", 0);
    else if (w === "cf") set("fg", n);
    else if (w === "highlight" || w === "cb") set("bg", n);
    else if (w === "f") set("f", String(n));
    else if (w === "plain") { set("b", 0); set("i", 0); set("u", 0); set("fg", 0); set("bg", 0); }
    else if (w === "u") { text(String.fromCharCode(n < 0 ? n + 65536 : n)); if (rtf[i] !== BS) i++; }
  }
  flush();
  return html.replace(/\s+$/, "");
}

let infoTexts = {};
let currentInfo = "";
function showInfo(name, animate = true) {
  currentInfo = name;
  $$(".tab").forEach((tb) => tb.classList.toggle("active", tb.dataset.info === name));
  const panel = $("#infoText");
  // A Hebrew version (name.he.rtf) wins when the UI is in Hebrew.
  const heName = name.replace(/\.(\w+)$/, ".he.$1");
  const src = (LANG === "he" && infoTexts[heName]) || infoTexts[name] || "";
  const isRtf = src.trimStart().startsWith("{" + BS + "rtf");
  panel.dir = LANG === "he" && infoTexts[heName] ? "rtl" : "ltr";
  panel.classList.toggle("plain", !isRtf);
  panel.innerHTML = isRtf ? rtfToHtml(src) : esc(src);
  if (!animate) return;
  panel.scrollTop = 0;
  panel.classList.remove("fade-in");
  void panel.offsetWidth;
  panel.classList.add("fade-in");
}
$$(".tab").forEach((tb) => (tb.onclick = () => showInfo(tb.dataset.info)));

// ---------- 5] Links ----------
let linksState = null; // {online, error}
function renderLinks(text) {
  return text.split("\n").map((l) => {
    const h = l.match(/^(#{1,3})\s+(.*)$/);
    if (h) return h[1].length === 1 ? `<h2>${esc(h[2])}</h2>` : `<h3>${esc(h[2])}</h3>`;
    return esc(l).replace(/https?:\/\/[^\s)]+/g, (u) => `<a data-url="${u}">${u}</a>`);
  }).join("\n").replace(/\n(<h[23]>)/g, "$1").replace(/(<\/h[23]>)\n/g, "$1");
}
function renderLinksPill() {
  const pill = $("#linksState");
  if (!linksState) { pill.hidden = true; return; }
  pill.hidden = false;
  pill.className = "pill " + (linksState.online ? "ok" : "warn");
  pill.textContent = t(linksState.online ? "links.online" : "links.offline");
  pill.title = (linksState.error ? linksState.error + "\n" : "") + t("links.tip", { url: pill.dataset.url });
}
async function loadLinks() {
  linksState = linksState || { online: false };
  const box = $("#linksBox");
  await run($("#btnLinks"), t("links.fetching"), async () => {
    const r = await call("links.fetch");
    box.innerHTML = renderLinks(r.text);
    box.classList.remove("fade-in"); void box.offsetWidth; box.classList.add("fade-in");
    linksState = { online: r.online, error: r.error };
    renderLinksPill();
    return r.online ? t("links.updated") : t("links.fallback", { err: r.error });
  });
}
$("#btnLinks").onclick = loadLinks;

// ---------- Boot ----------
(async function start() {
  applyI18n();
  log(t("con.boot"));
  try {
    boot = await call("app.boot");
    $("#ver").textContent = boot.version;
    htmlVars.path = boot.hostsPath;
    defaultDomains = boot.domains;
    infoTexts = boot.info;
    $("#domains").value = store.get("domains", "") || defaultDomains.join("\n");
    ipInput.value = store.get("ip", "");
    if (store.get("ipmode") === "custom") { $("input[value=custom]").checked = true; syncIP(); }
    dupExe.value = store.get("exe", "");
    currentInfo = "exe-args.txt";
    applyI18n();
    show(store.get("page", "hosts"));
    log(t("con.ready", { v: boot.webview, path: boot.hostsPath }));
    if (boot.settingsErr) { store.failed = true; log(t(boot.settingsErr), "err"); }
    hostsStatus();
  } catch (e) {
    log(t("con.bootFail", { err: e.message }), "err");
  }
})();

// ---------- Mock backend (browser preview only) ----------
function mockCall(method, args) {
  const wait = (v, ms = 500) => new Promise((r) => setTimeout(() => r(v), ms));
  const fail = (code, a) => new Promise((_, rej) => setTimeout(() => rej(Object.assign(new Error(t({ code, args: a })), { msg: { code, args: a } })), 300));
  switch (method) {
    case "app.boot": return wait({
      version: "abc1234+dirty", elevated: false, webview: "mock", hostsPath: "C:\\Windows\\System32\\drivers\\etc\\hosts",
      domains: ["gpcm.reagspy.com", "gpsp.reagspy.com", "master.reagspy.com"],
      info: {
        "exe-args.txt": "-fullscreen   (preview text)",
        "admin-commands.rtf": String.raw`{\rtf1{\fonttbl{\f0\fnil Segoe UI;}}{\colortbl ;\red255\green255\blue0;}\f0 sudo \b help\b0\par    this help\par \highlight1\b # note\highlight0\b0 : x\par}`,
        "tcl-basics.rtf": "sel /sys/",
        "tcl-example.rtf": String.raw`{\rtf1{\fonttbl{\f0\fnil Courier New;}}{\colortbl ;\red0\green128\blue0;\red0\green0\blue255;}\f0\cf1 # comment\par\cf2\b proc\cf0\b0  x \{\{desc ""\}\} \{\par\}}`,
      },
    }, 50);
    case "hosts.status": return wait([]);
    case "hosts.apply": return args.ip
      ? wait({ code: "hosts.applied", args: { n: args.domains.length, ip: args.ip } }, 1200)
      : wait({ code: "hosts.removed" });
    case "exe.pick": return wait("C:\\Games\\Rising Eagle\\RisingEagle.exe");
    case "exe.inspect": return wait({ path: args, type: "official", patches: PATCHES }, 100);
    case "exe.save": return wait({ code: "patch.done", args: { path: "C:\\Games\\Rising Eagle\\RisingEagle_modded.exe" } });
    case "dup.create": return fail("err.notGameExe", { text: "storage.dat" });
    case "links.fetch": return wait({ text: "# Discords\n\nhttps://discord.com/invite/example [Newer]\n\n## Old\nhttps://example.com", online: false, error: "mock" });
    default: return wait(null, 10);
  }
}
