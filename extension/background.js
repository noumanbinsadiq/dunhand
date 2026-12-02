// Dunhand — connects the Dunhand app (native messaging host com.dunhand.host) to this Chrome profile.
// It works only in tabs inside one collapsed "Dunhand" tab group, opened in the background and never focused.
// It drives pages with chrome.debugger (Chrome DevTools Protocol). Its page helper runs in an isolated world,
// so the page's own scripts cannot see or tamper with it. It has no "run JavaScript" op, never types into
// password or one-time-code fields, and dismisses (never accepts) page dialogs.
"use strict";
const HOST = "com.dunhand.host";
const GROUP_TITLE = "Dunhand";
let port = null;
const attached = new Set();
const worlds = new Map(); // tabId -> isolated-world execution context id
const books = new Map();  // tabId -> { requests, dialogs }

async function profileId() {
  const s = await chrome.storage.local.get("pid");
  if (s.pid) return s.pid;
  const pid = "p-" + [...crypto.getRandomValues(new Uint8Array(6))].map((b) => b.toString(16).padStart(2, "0")).join("");
  await chrome.storage.local.set({ pid });
  return pid;
}

async function connect() {
  if (port) return;
  try { port = chrome.runtime.connectNative(HOST); } catch (e) { port = null; return; }
  port.onMessage.addListener(onMsg);
  port.onDisconnect.addListener(() => { port = null; setTimeout(connect, 5000); });
  port.postMessage({ hello: true, profile: await profileId(), ext: chrome.runtime.getManifest().version });
}
chrome.runtime.onStartup.addListener(connect);
chrome.runtime.onInstalled.addListener(connect);
chrome.alarms.create("reconnect", { periodInMinutes: 1 });
chrome.alarms.onAlarm.addListener(connect);
connect();

const book = (t) => { if (!books.has(t)) books.set(t, { requests: 0, dialogs: [] }); return books.get(t); };
const short = (s, n) => (s = String(s)).length > n ? s.slice(0, n - 1) + "…" : s;
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const cdp = (tabId, method, params = {}) => chrome.debugger.sendCommand({ tabId }, method, params);

chrome.debugger.onDetach.addListener((src) => { attached.delete(src.tabId); worlds.delete(src.tabId); });
chrome.tabs.onRemoved.addListener((t) => { attached.delete(t); worlds.delete(t); books.delete(t); });
chrome.debugger.onEvent.addListener((src, method, p) => {
  const t = src.tabId;
  if (!attached.has(t)) return;
  if (method === "Page.javascriptDialogOpening") {
    // Never accept a page's alert/confirm/prompt/"Leave site?" box: dismiss it and report it.
    book(t).dialogs.push(`${p.type} "${short(p.message || "", 120)}"`);
    cdp(t, "Page.handleJavaScriptDialog", { accept: false }).catch(() => {});
  } else if (method === "Network.requestWillBeSent") {
    book(t).requests++;
  } else if (method === "Runtime.executionContextsCleared") {
    worlds.delete(t);
  } else if (method === "Runtime.executionContextDestroyed") {
    if (worlds.get(t) === p.executionContextId) worlds.delete(t);
  } else if (method === "Page.frameNavigated" && p.frame && !p.frame.parentId) {
    worlds.delete(t);
  }
});

// Popups opened from a Dunhand tab join the Dunhand group, so Dunhand never works outside it.
chrome.tabs.onCreated.addListener(async (tab) => {
  if (!tab.openerTabId) return;
  const gid = await groupId();
  const opener = await chrome.tabs.get(tab.openerTabId).catch(() => null);
  if (gid !== null && opener && opener.groupId === gid) chrome.tabs.group({ groupId: gid, tabIds: tab.id }).catch(() => {});
});

async function attach(tabId) {
  if (attached.has(tabId)) return;
  await chrome.debugger.attach({ tabId }, "1.3");
  attached.add(tabId);
  for (const [m, p] of [["Page.enable"], ["Runtime.enable"], ["Network.enable"],
    ["Emulation.setFocusEmulationEnabled", { enabled: true }], ["Page.setWebLifecycleState", { state: "active" }]])
    await cdp(tabId, m, p).catch(() => {});
}

