"use strict";
const $app = document.getElementById("app"), $toast = document.getElementById("toast");
let S = null;      // /api/state
const M = new Map(); // 对话：编号 → 消息
let epoch = 0, sent = []; // sent 是还没发出去的图片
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
  try { r = await fetch("/api/" + path, o); } catch { throw new Error("连不上主端"); }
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
  if (e.seen && e.state === "done") return "seen";
  if (e.state === "done") return needSub(e) ? "nosub" : "done";
  return { downloading: "down", error: "err", removed: "gone", future: "", waiting: "wait" }[e.state] || "";
}
function describe(e) {
  const t = { future: e.air ? e.air.slice(5).replace("-", "月") + "日播出" : "未播出", waiting: e.note || "还没有资源", downloading: "下载中 " + Math.floor(100 * (e.live?.progress || 0)) + "%", error: e.note, removed: "已在 qBittorrent 里删除" };
  return "第 " + e.label + " 集：" + (e.state === "done" ? (e.seen ? "看过了" : needSub(e) ? "已下好，还缺字幕" : "可以看了") : t[e.state]);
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
      h("a.logo", { href: "#/" }, h("img", { src: "icon-s.svg", alt: "" }), h("span", {}, "AY-Anime")),
      h("nav", {}, link("", "最近更新"), link("shows", "我的追番"), link("chat", "添加番剧"), link("log", "运行记录"), link("set", "设置")),
      h("div.lights", {},
        light(q.qbError ? "no" : q.qb ? "ok" : "mid", q.qbError ? "qBittorrent 未连接" : "qBittorrent " + q.qb, "#/set/qb"),
        light(tg === "ready" ? "ok" : tg === "error" ? "no" : "mid", tg === "ready" ? "Telegram" : "Telegram 未登录", "#/set/tg"),
        sitesBad > 0 && light("no", sitesBad + " 个资源站连不上", "#/set/source")))),
    h("main", { class: tab === "chat" && !route()[1] && "talk" }, body));
}

// must 为 true 时只列不做就下载不了的。
function setupList(must) {
  const s = S.setup, items = [
    [s.root, "选择保存位置", "视频和字幕都放在这里", "root"],
    [!S.health.qbError && !!S.health.qb, "连接 qBittorrent", S.health.qbError || "正在连接…", "qb"],
    !must && [S.setup.ai, "接入 AI", "能看图认番、听懂随意的说法、整理字幕来源", "ai"],
    !must && [S.tg.state === "ready", "登录 Telegram", "没有中文字幕的来源，从字幕频道自动下载", "tg"],
    !must && [s.password, "设置访问密码", "设好后，家里其他电脑和手机就能打开这个页面", "lan"],
  ].filter(x => x && !(must && x[0]));
  if (items.every(x => x[0])) return null;
  return h("section.panel.pad.todo", {}, h("h2", {}, "先完成这几项设置"),
    h("ol", {}, items.map(([ok, t, d, to]) => h("li", { class: ok && "ok" }, h("span.tick", {}, ok ? "✓" : ""),
      h("div.grow", {}, t, !ok && h("div.small.soft", {}, d)), !ok && h("a.btn.slim", { href: "#/set/" + to }, "去设置")))));
}

