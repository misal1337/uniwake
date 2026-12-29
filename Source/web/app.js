"use strict";
// Uniwake's page. It talks only to the app on this computer (relative "api/..." URLs, behind the
// app's token); the app talks to UniFi Site Manager.

const $ = (id) => document.getElementById(id);
let state = null;
let busyWake = new Set();
let wakeErr = {};          // device id → message from the last wake
let discovered = null;     // the Add devices list, once loaded

const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));

async function api(path, body) {
  const opt = body === undefined ? {} : { method: "POST", headers: { "Content-Type": "application/json", "X-Uniwake": "1" }, body: JSON.stringify(body) };
  const r = await fetch("api/" + path, opt);
  const j = await r.json().catch(() => ({ error: "The app didn't answer (HTTP " + r.status + ")" }));
  if (!r.ok || j.error) {
    const e = new Error(j.error || "HTTP " + r.status);
    e.unauthorized = !!j.unauthorized;
    throw e;
  }
  return j;
}

function platform() {
  const forced = /[#&]os=(windows|darwin|linux|android)/.exec(location.hash); // for previews of the other looks
  if (forced) return forced[1];
  const ua = navigator.userAgent;
  if (window.UniwakeAndroid || /Android/.test(ua)) return "android";
  if (/Mac OS X|Macintosh/.test(ua)) return "darwin";
  if (/Windows/.test(ua)) return "windows";
  return "linux";
}
document.documentElement.dataset.os = platform();
const [click, Click] = platform() === "android" ? ["tap", "Tap"] : ["click", "Click"];
// Android TV: a remote, no touch. (#tv=1 in the address forces it, for previews.)
const onTv = platform() === "android" && (/[#&]tv=1/.test(location.hash) || !!(window.UniwakeAndroid && UniwakeAndroid.isTv()));
if (platform() === "android") { // the key is often typed by hand (with a TV remote too): show it
  $("keyInput").type = "text";
  $("keyInput").placeholder = onTv ? "Press OK to type the key" : "Paste or type the key";
}

// Theme and backdrop: the saved choice, else the system's light/dark.
function applyLook() {
  const root = document.documentElement;
  const theme = state ? state.theme : "";
  const sysDark = window.UniwakeAndroid ? UniwakeAndroid.systemDark() : matchMedia("(prefers-color-scheme: dark)").matches;
  root.dataset.scheme = theme || (sysDark ? "dark" : "light");
  root.dataset.backdrop = state && state.native ? state.backdrop : "none";
  root.style.colorScheme = root.dataset.scheme;
  const framed = !!(state && state.native);
  $("titlebar").hidden = !framed;
  document.body.classList.toggle("framed", framed);
  if (window.UniwakeAndroid) { // the status and navigation bars follow the page
    const m = /(\d+),\s*(\d+),\s*(\d+)/.exec(getComputedStyle(document.body).backgroundColor);
    const bg = m ? "#" + [m[1], m[2], m[3]].map((n) => (+n).toString(16).padStart(2, "0")).join("") : "#000000";
    const sig = bg + root.dataset.scheme;
    if (sig !== lastBars) UniwakeAndroid.theme(root.dataset.scheme === "dark", bg);
    lastBars = sig;
  }
}
let lastBars = "";
// Android: the activity calls this when the system switches between light and dark.
window.__sys = () => { applyLook(); render(); };

// The app's own window tells the page whether it is maximised (for the caption button's icon).
window.__wnd = (x, y, maxed) => {
  document.documentElement.classList.toggle("maxed", maxed);
  const b = $("capMax");
  b.innerHTML = maxed // drawn, not font glyphs: the icon fonts aren't on every Windows
    ? `<svg viewBox="0 0 10 10" aria-hidden="true"><path d="M2.5 2.5v-1a1 1 0 0 1 1-1h5a1 1 0 0 1 1 1v5a1 1 0 0 1-1 1h-1"/><rect x=".5" y="2.5" width="7" height="7" rx="1"/></svg>`
    : `<svg viewBox="0 0 10 10" aria-hidden="true"><rect x=".5" y=".5" width="9" height="9" rx="1"/></svg>`;
  b.title = maxed ? "Restore" : "Maximise";
};
function windowOp(op) { api("window", { op }).catch(() => {}); }
document.addEventListener("mousedown", (ev) => {
  if (ev.button !== 0 || !state || !state.native) return;
  const op = ev.target.closest("[data-op]");
  if (op && op.classList.contains("tresize")) { ev.preventDefault(); windowOp("size-top"); return; }
  if (ev.target.closest("button, input, a, .chip, label")) return;
  if (ev.target.closest("[data-drag]") && ev.detail === 1) { ev.preventDefault(); windowOp("drag"); }
});
document.addEventListener("dblclick", (ev) => {
  if (state && state.native && ev.target.closest("[data-drag]") && !ev.target.closest("button, input, .chip")) windowOp("max");
});
document.addEventListener("click", (ev) => {
  const b = ev.target.closest(".cap[data-op]");
  if (b) windowOp(b.dataset.op);
});
applyLook();

// verLess compares dotted versions: verLess("11.0.9", "11.1.58") is true.
function verLess(a, b) {
  const p = (v) => String(v).replace(/^v/, "").split(".").map((x) => parseInt(x, 10) || 0);
  const x = p(a), y = p(b);
  for (let i = 0; i < Math.max(x.length, y.length); i++) { if ((x[i] || 0) !== (y[i] || 0)) return (x[i] || 0) < (y[i] || 0); }
  return false;
}

// ---------- time words ----------
function ago(unix) {
  if (!unix) return "never";
  const s = Date.now() / 1000 - unix;
  if (s < 60) return "just now";
  if (s < 3600) return Math.floor(s / 60) + " min ago";
  if (s < 86400) return Math.floor(s / 3600) + " h ago";
  const d = Math.floor(s / 86400);
  return d === 1 ? "yesterday" : d + " days ago";
}
function dur(sec) {
  if (sec < 90) return "a minute";
  if (sec < 3600) return Math.round(sec / 60) + " min";
  if (sec < 172800) return Math.round(sec / 3600) + " h";
  return Math.round(sec / 86400) + " days";
}
function fmtDate(iso) {
  if (!iso) return "";
  const [y, m, d] = iso.split("-").map(Number);
  return new Date(y, m - 1, d).toLocaleDateString(undefined, { day: "numeric", month: "short", year: "numeric" });
}
function plusMonth() {
  const d = new Date();
  d.setMonth(d.getMonth() + 1);
  return d.getFullYear() + "-" + String(d.getMonth() + 1).padStart(2, "0") + "-" + String(d.getDate()).padStart(2, "0");
}

// ---------- the main window ----------
function render() {
  if (!state) return;
  applyLook();
  applyAccent();
  $("ver").textContent = "v" + state.version;
  $("bakBtn").hidden = !state.rdp || platform() === "android";

  // The key's line under the title.
  const k = state.key, chip = $("keyChip");
  chip.className = "chip";
  chip.title = k.set ? "Key …" + k.hint + (k.expires ? ", expires on " + fmtDate(k.expires) : "") + ". Click to add a new key or change the date." : "";
  if (!k.set) { chip.textContent = "No API key: " + click + " to add one"; chip.classList.add("bad"); }
  else if (state.unauthorized) { chip.textContent = "API key refused: " + click + " to replace it"; chip.classList.add("bad"); }
  else if (k.daysLeft == null) chip.textContent = "Key …" + k.hint + " · no expiry date set";
  else if (k.daysLeft < 0) { chip.textContent = "Key expired on " + fmtDate(k.expires); chip.classList.add("bad"); }
  else if (k.daysLeft === 0) { chip.textContent = "Key expires today"; chip.classList.add("bad"); }
  else {
    chip.textContent = "Key expires in " + k.daysLeft + (k.daysLeft === 1 ? " day" : " days");
    if (k.daysLeft <= 5) chip.classList.add("warn");
  }

  // A banner for what needs doing.
  const b = $("banner");
  let msg = "", cls = "", action = "";
  if (!k.set) { msg = "Enter a UniFi Site Manager API key to get started."; action = "Enter key"; }
  else if (state.unauthorized) { msg = "UniFi refused the API key. It has probably expired: create a new one at unifi.ui.com and enter it here."; cls = "bad"; action = "Enter new key"; }
  else if (k.daysLeft != null && k.daysLeft < 0) { msg = "The key's expiry date has passed. If waking stops working, enter a new key."; cls = "bad"; action = "Enter new key"; }
  else if (k.daysLeft != null && k.daysLeft <= 5) { msg = "The API key expires " + (k.daysLeft === 0 ? "today" : "in " + k.daysLeft + (k.daysLeft === 1 ? " day" : " days")) + ". Create a new one at unifi.ui.com before then."; action = "Enter new key"; }
  else if (state.error) { msg = state.error; cls = "bad"; }
  b.hidden = !msg;
  b.className = "banner " + cls;
  setHTML(b, msg ? `<span>${esc(msg)}</span><span class="spacer"></span>` + (action ? `<button class="btn" type="button" data-act="key">${esc(action)}</button>` : "") : "");

  $("addBtn").disabled = !k.set || state.unauthorized;

  // The devices, grouped by console.
  const list = $("list");
  if (!state.devices.length) {
    setHTML(list, `<div class="empty">
      <svg viewBox="0 0 64 64"><path d="M32 12v20"/><path d="M21 19.5a17 17 0 1 0 22 0"/></svg>
      <h2>No devices yet</h2>
      <p>Choose the wired PCs you want to wake. They can be on any of your UniFi sites.</p>
      ${k.set && !state.unauthorized ? `<button class="btn accent" type="button" data-act="add">Add devices</button>` : `<button class="btn accent" type="button" data-act="key">Enter API key</button>`}
    </div>`);
    return;
  }
  const groups = new Map();
  for (const d of state.devices) {
    const g = groupName(d);
    if (!groups.has(g)) groups.set(g, []);
    groups.get(g).push(d);
  }
  let html = "";
  for (const [name, devs] of groups) {
    const c = devs[0].consoleConnected;
    html += `<section class="group"><div class="ghead">${esc(name)}${c === false ? ` <span class="muted">offline in Site Manager</span>` : ""}</div>${limitNote(devs[0].console)}<div class="cards">`;
    for (const d of devs) html += deviceRow(d);
    html += `</div></section>`;
  }
  setHTML(list, html);
}

// A note for a console that needs one: UniFi allows 100 requests a minute per console, counted for
// everything using the account's keys. Consoles well under it get no note.
function limitNote(con) {
  const n = state.limits && state.limits[con];
  if (!n) return "";
  const max = state.consoleLimit || 100;
  let msg;
  if (n.limited) {
    msg = `UniFi is limiting requests to this console (${max} a minute). Uniwake has paused and slowed its checks. Other devices, apps or scripts using the same account's API keys count towards the same limit.`;
  } else {
    msg = `This console has ${n.sites} sites with devices in your list, so each is checked every ${n.every} s instead of every 30 s. That keeps Uniwake under UniFi's limit of ${max} requests a minute per console. Online states may take a little longer to update.`;
  }
  return `<div class="limitnote${n.limited ? " bad" : ""}">${esc(msg)}</div>`;
}

// Only touch the DOM when something changed, so hover and focus survive the 3-second refresh.
const lastHTML = new WeakMap();
// When the list does change, the focused button is found again in the new rows (by the device and
// the button's job), so a TV remote or keyboard user keeps their place.
function setHTML(el, html) {
  if (lastHTML.get(el) === html) return;
  lastHTML.set(el, html);
  const a = document.activeElement;
  const had = a && a !== document.body && el.contains(a);
  const row = had ? a.closest("[data-id]") : null;
  const id = row ? row.dataset.id : null, act = had ? a.dataset.act : null;
  el.innerHTML = html;
  if (!had) return;
  const newRow = id == null ? null : [...el.querySelectorAll("[data-id]")].find((r) => r.dataset.id === id);
  const scope = newRow || el;
  const t = [act && scope.querySelector(`[data-act="${act}"]`), scope.querySelector(`[data-act="more"]`), scope.querySelector("button")]
    .find((b) => b && !b.disabled);
  if (t) t.focus({ preventScroll: true });
}

function deviceRow(d) {
  let dot = "dot", sub;
  const ip = !d.ip ? "" : platform() === "android" ? "<br>" + esc(d.ip) : " · " + esc(d.ip); // narrow rows: on its own line
  const err = wakeErr[d.id];
  if (err) { dot += " err"; sub = `<span class="bad">${esc(err)}</span>`; }
  else if (d.waking || busyWake.has(d.id)) { dot += " wake"; sub = busyWake.has(d.id) ? "Sending wake request…" : "Wake request sent · waiting for it to come online…"; }
  else if (!d.known) sub = d.error ? `<span class="bad">${esc(d.error)}</span>` : "Checking…";
  else if (!d.found) { dot += " err"; sub = "No longer listed as a wired client on this console"; }
  else if (d.online) { dot += " on"; sub = `<span class="good">Online</span>` + (d.uptime ? " for " + dur(d.uptime) : "") + ip; }
  else if (platform() === "android" && d.lastSeen) sub = "Offline for " + dur(Math.max(60, Date.now() / 1000 - d.lastSeen)) + ip;
  else sub = "Offline · last seen " + ago(d.lastSeen) + ip;
  if (d.known && d.error && !err) sub += ` · <span class="bad">${esc(d.error)}</span>`;
  const tooOld = d.canWake === false;
  if (tooOld) sub = `<span class="bad">Wake-on-LAN needs UniFi Network 11.1.58 or newer on this console (it has ${esc(d.networkVersion)})</span>`;
  const canWake = state.key.set && !state.unauthorized && !busyWake.has(d.id) && !tooOld;
  // on Android always the same word, so the buttons of all rows line up; its colour tells them apart
  const label = d.online && platform() !== "android" ? "Wake again" : "Wake";
  return `<div class="dev" data-id="${esc(d.id)}">
    ${iconHTML(d.img, dot)}
    <div class="dinfo"><div class="dname">${esc(d.name || d.mac)}</div><div class="dsub">${sub}</div></div>
    ${state.rdp ? `<button class="btn subtle icon rdpbtn${d.rdp ? " set" : ""}" type="button" data-act="rdp" ${rdpBusy.has(d.id) ? "disabled" : ""} title="${rdpWays(d).length > 1 ? "Connect with Remote Desktop…" : d.rdp ? "Connect with Remote Desktop to " + esc(d.rdp) : "Set up Remote Desktop"}" aria-label="Remote Desktop">
      <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M2.5 2h11A1.5 1.5 0 0 1 15 3.5v7a1.5 1.5 0 0 1-1.5 1.5H10v1.3h1.4a.6.6 0 1 1 0 1.2H4.6a.6.6 0 1 1 0-1.2H6V12H2.5A1.5 1.5 0 0 1 1 10.5v-7A1.5 1.5 0 0 1 2.5 2Zm0 1.2a.3.3 0 0 0-.3.3v7c0 .17.13.3.3.3h11a.3.3 0 0 0 .3-.3v-7a.3.3 0 0 0-.3-.3h-11ZM7.2 12v1.3h1.6V12H7.2Zm1.38-7.42 2.25 2a.6.6 0 0 1 0 .9l-2.25 2a.6.6 0 1 1-.8-.9l1.07-.95H5.1a.6.6 0 0 1 0-1.2h3.55l-1.07-.95a.6.6 0 1 1 .8-.9Z"/></svg>
    </button>` : ""}
    <button class="btn ${d.online ? "" : "accent"} wakebtn" type="button" data-act="wake" ${canWake ? "" : "disabled"} title="${d.online ? "It's already online; send another wake request anyway" : "Send a Wake-on-LAN request through the site's gateway"}">${label}</button>
    <button class="btn subtle icon" type="button" data-act="more" title="More" aria-label="More">
      <svg viewBox="0 0 16 16"><circle cx="3" cy="8" r="1.3"/><circle cx="8" cy="8" r="1.3"/><circle cx="13" cy="8" r="1.3"/></svg>
    </button>
  </div>`;
}

// The device's picture as UniFi shows it (fetched through the app), with the status dot on its
// corner; a plain computer outline when UniFi has no picture.
function iconHTML(icon, dot) {
  const pic = icon
    ? `<img src="api/icon?p=${encodeURIComponent(icon)}" alt="" loading="lazy" draggable="false">`
    : `<svg viewBox="0 0 24 24" aria-hidden="true"><rect x="3" y="4" width="18" height="12" rx="1.5"/><path d="M9 20h6M12 16v4"/></svg>`;
  return `<span class="dicon">${pic}${dot ? `<span class="${dot}"></span>` : ""}</span>`;
}

function applyAccent() {
  const root = document.documentElement;
  // Windows' accent colour, or Android's Material You colour.
  if (!/^(windows|android)$/.test(platform()) || !state.accentLight) { root.style.removeProperty("--accent"); return; }
  const dark = root.dataset.scheme === "dark";
  root.style.setProperty("--accent", dark ? state.accentDark : state.accentLight);
}

async function load() {
  try {
    state = await api("state");
    render();
    $("status").textContent = "";
  } catch (e) {
    $("status").textContent = "Lost contact with the app: " + e.message;
  }
}

async function wake(id) {
  busyWake.add(id);
  delete wakeErr[id];
  render();
  try {
    await api("wake", { id });
    const d = state.devices.find((x) => x.id === id);
    toast("Wake request sent to " + (d ? d.name : "the device") + ".");
  } catch (e) {
    wakeErr[id] = e.message;
    setTimeout(() => { delete wakeErr[id]; render(); }, 15000);
  }
  busyWake.delete(id);
  await load();
}

async function saveDevices(list) {
  await api("devices", { devices: list.map(({ console, consoleName, site, mac, name, img }) => ({ console, consoleName, site, mac, name, img: img || "" })) });
  await load();
}

// ---------- the … menu ----------
const groupName = (d) => d.consoleName || "Console";
// The list with device i moved one place (step -1: up, 1: down) within its group, or its whole group
// moved past the next one; null when there is nowhere to move to. (order.go does this for Windows.)
function moved(list, i, step, whole) {
  const byName = new Map();
  for (const d of list) byName.set(groupName(d), [...(byName.get(groupName(d)) || []), d]);
  const groups = [...byName.values()];
  const g = byName.get(groupName(list[i]));
  const arr = whole ? groups : g;
  const at = arr.indexOf(whole ? g : list[i]), to = at + step;
  if (to < 0 || to >= arr.length) return null;
  [arr[at], arr[to]] = [arr[to], arr[at]];
  return groups.flat();
}
function openMenu(btn, id) {
  const m = $("menu");
  const i = state.devices.findIndex((d) => d.id === id);
  const d = state.devices[i];
  const moves = { up: [-1, false], down: [1, false], gup: [-1, true], gdown: [1, true] };
  const moveBtn = (k, label) => moved(state.devices, i, ...moves[k]) ? `<button data-m="${k}">${esc(label)}</button>` : "";
  m.innerHTML = `
    ${moveBtn("up", "Move up")}
    ${moveBtn("down", "Move down")}
    ${moveBtn("gup", "Move " + groupName(d) + " group up")}
    ${moveBtn("gdown", "Move " + groupName(d) + " group down")}
    ${state.rdp ? `<button data-m="rdp">${d.rdp ? "Edit Remote Desktop details…" : "Set up Remote Desktop…"}</button>` : ""}
    <button data-m="copy">Copy MAC address</button>
    <hr><button data-m="remove" class="danger">Remove from this list</button>`;
  placeMenu(m, btn, id);
  m.onclick = async (ev) => {
    const a = ev.target.closest("button")?.dataset.m;
    if (!a) return;
    closeMenu();
    const list = state.devices.slice();
    if (moves[a]) { // the list may have been refreshed since the menu opened
      const at = list.findIndex((x) => x.id === id);
      const next = at < 0 ? null : moved(list, at, ...moves[a]);
      if (next) await saveDevices(next);
    }
    else if (a === "rdp") openRDP(id);
    else if (a === "remove") { list.splice(i, 1); await saveDevices(list); toast(d.name + " removed. Add it back with Add devices."); }
    else if (a === "copy") {
      if (window.UniwakeAndroid) UniwakeAndroid.copy(d.mac); else navigator.clipboard?.writeText(d.mac);
      toast("Copied " + d.mac);
    }
  };
}
function closeMenu() { $("menu").hidden = true; }
function placeMenu(m, btn, id) { // under its button, or above it when there is no room
  m.dataset.of = btn.dataset.act + "/" + id;
  m.hidden = false;
  const r = btn.getBoundingClientRect();
  const w = m.offsetWidth, h = m.offsetHeight;
  m.style.left = Math.max(8, Math.min(r.right - w, innerWidth - w - 8)) + "px";
  m.style.top = Math.max(8, r.bottom + 4 + h > innerHeight ? r.top - h - 4 : r.bottom + 4) + "px";
}
const menuOf = (act, id) => !$("menu").hidden && $("menu").dataset.of === act + "/" + id;
// The monitor button of a PC with several ways to connect: which one?
function openWays(btn, d) {
  const m = $("menu");
  m.innerHTML = rdpWays(d).map((w, i) => `<button class="way" data-way="${i}"><span>${esc(w.label)}</span><small>${esc(w.address)}</small></button>`).join("");
  placeMenu(m, btn, d.id);
  m.onclick = (ev) => {
    const b = ev.target.closest("button[data-way]");
    if (!b) return;
    closeMenu();
    rdpConnect(d, +b.dataset.way);
  };
}

// ---------- Add devices ----------
let picked = new Map(); // id → device

function devId(c, s, mac) { return c + "/" + s + "/" + mac; }

async function openAdd() {
  $("addDlg").hidden = false;
  $("addSearch").value = "";
  picked = new Map(state.devices.map((d) => [d.id, d]));
  updateAddCount();
  $("addBody").innerHTML = `<div class="loading"><div class="spinner"></div>Asking your consoles through UniFi Site Manager…</div>`;
  try {
    discovered = await api("discover");
    renderAdd();
  } catch (e) {
    $("addBody").innerHTML = `<div class="anote bad">${esc(e.message)}</div>`;
    if (e.unauthorized) load();
  }
  if (!onTv) { $("addSearch").focus(); return; }
  // TV: start on the first device, unless the user already moved somewhere while the list loaded.
  const a = document.activeElement;
  if (!a || a === document.body || a === $("addSearch") || !$("addDlg").contains(a)) {
    const first = $("addBody").querySelector("input[type=checkbox]") || $("addCancel");
    first.focus();
  }
}

function renderAdd() {
  if (!discovered) return;
  const q = $("addSearch").value.trim().toLowerCase();
  let html = "";
  for (const c of discovered) {
    const meta = [c.model, c.networkVersion ? "Network " + c.networkVersion : ""].filter(Boolean).join(" · ");
    html += `<div class="agroup"><div class="ahead">${esc(c.name)} <span class="muted">${esc(meta)}</span></div>`;
    if (c.networkVersion && verLess(c.networkVersion, "11.1.58")) html += `<div class="anote2 small" style="margin:0 2px 6px">This console has UniFi Network ${esc(c.networkVersion)}. Wake-on-LAN needs 11.1.58 or newer, so update UniFi Network on it first.</div>`;
    if (c.error) { html += `<div class="arows"><div class="anote bad">${esc(c.error)}</div></div></div>`; continue; }
    for (const s of c.sites) {
      if (c.sites.length > 1) html += `<div class="muted small" style="margin:6px 2px">${esc(s.name)}</div>`;
      if (s.error) { html += `<div class="arows"><div class="anote bad">${esc(s.error)}</div></div>`; continue; }
      const hosts = s.hosts.filter((h) => !q || [h.name, h.hostname, h.ip, h.mac, h.vendor].some((v) => (v || "").toLowerCase().includes(q)));
      if (!hosts.length) { html += `<div class="arows"><div class="anote">${q ? "No matches." : "No wired clients."}</div></div>`; continue; }
      const row = (h) => {
        const id = devId(c.id, s.ref, h.mac);
        const label = h.name || h.hostname || h.mac;
        const sub = [h.online ? "Online" : "Offline · " + ago(h.lastSeen), h.ip, h.mac, h.name && h.hostname && h.hostname !== h.name ? h.hostname : "", h.network].filter(Boolean).join(" · ");
        const port = h.sharedPort > 0 && h.uplink && h.uplinkPort
          ? `Last seen on port ${h.uplinkPort} of ${h.uplink}, shared with ${h.sharedPort} other device${h.sharedPort === 1 ? "" : "s"}` : "";
        const why = h.doubt === "private-mac" ? "Uses a private Wi-Fi address, so it's most likely a phone, tablet or laptop on Wi-Fi"
          : h.doubt === "mobile" ? "Looks like a phone or tablet" : "";
        const note = [why, why ? port : (h.sharedPort > 0 ? port : "")].filter(Boolean).join(". ");
        return `<label class="arow"><input type="checkbox" data-id="${esc(id)}" data-c="${esc(c.id)}" data-cn="${esc(c.name)}" data-s="${esc(s.ref)}" data-mac="${esc(h.mac)}" data-name="${esc(label)}" data-img="${esc(h.img || "")}" ${picked.has(id) ? "checked" : ""}>
          ${iconHTML(h.img, "dot" + (h.online ? " on" : ""))}
          <div class="dinfo"><div class="dname">${esc(label)}</div><div class="dsub">${esc(sub)}</div>${note ? `<div class="dsub anote2">${esc(note)}</div>` : ""}</div></label>`;
      };
      const good = hosts.filter((h) => !h.doubt), doubtful = hosts.filter((h) => h.doubt);
      if (good.length) html += `<div class="arows">${good.map(row).join("")}</div>`;
      if (doubtful.length) {
        // UniFi lists these as wired, but they are most likely Wi-Fi devices, which can't be woken.
        html += `<details class="adoubt"${q ? " open" : ""}><summary>Probably can't be woken (${doubtful.length})</summary>
          <p class="muted small">UniFi lists these as wired, but they look like Wi-Fi devices. UniFi can record a Wi-Fi device as wired if it saw it on a cable port first (for example while an access point was restarting or updating), or if it sits behind a non-UniFi access point. Wake-on-LAN can't reach a phone or tablet, and rarely a laptop on Wi-Fi.</p>
          <div class="arows">${doubtful.map(row).join("")}</div></details>`;
      }
    }
    html += `</div>`;
  }
  $("addBody").innerHTML = html || `<div class="anote">The key's account has no consoles running UniFi Network.</div>`;
}

function updateAddCount() {
  const n = picked.size;
  $("addCount").textContent = n === 0 ? "None selected" : n + (n === 1 ? " device selected" : " devices selected");
}

async function saveAdd() {
  // Keep the order already on the main window; add new ones at the end in the list's order.
  const list = state.devices.filter((d) => picked.has(d.id));
  for (const [id, d] of picked) if (!list.some((x) => x.id === id)) list.push(d);
  $("addSave").disabled = true;
  try {
    await saveDevices(list);
    $("addDlg").hidden = true;
  } catch (e) { toast(e.message, true); }
  $("addSave").disabled = false;
}

// ---------- the key ----------
function openKey() {
  const k = state.key;
  $("keyErr").hidden = true;
  $("keyInput").value = "";
  $("keyExp").value = k.expires || plusMonth();
  $("keyNowBox").hidden = !k.set;
  if (k.set) {
    const when = k.daysLeft == null ? "no expiry date set" : k.daysLeft < 0 ? "expired on " + fmtDate(k.expires) : "expires on " + fmtDate(k.expires) + " (" + (k.daysLeft === 0 ? "today" : "in " + k.daysLeft + (k.daysLeft === 1 ? " day" : " days")) + ")";
    $("keyNow").innerHTML = `Current key <b class="mono">…${esc(k.hint)}</b>, ${esc(when)}.<br><span class="muted small">Stored in: ${esc(k.store)}</span>`;
  }
  $("keyWhere").textContent = { windows: "encrypted for your Windows account", darwin: "in your macOS Keychain", linux: "in your keyring", android: "encrypted with this device's Android Keystore" }[platform()];
  $("keyDateOnly").hidden = !k.set;
  $("keySave").textContent = k.set ? "Save new key" : "Save key";
  $("keyDlg").hidden = false;
  $("keyInput").focus();
}

async function saveKey(ev) {
  ev.preventDefault();
  const key = $("keyInput").value.trim();
  if (!key) { showKeyErr("Paste the key first."); return; }
  $("keySave").disabled = true;
  $("keySave").textContent = "Checking…";
  try {
    const r = await api("key", { key, expires: $("keyExp").value });
    $("keyDlg").hidden = true;
    toast("Key saved. It can see " + r.consoles + (r.consoles === 1 ? " console." : " consoles."));
    await load();
    if (!state.devices.length) openAdd();
  } catch (e) { showKeyErr(e.message); }
  $("keySave").disabled = false;
  $("keySave").textContent = state.key.set ? "Save new key" : "Save key";
}
function showKeyErr(m) { $("keyErr").textContent = m; $("keyErr").hidden = false; }

// ---------- appearance ----------
function markLook() {
  for (const b of $("themeSeg").children) b.setAttribute("aria-pressed", String((b.dataset.v || "") === (state.theme || "")));
  for (const b of $("backdropSeg").children) b.setAttribute("aria-pressed", String(b.dataset.v === state.backdrop));
}
function openLook() {
  // Only the Windows app's own window has a backdrop; elsewhere the system's own look is kept.
  $("backdropRow").hidden = !state.native;
  $("backdropNote").hidden = !state.native;
  markLook();
  $("lookDlg").hidden = false;
}

// ---------- updates (only when asked: nothing is checked in the background) ----------
let upd = null;
async function checkUpdates() {
  $("updDlg").hidden = false;
  $("updErr").hidden = true;
  $("updNotes").hidden = true;
  $("updInstall").hidden = true;
  $("updPage").hidden = true;
  $("updText").textContent = "Checking GitHub for a newer version…";
  try {
    upd = await api("update", { action: "check" });
  } catch (e) {
    $("updText").textContent = "Uniwake v" + state.version + " is installed.";
    $("updErr").textContent = e.message;
    $("updErr").hidden = false;
    return;
  }
  if (upd.none) {
    $("updText").textContent = "Uniwake v" + upd.current + " is installed. No releases have been published on GitHub yet.";
  } else if (!upd.newer) {
    $("updText").textContent = "You're up to date: Uniwake v" + upd.current + " is the newest version.";
    $("updPage").hidden = false;
  } else {
    $("updText").textContent = "Version " + upd.latest + " is available (you have " + upd.current + ")." +
      (!upd.canInstall ? " Download it from the release page."
        : platform() === "android" ? " Install it now: the first time, Android asks you to allow Uniwake to install apps (only for its own updates). Uniwake closes while it updates; open it again afterwards."
        : " Install it now: the app restarts in the new version.");
    if (upd.notes) { $("updNotes").textContent = upd.notes; $("updNotes").hidden = false; }
    $("updInstall").hidden = !upd.canInstall;
    $("updPage").hidden = false;
    $("updLabel").textContent = "Update to v" + upd.latest;
    $("updBtn").classList.add("has");
  }
}
$("updBtn").onclick = checkUpdates;
$("updClose").onclick = () => ($("updDlg").hidden = true);
$("updPage").onclick = () => api("update", { action: "page" }).catch((e) => toast(e.message, true));
$("updInstall").onclick = async () => {
  const b = $("updInstall");
  b.disabled = true;
  b.textContent = "Downloading…";
  try {
    await api("update", { action: "install" });
    $("updText").textContent = platform() === "android"
      ? "Downloaded and checked. Handing version " + upd.latest + " to Android…"
      : "Installed. Restarting in version " + upd.latest + "…";
  } catch (e) {
    $("updErr").textContent = e.message;
    $("updErr").hidden = false;
    b.disabled = false;
    b.textContent = "Install update";
  }
};

// Android: the activity reports how the install is going.
window.__updStatus = (status, msg) => {
  const b = $("updInstall");
  $("updDlg").hidden = false;
  if (status === "permission") {
    $("updText").textContent = "Android needs your permission for Uniwake to install apps (only asked once). Turn it on, then press Back to return here.";
  } else if (status === "installing") {
    $("updText").textContent = "Android is installing version " + (upd ? upd.latest : "") + ". If it asks, confirm the update. Uniwake closes when it's done: open it again.";
  } else if (status === "done") {
    $("updText").textContent = "Updated. Open Uniwake again to use the new version.";
  } else {
    $("updErr").textContent = msg;
    $("updErr").hidden = false;
    b.disabled = false;
    b.textContent = "Install update";
  }
};

// ---------- odds and ends ----------
let toastTimer;
function toast(msg, bad) {
  const t = $("toast");
  t.textContent = msg;
  t.className = "toast" + (bad ? " bad" : "");
  t.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => (t.hidden = true), 4000);
}

document.addEventListener("click", (ev) => {
  const btn = ev.target.closest("[data-act]");
  if (!ev.target.closest("#menu") && !(btn && /^(more|rdp)$/.test(btn.dataset.act))) closeMenu();
  if (!btn) return;
  const id = btn.closest(".dev")?.dataset.id;
  switch (btn.dataset.act) {
    case "wake": wake(id); break;
    case "more": menuOf("more", id) ? closeMenu() : openMenu(btn, id); break;
    case "add": openAdd(); break;
    case "key": openKey(); break;
    case "rdp": {
      const d = state.devices.find((x) => x.id === id);
      if (menuOf("rdp", id)) { closeMenu(); break; }
      closeMenu();
      if (d && rdpWays(d).length > 1) openWays(btn, d);
      else d && d.rdp ? rdpConnect(d, 0) : openRDP(id);
      break;
    }
  }
});

// ---------- Remote Desktop (Windows and Android apps) ----------
// The monitor button connects straight away once a PC has its details, or asks which way when it has
// several (openWays); the details are set up and changed from the … menu (or the monitor button, the
// first time). The dialog edits all of the PC's ways at once; rdpList has them as typed, rdpData is
// the one shown.
const RDP_MAX = 5;
const rdpWays = (d) => d.rdpWays || [];
let rdpId = null, rdpSet = false, rdpList = [], rdpData = null;
// The name of a way until the user gives it one (as autoLabel in rdp.go).
function autoLabel(host) {
  const h = host.trim().toLowerCase().replace(/^\[|\]$/g, "").replace(/\.$/, "");
  if (!h) return "New";
  const v4 = /^(\d+)\.(\d+)\.\d+\.\d+$/.exec(h);
  if (v4) {
    const a = +v4[1], b = +v4[2];
    if (a === 100 && b >= 64 && b < 128) return "Tailscale";
    return a === 10 || a === 127 || (a === 172 && b >= 16 && b < 32) || (a === 192 && b === 168) || (a === 169 && b === 254) ? "LAN" : "Public IP";
  }
  if (h.includes(":")) return h.startsWith("fd7a:115c:a1e0:") ? "Tailscale" : /^(f[cd]|fe[89ab])/.test(h) ? "LAN" : "Public IP";
  if (h.endsWith(".ts.net")) return "Tailscale";
  return !h.includes(".") || /\.(local|lan|internal|home\.arpa)$/.test(h) ? "LAN" : "DDNS";
}
const wayLabel = (w) => w.name.trim().replace(/\s+/g, " ") || autoLabel(w.host);
function rdpTabs() {
  $("rdpTabs").innerHTML = rdpList.map((w, i) => `<button type="button" data-tab="${i}" aria-pressed="${w === rdpData}">${esc(wayLabel(w))}</button>`).join("")
    + (rdpList.length < RDP_MAX ? `<button type="button" data-tab="add">${rdpList.length > 1 ? "+ Add" : "+ Add another way to connect"}</button>` : "");
  const auto = autoLabel($("rdpHost").value);
  $("rdpName").placeholder = auto === "New" ? "DDNS, LAN, Tailscale…" : auto;
  $("rdpForget").textContent = rdpList.length > 1 ? "Remove " + wayLabel(rdpData) : "Forget";
  $("rdpForget").dataset.armed = "";
  $("rdpForget").hidden = !(rdpSet || rdpList.length > 1);
}
function rdpKeep() { // what is typed goes to the way shown
  Object.assign(rdpData, { name: $("rdpName").value, host: $("rdpHost").value, port: $("rdpPort").value, user: $("rdpUser").value, password: $("rdpBlank").checked ? "" : $("rdpPass").value, blank: $("rdpBlank").checked });
  if (platform() === "android") Object.assign(rdpData, { res: $("rdpRes").value === "own" ? $("rdpResOwn").value : $("rdpRes").value, scale: +$("rdpScale").value, admin: $("rdpAdmin").checked });
}
for (const id of ["rdpName", "rdpHost"]) $(id).addEventListener("input", () => { rdpKeep(); rdpTabs(); });
$("rdpTabs").onclick = (ev) => {
  const t = ev.target.closest("button[data-tab]")?.dataset.tab;
  if (!t) return;
  rdpKeep();
  rdpErr("");
  if (t === "add") { // the same PC, so the same login, at another address
    const hint = rdpData.hint && "Same as " + wayLabel(rdpData) + ": leave empty to use it";
    rdpList.push({ ...rdpData, name: "", host: "", port: "", hint });
    rdpData = rdpList[rdpList.length - 1];
  } else rdpData = rdpList[+t];
  rdpShowEdit(t === "add");
};
if (platform() === "android") { // Uniwake shows the session itself (RdpActivity.java)
  $("rdpHelp").innerHTML = "Opens the PC's desktop here in Uniwake. The PC needs Remote Desktop switched on (Windows Pro or higher) and a way to reach it from this device.";
  $("rdpNote").textContent = "The password is saved encrypted with this device's Keystore and never shown again. Leave it empty to be asked each time.";
  $("rdpDisp").hidden = false;
  $("rdpRes").innerHTML = [["", "Match this screen"], ["75", "75% of this screen"], ["50", "50% of this screen"], ["1280x720", "1280 × 720"], ["1600x900", "1600 × 900"], ["1920x1080", "1920 × 1080"], ["2560x1440", "2560 × 1440"], ["3840x2160", "3840 × 2160"], ["own", "Other…"]].map(([v, t]) => `<option value="${v}">${t}</option>`).join("");
  $("rdpScale").innerHTML = [0, 100, 125, 150, 175, 200, 225, 250, 300, 350, 400].map((v) => `<option value="${v}">${v ? v + "%" : "Automatic (Retina style)"}</option>`).join("");
  $("rdpRes").onchange = () => { $("rdpResOwn").hidden = $("rdpRes").value !== "own"; };
}
function rdpShowDisplay() {
  const res = (rdpData && rdpData.res) || "", scale = String((rdpData && rdpData.scale) || 0);
  const has = (id, v) => [...$(id).options].some((o) => o.value === v);
  $("rdpRes").value = has("rdpRes", res) ? res : "own";
  $("rdpResOwn").value = has("rdpRes", res) ? "" : res;
  $("rdpResOwn").hidden = $("rdpRes").value !== "own";
  if (!has("rdpScale", scale)) $("rdpScale").add(new Option(scale + "%", scale));
  $("rdpScale").value = scale;
  $("rdpAdmin").checked = !!(rdpData && rdpData.admin);
}
const rdpBusy = new Set();
function rdpErr(m) { $("rdpErr").textContent = m || ""; $("rdpErr").hidden = !m; }
async function openRDP(id) {
  rdpId = id;
  rdpList = [];
  rdpData = null;
  const d = state.devices.find((x) => x.id === id);
  $("rdpSub").textContent = d ? d.name : "";
  rdpErr("");
  $("rdpEdit").hidden = true;
  for (const b of ["rdpForget", "rdpSave"]) $(b).hidden = true;
  $("rdpDlg").hidden = false;
  try {
    const r = await api("rdp", { action: "get", id });
    if (id !== rdpId) return;
    rdpSet = r.set;
    rdpList = r.ways.map((w, i) => ({ from: i, name: w.name, host: w.host, port: w.port === 3389 ? "" : String(w.port), user: w.user, password: "", blank: w.blank, res: w.res, scale: w.scale, admin: w.admin,
      hint: w.hasPassword ? "Saved: leave empty to keep it" : "" }));
    if (!rdpList.length) rdpList = [{ from: -1, name: "", host: "", port: "", user: "", password: "", blank: false, res: "", scale: 0, admin: false, hint: "" }];
    rdpData = rdpList[0];
    rdpShowEdit(!rdpSet);
  } catch (e) { rdpErr(e.message); }
}
function rdpShowEdit(fresh) {
  $("rdpEdit").hidden = false;
  $("rdpName").value = rdpData.name;
  $("rdpHost").value = rdpData.host;
  $("rdpPort").value = rdpData.port;
  $("rdpUser").value = rdpData.user;
  $("rdpPass").value = rdpData.password;
  $("rdpBlank").checked = rdpData.blank;
  $("rdpPass").disabled = rdpData.blank;
  $("rdpPass").placeholder = rdpData.hint || "";
  if (platform() === "android") rdpShowDisplay();
  rdpTabs();
  $("rdpSave").hidden = false;
  if (platform() !== "android" || onTv || fresh) $("rdpHost").focus(); // on a phone it would open the keyboard over the details
}
async function rdpConnect(d, way) {
  const to = (rdpWays(d)[way] || { address: d.rdp }).address;
  rdpBusy.add(d.id);
  render();
  try {
    const r = await api("rdp", { action: "connect", id: d.id, way });
    toast("Opening Remote Desktop to " + to + "…" + (r && r.note ? " " + r.note : d.known && !d.online ? " UniFi sees this PC as offline: wake it first if it doesn't connect." : ""));
  } catch (e) { toast(e.message, true); }
  rdpBusy.delete(d.id);
  render();
}
$("rdpForm").onsubmit = async (ev) => {
  ev.preventDefault();
  if ($("rdpEdit").hidden) return;
  rdpErr("");
  $("rdpSave").disabled = true;
  try {
    rdpKeep();
    const r = await api("rdp", { action: "save", id: rdpId, ways: rdpList.map(({ hint, ...w }) => w) });
    $("rdpPass").value = "";
    rdpList = [];
    $("rdpDlg").hidden = true;
    const press = platform() === "android" ? "Tap" : "Click";
    toast("Saved. " + press + " the monitor button to " + (r.ways.length > 1 ? `choose between the ${r.ways.length} ways to connect.` : "connect to " + r.ways[0].address + "."));
    load();
  } catch (e) { rdpErr(e.message); }
  $("rdpSave").disabled = false;
};
$("rdpCancel").onclick = () => ($("rdpDlg").hidden = true);

// ---------- Remote Desktop backup (Windows app): Windows' own file dialog comes from the app ----------
let bakMode = "save";
function bakCount() { return state.devices.filter((d) => d.rdp).length; }
function bakMsg(el, m) { $(el).textContent = m || ""; $(el).hidden = !m; }
function bakShow(mode) {
  bakMode = mode;
  for (const b of $("bakSeg").children) b.setAttribute("aria-pressed", String(b.dataset.v === mode));
  const n = bakCount();
  const save = mode === "save";
  $("bakHelp").innerHTML = save
    ? (n ? `Saves the Remote Desktop details of the ${n} ${n === 1 ? "PC" : "PCs"} in your list that ${n === 1 ? "has" : "have"} them, passwords included, into one file encrypted with a password you choose (AES-256). Use it to move them to another PC or Windows account.`
      : "No PC in your list has Remote Desktop details yet. Set them up from a PC's … menu first.")
    : "Each PC in your list gets the details saved under the <b>same PC name</b>, replacing what it has now. Details of PCs whose names aren't in your list are left out.";
  $("bakPassLbl").textContent = save ? "Password for the backup (at least 8 characters)" : "Backup password";
  $("bakPass2Box").hidden = !save;
  $("bakPass").value = $("bakPass2").value = "";
  $("bakGo").textContent = save ? "Save backup…" : "Choose backup…";
  $("bakGo").disabled = save && !n;
  bakMsg("bakErr");
  bakMsg("bakResult");
  $("bakPass").focus();
}
$("bakBtn").onclick = () => { $("bakDlg").hidden = false; bakShow("save"); };
$("bakClose").onclick = () => ($("bakDlg").hidden = true);
$("bakSeg").addEventListener("click", (ev) => {
  const b = ev.target.closest("button[data-v]");
  if (b && b.dataset.v !== bakMode && !$("bakGo").dataset.busy) bakShow(b.dataset.v);
});
$("bakForm").onsubmit = async (ev) => {
  ev.preventDefault();
  const go = $("bakGo");
  if (go.dataset.busy) return;
  bakMsg("bakErr");
  bakMsg("bakResult");
  const pass = $("bakPass").value;
  if (bakMode === "save") {
    if ([...pass].length < 8) { bakMsg("bakErr", "Choose a password of at least 8 characters."); return; }
    if (pass !== $("bakPass2").value) { bakMsg("bakErr", "The two passwords don't match."); return; }
  } else if (!pass) { bakMsg("bakErr", "Enter the password the backup was saved with."); return; }
  go.dataset.busy = "1";
  go.disabled = true;
  try {
    const r = await api("rdpbackup", { action: bakMode, password: pass });
    if (!r.cancelled) {
      $("bakPass").value = $("bakPass2").value = "";
      if (bakMode === "save") {
        bakMsg("bakResult", `Saved ${r.count} ${r.count === 1 ? "PC" : "PCs"} to ${r.file}. Keep the password somewhere safe: the file can't be opened without it.`);
      } else {
        let m = r.restored.length ? "Restored: " + r.restored.join(", ") + "." : "No PC in your list has a name that's in this backup, so nothing was restored.";
        if (r.dropped.length) m += " Left out (not in your list): " + r.dropped.join(", ") + ".";
        bakMsg("bakResult", m);
        load();
      }
    }
  } catch (e) { bakMsg("bakErr", e.message); }
  delete go.dataset.busy;
  go.disabled = false;
};
$("rdpForget").onclick = async () => {
  const b = $("rdpForget");
  if (rdpList.length > 1) { // one of several: out of the dialog, final with Save
    const i = rdpList.indexOf(rdpData);
    rdpList.splice(i, 1);
    rdpData = rdpList[Math.min(i, rdpList.length - 1)];
    rdpErr("");
    rdpShowEdit(false);
    return;
  }
  if (b.dataset.armed !== "1") { // a second click confirms
    b.dataset.armed = "1";
    b.textContent = Click + " again to forget";
    setTimeout(() => { if (b.dataset.armed === "1") { b.dataset.armed = ""; b.textContent = "Forget"; } }, 4000);
    return;
  }
  b.dataset.armed = "";
  b.textContent = "Forget";
  try {
    await api("rdp", { action: "forget", id: rdpId });
    $("rdpDlg").hidden = true;
    toast("Remote Desktop details removed.");
    load();
  } catch (e) { rdpErr(e.message); }
};
$("addBtn").onclick = openAdd;
$("lookBtn").onclick = openLook;
$("lookClose").onclick = () => ($("lookDlg").hidden = true);
for (const seg of ["themeSeg", "backdropSeg"]) {
  $(seg).addEventListener("click", async (ev) => {
    const b = ev.target.closest("button[data-v]");
    if (!b) return;
    const body = seg === "themeSeg"
      ? { theme: b.dataset.v || "system", backdrop: state.native ? state.backdrop : "" }
      : { theme: state.theme || "system", backdrop: b.dataset.v };
    try { await api("look", body); await load(); markLook(); } catch (e) { toast(e.message, true); }
  });
}
$("infoBtn").onclick = () => ($("infoDlg").hidden = false);
$("licBtn").onclick = async () => {
  try {
    const r = await fetch("licences.txt");
    if (!r.ok) throw new Error("couldn't read the licences");
    $("licText").textContent = await r.text();
    $("licText").hidden = false;
    $("licBtn").hidden = true;
    $("licText").focus();
  } catch (e) { toast(e.message, true); }
};
$("infoClose").onclick = () => ($("infoDlg").hidden = true);
$("keyChip").onclick = openKey;
$("keyBtn").onclick = openKey;
$("refresh").onclick = async () => {
  const b = $("refresh");
  b.classList.add("busy");
  await api("refresh", {}).catch(() => {});
  setTimeout(async () => { await load(); b.classList.remove("busy"); }, 2500);
};
$("addCancel").onclick = () => ($("addDlg").hidden = true);
$("addSave").onclick = saveAdd;
$("addSearch").oninput = renderAdd;
$("addBody").addEventListener("change", (ev) => {
  const i = ev.target;
  if (!i.dataset.id) return;
  if (i.checked) picked.set(i.dataset.id, { id: i.dataset.id, console: i.dataset.c, consoleName: i.dataset.cn, site: i.dataset.s, mac: i.dataset.mac, name: i.dataset.name, img: i.dataset.img || "" });
  else picked.delete(i.dataset.id);
  updateAddCount();
});
$("keyForm").onsubmit = saveKey;
$("keyCancel").onclick = () => ($("keyDlg").hidden = true);
$("keyDateOnly").onclick = async () => {
  try { await api("expiry", { expires: $("keyExp").value }); $("keyDlg").hidden = true; toast("Expiry date saved."); await load(); }
  catch (e) { showKeyErr(e.message); }
};
$("keyForget").onclick = async () => {
  const b = $("keyForget");
  if (b.dataset.armed !== "1") { // a second click confirms, instead of a browser pop-up
    b.dataset.armed = "1";
    b.textContent = Click + " again to forget";
    setTimeout(() => { b.dataset.armed = ""; b.textContent = "Forget key"; }, 4000);
    return;
  }
  b.dataset.armed = "";
  b.textContent = "Forget key";
  await api("forget", {}).catch((e) => toast(e.message, true));
  $("keyDlg").hidden = true;
  await load();
};
// Closes the menu or the top dialog; false when nothing was open. Escape, and Back on Android.
function closeTop() {
  if (!$("menu").hidden) { closeMenu(); return true; }
  for (const id of ["infoDlg", "lookDlg", "updDlg", "rdpDlg", "bakDlg", "keyDlg", "addDlg"]) {
    if (!$(id).hidden) { $(id).hidden = true; return true; }
  }
  return false;
}
window.__back = closeTop;
document.addEventListener("keydown", (ev) => {
  if (ev.key === "Escape") closeTop();
});

// Android TV remotes (and keyboards on tablets): the arrow keys move the focus to the nearest
// control in that direction, within the open menu or dialog if there is one.
if (platform() === "android") {
  const focusables = () => {
    const scope = !$("menu").hidden ? $("menu") : [...document.querySelectorAll(".scrim")].find((s) => !s.hidden) || document;
    return [...scope.querySelectorAll("button, input, summary, [tabindex]:not([tabindex='-1'])")].filter((el) => {
      if (el.disabled || el.closest("[hidden]")) return false;
      // Inside a closed "Probably can't be woken" group: Chromium still gives these a position,
      // but they can't take the focus (the remote used to get stuck on the row above them).
      const det = el.closest("details");
      if (det && !det.open && !(el.tagName === "SUMMARY" && el.parentElement === det)) return false;
      if (el.checkVisibility && !el.checkVisibility({ contentVisibilityAuto: true, visibilityProperty: true })) return false;
      const r = el.getBoundingClientRect();
      return r.width > 0 && r.height > 0;
    });
  };
  const isEnter = (ev) => ev.key === "Enter" || ev.keyCode === 13 || ev.keyCode === 23;
  const isText = (t) => t && t.tagName === "INPUT" && !/checkbox|radio|button|submit|date/.test(t.type);
  // A row of Add devices is one stop for the remote: its tick box (the label around it shows the
  // focus). Scroll the whole row into view, not just the small box.
  const show = (el) => (el.closest(".arow, .dev") || el).scrollIntoView({ block: "nearest" });

  // On a TV the on-screen keyboard opens whenever a text field gets the focus, and then takes the
  // D-pad for itself, so passing over the search box or the key box trapped the remote. Fields stay
  // keyboard-less (inputmode none) until the user presses OK on one.
  if (onTv) {
    for (const i of document.querySelectorAll("input")) if (isText(i)) i.setAttribute("inputmode", "none");
    document.addEventListener("focusout", (ev) => { if (isText(ev.target)) ev.target.setAttribute("inputmode", "none"); });
  }
  const typeIn = (t) => {
    t.blur();
    t.setAttribute("inputmode", "text");
    t.focus();
    if (window.UniwakeAndroid && UniwakeAndroid.showKeyboard) UniwakeAndroid.showKeyboard();
  };

  // OK on a tick box toggles it once. The box's own Enter handling is blocked at every stage, and a
  // real click that some remotes send as well within half a second is dropped, so it can't toggle
  // twice (which looked like the press did nothing).
  let keyToggled = { el: null, at: 0 };
  for (const type of ["keypress", "keyup"]) {
    document.addEventListener(type, (ev) => { if (isEnter(ev) && ev.target.type === "checkbox") ev.preventDefault(); }, true);
  }
  document.addEventListener("click", (ev) => {
    if (!ev.isTrusted || Date.now() - keyToggled.at > 500) return;
    const box = ev.target.type === "checkbox" ? ev.target : ev.target.closest("label")?.querySelector("input[type=checkbox]");
    if (box && box === keyToggled.el) { ev.preventDefault(); ev.stopPropagation(); }
  }, true);

  document.addEventListener("keydown", (ev) => {
    const dirs = { ArrowUp: [0, -1], ArrowDown: [0, 1], ArrowLeft: [-1, 0], ArrowRight: [1, 0] };
    const t = ev.target;
    if (isEnter(ev) && t.type === "checkbox") {
      ev.preventDefault();
      if (!ev.repeat) { keyToggled = { el: t, at: Date.now() }; t.click(); }
      return;
    }
    if (isEnter(ev) && onTv && isText(t) && t.getAttribute("inputmode") === "none") { ev.preventDefault(); typeIn(t); return; }
    if (isEnter(ev) && t.type === "date" && t.showPicker) { ev.preventDefault(); try { t.showPicker(); } catch (e) { /* not allowed here */ } return; }
    const d = dirs[ev.key];
    if (!d) return;
    const typing = isText(t) && !(onTv && t.getAttribute("inputmode") === "none");
    if (typing && d[0] !== 0) return; // left/right move the caret
    const list = focusables();
    if (!list.length) return;
    ev.preventDefault();
    if (!list.includes(t)) { list[0].focus(); show(list[0]); return; }
    const a = t.getBoundingClientRect(), ax = a.left + a.width / 2, ay = a.top + a.height / 2;
    let best = null;
    if (d[1]) {
      // Up/down move through the screen's sections in order (title bar → list → Add devices →
      // footer; in a dialog: top → scrolling list → buttons). Screen positions are compared only
      // within one section: rows scrolled out of a dialog's list sit below its buttons on screen,
      // which used to send the remote to Cancel, or nowhere.
      const sec = (el) => {
        if (el.id === "addBtn") return 2;
        const s = el.closest(".bar, .dhead, main, .dbody, .foot, .dfoot");
        return !s ? 0 : s.matches(".bar, .dhead") ? 0 : s.matches("main, .dbody") ? 1 : 3;
      };
      const here = sec(t);
      const c = [];
      for (const el of list) {
        if (el === t) continue;
        const b = el.getBoundingClientRect(), s = sec(el);
        if (s !== here && (s - here) * d[1] < 0) continue; // a section the other way
        const gap = d[1] > 0 ? b.top - a.bottom : a.top - b.bottom;
        if (s === here && gap < -2) continue;
        c.push({ el, s, b, across: Math.abs(b.left + b.width / 2 - ax) });
      }
      // This section first; else the next section with anything in it, from its near edge.
      let pool = c.filter((x) => x.s === here);
      if (!pool.length && c.length) {
        const next = d[1] > 0 ? Math.min(...c.map((x) => x.s)) : Math.max(...c.map((x) => x.s));
        pool = c.filter((x) => x.s === next);
      }
      for (const x of pool) x.gap = d[1] > 0 ? x.b.top : -x.b.bottom;
      const near = Math.min(...pool.map((x) => x.gap));
      let line = pool.filter((x) => x.gap <= near + 16);
      const same = t.dataset.act && line.filter((x) => x.el.dataset.act === t.dataset.act); // Wake → Wake
      if (same && same.length) line = same;
      for (const x of line) if (!best || x.across < best.across) best = x;
      best = best && best.el;
    } else {
      let bestScore = Infinity;
      for (const el of list) {
        if (el === t) continue;
        const b = el.getBoundingClientRect(), bx = b.left + b.width / 2, by = b.top + b.height / 2;
        const along = (bx - ax) * d[0];
        if (along <= 1) continue;
        const score = along + Math.abs(by - ay) * 2.5;
        if (score < bestScore) { bestScore = score; best = el; }
      }
    }
    if (best) { best.focus({ preventScroll: true }); show(best); }
  });
  // A dialog that opens takes the focus, so the remote works in it at once.
  const mo = new MutationObserver(() => {
    const open = [...document.querySelectorAll(".scrim")].find((s) => !s.hidden);
    if (open && !open.contains(document.activeElement)) {
      const first = open.querySelector("input:not([type='checkbox']), button.accent, button");
      if (first && !matchMedia("(pointer: coarse)").matches) first.focus();
    }
  });
  for (const s of document.querySelectorAll(".scrim")) mo.observe(s, { attributes: true, attributeFilter: ["hidden"] });
}
document.addEventListener("contextmenu", (ev) => { if (!ev.target.closest("input")) ev.preventDefault(); });
matchMedia("(prefers-color-scheme: dark)").addEventListener("change", () => { applyLook(); render(); });

// Fresh state every 3 s while visible (it's local and cheap); check in with the app every 20 s.
setInterval(() => { if (!document.hidden) load(); }, 3000);
setInterval(() => api("ping", {}).catch(() => {}), 20000);
document.addEventListener("visibilitychange", () => { if (!document.hidden) load(); });
addEventListener("pagehide", () => navigator.sendBeacon("api/bye"));
api("ping", {}).catch(() => {});
load().then(() => {
  // The Windows window starts hidden; show it once this first state has been painted (two frames).
  if (state && state.native) requestAnimationFrame(() => requestAnimationFrame(() => windowOp("ready")));
  if (state && !state.key.set) openKey();
  else if (/[#&]open=key/.test(location.hash)) openKey();   // for previews
  else if (/[#&]open=add/.test(location.hash)) openAdd();
  else if (/[#&]open=info/.test(location.hash)) $("infoDlg").hidden = false;
  else if (/[#&]open=look/.test(location.hash)) openLook();
  else if (/[#&]open=rdp/.test(location.hash) && state && state.devices.length) openRDP(state.devices[0].id);
});

$("rdpBlank").onchange = () => { $("rdpPass").disabled = $("rdpBlank").checked; if ($("rdpBlank").checked) $("rdpPass").value = ""; };