async function world(tabId) {
  if (worlds.has(tabId)) return worlds.get(tabId);
  const { frameTree } = await cdp(tabId, "Page.getFrameTree");
  const { executionContextId } = await cdp(tabId, "Page.createIsolatedWorld", { frameId: frameTree.frame.id, worldName: "dunhand" });
  worlds.set(tabId, executionContextId);
  return executionContextId;
}

// evalLib runs Dunhand's own fixed helper code (never code from a request) in the isolated world.
async function evalLib(tabId, expr) {
  await attach(tabId);
  for (let attempt = 0; attempt < 2; attempt++) {
    const contextId = await world(tabId);
    let r;
    try {
      r = await cdp(tabId, "Runtime.evaluate", { expression: expr, contextId, awaitPromise: true, returnByValue: true, userGesture: true });
    } catch (e) {
      if (attempt === 0 && /context/i.test(String(e.message))) { worlds.delete(tabId); continue; }
      throw e;
    }
    if (r.exceptionDetails) {
      const d = r.exceptionDetails;
      throw new Error(String((d.exception && d.exception.description) || d.text).split("\n")[0].replace(/^Error: /, ""));
    }
    return r.result.value;
  }
}

// ---------- page helper (installed once per page, inside the isolated world) ----------
function dunhandLib() {
  if (window.__dunhand && window.__dunhand.v === 1) return;
  const refs = new Map(), ids = new WeakMap();
  let seq = 0;
  const norm = (s) => String(s || "").replace(/[\s ]+/g, " ").trim().toLowerCase();
  const INTER = "a[href],button,input:not([type=hidden]),select,textarea,summary,[contenteditable=''],[contenteditable=true],[onclick]," +
    "[role=button],[role=link],[role=checkbox],[role=radio],[role=switch],[role=tab],[role=menuitem],[role=menuitemcheckbox],[role=menuitemradio]," +
    "[role=option],[role=combobox],[role=textbox],[role=searchbox],[role=slider],[role=spinbutton],[role=treeitem],[tabindex]:not([tabindex='-1'])";
  const all = (root = document, out = []) => {
    for (const e of root.querySelectorAll("*")) { out.push(e); if (e.shadowRoot) all(e.shadowRoot, out); }
    return out;
  };
  const up = (e) => e.parentElement || (e.parentNode && e.parentNode.host) || null;
  const within = (a, b) => { for (let x = a; x; x = up(x)) if (x === b) return true; return false; };
  const visible = (e) => {
    const r = e.getBoundingClientRect();
    if (r.width < 1 || r.height < 1) return false;
    const s = getComputedStyle(e);
    return s.visibility !== "hidden" && s.display !== "none" && s.opacity !== "0";
  };
  const isInter = (e) => e.matches(INTER) && e.tagName !== "LABEL";
  const role = (e) => {
    const r = e.getAttribute("role"); if (r) return r.split(" ")[0];
    const t = e.tagName.toLowerCase(), ty = (e.getAttribute("type") || "").toLowerCase();
    if (t === "a") return "link";
    if (t === "button" || t === "summary") return "button";
    if (t === "select") return e.multiple ? "listbox" : "select";
    if (t === "textarea") return "textbox";
    if (t === "input") return { checkbox: "checkbox", radio: "radio", button: "button", submit: "button", reset: "button", range: "slider",
      number: "spinbutton", search: "searchbox", file: "file", password: "password" }[ty] || "textbox";
    if (e.isContentEditable) return "textbox";
    return t;
  };
  const txt = (e) => norm(e.innerText || e.textContent);
  const name = (e) => {
    let n = e.getAttribute("aria-label");
    if (!n && e.getAttribute("aria-labelledby"))
      n = e.getAttribute("aria-labelledby").split(" ").map((i) => { const x = (e.getRootNode().getElementById ? e.getRootNode() : document).getElementById(i); return x ? x.innerText : ""; }).join(" ");
    if (!n && e.labels && e.labels.length) n = [...e.labels].map((l) => l.innerText).join(" ");
    if (!n && /^(INPUT|TEXTAREA|SELECT)$/.test(e.tagName)) n = e.placeholder || e.title || e.name || e.id || " ";
    if (!n && e.tagName === "INPUT" && /^(submit|button|reset)$/.test(e.type)) n = e.value;
    if (!n) n = e.innerText || e.title || (e.querySelector && e.querySelector("img[alt]") && e.querySelector("img[alt]").alt) || "";
    n = String(n).replace(/[\s ]+/g, " ").trim();
    return n.length > 80 ? n.slice(0, 77) + "…" : n;
  };
  // A secret field is a password or one-time-code field, judged from the DOM (a page can disguise one).
  const secret = (e) => !!e && (e.type === "password" || /one-time-code|password/.test(e.autocomplete || "") ||
    /(^|[^a-z0-9])(otp|2fa|totp|mfa|passcode|passwd|pin|one.?time|verification.?code|security.?code|auth.?code|cvv|cvc)([^a-z0-9]|$)/i.test([e.name, e.id, e.getAttribute && e.getAttribute("aria-label"), e.placeholder].join(" ")));
  // Focus inside an embedded frame cannot be checked from here, so it is treated like a secret field.
  const frame = (e) => !!e && /^(IFRAME|FRAME|OBJECT|EMBED)$/.test(e.tagName);
  const guarded = (e) => secret(e) || frame(e);
  const deepActive = () => { let a = document.activeElement; while (a && a.shadowRoot && a.shadowRoot.activeElement) a = a.shadowRoot.activeElement; return a; };
  const disabled = (e) => e.disabled || e.getAttribute("aria-disabled") === "true" || !!(e.closest && e.closest("fieldset[disabled]"));
  const state = (e) => {
    const s = [], r = role(e);
    if (/^(textbox|searchbox|spinbutton|combobox)$/.test(r) && "value" in e && e.value && !secret(e)) s.push('value="' + String(e.value).slice(0, 40) + '"');
    if ((r === "password" || secret(e)) && e.value) s.push('value="•••"');
    if (e.tagName === "SELECT") s.push('value="' + (e.selectedOptions[0] ? e.selectedOptions[0].text.trim() : "") + '"');
    const ch = e.getAttribute("aria-checked") || e.getAttribute("aria-pressed") || e.getAttribute("aria-selected") || ("checked" in e && /checkbox|radio/.test(e.type) ? String(e.checked) : null);
    if (ch === "true") s.push("checked"); else if (ch === "false" && /checkbox|radio|switch|menuitemcheckbox/.test(r)) s.push("unchecked");
    if (e.getAttribute("aria-expanded") === "true") s.push("expanded");
    if (disabled(e)) s.push("disabled");
    if (e === deepActive()) s.push("focused");
    if (secret(e)) s.push("secret");
    return s.join(" ");
  };
  const ref = (e) => { let id = ids.get(e); if (!id) { id = "e" + ++seq; ids.set(e, id); refs.set(id, e); } return id; };
  const line = (e) => { const st = state(e); return `${ref(e)} ${role(e)} "${name(e)}"${st ? " " + st : ""}`; };
  const byRef = (r) => {
    const e = refs.get("e" + String(r).replace(/^\D+/, ""));
    if (!e || !e.isConnected) throw new Error(`ref ${r} is gone (page changed); run browser_read again`);
    return e;
  };
  const deepQuery = (sel) => all().filter((e) => e.matches(sel));
  const score = (e, q) => {
    const words = q.split(" ").filter(Boolean);
    const hay = [name(e), e.getAttribute("title"), e.getAttribute("placeholder"), e.getAttribute("aria-label"), "value" in e && typeof e.value === "string" && !secret(e) ? e.value : "", e.id, e.getAttribute("name"), e.getAttribute("data-testid")].map(norm);
    const nm = hay[0];
    let s = 0;
    if (hay.some((h) => h === q)) s = 100;
    else if (nm.startsWith(q)) s = 80;
    else if (hay.some((h) => h.includes(q))) s = 60;
    else {
      const blob = hay.join(" ") + " " + role(e);
      const hit = words.filter((w) => blob.includes(w)).length;
      if (!hit) return 0;
      s = 40 * hit / words.length;
    }
    if (isInter(e)) s += 15;
    if (words.includes(role(e))) s += 10;
    if (disabled(e)) s -= 20;
    return s - Math.min(nm.length, 200) / 50;
  };
  const interAncestor = (e) => { for (let x = e, i = 0; x && i < 6; x = up(x), i++) if (x.nodeType === 1 && isInter(x)) return x; return e; };
  const search = (q, max, roles) => {
    q = norm(q);
    const seen = new Map();
    for (const e of all()) {
      if (!visible(e)) continue;
      const inter = isInter(e);
      if (!inter) {
        const own = norm([...e.childNodes].filter((n) => n.nodeType === 3).map((n) => n.textContent).join(" "));
        if (!own || !own.includes(q.split(" ")[0])) continue;
      }
      let s = score(e, q);
      if (s <= 0) continue;
      const t = inter ? e : interAncestor(e);
      if (roles && !roles.test(role(t))) continue;
      if (t !== e) s -= 5;
      if (!seen.has(t) || seen.get(t) < s) seen.set(t, s);
    }
    return [...seen.entries()].sort((a, b) => b[1] - a[1]).slice(0, max).map((x) => x[0]);
  };
  const resolve = (a) => {
    if (a.ref) return byRef(a.ref);
    if (a.selector) { const v = deepQuery(a.selector); const e = v.find(visible); if (e) return e; }
    if (a.text) { const e = search(a.text, 1, null)[0]; if (e) return e; }
    return null;
  };
  const deepPoint = (x, y) => { let e = document.elementFromPoint(x, y); while (e && e.shadowRoot) { const d = e.shadowRoot.elementFromPoint(x, y); if (!d || d === e) break; e = d; } return e; };
  window.__dunhand = {
    v: 1,
    read(a) {
      const root = a.ref ? byRef(a.ref) : document;
      const max = a.max || 60, f = norm(a.filter || "").split(" ").filter(Boolean);
      const els = all(root.shadowRoot || root).filter((e) => (isInter(e) || (a.all && /^H[1-4]$/.test(e.tagName))) && visible(e));
      const listed = new Set(els), out = [];
      for (const e of els) {
        if (e.tagName === "INPUT" && e.closest("label") && listed.has(e.closest("label"))) continue;
        const l = line(e);
        if (f.length && !f.every((w) => norm(l).includes(w))) continue;
        out.push(l);
      }
      const head = `${document.title.slice(0, 60)} — ${location.href.slice(0, 100)}`;
      return [head, ...out.slice(0, max), out.length > max ? `… ${out.length - max} more (use filter or max)` : ""].filter(Boolean).join("\n");
    },
    find(a) {
      const r = search(a.query || "", a.max || 10, null);
      return r.length ? r.map(line).join("\n") : "no match for " + JSON.stringify(a.query);
    },
    point(a) {
      const e = resolve(a);
      if (!e) return null;
      e.scrollIntoView({ block: "center", inline: "center" });
      const r = e.getBoundingClientRect();
      const x = r.left + r.width / 2, y = r.top + r.height / 2;
      const hit = deepPoint(x, y);
      return { x, y, ref: ref(e), role: role(e), name: name(e), disabled: disabled(e), secret: guarded(e),
        covered: !!hit && !within(hit, e) && !within(e, hit), native: e.tagName === "SELECT",
        checked: (e.getAttribute("aria-checked") || e.getAttribute("aria-pressed") || String(!!e.checked)) === "true" };
    },
    // probe: is the target (or, with no target, the focused element) a secret field?
    probe(a) {
      if (a.ref || a.text || a.selector) { const e = resolve(a); return { found: !!e, secret: guarded(e) }; }
      return { found: true, secret: guarded(deepActive()) };
    },
    activeSecret() { return guarded(deepActive()); },
    click(r) { const e = byRef(r); e.focus && e.focus(); e.click(); return "clicked " + name(e); },
    focus(r) { const e = byRef(r); e.focus && e.focus(); return within(deepActive(), e); },
    gone(a) { return !resolve(a); },
    selectNative(r, want) {
      const e = byRef(r), w = norm(want);
      const o = [...e.options].find((o) => norm(o.text) === w || o.value === want) || [...e.options].find((o) => norm(o.text).includes(w));
      if (!o) throw new Error("no option " + JSON.stringify(want) + " (have: " + [...e.options].map((o) => o.text.trim()).slice(0, 15).join(", ") + ")");
      Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, "value").set.call(e, o.value);
      e.dispatchEvent(new Event("input", { bubbles: true })); e.dispatchEvent(new Event("change", { bubbles: true }));
      return "selected " + o.text.trim();
    },
    option(want) {
      const opts = all().filter((e) => visible(e) && (/^(option|menuitem|menuitemradio|menuitemcheckbox|treeitem|gridcell)$/.test(e.getAttribute("role") || "") ||
        (e.tagName === "LI" && e.closest("[role=listbox],[role=menu],ul[class*=menu],ul[class*=list]"))));
      const w = norm(want);
      const m = opts.find((e) => norm(name(e)) === w) || opts.find((e) => norm(name(e)).startsWith(w)) || opts.find((e) => norm(name(e)).includes(w));
      if (!m) return opts.length ? { none: opts.slice(0, 12).map((e) => name(e)) } : null;
      return { ref: ref(m) };
    },
    scrollTo(where) { scrollTo(0, where === "top" ? 0 : document.body.scrollHeight); return where; },
    viewport() { return { w: innerWidth, h: innerHeight }; },
    text(a) { const e = a.ref || a.selector || a.text ? resolve(a) : document.body; return e ? (e.innerText || "") : ""; },
  };
}
const LIB = `(${dunhandLib.toString()})();`;
const J = JSON.stringify;
const lib = (t, call) => evalLib(t, LIB + "window.__dunhand." + call);