// ---- 对话 ----
function home() {
  if (!document.getElementById("say")) {
    const box = h("textarea", { id: "say", rows: 1, placeholder: "想追什么？可以一行写一部，也可以粘贴图片", "aria-label": "想追什么", oninput: grow, onkeydown: e => { if (e.key === "Enter" && !e.shiftKey && !e.isComposing) { e.preventDefault(); say(); } }, onpaste: e => addPics(e.clipboardData.files, e) });
    const file = h("input", { type: "file", accept: "image/*", multiple: true, hidden: true, onchange: () => { addPics(file.files); file.value = ""; } });
    page("chat", h("div"), h("div.log", { id: "log" }), h("form.panel.say", { onsubmit: e => { e.preventDefault(); say(); }, ondragover: e => e.preventDefault(), ondrop: e => addPics(e.dataTransfer.files, e) },
      h("div.pics", { id: "pics" }), box,
      h("div.row", {}, file, h("button.btn.slim", { type: "button", onclick: () => file.click() }, "发图片"), h("button.btn.slim", { type: "button", onclick: template }, "给其他 AI 用的范本"),
        h("button.btn.slim", { type: "button", onclick: () => ask("清空对话？", "聊天记录和发过的图片会被删除，在追的番不受影响。", "清空", () => act(() => api("chat/clear", {}))) }, "清空"), h("span.grow"), h("button.btn.main", {}, "发送")), h("div.small.soft", { id: "plan", hidden: true }, "正在使用 ChatGPT 套餐　", usage())));
    drawPics();
  }
  document.getElementById("plan").hidden = !(S.ais || []).some(x => x.now && x.account);
  document.querySelector("main").firstChild.replaceChildren(...[setupList()].filter(Boolean));
  drawChat();
}
function grow() { const b = document.getElementById("say"); b.style.height = "auto"; b.style.height = Math.min(b.scrollHeight + 2, 200) + "px"; }
function addPics(files, e) {
  const l = [...files].filter(f => f.type.startsWith("image/"));
  if (l.length) e?.preventDefault();
  for (const f of l) sent.push({ file: f, url: URL.createObjectURL(f) });
  drawPics();
}
function drawPics() {
  document.getElementById("pics")?.replaceChildren(...sent.map((x, i) => h("button", { type: "button", title: "去掉这张", onclick: () => { sent.splice(i, 1); drawPics(); } }, h("img", { src: x.url, alt: "" }))));
}
async function say() {
  const box = document.getElementById("say"), text = box.value.trim(), pics = sent;
  if (!text && !pics.length) return;
  box.value = ""; sent = []; grow(); drawPics();
  try {
    const ids = [];
    for (const x of pics) {
      const r = await fetch("/api/chat/image", { method: "POST", headers: { "X-ZF": "1" }, body: x.file }), d = await r.json();
      if (!r.ok) throw new Error(d.error);
      ids.push(d.id);
    }
    await api("chat", { Text: text, Images: ids });
  } catch (e) { box.value = text; sent = pics; grow(); drawPics(); toast(e.message); }
}
async function template() {
  const { text } = await api("chat/template"), t = h("textarea", { rows: 12, readonly: true }, text);
  dialog("给其他 AI 用的范本", [h("p.small.soft", {}, "把这段文字和图片一起发给你常用的 AI，再把它的回答整段粘贴回这里。"), t], "复制", async () => {
    t.select(); // 局域网地址不是 https，剪贴板接口用不了
    if (navigator.clipboard) await navigator.clipboard.writeText(text); else document.execCommand("copy");
    toast("已复制");
  });
}
function push(d) {
  if (d.epoch !== epoch) { M.clear(); epoch = d.epoch; }
  for (const m of d.messages || []) M.set(m.id, m);
  if (route()[0] === "chat") drawChat();
}
function drawChat() {
  const log = document.getElementById("log");
  if (!log) return;
  const near = innerHeight + scrollY > document.body.scrollHeight - 160, have = new Map([...log.children].map(x => [x.dataset.k, x])), l = [...M.values()].sort((a, b) => a.id - b.id).slice(-80);
  const next = l.map(m => { const k = epoch + ":" + m.id + ":" + m.rev; const el = have.get(k) || (m.user ? mine(m) : answer(m)); el.dataset.k = k; return el; });
  if (!next.length) next.push(h("div.hello", {}, h("img", { src: "icon.svg", alt: "" }), h("h1", {}, "想追什么？"), h("p.soft", {}, "告诉我番名，或者直接发一张图，图里的番一次全部找出来。")));
  if (next.length !== log.children.length || next.some((x, i) => x !== log.children[i])) { log.replaceChildren(...next); if (near) scrollTo(0, document.body.scrollHeight); }
}
const mine = m => h("div.mine", {}, (m.images || []).length > 0 && h("div.pics", {}, m.images.map(i => h("a", { href: "/api/chat/image?id=" + encodeURIComponent(i), target: "_blank" }, h("img", { src: "/api/chat/image?s=1&id=" + encodeURIComponent(i), alt: "发送的图片" })))), m.text && h("div.bubble", {}, m.text));
const plain = t => (t || "").replace(/\*\*|`/g, "").replace(/^\s*[-*] /gm, "•  ").replace(/^#+ */gm, "").trim();
function answer(m) {
  const wait = { look: "正在看图…", think: "正在想…", search: "正在查找番剧资料…", folder: "正在整理文件夹…", write: m.text ? "" : "正在回答…" }[m.state], post = (p, b, t) => act(() => api("chat/" + p, { ID: m.id, ...b }), t);
  const l = m.found || [], sure = l.filter(f => f.state === "sure").length;
  return h("div.reply", {}, h("img", { src: "icon-s.svg", alt: "" }), h("div.grow", {},
    m.text && h("div.text", { class: m.state === "error" && "bad" }, plain(m.text)),
    wait && h("div.row.soft", {}, wait, h("button.btn.slim", { onclick: () => post("stop", {}) }, "停止")),
    (m.notes || []).map(n => h("div", {}, "✓ " + n)),
    l.length > 0 && h("section.panel", {}, l.length > 1 && h("header.row.pad", {}, h("strong.grow", {}, `共 ${l.length} 部`), sure > 1 && h("button.btn.main", { onclick: () => post("add", {}) }, `全部开始追（${sure}）`)), l.map((f, i) => foundRow(f, i, post))),
    (m.asks || []).map((q, i) => q.done ? h("div.soft", {}, q.done === "yes" ? `已停止追《${q.name}》` : `继续追《${q.name}》`) : h("div.panel.pad", {}, h("p", {}, `确定不再追《${q.name}》吗？`), h("div.row.acts", {},
      h("button.btn.danger", { onclick: () => { const box = h("input", { type: "checkbox" }); dialog(`不再追《${q.name}》？`, h("label.check", {}, box, h("span", {}, "同时删除已下载的视频和字幕")), "不追了", () => post("confirm", { Item: i, Yes: true, Files: box.checked }), true); } }, "不追了"),
      h("button.btn", { onclick: () => post("confirm", { Item: i, Yes: false }) }, "继续追")))),
    m.tip === "vision" && h("div.row", {}, h("button.btn", { onclick: template }, "复制范本给其他 AI 看图"), h("a.btn", { href: "#/set/ai" }, "换一个能看图的模型")),
    m.tip === "ai" && h("div", {}, h("a.btn.main", { href: "#/set/ai" }, "接入 AI")), m.tip === "root" && h("div", {}, h("a.btn.main", { href: "#/set/root" }, "选择保存位置"))));
}
function foundRow(f, i, post) {
  const cs = f.choices || [], c = cs.find(x => x.id === f.pick) || (f.state === "pick" ? null : cs[0]), nm = x => x.nameCn || x.name, pick = id => post("pick", { Item: i, Subject: id });
  const info = c && [c.nameCn && c.name, c.date, c.total && c.total + " 集"].filter(Boolean).join(" · ");
  const other = ["sure", "tracking"].includes(f.state) && cs.length > 1 && h("select", { "aria-label": "换一部", onchange: e => pick(+e.target.value) }, cs.map(x => { const o = h("option", { value: x.id }, `${nm(x)}（${x.date || "日期不明"}）`); o.selected = x.id === f.pick; return o; }));
  const ctl = { search: "正在查找…", adding: "正在添加…", sure: [h("button.btn.slim", { onclick: () => pick(0) }, "不要"), h("button.btn.slim.main", { onclick: () => post("add", { Items: [i] }) }, "开始追")], added: h("a", { href: "#/show/" + f.show }, "已开始追"), tracking: h("a", { href: "#/show/" + f.show }, "本来就在追"),
    none: h("button.btn.slim", { onclick: () => pick(0) }, "不要"), skip: cs.length > 0 && h("button.btn.slim", { onclick: () => pick(f.pick || cs[0].id) }, "放回来"), pick: h("button.btn.slim", { onclick: () => pick(0) }, "都不是"), error: cs.length > 0 && h("button.btn.slim", { onclick: () => pick(f.pick || cs[0].id) }, "再试") }[f.state];
  return h("div.found", { class: f.state === "skip" && "off" }, cover(c?.image), h("div.grow", {}, h("strong", {}, c ? nm(c) : f.title || f.origin), h("div.small", { class: f.state === "error" ? "bad" : "soft" }, f.state === "pick" ? "有几部相近，点一下你要的那部" : f.state === "none" ? f.note || "没有找到，可以打字告诉我它的原名" : f.state === "error" ? f.note : info), f.folder && f.state !== "skip" && h("div.small.soft", { title: f.dir }, "📁 " + f.folder), other), h("div.row", {}, ctl),
    f.state === "pick" && h("div.picks", {}, cs.slice(0, 6).map(x => h("button.pick", { onclick: () => pick(x.id) }, cover(x.image), h("div.grow", {}, h("strong", {}, nm(x)), h("div.small.soft", {}, [x.date, x.platform].filter(Boolean).join(" · ")))))));
}

// ---- 看过没有 ----
const landed = e => ["done", "downloading", "error"].includes(e.state);
const fresh = s => s.eps.filter(e => landed(e) && !e.seen);
const see = (s, eps, on) => act(async () => { await api("seen", { ID: s.id, Eps: eps.map(e => e.n), On: on }); if (D?.id === s.id) D = await api("show?id=" + encodeURIComponent(s.id)); }, on ? "已标为看过" : "已改回没看").then(redraw);
function seenItems(s) {
  const all = fresh(s), done = all.filter(e => e.state === "done"), l = done.length ? done : all, old = s.eps.filter(e => landed(e) && e.seen);
  if (l.length === 1) return [[`已观看第 ${l[0].label} 集`, () => see(s, l, true)]];
  if (l.length) return [[`${l.length} 集都已观看`, () => see(s, l, true)], ...l.slice(0, -1).map((e, i) => [`看到第 ${e.label} 集`, () => see(s, l.slice(0, i + 1), true)])];
  return [old.length && [`第 ${old.at(-1).label} 集改回没看`, () => see(s, old.slice(-1), false)], old.length > 1 && [`${old.length} 集都改回没看`, () => see(s, old, false)]].filter(Boolean);
}

// ---- 最近更新 ----
let allDays = false;
function dayRow(r) {
  const s = S.shows.find(x => x.id === r.show), m = s ? seenItems(s) : [], old = allDays && r.seen, key = "day" + r.show;
  const st = { ready: ["good", "✓ 可以看了"], sub: ["warn", "还缺字幕"], down: ["", "下载中 " + Math.floor(100 * (r.progress || 0)) + "%"] }[r.state] || ["bad", "出错了"];
  const go = h("a", { href: "#/show/" + r.show, oncontextmenu: ev => { if (m.length) { ev.preventDefault(); openMenu = key; redraw(); } } }, h("span.clock", {}, h("span.num", {}, r.clock), r.real && h("small.soft", {}, r.real)), cover(r.image),
    h("div.grow", {}, h("div.cut", {}, r.name), h("div.small.soft", {}, `第 ${r.eps} 集`, r.state === "error" && r.note && " · " + r.note)), old ? h("span.small.soft", {}, "看过了") : h("span.small", { class: st[0] }, st[1]));
  return h("div.day", { class: old && "old" }, go, m.length > 0 && menu(key, m, "···"));
}
// 一集都还没更新的番，写上什么时候播。
function waitRow(s) {
  const e = s.eps.find(x => x.state !== "removed");
  return h("div.day", {}, h("a", { href: "#/show/" + s.id }, h("span.clock"), cover(s.image), h("div.grow.cut", {}, s.name), h("span.small.soft", {}, s.paused ? "已暂停" : e ? (e.state === "future" ? describe(e).split("：")[1] : "等资源") : "")));
}
function days() {
  const l = (allDays ? S.days : S.fresh) || [], n = S.fresh.reduce((n, d) => n + d.rows.length, 0), air = s => s.eps.find(x => x.state !== "removed")?.air || "9";
  const wait = allDays ? S.shows.filter(s => !s.eps.some(landed)).sort((a, b) => a.paused - b.paused || (air(a) < air(b) ? -1 : air(a) > air(b) ? 1 : 0)) : [];
  const tab = (t, on) => h("button", { type: "button", "aria-pressed": String(allDays === on), onclick: () => { allDays = on; days(); } }, t);
  page("", h("div.narrow", {}, setupList(true), S.days.length > 0 && h("div.seg", {}, tab("没看的" + (n ? " " + n : ""), false), tab("全部", true)), l.length ? l.map(d => h("section.panel.block", {}, h("header", {}, h("h2", {}, d.title), d.ago < 2 && h("span.small.good", {}, d.ago ? "昨天" : "今天")), d.rows.map(dayRow)))
    : S.days.length ? h("section.panel", {}, h("div.empty", {}, h("strong", {}, "都看完了"), h("div.small", {}, "有新的一集更新，就会出现在这里。看过的在“全部”里。")))
    : h("section.panel", {}, h("div.empty", {}, "还没有更新。每部番最近一次更新的日期和时间会列在这里。", !S.shows.length && h("p", {}, h("a.btn.main", { href: "#/chat" }, "添加番剧")))), wait.length > 0 && h("section.panel.block", {}, h("header", {}, h("h2", {}, "还没更新"), h("span.small.soft", {}, wait.length + " 部")), wait.map(waitRow)), h("p.small.soft.daynote", {}, S.dayNote, "　", h("a", { href: "#/set/days" }, "调整"))));
}

// ---- 追番列表 ----
function list() {
  page("shows", h("div.cols", {},
    h("div", {},
      h("section.panel", {}, S.shows.length ? S.shows.map(showRow) : h("div.empty", {}, "还没有在追的番。到“添加番剧”里说一句想追什么就行。")),
      S.shows.length > 0 && h("div.legend", {}, [["done", "可以看"], ["nosub", "缺字幕"], ["seen", "看过了"], ["down", "下载中"], ["wait", "等资源"], ["", "未播出"]].map(([c, t]) => h("span", {}, h("i.cell", { class: c }), t)))),
    h("aside.panel", {}, h("div.pad", {}, h("h2", {}, "最近记录")), feed(S.events || []))));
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
  if (!list.length) return h("div.empty.small", {}, "暂时没有记录");
  return h("ul.feed", {}, list.map(e => h("li", {}, h("time", {}, when(e.time)),
    h("span", { class: { good: "good", warn: "warn", error: "bad" }[e.level] || "" }, (e.show ? `《${e.show}》` : "") + e.text))));
}

// ---- 详情 ----
let D = null;
async function show(id, keep) {
  try { D = await api("show?id=" + encodeURIComponent(id)); } catch (e) { toast(e.message); location.hash = "#/shows"; return; }
  if (route()[1] !== id) return;
  drawShow();
  if (!keep) scrollTo(0, 0);
}
function drawShow() {
  const s = D, post = (p, b, m) => act(async () => { const r = await api(p, { ID: s.id, ...b }); await show(s.id, true).catch(() => {}); return r; }, m);
  page("shows",
    h("div.hero", {}, cover(s.image), h("div.grow", {},
      h("h1", {}, s.name), h("p.soft", {}, s.origin),
      h("p", {}, s.source ? ["来源 ", h("span.tag.src", {}, srcName(s.source) + "，" + s.source.sub), s.pinned && " 由你指定"] : h("span.warn", {}, "还没有锁定来源")),
      s.note && h("p.small.warn", {}, s.note),
      h("p.path.soft", {}, s.dir),
      h("div.row", { class: "acts" },
        h("button.btn.main", { onclick: () => post("show/check", {}, "正在检查更新") }, "检查更新"),
        h("button.btn", { onclick: () => post(s.paused ? "show/resume" : "show/pause", {}, s.paused ? "已继续" : "已暂停") }, s.paused ? "继续追" : "暂停"),
        menu("show", [...seenItems(s), ["不追了…", () => removeDialog(s), "danger"]], "更多"),
        h("span.small.soft", {}, "上次检查 " + (when(s.lastCheck) || "还没有"), !s.paused && !zero(s.nextCheck) && "，下次 " + when(s.nextCheck))))),
    h("section.panel.block", {}, h("header", {}, h("h2", {}, "剧集")), s.eps.length ? s.eps.map(e => epRow(s, e, post)) : h("div.empty", {}, "还没有剧集信息")),
    subPanel(s, post),
    h("section.panel.block", {}, h("header", {}, h("h2.grow", {}, "视频来源"), s.pinned && h("button.btn.slim", { onclick: () => post("show/switch", { Key: "" }, "已恢复自动选择") }, "恢复自动选择")),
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
  const m = landed(e) ? [[e.seen ? "改回没看" : "已观看", () => see(s, [e], !e.seen)]] : [];
  if (e.state === "done") {
    m.push(["换一个字幕", () => post("ep/othersub", { N: e.n }, "正在找其他字幕")], ["上传字幕…", () => upload(s, e, post)]);
    if (e.sub.file) m.push(["调整字幕时间…", () => shift(s, e, post)]);
  }
  if (["done", "downloading", "error", "removed"].includes(e.state)) m.push(["换一个种子", () => ask("换一个种子", `会删除第 ${e.label} 集现在的文件，改用其他种子重新下载。`, "换种子", () => post("ep/other", { N: e.n }, "正在换种子"))], ["重新下载", () => ask("重新下载", `会删除第 ${e.label} 集现在的文件，再下载一次。`, "重新下载", () => post("ep/redo", { N: e.n }, "已重新开始"))]);
  const right = ev => { if (m.length) { ev.preventDefault(); openMenu = "ep" + e.n; drawShow(); } };
  return h("div.ep", { class: e.state === "future" ? "future" : landed(e) && e.seen && "old", oncontextmenu: right }, cell(e),
    h("div", {}, h("div.small.soft.cut", {}, e.name, landed(e) && e.seen && " 看过了"), video, e.state === "done" && e.note && h("div.small.warn", {}, e.note), e.title && h("div.small.soft.cut", { title: e.title }, e.title)),
    h("div.s", {}, e.state === "done" && [h("div", { class: needSub(e) ? "warn" : "" }, "字幕：" + (subText[e.sub.state] || "处理中")),
      h("div.small.soft", { title: e.sub.from }, e.sub.detail, e.sub.manual ? `（手动平移 ${(e.sub.manual / 1000).toFixed(1)} 秒）` : "", e.sub.state === "waiting" && !zero(e.sub.next) && "，" + when(e.sub.next) + " 再试")]),
    m.length ? menu("ep" + e.n, m) : h("span"));
}
// 有菜单的两个页面重画一遍。
function redraw() { const [r] = route(); if (r === "show" && D) drawShow(); else if (!r) days(); }
function menu(key, items, label = "操作") {
  const box = h("div.menu", {}, h("button.btn", { class: key === "show" ? "" : "slim", "aria-haspopup": "true", "aria-expanded": String(openMenu === key), onclick: ev => { ev.stopPropagation(); openMenu = openMenu === key ? null : key; redraw(); } }, label));
  if (openMenu === key) box.append(h("div", {}, items.map(([t, f, c]) => h("button", { class: c, onclick: () => { openMenu = null; redraw(); f(); } }, t))));
  return box;
}
document.addEventListener("click", () => { if (openMenu) { openMenu = null; redraw(); } });
document.addEventListener("keydown", e => { if (e.key === "Escape" && openMenu) { openMenu = null; redraw(); } });
function subPanel(s, post) {
  const on = k => (s.subPick || "") === k, row = (k, title, tags, note) => h("div.track", { class: on(k) && "now" }, h("span"), h("div.grow", {}, h("div.row", {}, h("strong", {}, title), tags), h("div.small.soft", {}, note)),
    on(k) ? h("span.tag.src", {}, "正在用") : h("button.btn.slim", { onclick: () => post("subs/pick", { Key: k }, "已选定，已下好的集会马上换") }, "用这个"));
  return h("section.panel.block", {}, h("header", {}, h("h2.grow", {}, "字幕来源"), h("button.btn.slim", { disabled: s.subsBusy, onclick: () => post("subs/scan", {}, "正在查找") }, s.subsBusy ? "正在查找…" : "重新查找")),
    row("", "自动选择", null, "先用视频内封的简体，没有就从频道里挑时间轴对得上的"),
    (s.subs || []).map(x => row(x.key, x.platform, [h("span.tag", {}, x.lang === "cht" ? "繁体" : "简体"), (x.formats || []).map(f => h("span.tag", {}, f)), x.ai && h("span.tag.src", {}, "AI 归类")], `${(x.eps || []).length} 集 · ${x.sample || ""}`)));
}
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
  dialog(`不再追《${s.name}》？`, [h("p", {}, "以后的集不会再下载。"), h("label.check", {}, box, h("span", {}, "同时删除已下载的视频和字幕"))], "不追了", async () => {
    await act(() => api("show/remove", { ID: s.id, Files: box.checked }), "已停止追番"); location.hash = "#/shows";
  }, true);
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
  if (route()[0] === "log") page("log", h("section.panel", {}, h("div.pad", {}, h("h2", {}, "运行记录")), feed(list)));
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

  // 搬运组
  c.rippers ||= []; c.rippersNew ||= [];
  const rippers = h("ol.order"), newName = h("input", { type: "text", placeholder: "组名", "aria-label": "搬运组的名字" });
  const addRipper = () => { const n = newName.value.trim(); if (!n) return; if (!c.rippers.includes(n)) c.rippers.push(n); c.rippersNew = c.rippersNew.filter(x => x !== n); newName.value = ""; mark(); drawRippers(); };
  const drawRippers = () => rippers.replaceChildren(...c.rippers.map((n, i) => h("li", {}, h("span.rank.num", {}, i + 1), h("span.grow", {}, n),
    h("button.btn", { type: "button", disabled: i === 0, "aria-label": n + " 上移", onclick: () => { c.rippers.splice(i - 1, 0, c.rippers.splice(i, 1)[0]); mark(); drawRippers(); } }, "↑"),
    h("button.btn", { type: "button", disabled: i === c.rippers.length - 1, "aria-label": n + " 下移", onclick: () => { c.rippers.splice(i + 1, 0, c.rippers.splice(i, 1)[0]); mark(); drawRippers(); } }, "↓"),
    h("button.btn", { type: "button", "aria-label": "去掉 " + n, onclick: () => { c.rippers.splice(i, 1); mark(); drawRippers(); } }, "×"))),
    ...c.rippersNew.map(n => h("li", {}, h("span.rank", {}, "·"), h("span.grow", {}, n, " ", h("span.tag.src", {}, "新发现")),
      h("button.btn", { type: "button", onclick: () => { c.rippersNew = c.rippersNew.filter(x => x !== n); c.rippers.push(n); mark(); drawRippers(); } }, "排进名单"),
      h("button.btn", { type: "button", "aria-label": "去掉 " + n, onclick: () => { c.rippersNew = c.rippersNew.filter(x => x !== n); mark(); drawRippers(); } }, "×"))));
  drawRippers();

  // 资源站：添加和删除马上生效，不用再点保存
  const sites = h("div.sites"), siteURL = h("input", { type: "text", placeholder: "网站首页或 RSS 地址，搜索地址里用 {q} 代替番名", "aria-label": "资源站地址" });
  const reSites = async () => { const n = await api("config"); C.sites = n.sites; c.feeds = n.config.feeds; drawSites(); };
  const addSite = async ev => {
    if (!siteURL.value.trim()) return;
    ev.target.disabled = true;
    try { const r = await api("site/add", { URL: siteURL.value.trim() }); siteURL.value = ""; toast(`已添加“${r.name}”，读到 ${r.count} 条`); await reSites(); } catch (e) { toast(e.message); }
    ev.target.disabled = false;
  };
  const drawSites = () => sites.replaceChildren(...C.sites.map(s => h("div.site", {}, h("label.check.grow", {}, h("input", { type: "checkbox", checked: !(c.sitesOff || []).includes(s.name), onchange: e => { c.sitesOff = (c.sitesOff || []).filter(x => x !== s.name); if (!e.target.checked) c.sitesOff.push(s.name); mark(); } }),
    h("span", {}, s.name, h("div.small", { class: s.bad ? "warn" : "soft" }, s.text))),
    s.custom && h("button.btn.slim", { type: "button", onclick: () => ask(`删除“${s.name}”？`, "以后不再读这个站，已下载的不受影响。", "删除", () => act(async () => { await api("site/remove", { Name: s.name }); await reSites(); }, "已删除")) }, "删除"))));
  drawSites();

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

  const aiBox = h("div"); aiPanel(aiBox, null, mark);
  const siteOut = h("div.small.soft"), qbOut = out.cloneNode();
  const rootInput = text("root", { placeholder: "例如 D:\\追番" });
  const oldPw = h("input", { type: "password", placeholder: "现在的密码", autocomplete: "current-password" }), newPw = h("input", { type: "password", placeholder: "至少 6 位", autocomplete: "new-password", id: "newpw" });
  const autoBox = C.autostart !== undefined && h("label.check", {}, h("input", { type: "checkbox", checked: C.autostart, onchange: e => { C.autostart = e.target.checked; C.autoTouched = true; mark(); } }), h("span", {}, "开机后自动启动"));

  page("set", h("div.set", {},
    h("aside", {}, [["root", "保存位置"], ["days", "最近更新"], ["qb", "qBittorrent"], ["source", "来源优先级"], ["sub", "字幕样式"], ["tg", "Telegram"], ["ai", "AI"], ["lan", "设备与访问"], ["net", "网络代理"], ["note", "通知"]].map(([k, t]) => h("a", { href: "#/set/" + k }, t))),
    h("div", {},
      block("root", "保存位置",
        field("根目录", h("div.pair", {}, rootInput, h("button.btn", { type: "button", onclick: () => browse(rootInput) }, "浏览…")), "只影响之后新追的番"),
        field("文件夹", text("pathTemplate"), "{year}-{month} 是开播季度，例如 2026-10；{title} 是番名"),
        field("文件名", text("fileTemplate"), "视频和字幕用同一个名字，例如 FX 战士久留美 S01E01"),
        autoBox),
      block("days", "最近更新",
        field("一天算到", (() => { const x = pick("dayEnd", [24, 25, 26, 27, 28, 29, 30].map(n => [n, n === 24 ? "24:00（零点）" : `${n}:00（凌晨 ${n - 24} 点）`])); x.onchange = e => put("dayEnd", +e.target.value); return x; })(), "在这之前更新的都列在前一天，钟点仍写实际时间"),
        field("按哪里的时间", pick("dayZone", [["cst", "北京时间"], ["jst", "日本时间"], ["local", "主端当地时间"]]))),
      block("qb", "qBittorrent",
        h("p.small.soft", {}, "先在 qBittorrent 的“工具 → 选项 → Web UI”里勾选启用，再把那里的端口、用户名和密码填到这里。"),
        field("地址", text("qb.url")), field("用户名", text("qb.user")), field("密码", secret("qb.pass", "qbPass")),
        h("div.row", {}, testBtn("qb", "测试连接", qbOut), qbOut),
        field("做种到分享率", num("seedRatio"), "达到后停止做种，-1 表示不限"), field("最多做种天数", num("seedDays"), "两个条件先到先停，-1 表示不限")),
      block("source", "来源优先级",
        field("顺序", order, "从上往下选，同一级里再比字幕、画质、完整度和更新速度"),
        field("搬运组", h("div", {}, rippers, h("div.pair", { class: "acts" }, newName, h("button.btn", { type: "button", onclick: addRipper }, "添加"))), "CR、B-Global、Baha 常有好几家同时发，同一个来源里按这里的顺序选，和字幕组分开排。新见到的组会自动加进来"),
        field("偏好的字幕组", lines("groups"), "每行一个，越靠前加分越多。好几家都有时，先看画面有多精细，不选最小的"), field("不要的组", lines("block", { rows: 2 }), "每行一个"),
        field("主源晚到", h("div.pair", {}, num("waitHours", { min: 0 }), "小时后改用备用源"), "超过这个时间主源还没更新，就先下别的来源"),
        tick("upgrade", "主源补上后自动换回", "只替换程序自己下载的备用文件"),
        field("检查间隔", h("div.pair", {}, num("pollMinutes", { min: 5 }), "分钟"), "快到更新时间时自动加快到 5 分钟"),
        field("资源站", h("div", {}, sites, h("div.pair", { class: "acts" }, siteURL, h("button.btn", { type: "button", onclick: addSite }, "添加"))), "像 RSS 订阅一样定时把每个站都读一遍"),
        h("div.row", {}, testBtn("sites", "现在全部读一遍", siteOut, r => { C.sites = r.list; drawSites(); const bad = r.list.filter(x => x.bad); return bad.length ? "读不到：" + bad.map(x => x.name).join("、") : "都正常"; })), siteOut),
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
      block("ai", "AI", aiBox),
      block("lan", "设备与访问",
        tick("lan", "允许局域网里的其他设备访问"),
        C.lan.length > 0 && field("访问地址", h("div", {}, C.lan.map(u => h("div.path", {}, u))), C.has.password ? "在同一网络的电脑或手机浏览器里打开" : "先设置密码，其他设备才能打开"),
        field("端口", num("port", { step: 1 })),
        field(C.has.password ? "更改密码" : "设置密码", h("div.pair", {}, C.has.password && oldPw, newPw, h("button.btn", { type: "button", onclick: () => act(async () => { await api("password", { Old: oldPw.value, New: newPw.value }); C.has.password = true; drawSettings(); location.hash = "#/set/lan"; }, "密码已保存，其他设备需要重新登录") }, "保存密码")), "忘记密码时，在主端上打开程序可以直接重设")),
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
// ChatGPT 账号登录：用量算在用户自己的 ChatGPT 套餐里。
const usage = () => h("a", { href: "https://chatgpt.com/settings/usage", target: "_blank", rel: "noopener" }, "管理用量");
const gptBtn = (text, onclick) => h("button.btn.gpt", { type: "button", onclick }, h("img", { src: "chatgpt.svg", alt: "" }), text);
const gone = r => { if (r.told === false) toast("已从这里删除，但没能通知 OpenAI。可以到 ChatGPT 的“设置 → 安全与登录”里断开 AY-Anime"); };
// 登录并等结果；box 显示进度，done 收到登录好的账号。取消或失败后调用 fail。
async function gptLogin(box, account, done, fail) {
  const tab = open("", "_blank"); // 先开好窗口，等拿到网址再转过去，免得被浏览器拦下
  try {
    const { login, url } = await api("ai/chatgpt/start", { Account: account || "" });
    if (tab) { tab.opener = null; tab.location = url; }
    let live = true;
    const end = (f, x) => { if (live) { live = false; f(x); } };
    const back = h("input", { type: "text", placeholder: "粘贴 http://127.0.0.1 开头的网址", "aria-label": "登录后的网址" });
    box.replaceChildren(h("div.row", {}, h("div.grow", {}, h("strong", {}, "在新打开的页面里登录 ChatGPT"), h("div.small.soft", {}, "登录并允许使用套餐后，这里会自动继续")), h("a.btn", { href: url, target: "_blank", rel: "noopener" }, "重新打开"), h("button.btn", { type: "button", onclick: () => end(fail) }, "取消")),
      h("p.small.soft", {}, "如果不是在主端那台电脑上登录，最后会停在一个打不开的页面，这是正常的：把那个页面的网址整段复制，粘贴到这里。"),
      h("form.row", { onsubmit: e => { e.preventDefault(); act(async () => { const r = await api("ai/chatgpt/finish", { URL: back.value }); end(done, r); }); } }, back, h("button.btn", {}, "确定")));
    while (live && box.isConnected) {
      const r = await api("ai/chatgpt/wait", { Login: login });
      if (!r.wait) return end(done, r);
    }
  } catch (e) { tab?.close(); toast(e.message); fail(); }
}
// 接入的 AI 按顺序列出；edit 是正在更换的那一个，{} 表示添加。
async function aiPanel(box, edit, mark) {
  S = await api("state");
  const l = S.ais || [], again = e => aiPanel(box, e, mark), intro = h("p.small.soft", {}, "AI 用来看图认番、听懂随意的说法、整理字幕来源。可以接入好几个：从上往下用，前一个没反应或出错，就自动换下一个，过几分钟再回头试它。");
  if (l.length && !edit) {
    const move = (i, j) => act(async () => { const v = l.map(x => x.id); [v[i], v[j]] = [v[j], v[i]]; await api("ai/order", { IDs: v }); again(); });
    const wait = h("input.num", { type: "number", min: 10, max: 600, value: C.config.aiWait, "aria-label": "多少秒没反应就换下一个", onchange: () => { C.config.aiWait = +wait.value; mark(); } }), out = h("span.small.soft");
    const row = (x, i) => h("li", {}, h("span.rank.num", {}, i + 1), h("div.grow", {}, h("div.row", {}, h("strong", {}, x.name), x.account && h("span.tag.src", {}, "会员额度"), h("span.tag", {}, x.vision ? "能看图" : "看不了图"), l.length > 1 && x.now && h("span.tag.src", {}, "正在用")), h("div.small.soft", {}, x.model, x.email && "　" + x.email, x.account && "　", x.account && usage()), x.text && h("div.small", { class: x.bad ? "warn" : "soft" }, x.text)),
      l.length > 1 && h("button.btn", { type: "button", disabled: i === 0, "aria-label": x.name + " 上移", onclick: () => move(i, i - 1) }, "↑"), l.length > 1 && h("button.btn", { type: "button", disabled: i === l.length - 1, "aria-label": x.name + " 下移", onclick: () => move(i, i + 1) }, "↓"),
      x.login && gptBtn("重新登录", e => { const li = e.currentTarget.closest("li"), b = h("div.grow"); gptLogin(b, x.account, () => { again(); toast("已重新登录 ChatGPT"); }, again); li.replaceChildren(b); }),
      h("button.btn", { type: "button", onclick: () => again(x) }, "更换"), h("button.btn", { type: "button", "aria-label": "删除 " + x.name, onclick: () => confirm(`删除 ${x.name} 的 ${x.model}？` + (!x.account ? "会一并删除为它保存的密钥。" : l.filter(y => y.account === x.account).length > 1 ? "这个 ChatGPT 账号还有别的模型在用，会保持登录。" : "会同时退出这个 ChatGPT 账号，以后可以再登录。")) && act(async () => { const r = await api("ai/remove", { ID: x.id }); await again(); toast("已删除"); gone(r); }) }, "×"));
    return box.replaceChildren(intro, h("ol.order.ais", {}, l.map(row)), h("div.row", {}, h("button.btn", { type: "button", onclick: () => again({}) }, "再加一个 AI"),
      h("button.btn", { type: "button", onclick: async () => { out.textContent = "正在测试…"; try { const r = await api("test/ai", {}); await again(); toast(r.bad.length ? r.bad.join("；") : "都能用"); } catch (e) { out.textContent = e.message; } } }, "全部测一遍"), out),
      l.length > 1 && h("div.field", {}, h("label.k", {}, "多久没反应就换下一个"), h("div.row", {}, wait, h("span.small.soft", {}, "秒，看图时等两倍的时间"))) || "");
  }
  const all = await api("ai/providers"), key = h("input", { type: "password", autocomplete: "off", placeholder: "粘贴 API 密钥", "aria-label": "API 密钥" }), base = h("input", { type: "text", placeholder: "https://…/v1", "aria-label": "接口地址" }), models = h("div"), hint = h("div.small.soft");
  const sel = h("select", { "aria-label": "服务商", onchange: () => pickP(sel.value) }, h("option", { value: "" }, "选择服务商"), [...all].sort((a, b) => b.top - a.top).map(p => h("option", { value: p.id }, p.name)), h("option", { value: "custom" }, "自定义接口"));
  const baseRow = h("div.field", { hidden: true }, h("label.k", {}, "接口地址"), base);
  const pickP = id => { sel.value = id; baseRow.hidden = id !== "custom"; models.replaceChildren(); key.placeholder = l.some(x => x.provider === id) ? "已保存密钥，要换才填" : "粘贴 API 密钥"; };
  key.oninput = async () => {
    if (key.value.trim().length < 12) return;
    const r = await api("ai/detect", { Key: key.value.trim() }).catch(() => null);
    if (!r) return;
    if (r.sure) { pickP(r.providers[0].id); hint.textContent = "看起来是 " + r.providers[0].name + " 的密钥"; load(); }
    else hint.replaceChildren(r.providers.length ? "好几家的密钥都长这样，点一下是哪家：" : "认不出是哪家的，请在下面选服务商", ...r.providers.map(p => h("button.btn.slim", { type: "button", onclick: () => { pickP(p.id); load(); } }, p.name)));
  };
  // 选好 ChatGPT 账号后，下面填密钥的部分都用不到。
  let acc = "";
  const keys = h("div"), plan = h("div.plan"), known = S.accounts || [];
  const withGpt = x => { acc = x.account; keys.hidden = true; plan.replaceChildren(h("div.row", {}, h("strong.grow", {}, "ChatGPT 套餐　" + (x.email || "")), h("button.btn.slim", { type: "button", onclick: () => again(edit || (l.length ? {} : undefined)) }, "换一家"))); load(); };
  const signed = x => { withGpt(x); if (x.first) dialog("正在使用你的 ChatGPT 套餐", [h("p", {}, "选好模型后，AY-Anime 里用到它的地方都算在你的 ChatGPT 套餐里，AY-Anime 本身不收费。用了多少、最多让它用多少，可以在 ChatGPT 的设置里管理。"), h("p", {}, usage())], "知道了", () => {}); };
  const signin = id => gptLogin(plan, id, signed, () => again(edit || (l.length ? {} : undefined)));
  plan.append(h("div.row", {}, h("div.grow", {}, h("strong", {}, "用 ChatGPT 会员额度，不用填密钥"), h("div.small.soft", {}, "Go、Plus、Pro 或 Business 账号都可以，用量算在你自己的套餐里")), gptBtn(known.length ? "登录另一个账号" : "使用 ChatGPT 登录", () => signin(""))),
    ...known.map(x => h("div.row", {}, h("span.grow", {}, x.email || "ChatGPT 账号"), h("button.btn", { type: "button", onclick: () => x.in ? withGpt({ account: x.id, email: x.email }) : signin(x.id) }, x.in ? "选模型" : "重新登录"),
      !l.some(y => y.account === x.id) && h("button.btn", { type: "button", "aria-label": "退出并移除 " + x.email, onclick: () => act(async () => { gone(await api("ai/chatgpt/forget", { Account: x.id })); again(edit || (l.length ? {} : undefined)); }) }, "×"))));
  const args = () => acc ? { ID: edit?.id || "", Provider: "chatgpt", Account: acc } : ({ ID: edit?.id || "", Provider: sel.value, Key: key.value.trim(), Base: sel.value === "custom" ? base.value.trim() : "" });
  async function load() {
    models.textContent = "正在读取模型列表…";
    try {
      const { models: ms } = await api("ai/models", args());
      models.replaceChildren(h("p.small.soft", {}, `共 ${ms.length} 个模型，点一个就开始用`), h("div.list", {}, ms.map(m => h("button", { type: "button", onclick: async () => {
        toast("正在测试 " + m.name);
        await act(async () => { await api("ai/use", { ...args(), Model: m.id, Vision: m.vision }); again(); }, "AI 已接入");
      } }, m.name || m.id, m.best && h("span.tag.src", {}, "推荐"), m.vision && h("span.tag", {}, "能看图")))));
    } catch (e) { models.textContent = e.message; }
  }
  box.replaceChildren(intro, l.length ? h("div.row", {}, h("strong.grow", {}, edit.id ? `更换 ${edit.name} 的 ${edit.model}` : "再加一个 AI"), h("button.btn.slim", { type: "button", onclick: () => again() }, "取消")) : "", plan, keys, models);
  keys.append(h("p.small.soft", {}, "或者用 API 密钥"), h("div.field", {}, h("label.k", {}, "API 密钥"), h("div", {}, key, hint)), h("div.field", {}, h("label.k", {}, "服务商"), sel), baseRow,
    h("div.row", {}, h("button.btn", { type: "button", onclick: () => sel.value ? load() : toast("请先选择服务商") }, "列出全部模型")));
  if (edit?.account) { if (!edit.login) withGpt(edit); } else if (edit?.id) { base.value = edit.base; pickP(edit.provider); load(); }
}
addEventListener("beforeunload", e => { if (dirty) e.preventDefault(); });

// ---- 登录 ----
function gate(msg) {
  if (document.getElementById("pw")) return;
  const pw = h("input", { type: "password", id: "pw", placeholder: "访问密码", autocomplete: "current-password", "aria-label": "访问密码" }), err = h("p.bad.small");
  api0().then(s => {
    $app.replaceChildren(h("div.gate", {}, s.hasPassword
      ? h("form.panel", { onsubmit: async e => { e.preventDefault(); const r = await fetch("/api/login", { method: "POST", headers: { "Content-Type": "application/json", "X-ZF": "1" }, body: JSON.stringify({ Password: pw.value }) }); if (r.ok) boot(); else err.textContent = (await r.json()).error; } },
        h("div.logo", {}, h("img", { src: "icon-s.svg", alt: "" }), "AY-Anime"), pw, err, h("button.btn.main", {}, "登录"))
      : h("form.panel", {}, h("div.logo", {}, h("img", { src: "icon-s.svg", alt: "" }), "AY-Anime"), h("p", {}, msg || "请先在主端上打开 AY-Anime，到“设置 → 设备与访问”里设置访问密码，然后刷新这个页面。"))));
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
  if (r === "chat") home();
  else if (r === "shows") list();
  else if (r === "show" && D?.id === id && !document.querySelector("dialog")) await show(id, true);
  else if (r === "log") await logs();
  else if (r === "set") settings.tick?.();
  else if (r !== "show") days();
}
async function go() {
  if (!S) return;
  const [r, x] = route(); openMenu = null;
  if (r === "show") await show(x);
  else if (r === "log") await logs();
  else if (r === "set") { if (x && document.querySelector(".set")) document.getElementById("s-" + x)?.scrollIntoView(); else await settings(x); }
  else if (r === "shows") { list(); scrollTo(0, 0); }
  else if (r === "chat") { home(); scrollTo(0, document.body.scrollHeight); }
  else { days(); scrollTo(0, 0); }
}
addEventListener("hashchange", () => go().catch(e => { console.error(e); toast(e.message); }));
let stream;
async function boot() {
  const s = await api0();
  if (!s.in) return gate();
  S = await api("state"); await go();
  stream?.close(); stream = new EventSource("/api/stream?chat=1");
  stream.addEventListener("chat", e => push(JSON.parse(e.data)));
  let t; stream.onmessage = () => { clearTimeout(t); t = setTimeout(() => refresh().catch(() => {}), 150); };
}
boot().catch(e => { $app.replaceChildren(h("div.gate", {}, h("p", {}, e.message + "，请确认它正在运行"))); });
