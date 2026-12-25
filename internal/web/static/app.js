"use strict";
const $app = document.getElementById("app"), $toast = document.getElementById("toast");
let S = null;      // /api/state
let reply = null;  // 上一次指令的回应
let draft = "";    // 指令框里没发出去的内容
let busy = false;
let openMenu = null;

// ---- 工具 ----
function h(tag, props, ...kids) {
  const [name, ...cls] = tag.split(".");
  const el = document.createElement(name || "div");
  if (cls.length) el.className = cls.join(" ");
  for (const [k, v] of Object.entries(props || {})) {
    if (v == null || v === false) continue;
    if (k.startsWith("on")) el.addEventListener(k.slice(2), v);
    else if (k === "class") el.className += " " + v;
    else if (k === "value" || k === "checked" || k === "disabled") el[k] = v;
    else el.setAttribute(k, v === true ? "" : v);
  }
  for (const k of kids.flat(9)) if (k != null && k !== false) el.append(k);
  return el;
}
async function api(path, body) {
  const o = body === undefined ? {} : { method: "POST", headers: { "Content-Type": "application/json", "X-ZF": "1" }, body: JSON.stringify(body) };
  let r;
  try { r = await fetch("/api/" + path, o); } catch { throw new Error("连不上小主机上的追番助手"); }
  const d = await r.json().catch(() => ({}));
  if (r.status === 401) { gate(d.error); throw new Error(d.error || "请先登录"); }
  if (!r.ok) throw new Error(d.error || "操作失败");
  return d;
}
let toastTimer;
function toast(t) {
  $toast.textContent = t; $toast.className = "on";
  clearTimeout(toastTimer); toastTimer = setTimeout(() => $toast.className = "", 3800);
}
async function act(fn, done) {
  try { const r = await fn(); if (done) toast(typeof done === "function" ? done(r) : done); await refresh(); return r; }
  catch (e) { toast(e.message); }
}
const zero = t => !t || t.startsWith("0001");
function when(t) {
  if (zero(t)) return "";
  const d = new Date(t), n = new Date(), p = x => String(x).padStart(2, "0"), hm = p(d.getHours()) + ":" + p(d.getMinutes());
  const day = Math.round((new Date(n.getFullYear(), n.getMonth(), n.getDate()) - new Date(d.getFullYear(), d.getMonth(), d.getDate())) / 864e5);
  return day === 0 ? "今天 " + hm : day === 1 ? "昨天 " + hm : day === -1 ? "明天 " + hm : `${d.getMonth() + 1}月${d.getDate()}日 ` + hm;
}
const speed = b => b > 1048576 ? (b / 1048576).toFixed(1) + " MB/s" : Math.round(b / 1024) + " KB/s";
const size = b => b > 1073741824 ? (b / 1073741824).toFixed(2) + " GB" : Math.round(b / 1048576) + " MB";
const cover = u => u ? h("img.cover", { src: "/api/image?u=" + encodeURIComponent(u), alt: "", loading: "lazy" }) : h("div.cover");
const srcName = s => [s.source, s.group].filter(Boolean).join(" · ");
const route = () => location.hash.replace(/^#\/?/, "").split("/");

// ---- 剧集格 ----
const needSub = e => e.state === "done" && (e.sub.state === "waiting" || e.sub.state === "failed" || e.sub.state === "");
function cellClass(e) {
  if (e.state === "done") return needSub(e) ? "nosub" : "done";
  return { downloading: "down", error: "err", removed: "gone", future: "", waiting: "wait" }[e.state] || "";
}
function describe(e) {
  const t = { future: e.air ? e.air.slice(5).replace("-", "月") + "日播出" : "未播出", waiting: e.note || "还没有资源", downloading: "下载中 " + Math.floor(100 * (e.live?.progress || 0)) + "%", error: e.note, removed: "已在 qBittorrent 里删除" };
  return "第 " + e.label + " 集：" + (e.state === "done" ? (needSub(e) ? "已下好，还缺字幕" : "可以看了") : t[e.state]);
}
function cell(e, id) {
  const c = h(id ? "a.cell" : "div.cell", { class: cellClass(e), title: describe(e), "aria-label": describe(e), href: id && "#/show/" + id });
  if (e.state === "downloading") { const i = h("i"); i.style.width = 100 * (e.live?.progress || 0) + "%"; c.append(i); }
  c.append(h("b", {}, e.label));
  return c;
}

// ---- 框架 ----
function page(tab, ...body) {
  const q = S.health, tg = S.tg.state;
  const sitesBad = Object.keys(q.sites).length;
  const light = (cls, text, to) => h("a", { href: to, title: text }, h("span.dot." + cls), h("span", {}, text));
  const link = (k, t) => h("a", { href: "#/" + k, "aria-current": tab === k && "page" }, t);
  $app.replaceChildren(
    h("header.bar", {}, h("div", {},
      h("a.logo", { href: "#/" }, h("img", { src: "icon.svg", alt: "" }), h("span", {}, "追番助手")),
      h("nav", {}, link("", "在追"), link("log", "日志"), link("set", "设置")),
      h("div.lights", {},
        light(q.qbError ? "no" : q.qb ? "ok" : "mid", q.qbError ? "qBittorrent 未连接" : "qBittorrent " + q.qb, "#/set/qb"),
        light(tg === "ready" ? "ok" : tg === "error" ? "no" : "mid", tg === "ready" ? "Telegram" : "Telegram 未登录", "#/set/tg"),
        sitesBad > 0 && light("no", sitesBad + " 个资源站连不上", "#/set/source")))),
    h("main", {}, body));
}

function setupList() {
  const s = S.setup, items = [
    [s.root, "选择保存位置", "视频和字幕都放在这里", "root"],
    [!S.health.qbError && !!S.health.qb, "连接 qBittorrent", S.health.qbError || "正在连接…", "qb"],
    [S.tg.state === "ready", "登录 Telegram", "没有中文字幕的来源，从字幕频道自动下载", "tg"],
    [s.password, "设置访问密码", "设好后，家里其他电脑和手机就能打开这个页面", "lan"],
  ];
  if (items.every(x => x[0])) return null;
  return h("section.panel.pad.todo", {}, h("h2", {}, "先完成这几项设置"),
    h("ol", {}, items.map(([ok, t, d, to]) => h("li", { class: ok && "ok" }, h("span.tick", {}, ok ? "✓" : ""),
      h("div.grow", {}, t, !ok && h("div.small.soft", {}, d)), !ok && h("a.btn.slim", { href: "#/set/" + to }, "去设置")))));
}

async function say(text, pick) {
  busy = true; draft = text; home();
  try {
    reply = pick ? { text: `开始追《${(await api("add", pick)).name}》，正在查找资源` } : await api("command", { text });
    draft = reply.choices?.length ? text : "";
  } catch (e) { reply = { text: e.message, err: true }; }
  busy = false; await refresh();
}

function home() {
  const input = h("input", { type: "text", value: draft, placeholder: "想追什么？例如：我要追《FX 战士久留美》", "aria-label": "告诉助手想做什么", oninput: e => draft = e.target.value, id: "ask" });
  const focus = document.activeElement?.id === "ask", at = document.activeElement?.selectionStart;
  page("",
    setupList(),
    h("form.panel.ask", { onsubmit: e => { e.preventDefault(); if (draft.trim() && !busy) say(draft); } }, input,
      h("button.btn.main", { disabled: busy }, busy ? "正在查找…" : "发送")),
    reply && h("div.answer", { class: reply.err && "err" }, reply.text,
      reply.choices?.length > 0 && h("div.picks", {}, reply.choices.map(c => h("button.pick", { type: "button", disabled: busy, onclick: () => say(draft, { ID: c.id, Typed: reply.typed }) },
        cover(c.image), h("div.grow", {}, h("strong", {}, c.nameCn || c.name), h("div.small.soft", {}, c.name),
          h("div.small.soft", {}, [c.date, c.platform, c.total && c.total + " 集"].filter(Boolean).join(" · "))))))),
    h("div.cols", {},
      h("div", {},
        h("section.panel", {}, S.shows.length ? S.shows.map(showRow) : h("div.empty", {}, "还没有在追的番。在上面写一句想追什么就行。")),
        S.shows.length > 0 && h("div.legend", {}, [["done", "可以看"], ["nosub", "缺字幕"], ["down", "下载中"], ["wait", "等资源"], ["", "未播出"]].map(([c, t]) => h("span", {}, h("i.cell", { class: c }), t)))),
      h("aside.panel", {}, h("div.pad", {}, h("h2", {}, "最近动态")), feed(S.events || []),
        S.setup.password && S.lanOn && S.lan.length > 0 && h("div.pad.small", {}, h("strong", {}, "在其他设备上打开"), S.lan.slice(0, 2).map(u => h("div.path", {}, u))))));
  if (focus) { const i = document.getElementById("ask"); i.focus(); i.setSelectionRange(at, at); }
}

function showRow(s) {
  const next = s.eps.find(e => e.state === "future");
  const down = s.eps.filter(e => e.state === "downloading"), sp = down.reduce((n, e) => n + (e.live?.speed || 0), 0);
  const note = s.paused ? "已暂停" : down.length ? `正在下载 ${down.length} 集${sp ? "，" + speed(sp) : ""}` : s.finished ? "已追完" : s.note || (next && `第 ${next.label} 集 ${next.air.slice(5).replace("-", "月")}日播出`);
  return h("article.show", { class: (s.paused || s.finished) && "off" }, cover(s.image),
    h("div.row", {}, h("a.name.cut", { href: "#/show/" + s.id }, s.name), s.source && h("span.tag.src", {}, srcName(s.source))),
    h("div.small.soft", {}, note || "\u00a0"),
    h("div.strip", {}, s.eps.map(e => cell(e, s.id))));
}

function feed(list) {
  if (!list.length) return h("div.empty.small", {}, "暂时没有动态");
  return h("ul.feed", {}, list.map(e => h("li", {}, h("time", {}, when(e.time)),
    h("span", { class: { good: "good", warn: "warn", error: "bad" }[e.level] || "" }, (e.show ? `《${e.show}》` : "") + e.text))));
}

// ---- 详情 ----
let D = null;
async function show(id, keep) {
  try { D = await api("show?id=" + encodeURIComponent(id)); } catch (e) { toast(e.message); location.hash = "#/"; return; }
  if (route()[1] !== id) return;
  drawShow();
  if (!keep) scrollTo(0, 0);
}
function drawShow() {
  const s = D, post = (p, b, m) => act(async () => { const r = await api(p, { ID: s.id, ...b }); await show(s.id, true).catch(() => {}); return r; }, m);
  page("",
    h("div.hero", {}, cover(s.image), h("div.grow", {},
      h("h1", {}, s.name), h("p.soft", {}, s.origin),
      h("p", {}, s.source ? ["来源 ", h("span.tag.src", {}, srcName(s.source) + "，" + s.source.sub), s.pinned && " 由你指定"] : h("span.warn", {}, "还没有锁定来源")),
      s.note && h("p.small.warn", {}, s.note),
      h("p.path.soft", {}, s.dir),
      h("div.row", { class: "acts" },
        h("button.btn.main", { onclick: () => post("show/check", {}, "正在检查更新") }, "检查更新"),
        h("button.btn", { onclick: () => post(s.paused ? "show/resume" : "show/pause", {}, s.paused ? "已继续" : "已暂停") }, s.paused ? "继续追" : "暂停"),
        h("button.btn.danger", { onclick: () => removeDialog(s) }, "不追了"),
        h("span.small.soft", {}, "上次检查 " + (when(s.lastCheck) || "还没有"), !s.paused && !zero(s.nextCheck) && "，下次 " + when(s.nextCheck))))),
    h("section.panel.block", {}, h("header", {}, h("h2", {}, "剧集")), s.eps.length ? s.eps.map(e => epRow(s, e, post)) : h("div.empty", {}, "还没有剧集信息")),
    h("section.panel.block", {}, h("header", {}, h("h2.grow", {}, "可用来源"), s.pinned && h("button.btn.slim", { onclick: () => post("show/switch", { Key: "" }, "已恢复自动选择") }, "恢复自动选择")),
      (s.tracks || []).length ? s.tracks.slice(0, 15).map((t, i) => trackRow(s, t, i, post)) : h("div.empty", {}, "还没有找到资源，会持续检查")));
}
function epRow(s, e, post) {
  const l = e.live, subText = { hard: "画面自带", embedded: "已套用样式", telegram: "已套用样式", manual: "已套用样式", waiting: "正在找", failed: "没找到", off: "已关闭" };
  const video = e.state === "downloading" ? [
    h("div", {}, l ? `${Math.floor(l.progress * 100)}% · ${speed(l.speed)}` : "等待 qBittorrent", e.batch ? [" ", h("span.tag", {}, "合集")] : e.fallback && [" ", h("span.tag.amber", {}, "备用源")]),
    (() => { const i = h("i"); i.style.width = 100 * (l?.progress || 0) + "%"; return h("div.meter", {}, i); })(),
    h("div.small.soft", {}, l && size(l.size) + `，做种者 ${l.seeds}`)]
    : e.state === "done" ? [h("div.cut", { title: e.file }, e.file), h("div.small.soft", {}, e.batch ? h("span.tag", {}, "合集") : e.fallback && h("span.tag.amber", {}, "备用源"), l ? ` 做种中，分享率 ${l.ratio.toFixed(2)}` : "")]
    : h("div", { class: e.state === "error" ? "bad" : "soft" }, e.state === "future" ? describe(e).split("：")[1] : e.note || { waiting: "还没有资源", removed: "已在 qBittorrent 里删除" }[e.state]);
  const m = [];
  if (e.state === "done") {
    m.push(["换一个字幕", () => post("ep/othersub", { N: e.n }, "正在找其他字幕")], ["上传字幕…", () => upload(s, e, post)]);
    if (e.sub.file) m.push(["调整字幕时间…", () => shift(s, e, post)]);
  }
  if (["done", "downloading", "error", "removed"].includes(e.state)) m.push(["换一个种子", () => ask("换一个种子", `会删除第 ${e.label} 集现在的文件，改用其他种子重新下载。`, "换种子", () => post("ep/other", { N: e.n }, "正在换种子"))], ["重新下载", () => ask("重新下载", `会删除第 ${e.label} 集现在的文件，再下载一次。`, "重新下载", () => post("ep/redo", { N: e.n }, "已重新开始"))]);
  return h("div.ep", { class: e.state === "future" && "future" }, cell(e),
    h("div", {}, h("div.small.soft.cut", {}, e.name), video, e.state === "done" && e.note && h("div.small.warn", {}, e.note), e.title && h("div.small.soft.cut", { title: e.title }, e.title)),
    h("div.s", {}, e.state === "done" && [h("div", { class: needSub(e) ? "warn" : "" }, "字幕：" + (subText[e.sub.state] || "处理中")),
      h("div.small.soft", { title: e.sub.from }, e.sub.detail, e.sub.manual ? `（手动平移 ${(e.sub.manual / 1000).toFixed(1)} 秒）` : "", e.sub.state === "waiting" && !zero(e.sub.next) && "，" + when(e.sub.next) + " 再试")]),
    m.length ? menu("ep" + e.n, m) : h("span"));
}
function menu(key, items) {
  const box = h("div.menu", {}, h("button.btn.slim", { "aria-haspopup": "true", "aria-expanded": String(openMenu === key), onclick: ev => { ev.stopPropagation(); openMenu = openMenu === key ? null : key; drawShow(); } }, "操作"));
  if (openMenu === key) box.append(h("div", {}, items.map(([t, f]) => h("button", { onclick: () => { openMenu = null; drawShow(); f(); } }, t))));
  return box;
}
document.addEventListener("click", () => { if (openMenu) { openMenu = null; if (route()[0] === "show") drawShow(); } });
document.addEventListener("keydown", e => { if (e.key === "Escape" && openMenu) { openMenu = null; drawShow(); } });
function trackRow(s, t, i, post) {
  const now = s.source && s.source.key === t.key;
  return h("div.track", { class: now && "now" }, h("span.rank.num", {}, i + 1),
    h("div.grow", {}, h("div", {}, h("strong", {}, srcName(t)), " ", h("span.soft", {}, [t.sub, t.resolution && t.resolution + "p", t.codec].filter(Boolean).join(" · "))),
      h("div.small.soft", {}, t.reasons.join("，"))),
    now ? h("span.tag.src", {}, "正在用") : h("button.btn.slim", { onclick: () => ask("改用这个来源", `以后《${s.name}》都从“${srcName(t)}”下载，已下载的集不变。`, "改用", () => post("show/switch", { Key: t.key }, "来源已更改")) }, "改用"));
}

// ---- 对话框 ----
function dialog(title, body, okText, ok, danger) {
  const d = h("dialog", { onclose: () => d.remove() }, h("form", { onsubmit: async e => { e.preventDefault(); if (await ok() !== false) d.close(); } },
    h("h2", {}, title), body, h("div.row", {}, h("button.btn.main", { class: danger ? "danger" : "" }, okText), h("button.btn", { type: "button", onclick: () => d.close() }, "取消"))));
  document.body.append(d); d.showModal(); return d;
}
const ask = (title, text, okText, ok) => dialog(title, h("p", {}, text), okText, ok);
function removeDialog(s) {
  const box = h("input", { type: "checkbox" });
  dialog(`不再追《${s.name}》`, h("label.check", {}, box, h("span", {}, "同时删除程序下载的视频和字幕")), "不追了", async () => {
    await act(() => api("show/remove", { ID: s.id, Files: box.checked }), "已停止追番"); location.hash = "#/";
  });
}
function shift(s, e, post) {
  const i = h("input", { type: "number", step: "0.1", value: "0", "aria-label": "秒数" });
  dialog("调整字幕时间", [h("p", {}, "字幕比声音早出现，填正数让它晚一点；出现得晚，填负数。"), h("div.pair", {}, i, "秒")], "调整", () => post("ep/shift", { N: e.n, Ms: Math.round(parseFloat(i.value || 0) * 1000) }, "字幕时间已调整"));
}
function upload(s, e, post) {
  const f = h("input", { type: "file", accept: ".ass,.ssa,.srt" });
  dialog("上传字幕", [h("p", {}, "支持 .ass、.ssa、.srt。会自动套用你的样式，并改成和视频相同的文件名。"), f], "上传", async () => {
    if (!f.files[0]) { toast("请先选择文件"); return false; }
    const b = new Uint8Array(await f.files[0].arrayBuffer()); let t = "";
    for (let i = 0; i < b.length; i += 32768) t += String.fromCharCode(...b.subarray(i, i + 32768));
    await post("ep/upload", { N: e.n, Name: f.files[0].name, Data: btoa(t) }, "字幕已更换");
  });
}
function browse(input) {
  const list = h("div.list"), cur = h("div.path");
  let at = input.value;
  const go = async p => {
    try {
      const r = await api("dirs?path=" + encodeURIComponent(p)); at = r.path; cur.textContent = at || "选择磁盘";
      list.replaceChildren(...(r.path ? [h("button", { type: "button", onclick: () => go(r.parent) }, "← 上一级")] : []), ...r.dirs.map(d => h("button", { type: "button", onclick: () => go(d) }, d.split(/[\\/]/).filter(Boolean).pop() || d)));
    } catch (e) { if (p) go(""); else toast(e.message); }
  };
  dialog("选择保存位置", [cur, list], "选这里", () => { if (!at) { toast("请选择一个文件夹"); return false; } input.value = at; input.dispatchEvent(new Event("input", { bubbles: true })); });
  go(at);
}

// ---- 日志 ----
async function logs() {
  const list = await api("events").catch(() => []);
  if (route()[0] === "log") page("log", h("section.panel", {}, h("div.pad", {}, h("h2", {}, "日志")), feed(list)));
}

// ---- 设置 ----
let C = null, dirty = false;
async function settings(sec) {
  if (!C || !dirty) { C = await api("config"); C.clear = []; dirty = false; }
  drawSettings();
  if (sec) document.getElementById("s-" + sec)?.scrollIntoView();
}
function drawSettings() {
  const c = C.config, get = p => p.split(".").reduce((o, k) => o[k], c);
  const mark = () => { dirty = true; saveText.textContent = "有未保存的修改"; saveBtn.disabled = false; };
  const put = (p, v) => { const k = p.split("."), l = k.pop(); k.reduce((o, x) => o[x], c)[l] = v; mark(); };
  const field = (label, ctl, hint) => h("div.field", {}, h("label.k", { for: ctl.id || (ctl.querySelector?.("input,select")?.id) }, label), h("div", {}, ctl, hint && h("div.small.soft", {}, hint)));
  const text = (p, o = {}) => h("input", { type: "text", id: "f-" + p, value: get(p) ?? "", ...o, oninput: e => { put(p, e.target.value); o.after?.(); } });
  const num = (p, o = {}) => h("input", { type: "number", id: "f-" + p, value: get(p), step: "any", ...o, oninput: e => { put(p, parseFloat(e.target.value) || 0); o.after?.(); } });
  const pick = (p, opts, after) => h("select", { id: "f-" + p, onchange: e => { put(p, e.target.value); after?.(); } }, opts.map(([v, t]) => { const o = h("option", { value: v }, t); o.selected = get(p) === v; return o; }));
  const secret = (p, has) => h("input", { type: "password", id: "f-" + p, autocomplete: "new-password", placeholder: C.has[has] ? "已保存，不改就留空" : "", oninput: e => put(p, e.target.value) });
  const tick = (p, label, hint) => h("label.check", {}, h("input", { type: "checkbox", checked: get(p), onchange: e => put(p, e.target.checked) }), h("span", {}, label, hint && h("div.small.soft", {}, hint)));
  const lines = (p, o = {}) => h("textarea", { id: "f-" + p, rows: 3, ...o, oninput: e => put(p, e.target.value.split("\n").map(x => x.trim()).filter(Boolean)) }, (get(p) || []).join("\n"));
  const block = (id, title, ...body) => h("section.panel.block", { id: "s-" + id }, h("header", {}, h("h2", {}, title)), h("div.pad", {}, body));
  const out = h("span.small.soft"), testBtn = (what, label, target, show) => h("button.btn", { type: "button", onclick: async ev => {
    ev.target.disabled = true; target.className = "small soft"; target.textContent = "正在测试…";
    try { const r = await api("test/" + what, { config: c }); target.className = "small good"; target.replaceChildren(...[show ? show(r) : r.text].flat()); }
    catch (e) { target.className = "small bad"; target.textContent = e.message; }
    ev.target.disabled = false; } }, label);

  const saveText = h("span.soft.grow", {}, dirty ? "有未保存的修改" : ""), saveBtn = h("button.btn.main", { type: "button", disabled: !dirty, onclick: save }, "保存设置");

  // 来源顺序
  const order = h("ol.order"), drawOrder = () => order.replaceChildren(...c.order.map((n, i) => h("li", {}, h("span.rank.num", {}, i + 1), h("span.grow", {}, { CR: "CR（Crunchyroll）", "B-Global": "B-Global（哔哩哔哩国际版）", Baha: "Baha（巴哈姆特动画疯）" }[n] || n),
    h("button.btn", { type: "button", disabled: i === 0, "aria-label": n + " 上移", onclick: () => { c.order.splice(i - 1, 0, c.order.splice(i, 1)[0]); mark(); drawOrder(); } }, "↑"),
    h("button.btn", { type: "button", disabled: i === c.order.length - 1, "aria-label": n + " 下移", onclick: () => { c.order.splice(i + 1, 0, c.order.splice(i, 1)[0]); mark(); drawOrder(); } }, "↓"))));
  drawOrder();

  // 样式预览
  const line = h("p", {}, "这次我一定要把钱赢回来"), screen = h("div.screen", {}, line);
  const preview = () => { const l = c.subtitle.look, k = screen.clientHeight / l.resY; line.style.fontFamily = `"${l.font}","Microsoft YaHei UI",sans-serif`; line.style.fontWeight = "600"; line.style.fontSize = l.size * k / 1.5 + "px"; line.style.bottom = l.marginV * k + "px"; line.style.webkitTextStrokeWidth = l.outline * 2 * k + "px"; line.style.textShadow = l.shadow ? `${l.shadow * k}px ${l.shadow * k}px 0 #000` : "none"; };

  // Telegram
  const tgBox = h("div"), pw = h("input", { type: "password", "aria-label": "两步验证密码", placeholder: "两步验证密码" });
  const drawTG = () => {
    const t = S.tg, b = (label, fn, cls) => h("button.btn", { type: "button", class: cls, onclick: fn }, label);
    const err = t.error && h("p.bad", {}, t.error);
    const key = t.state + "|" + t.error;
    if (t.state !== "qr" && tgBox.dataset.key === key) return;
    if (t.state === "qr" && tgBox.dataset.key === key) { const im = tgBox.querySelector("img"); if (im) im.src = "/api/tg/qr?" + Date.now(); return; }
    tgBox.dataset.key = key;
    tgBox.replaceChildren(...[
      t.state === "ready" ? [h("p.good", {}, "已登录：" + (t.user || "你的账号")), b("退出登录", () => ask("退出 Telegram", "退出后不再自动下载 Telegram 上的字幕。", "退出", () => act(() => api("tg/logout", {}), "已退出")))] :
      t.state === "qr" ? [h("p", {}, "打开手机 Telegram → 设置 → 设备 → 扫描二维码"), h("img.qr", { src: "/api/tg/qr?" + Date.now(), alt: "Telegram 登录二维码" }), h("p.small.soft", {}, "二维码会自动刷新")] :
      t.state === "password" ? [err, h("p", {}, "这个账号开了两步验证，请输入密码"), h("div.pair", {}, pw, b("确定", () => act(() => api("tg/password", { Password: pw.value })), "main"))] :
      t.state === "login" ? [err, b("显示登录二维码", () => act(() => api("tg/login", {})), "main")] :
      t.state === "connecting" ? h("p.soft", {}, "正在连接 Telegram…") :
      t.state === "error" ? [err, h("p.small.soft", {}, "会自动重试。国内网络需要在下面的“网络代理”里设置代理。")] :
      h("p.soft", {}, "填好 api_id 和 api_hash 并保存后，这里会出现登录按钮")].flat(3).filter(Boolean));
  };
  settings.tick = drawTG; drawTG();

  const aiExtra = h("div"), drawAI = () => aiExtra.replaceChildren(...(c.llm.kind === "" ? [] : [
    field(c.llm.kind === "claude" ? "API 密钥" : "API 密钥", secret("llm.key", "llmKey")),
    field("模型", text("llm.model", { placeholder: c.llm.kind === "claude" ? "留空用默认模型" : "例如 deepseek-chat" })),
    field("接口地址", text("llm.baseUrl", { placeholder: c.llm.kind === "claude" ? "留空用官方地址" : "例如 https://api.deepseek.com/v1" }))]));
  drawAI();
  const aiOut = out.cloneNode(), siteOut = h("div.small.soft"), qbOut = out.cloneNode();
  const rootInput = text("root", { placeholder: "例如 D:\\追番" });
  const oldPw = h("input", { type: "password", placeholder: "现在的密码", autocomplete: "current-password" }), newPw = h("input", { type: "password", placeholder: "至少 6 位", autocomplete: "new-password", id: "newpw" });
  const autoBox = C.autostart !== undefined && h("label.check", {}, h("input", { type: "checkbox", checked: C.autostart, onchange: e => { C.autostart = e.target.checked; C.autoTouched = true; mark(); } }), h("span", {}, "开机后自动启动"));

  page("set", h("div.set", {},
    h("aside", {}, [["root", "保存位置"], ["qb", "qBittorrent"], ["source", "来源优先级"], ["sub", "字幕样式"], ["tg", "Telegram"], ["ai", "AI"], ["lan", "访问与密码"], ["net", "网络代理"], ["note", "通知"]].map(([k, t]) => h("a", { href: "#/set/" + k }, t))),
    h("div", {},
      block("root", "保存位置",
        field("根目录", h("div.pair", {}, rootInput, h("button.btn", { type: "button", onclick: () => browse(rootInput) }, "浏览…")), "只影响之后新追的番"),
        field("文件夹", text("pathTemplate"), "{year}-{month} 是开播季度，例如 2026-10；{title} 是番名"),
        field("文件名", text("fileTemplate"), "视频和字幕用同一个名字，例如 FX 战士久留美 S01E01"),
        autoBox),
      block("qb", "qBittorrent",
        h("p.small.soft", {}, "先在 qBittorrent 的“工具 → 选项 → Web UI”里勾选启用，再把那里的端口、用户名和密码填到这里。"),
        field("地址", text("qb.url")), field("用户名", text("qb.user")), field("密码", secret("qb.pass", "qbPass")),
        h("div.row", {}, testBtn("qb", "测试连接", qbOut), qbOut),
        field("做种到分享率", num("seedRatio"), "达到后停止做种，-1 表示不限"), field("最多做种天数", num("seedDays"), "两个条件先到先停，-1 表示不限")),
      block("source", "来源优先级",
        field("顺序", order, "从上往下选，同一级里再比字幕、画质、完整度和更新速度"),
        field("偏好的组", lines("groups"), "每行一个，越靠前越优先"), field("不要的组", lines("block", { rows: 2 }), "每行一个"),
        field("主源晚到", h("div.pair", {}, num("waitHours", { min: 0 }), "小时后改用备用源"), "超过这个时间主源还没更新，就先下别的来源"),
        tick("upgrade", "主源补上后自动换回", "只替换程序自己下载的备用文件"),
        field("检查间隔", h("div.pair", {}, num("pollMinutes", { min: 5 }), "分钟"), "接近更新时间时会自动加快到 3 分钟"),
        field("资源站", h("div", {}, C.sites.map(s => h("label.check", {}, h("input", { type: "checkbox", checked: c.sites.includes(s), onchange: e => { c.sites = C.sites.filter(x => x === s ? e.target.checked : c.sites.includes(x)); mark(); } }), s)))),
        h("div.row", {}, testBtn("sites", "测试资源站", siteOut, r => Object.entries(r.sites).map(([k, v]) => h("div", {}, k + "：" + v)))), siteOut),
      block("sub", "字幕样式",
        tick("subtitle.enabled", "自动处理字幕"), screen, h("p.small.soft", {}, "示意效果。对白会改成下面的样式；画面上的招牌、标题等保持原样，只按比例缩放。"),
        field("字体", text("subtitle.look.font", { after: preview }), h("span", {}, "播放视频的电脑上要装有这个字体。", C.font && [h("a", { href: "/api/font", download: "AtlanYueySansRSC-SemiBold.ttf" }, "下载 AtlanYuey 圆体"), "，下载后右键选“为所有用户安装”"])),
        field("字号", num("subtitle.look.size", { after: preview })), field("描边", num("subtitle.look.outline", { after: preview })), field("阴影", num("subtitle.look.shadow", { after: preview })),
        field("左右边距", num("subtitle.look.marginH")), field("上下边距", num("subtitle.look.marginV", { after: preview })),
        field("画布", h("div.pair", {}, num("subtitle.look.resX", { "aria-label": "画布宽" }), "×", num("subtitle.look.resY", { "aria-label": "画布高", after: preview })), "以上数值都以这个画布为准"),
        field("文件名后缀", text("subtitle.suffix", { placeholder: "留空" }), "留空时字幕与视频完全同名。需要的话可以填 .zh-CN"),
        h("div.row", {}, h("button.btn", { type: "button", onclick: () => dirty ? toast("请先保存设置") : act(() => api("restyle", {}), r => `已更新 ${r.count} 个字幕文件`) }, "套用到已有字幕"),
          h("button.btn", { type: "button", onclick: () => { c.subtitle.look = { ...C.defaultLook }; mark(); drawSettings(); location.hash = "#/set/sub"; } }, "恢复脚本里的数值"))),
      block("tg", "Telegram",
        h("p.small.soft", {}, "用来从字幕频道下载简体中文字幕。在 ", h("a", { href: "https://my.telegram.org/apps", target: "_blank", rel: "noreferrer" }, "my.telegram.org"), " 登录后点 API development tools，创建一个应用就能得到下面两项。"),
        field("api_id", h("input", { type: "text", inputmode: "numeric", id: "f-apiid", value: c.tg.apiId || "", oninput: e => put("tg.apiId", parseInt(e.target.value) || 0) })), field("api_hash", secret("tg.apiHash", "tgHash")),
        field("登录", tgBox), field("字幕频道", lines("subtitle.channels", { rows: 2 }), "每行一个频道名或链接")),
      block("ai", "AI（可选）",
        h("p.small.soft", {}, "不用 AI 也能正常追番。配置后可以听懂更随意的说法，并在番名对不上时帮忙辨认。"),
        field("服务", pick("llm.kind", [["", "不使用"], ["claude", "Claude"], ["openai", "OpenAI 兼容接口（DeepSeek 等）"]], () => { drawAI(); })), aiExtra,
        h("div.row", {}, testBtn("ai", "测试 AI", aiOut), aiOut)),
      block("lan", "访问与密码",
        tick("lan", "允许局域网里的其他设备访问"),
        C.lan.length > 0 && field("访问地址", h("div", {}, C.lan.map(u => h("div.path", {}, u))), C.has.password ? "在同一网络的电脑或手机浏览器里打开" : "先设置密码，其他设备才能打开"),
        field("端口", num("port", { step: 1 })),
        field(C.has.password ? "更改密码" : "设置密码", h("div.pair", {}, C.has.password && oldPw, newPw, h("button.btn", { type: "button", onclick: () => act(async () => { await api("password", { Old: oldPw.value, New: newPw.value }); C.has.password = true; drawSettings(); location.hash = "#/set/lan"; }, "密码已保存，其他设备需要重新登录") }, "保存密码")), "忘记密码时，在小主机上打开程序可以直接重设")),
      block("net", "网络代理",
        field("代理", pick("proxy.mode", [["system", "跟随 Windows 系统代理"], ["none", "不使用代理"], ["custom", "指定代理地址"]])), field("代理地址", text("proxy.url", { placeholder: "例如 http://127.0.0.1:7890 或 socks5://127.0.0.1:7891" }), "只在选了“指定代理地址”时使用"),
        h("p.small.soft", {}, C.proxyNow ? "现在使用 " + C.proxyNow : "现在没有使用代理")),
      block("note", "通知",
        tick("notify.telegram", "发到 Telegram 收藏夹", "新的一集可以看了、来源更换或出错时通知"),
        field("Webhook", text("notify.webhook", { placeholder: "https://…" }), "把通知发到这个地址，内容为 JSON")),
      h("div.panel.savebar", {}, saveText, saveBtn))));
  preview();
  async function save() {
    saveBtn.disabled = true;
    try {
      const body = { config: c, clear: C.clear }; if (C.autoTouched) body.autostart = C.autostart;
      const r = await api("config", body);
      dirty = false; toast("设置已保存");
      if (r.reopen && location.port !== r.reopen) { toast("端口已更改，正在跳转"); setTimeout(() => { location.port = r.reopen; }, 1500); return; }
      const y = scrollY; C = await api("config"); C.clear = []; S = await api("state"); drawSettings(); scrollTo(0, y);
    } catch (e) { toast(e.message); saveBtn.disabled = false; }
  }
}
addEventListener("beforeunload", e => { if (dirty) e.preventDefault(); });

// ---- 登录 ----
function gate(msg) {
  if (document.getElementById("pw")) return;
  const pw = h("input", { type: "password", id: "pw", placeholder: "访问密码", autocomplete: "current-password", "aria-label": "访问密码" }), err = h("p.bad.small");
  api0().then(s => {
    $app.replaceChildren(h("div.gate", {}, s.hasPassword
      ? h("form.panel", { onsubmit: async e => { e.preventDefault(); const r = await fetch("/api/login", { method: "POST", headers: { "Content-Type": "application/json", "X-ZF": "1" }, body: JSON.stringify({ Password: pw.value }) }); if (r.ok) boot(); else err.textContent = (await r.json()).error; } },
        h("div.logo", {}, h("img", { src: "icon.svg", alt: "" }), "追番助手"), pw, err, h("button.btn.main", {}, "登录"))
      : h("form.panel", {}, h("div.logo", {}, h("img", { src: "icon.svg", alt: "" }), "追番助手"), h("p", {}, msg || "请先在小主机上打开追番助手，到“设置 → 访问与密码”里设置密码，然后刷新这个页面。"))));
    pw.focus();
  });
}
const api0 = () => fetch("/api/session").then(r => r.json());

// ---- 启动 ----
// 用输入法打字时不能重画输入框，否则拼音会被打断。
let composing = false;
addEventListener("compositionstart", () => composing = true);
addEventListener("compositionend", () => composing = false);
async function refresh() {
  if (composing) return;
  S = await api("state");
  const [r, id] = route();
  if (r === "") home();
  else if (r === "show" && D?.id === id && !document.querySelector("dialog")) await show(id, true);
  else if (r === "log") await logs();
  else if (r === "set") settings.tick?.();
}
async function go() {
  if (!S) return;
  const [r, x] = route(); openMenu = null;
  if (r === "show") await show(x);
  else if (r === "log") await logs();
  else if (r === "set") { if (x && document.querySelector(".set")) document.getElementById("s-" + x)?.scrollIntoView(); else await settings(x); }
  else { home(); scrollTo(0, 0); }
}
addEventListener("hashchange", () => go().catch(e => { console.error(e); toast(e.message); }));
let stream;
async function boot() {
  const s = await api0();
  if (!s.in) return gate();
  S = await api("state"); await go();
  stream?.close(); stream = new EventSource("/api/stream");
  let t; stream.onmessage = () => { clearTimeout(t); t = setTimeout(() => refresh().catch(() => {}), 150); };
}
boot().catch(e => { $app.replaceChildren(h("div.gate", {}, h("p", {}, e.message + "，请确认它正在运行"))); });