// Same rule as Dunhand's Go side: lowercase host without a trailing dot or a leading "www.".
const siteKey = (u) => {
  try {
    const x = new URL(u);
    if (x.protocol !== "http:" && x.protocol !== "https:") return "";
    return x.hostname.replace(/^\[|\]$/g, "").toLowerCase().replace(/\.$/, "").replace(/^www\./, "");
  } catch (e) { return ""; }
};
// expectSite refuses to act when the tab is no longer on the site the user approved (the page navigated by
// itself after the approval). It is checked when a message arrives and again right before input is sent.
async function expectSite(t, m) {
  if (!m || m.expect === undefined || m.expect === null || t === null || t === undefined) return;
  const x = await chrome.tabs.get(t);
  for (const u of [x.url, x.pendingUrl]) {
    if (u && siteKey(u) !== m.expect)
      throw new Error(`the page moved to ${siteKey(u) || "a non-web page"} after the action was approved for ${m.expect}; nothing was done`);
  }
}

async function waitPoint(t, a, ms) {
  const end = Date.now() + (ms || a.timeout || 15000);
  let last = null;
  while (Date.now() < end) {
    try { const p = await lib(t, `point(${J(a)})`); if (p) return p; } catch (e) { last = e; if (/is gone/.test(e.message)) throw e; }
    await sleep(350);
  }
  throw new Error("not found: " + (a.ref || a.selector || a.text) + (last ? " (" + last.message + ")" : ""));
}

async function stablePoint(t, a) {
  let p = await waitPoint(t, a);
  for (let i = 0; i < 15; i++) {
    await sleep(100);
    const q = await lib(t, `point(${J({ ref: p.ref })})`);
    if (!q) break;
    const still = Math.abs(q.x - p.x) < 1 && Math.abs(q.y - p.y) < 1;
    p = q;
    if (still) break;
  }
  return p;
}

const MODS = { alt: 1, option: 1, ctrl: 2, control: 2, cmd: 4, command: 4, meta: 4, shift: 8 };
const modBits = (s) => String(s || "").split("+").filter(Boolean).reduce((b, m) => b | (MODS[m.toLowerCase()] || 0), 0);
async function mouse(t, x, y) {
  await cdp(t, "Input.dispatchMouseEvent", { type: "mouseMoved", x, y });
  await cdp(t, "Input.dispatchMouseEvent", { type: "mousePressed", x, y, button: "left", clickCount: 1 });
  await cdp(t, "Input.dispatchMouseEvent", { type: "mouseReleased", x, y, button: "left", clickCount: 1 });
}
async function click(t, a) {
  await attach(t);
  const p = await stablePoint(t, a);
  if (p.disabled) throw new Error(`${p.ref} "${p.name}" is disabled`);
  await expectSite(t, a);
  if (p.covered) await lib(t, `click(${J(p.ref)})`);
  else await mouse(t, p.x, p.y);
  return `${p.ref} ${p.role} "${p.name}"`;
}

const KEYS = { enter: [13, "Enter", "\r"], tab: [9, "Tab"], escape: [27, "Escape"], esc: [27, "Escape"], backspace: [8, "Backspace"], delete: [46, "Delete"],
  arrowup: [38, "ArrowUp"], arrowdown: [40, "ArrowDown"], arrowleft: [37, "ArrowLeft"], arrowright: [39, "ArrowRight"], up: [38, "ArrowUp"], down: [40, "ArrowDown"],
  left: [37, "ArrowLeft"], right: [39, "ArrowRight"], home: [36, "Home"], end: [35, "End"], pageup: [33, "PageUp"], pagedown: [34, "PageDown"], space: [32, "Space", " "] };
const SAFE_ON_SECRET = new Set(["enter", "tab", "shift+tab", "escape", "esc", "arrowup", "arrowdown", "arrowleft", "arrowright", "up", "down", "left", "right"]);
const MAC_CMDS = { a: "selectAll", c: "copy", v: "paste", x: "cut", z: "undo" };
async function press(t, combo, repeat = 1) {
  await attach(t);
  if (!SAFE_ON_SECRET.has(String(combo).toLowerCase()) && await lib(t, "activeSecret()"))
    throw new Error("a password or one-time-code field (or an embedded frame Dunhand cannot check) has focus; Dunhand never types into those");
  const parts = String(combo).split("+"), k = parts.pop(), mods = modBits(parts.join("+"));
  const def = KEYS[k.toLowerCase()];
  let key, code, vk, text;
  if (def) { [vk, key, text] = def; code = key; if (key === "Space") key = " "; }
  else if (k.length === 1) { key = k; vk = k.toUpperCase().charCodeAt(0); code = /\d/.test(k) ? "Digit" + k : /[a-z]/i.test(k) ? "Key" + k.toUpperCase() : ""; text = k; }
  else { key = k; code = k; vk = 0; }
  if (mods & 6) text = undefined;
  const commands = mods & 4 && MAC_CMDS[k.toLowerCase()] ? [MAC_CMDS[k.toLowerCase()]] : undefined;
  for (let i = 0; i < Math.min(repeat || 1, 20); i++) {
    await cdp(t, "Input.dispatchKeyEvent", { type: text ? "keyDown" : "rawKeyDown", key, code, windowsVirtualKeyCode: vk, modifiers: mods, text, commands });
    await cdp(t, "Input.dispatchKeyEvent", { type: "keyUp", key, code, windowsVirtualKeyCode: vk, modifiers: mods });
  }
}

const SECRET_MSG = "that is a password or one-time-code field, or a field inside an embedded frame Dunhand cannot check; Dunhand never types into those";
async function typeInto(t, m) {
  if (m.ref || m.selector || m.text) {
    const p = await waitPoint(t, m);
    if (p.secret) throw new Error(SECRET_MSG);
    if (p.disabled) throw new Error(`${p.ref} "${p.name}" is disabled`);
    await expectSite(t, m);
    if (!(await lib(t, `focus(${J(p.ref)})`))) await mouse(t, p.x, p.y);
  } else await attach(t);
  if (await lib(t, "activeSecret()")) throw new Error(SECRET_MSG); // re-check what actually has focus
  await expectSite(t, m);
  if (m.clear) { await press(t, "cmd+a"); await press(t, "Backspace"); }
  if (m.value) await cdp(t, "Input.insertText", { text: String(m.value) });
  if (m.submit) await press(t, "Enter");
  return "typed";
}

async function selectOpt(t, m) {
  const want = String(m.option);
  const p = await waitPoint(t, m);
  if (p.native) { await expectSite(t, m); return await lib(t, `selectNative(${J(p.ref)}, ${J(want)})`); }
  if (p.disabled) throw new Error(`${p.ref} "${p.name}" is disabled`);
  await expectSite(t, m);
  await mouse(t, p.x, p.y);
  const end = Date.now() + (m.timeout || 8000);
  let seen = null;
  await sleep(250);
  while (Date.now() < end) {
    const o = await lib(t, `option(${J(want)})`);
    if (o && o.ref) { const r = await click(t, { ref: o.ref, expect: m.expect }); await sleep(150); return "selected " + r; }
    if (o && o.none) seen = o.none;
    await sleep(300);
  }
  await press(t, "Escape");
  throw new Error(`no option "${want}" in ${p.ref} "${p.name}"` + (seen ? " (visible: " + seen.join(", ") + ")" : " (no list opened)"));
}

// ---------- the Dunhand tab group ----------
async function groupId() {
  const { gid } = await chrome.storage.local.get("gid");
  if (gid === undefined) return null;
  const g = await chrome.tabGroups.get(gid).catch(() => null);
  return g ? g.id : null;
}
async function intoGroup(tabId) {
  let gid = await groupId();
  if (gid !== null) await chrome.tabs.group({ groupId: gid, tabIds: tabId }).catch(() => { gid = null; });
  if (gid === null) gid = await chrome.tabs.group({ tabIds: tabId });
  await chrome.tabGroups.update(gid, { title: GROUP_TITLE, color: "grey", collapsed: true });
  await chrome.storage.local.set({ gid });
}
async function workTab() {
  const { wtab } = await chrome.storage.local.get("wtab");
  const t = wtab ? await chrome.tabs.get(wtab).catch(() => null) : null;
  const gid = await groupId();
  return t && gid !== null && t.groupId === gid ? t.id : null;
}
async function openWork(url) {
  const cur = await workTab();
  if (cur) { await chrome.tabs.update(cur, { url }); return cur; }
  const wins = await chrome.windows.getAll({ windowTypes: ["normal"] });
  let tab;
  if (wins.length) {
    const w = wins.find((x) => x.focused) || wins[0];
    tab = await chrome.tabs.create({ windowId: w.id, url, active: false, index: 0 });
  } else {
    const w = await chrome.windows.create({ url, focused: false, state: "minimized" });
    tab = w.tabs[0];
  }
  await chrome.storage.local.set({ wtab: tab.id });
  await intoGroup(tab.id);
  return tab.id;
}
// target: the requested tab only if it is inside the Dunhand group; otherwise the work tab.
async function target(m) {
  const gid = await groupId();
  if (m.tab !== undefined && m.tab !== null) {
    const t = await chrome.tabs.get(Number(m.tab)).catch(() => null);
    if (!t || gid === null || t.groupId !== gid) throw new Error("tab " + m.tab + " is not in the Dunhand tab group");
    return t.id;
  }
  return await workTab();
}

async function loaded(t, ms) {
  const end = Date.now() + (ms || 30000);
  await attach(t).catch(() => {});
  while (Date.now() < end) {
    const x = await chrome.tabs.get(t);
    if (x.status === "complete") {
      const b = book(t), quietEnd = Math.min(end, Date.now() + 5000);
      let n = b.requests, last = Date.now();
      while (Date.now() < quietEnd && Date.now() - last < 600) { await sleep(150); if (b.requests !== n) { n = b.requests; last = Date.now(); } }
      return "loaded";
    }
    await sleep(300);
  }
  throw new Error("page did not finish loading");
}

async function handle(m, t) {
  const need = () => { if (t === null || t === undefined) throw new Error("no Dunhand tab yet; open a page first"); return t; };
  switch (m.op) {
    case "where": return t ? "ok" : "no tab";
    case "tabs": {
      const gid = await groupId();
      if (gid === null) return "";
      const work = await workTab();
      return (await chrome.tabs.query({ groupId: gid }))
        .map((x) => `${x.id}${x.id === work ? " [work tab]" : ""} ${short(x.title, 60)} — ${short(x.url, 100)}`).join("\n");
    }
    case "open": return "opened in tab " + await openWork(m.url || "about:blank");
    case "nav": await chrome.tabs.update(need(), { url: m.url }); await sleep(500); return "ok";
    case "back":
      await chrome.tabs.goBack(need()).catch((e) => { throw new Error("cannot go back: " + e.message); });
      await sleep(400); return await loaded(t, m.timeout);
    case "load": return await loaded(need(), m.timeout);
    case "read": return await lib(need(), `read(${J({ filter: m.filter, max: m.max, all: m.all })})`);
    case "find": return await lib(need(), `find(${J({ query: m.query, max: m.max })})`);
    case "probe": return await lib(need(), `probe(${J({ ref: m.ref, text: m.text, selector: m.selector })})`);
    case "wait": {
      need();
      const end = Date.now() + (m.timeout || 15000);
      if (m.urlhas) { while (Date.now() < end) { const x = await chrome.tabs.get(t); if (x.url.includes(m.urlhas)) return x.url; await sleep(300); } throw new Error("address never contained " + m.urlhas); }
      if (m.gone) { while (Date.now() < end) { if (await lib(t, `gone(${J(m)})`).catch(() => false)) return "gone"; await sleep(350); } throw new Error("still there: " + (m.text || m.selector || m.ref)); }
      const p = await waitPoint(t, m);
      return `${p.ref} ${p.role} "${p.name}"`;
    }
    case "click": return await click(need(), m);
    case "type": return await typeInto(need(), m);
    case "select": return await selectOpt(need(), m);
    case "check": {
      const p = await waitPoint(need(), m);
      const want = m.on === undefined ? true : !!m.on;
      if (p.checked === want) return `${p.ref} already ${want ? "checked" : "unchecked"}`;
      let q = null;
      for (let attempt = 0; attempt < 2; attempt++) {
        await click(t, { ref: p.ref, expect: m.expect });
        for (let i = 0; i < 8; i++) { await sleep(150); q = await lib(t, `point(${J({ ref: p.ref })})`); if (q && q.checked === want) break; }
        if (q && q.checked === want) break;
      }
      if (!q || q.checked !== want) throw new Error(`${p.ref} "${p.name}" did not change`);
      return `${p.ref} "${p.name}" ${want ? "checked" : "unchecked"}`;
    }
    case "scroll": {
      need();
      if (m.to === "top" || m.to === "bottom") return await lib(t, `scrollTo(${J(m.to)})`);
      if ((m.ref || m.text || m.selector) && !m.dir) { const p = await waitPoint(t, m); return `${p.ref} in view`; }
      const vp = await lib(t, "viewport()");
      const p = m.ref || m.text || m.selector ? await waitPoint(t, m) : { x: vp.w / 2, y: vp.h / 2 };
      const n = (m.amount || 600) * (/up|left/.test(m.dir) ? -1 : 1), horiz = /left|right/.test(m.dir);
      await cdp(t, "Input.dispatchMouseEvent", { type: "mouseWheel", x: p.x, y: p.y, deltaX: horiz ? n : 0, deltaY: horiz ? 0 : n });
      await sleep(250);
      return "scrolled " + (m.dir || "down");
    }
    case "key": {
      need();
      if (m.ref || m.text || m.selector) { const p = await waitPoint(t, m); await expectSite(t, m); await lib(t, `focus(${J(p.ref)})`); }
      await expectSite(t, m);
      await press(t, m.key, m.repeat); return "pressed " + m.key;
    }
    case "text": return String(await lib(need(), `text(${J({ ref: m.ref, text: m.text, selector: m.selector })})`) || "").slice(0, m.max || 4000);
    case "shot": {
      await attach(need());
      return (await cdp(t, "Page.captureScreenshot", { format: "jpeg", quality: 70 })).data;
    }
    default: throw new Error("unknown op " + m.op);
  }
}

async function onMsg(m) {
  if (!m || !m.id || !port) return;
  const reply = { id: m.id };
  let t = null;
  try {
    t = await target(m);
    await expectSite(t, m);
    const result = await handle(m, t);
    if (m.op === "open") t = await workTab();
    reply.ok = true; reply.result = result;
  } catch (e) {
    reply.ok = false; reply.error = String((e && e.message) || e);
  }
  if (t) {
    const x = await chrome.tabs.get(t).catch(() => null);
    if (x) reply.url = x.pendingUrl || x.url;
    const b = books.get(t);
    if (b && b.dialogs.length) { reply.dialogs = b.dialogs.splice(0); }
  }
  if (port) port.postMessage(reply);
}
