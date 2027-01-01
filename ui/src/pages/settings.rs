//! 设置。改了立刻生效，没有“保存”按钮。
use super::*;
use crate::date;
use crate::http;
use crate::theme::Theme;
use serde_json::{Value, json};
use std::rc::Rc;

pub const GENERAL: usize = 0;
pub const QB: usize = 1;
pub const SOURCE: usize = 2;
pub const SUB: usize = 3;
pub const TG: usize = 4;
pub const AI: usize = 5;
pub const DEVICE: usize = 6;
pub const NET: usize = 7;
pub const NOTE: usize = 8;
pub const ABOUT: usize = 9;

const LIST: [(Icon, &str); 10] = [
    (Icon::Folder, "通用"),
    (Icon::Download, "qBittorrent"),
    (Icon::Sliders, "来源"),
    (Icon::Caption, "字幕"),
    (Icon::Send, "Telegram"),
    (Icon::Spark, "AI"),
    (Icon::Laptop, "设备与访问"),
    (Icon::Globe, "网络"),
    (Icon::Bell, "通知"),
    (Icon::Info, "关于"),
];

pub fn view(a: &mut App) -> El {
    let t = a.ui.theme;
    let sec = a.section;
    let nav: Vec<El> = LIST.iter().enumerate().map(|(i, (ic, n))| {
        let on = i == sec;
        row![icon(*ic, 17., if on { t.accent } else { t.soft }), text(*n).lines(1).grow()].gap(11.).pads(0., 12.).h(34.).r(4.).bg(if on { t.hover } else { t.hover.a(0.) }).over(t.hover).on(move |a| {
            a.blur();
            a.section = i;
            a.ui.scrolls.remove("set");
        })
    }).collect();
    let mark = pill(a, "setnav", sec, 36., 34., (0., 0.));
    let c = a.config.clone();
    let body = if c.is_null() {
        row![spin(22., t.soft)].middle().h(200.)
    } else {
        match sec {
            QB => qb(a, &c),
            SOURCE => source(a, &c),
            SUB => sub(a, &c),
            TG => tg(a, &c),
            AI => col![head(&t, "AI", "看图认番、听懂随意的说法、在番名对不上时辨认、整理字幕来源。可以接入好几个：从上往下用，前一个没反应或出错，就自动换下一个，过几分钟再回头试它。不接入也能正常追番。"), super::ai::view(a)].gap(14.),
            DEVICE => device(a, &c),
            NET => net(a, &c),
            NOTE => note(a, &c),
            ABOUT => about(a, &c),
            _ => general(a, &c),
        }
    };
    let who = (!a.is_host()).then(|| dim(&t, format!("这里改的是主端“{}”的设置", a.host_name())).lines(1));
    col![
        bar(a, "设置", who.into_iter().collect()),
        row![
            stack![col![nav].gap(2.).own(At::Stretch).grow(), mark].w(168.).own(At::Start),
            col![body.max_w(700.).own(At::Start).grow()].scroll("set").grow().grow_h().trbl(2., 20., 28., 4.).own(At::Stretch)
        ].gap(22.).trbl(4., 4., 0., 20.).grow_h().stretch()
    ]
}

fn toggle(a: &mut App, c: &Value, path: &str, title: &str, note: &str) -> El {
    let t = a.ui.theme;
    let on = c.at("config").b(path);
    let p = path.to_string();
    line(&t, title, note, switch(a, path, on)).over(t.hover.fade(0.5)).on(move |a| a.save(&p, json!(!on)))
}
fn field_of(a: &mut App, key: &str, w: f32) -> El {
    let t = a.ui.theme;
    a.bind(key);
    let e = input(&t, key).w(w);
    if key.starts_with("sec:") { e.pass() } else { e }
}
pub(super) fn num(a: &mut App, path: &str, title: &str, note: &str, unit: &str) -> El {
    let t = a.ui.theme;
    let f = field_of(a, &format!("num:{path}"), 84.);
    line(&t, title, note, row![f, (!unit.is_empty()).then(|| text(unit).color(t.soft).lines(1))].gap(8.))
}
fn string(a: &mut App, path: &str, title: &str, note: &str, hint: &str) -> El {
    let t = a.ui.theme;
    let f = field_of(a, &format!("cfg:{path}"), 300.).hint(hint);
    line(&t, title, note, f)
}
fn secret(a: &mut App, c: &Value, path: &str, has: &str, title: &str, note: &str) -> El {
    let t = a.ui.theme;
    let f = field_of(a, &format!("sec:{path}"), 300.).hint(if c.at("has").b(has) { "已保存，要换才填" } else { "" });
    line(&t, title, note, f)
}
/// 多行清单，每行一个。
fn many(a: &mut App, path: &str, title: &str, note: &str, hint: &str) -> El {
    let t = a.ui.theme;
    let key = format!("lst:{path}");
    a.bind(&key);
    col![text(title), dim(&t, note), field(key).multi(8).hint(hint).pads(7., 10.).r(4.).bg(t.field).line(t.line).min_h(54.).shift(4.)].gap(1.).trbl(10., 14., 16., 14.)
}
/// 测试按钮和结果。
pub(super) fn test(a: &mut App, key: &'static str, label: &str, path: &'static str, show: fn(&Value) -> Result<String, String>) -> El {
    let t = a.ui.theme;
    let busy = a.is_busy(key);
    let b = wait(btn(&t, label), busy, &t);
    let b = if busy { b } else { b.on(move |a| {
        a.blur();
        a.notes.remove(key);
        a.call(key, path, Some(json!({})), move |a, r| {
            a.notes.insert(key.into(), r.and_then(|v| show(&v)));
            if key == "sites" {
                a.load_config(); // 刷新每个站的近况
            }
        });
    }) };
    let out = a.notes.get(key).map(|r| match r {
        Ok(s) => text(s).px(13.).color(t.good).grow(),
        Err(s) => text(s).px(13.).color(t.bad).grow(),
    });
    row![b.own(At::Start), out].gap(12.).pads(10., 14.)
}

pub fn folder_row(a: &mut App) -> El {
    let t = a.ui.theme;
    a.bind("cfg:root");
    let f = input(&t, "cfg:root").w(300.).hint("例如 D:\\追番");
    line(&t, "保存到", "只影响之后新追的番", row![f, btn(&t, "选择…").on(pick_root)].gap(8.))
}

pub fn pick_root(a: &mut App) {
    if a.is_host() {
        if let Some(p) = os::pick_folder() {
            a.ui.edit("cfg:root").set(&p);
            a.save("root", json!(p));
        }
        return;
    }
    // 连接端：浏览的是主端上的文件夹。
    let from = a.config.at("config").s("root").to_string();
    dirs(a, from);
    a.sheet("dirs", 480., |a| {
        let t = a.ui.theme;
        let d = a.notes.get("dirs").cloned();
        let v: Value = d.as_ref().and_then(|d| d.as_ref().ok()).and_then(|s| serde_json::from_str(s).ok()).unwrap_or(Value::Null);
        let at = v.s("path").to_string();
        let mut rows = vec![];
        if !at.is_empty() {
            let up = v.s("parent").to_string();
            rows.push(row![icon(Icon::Left, 15., t.soft), text("上一级")].gap(9.).pads(0., 12.).h(32.).over(t.hover).on(move |a| dirs(a, up.clone())));
        }
        for x in v.l("dirs") {
            let p = x.as_str().unwrap_or("").to_string();
            let n = p.trim_end_matches(['\\', '/']).rsplit(['\\', '/']).next().unwrap_or(&p).to_string();
            rows.push(row![icon(Icon::Folder, 16., t.accent), text(n).lines(1).grow()].gap(9.).pads(0., 12.).h(32.).over(t.hover).on(move |a| dirs(a, p.clone())));
        }
        let ok = at.clone();
        panel("选择主端上的文件夹", col![
            dim(&t, if at.is_empty() { "选择磁盘".to_string() } else { at.clone() }).lines(1),
            col![rows].scroll("dirs").h(300.).r(4.).bg(t.field).line(t.line)
        ].gap(8.), vec![btn(&t, "取消").on(|a| a.close()), main_btn(&t, "选这里").disabled(at.is_empty()).on(move |a| {
            a.close();
            a.ui.edit("cfg:root").set(&ok);
            a.save("root", json!(ok));
        })])
    });
}

fn dirs(a: &mut App, p: String) {
    a.busy.remove("dirs");
    a.call("dirs", &format!("/api/dirs?path={}", http::escape(&p)), None, move |a, r| match r {
        Ok(v) => {
            a.ui.scrolls.remove("dirs");
            a.notes.insert("dirs".into(), Ok(v.to_string()));
        }
        Err(_) if !p.is_empty() => dirs(a, String::new()),
        Err(e) => a.oops(&e),
    });
}

pub fn autostart(a: &mut App, c: &Value) -> Option<El> {
    let t = a.ui.theme;
    let on = c.get("autostart")?.as_bool()?;
    let title = if a.is_host() { "开机后自动启动" } else { "主端开机后自动启动" };
    let sw = switch(a, "autostart", on);
    let note = if c.b("guard") { "登录 Windows 后马上在后台运行；意外停掉时，5 分钟内会自动重新启动" } else { "登录 Windows 后在后台运行，右下角有图标，不会弹出窗口" };
    Some(line(&t, title, note, sw).on(move |a| set_autostart(a, !on)))
}
pub fn set_autostart(a: &mut App, on: bool) {
    let mut v = (*a.config).clone();
    v["autostart"] = json!(on);
    a.config = Rc::new(v);
    a.save_raw(json!({"config": {}, "autostart": on}), String::new());
}

fn general(a: &mut App, c: &Value) -> El {
    let t = a.ui.theme;
    let root = folder_row(a);
    let path = string(a, "pathTemplate", "文件夹", "{year}-{month} 是开播季度，{title} 是番名", "");
    let file = string(a, "fileTemplate", "文件名", "视频和字幕同名。{season} 是季，{ep} 是集", "");
    let auto = autostart(a, c);
    let now = match a.prefs.theme.as_str() {
        "light" => 1,
        "dark" => 2,
        _ => 0,
    };
    let look = tabs(a, "theme", &["跟随系统".into(), "浅色".into(), "深色".into()], now, |a, i| {
        a.prefs.theme = ["", "light", "dark"][i].into();
        a.prefs.save();
        a.retheme();
    });
    let ex = {
        let f = |s: &str| s.replace("{year}", "2026").replace("{month}", "10").replace("{title}", "FX 战士久留美").replace("{season}", "01").replace("{ep}", "01");
        let root = c.at("config").s("root");
        format!("{}\\{}\\{}.mkv", if root.is_empty() { "…" } else { root }, f(c.at("config").s("pathTemplate")).replace('/', "\\"), f(c.at("config").s("fileTemplate")))
    };
    let ends = ["24:00（零点）", "25:00（凌晨 1 点）", "26:00（凌晨 2 点）", "27:00（凌晨 3 点）", "28:00（凌晨 4 点）", "29:00（凌晨 5 点）", "30:00（早上 6 点）"];
    let end = (c.at("config").i("dayEnd") - 24).clamp(0, 6) as usize;
    let end = select(&t, ends[end], move |_| ends.iter().enumerate().map(|(i, s)| item(s, move |a| a.save("dayEnd", json!(24 + i))).tick(i == end)).collect()).w(190.);
    let zones = ["cst", "jst", "local"];
    let zone = zones.iter().position(|z| *z == c.at("config").s("dayZone")).unwrap_or(0);
    let zone = tabs(a, "zone", &["北京时间".into(), "日本时间".into(), "主端当地".into()], zone, move |a, i| a.save("dayZone", json!(zones[i])));
    col![
        head(&t, "保存位置", ""), group(&t, vec![root, path, file]), dim(&t, format!("例如 {ex}")).trbl(0., 0., 0., 4.),
        head(&t, "最近更新", "").trbl(10., 2., 0., 2.), group(&t, vec![line(&t, "一天算到几点", "在这之前更新的都列在前一天，钟点仍写实际时间", end), line(&t, "按哪里的时间", "", zone)]),
        if a.is_host() {
            col![head(&t, "运行", "").trbl(10., 2., 0., 2.), group(&t, auto.into_iter().chain([line(&t, "外观", "深浅和强调色默认跟随 Windows", look)]).collect())].gap(10.)
        } else {
            col![auto.map(|x| col![head(&t, "运行", ""), group(&t, vec![x])].gap(10.).trbl(10., 0., 0., 0.)), head(&t, "这台电脑", "").trbl(10., 2., 0., 2.), group(&t, here(a).into_iter().chain([line(&t, "外观", "深浅和强调色默认跟随 Windows", look)]).collect())].gap(10.)
        },
    ].gap(10.)
}

/// 连接端自己的两个开关。
fn here(a: &mut App) -> Vec<El> {
    let t = a.ui.theme;
    let (stay, login) = (!a.prefs.quit, *a.login.get_or_insert_with(|| os::tray_login(None)));
    let s = switch(a, "stay", stay);
    let mut l = vec![line(&t, "关掉窗口后留在右下角", "只留一个图标，点一下就能再打开，几乎不占资源", s).over(t.hover.fade(0.5)).on(move |a| {
        a.prefs.quit = stay;
        a.prefs.save();
        a.login = None;
        a.tray();
    })];
    if stay {
        let on = !a.prefs.mute;
        let s = switch(a, "news", on);
        l.push(line(&t, "有新集时弹通知", "字幕也配好、可以看了才提醒；不出声，几部一起更新时并成一条", s).over(t.hover.fade(0.5)).on(move |a| {
            a.prefs.mute = on;
            a.prefs.save();
        }));
        let s = switch(a, "login", login);
        l.push(line(&t, "登录 Windows 时就出现在右下角", "不会弹出窗口", s).over(t.hover.fade(0.5)).on(move |a| a.login = Some(os::tray_login(Some(!login)))));
    }
    l
}

pub fn qb_group(a: &mut App, c: &Value) -> El {
    let t = a.ui.theme;
    let u = string(a, "qb.url", "地址", "", "http://127.0.0.1:8080");
    let n = string(a, "qb.user", "用户名", "", "admin");
    let p = secret(a, c, "qb.pass", "qbPass", "密码", "");
    let x = test(a, "qb", "测试连接", "/api/test/qb", |v| Ok(v.s("text").into()));
    group(&t, vec![u, n, p, x])
}

fn qb(a: &mut App, c: &Value) -> El {
    let t = a.ui.theme;
    let g = qb_group(a, c);
    let r = num(a, "seedRatio", "做种到分享率", "达到后停止做种，-1 表示不限", "");
    let d = num(a, "seedDays", "最多做种", "两个条件先到先停，-1 表示不限", "天");
    col![
        head(&t, "连接 qBittorrent", "先在 qBittorrent 的“工具 → 选项 → Web UI”里勾选启用，再把那里的端口、用户名和密码填到这里。"), g,
        head(&t, "做种", "").trbl(10., 2., 0., 2.), group(&t, vec![r, d]),
    ].gap(10.)
}

fn names(v: &Value, path: &str) -> Vec<String> {
    v.l(path).iter().filter_map(|x| x.as_str().map(|s| s.into())).collect()
}

/// 可以上移、下移的清单；`del` 为 true 时还能删除。
fn ranked(t: &Theme, path: &'static str, list: &[String], label: fn(&str) -> String, del: bool) -> Vec<El> {
    let n = list.len();
    list.iter().enumerate().map(|(i, x)| {
        let set = |f: fn(&mut Vec<String>, usize)| {
            let list = list.to_vec();
            move |a: &mut App| {
                let mut l = list.clone();
                f(&mut l, i);
                a.save(path, json!(l));
            }
        };
        let up = tool(t, Icon::Above, "上移");
        let down = tool(t, Icon::Down, "下移");
        row![
            text((i + 1).to_string()).color(t.faint).mid().lines(1).w(18.),
            text(label(x)).lines(1).grow(),
            if i > 0 { up.on(set(|l, i| l.swap(i, i - 1))) } else { up.disabled(true) },
            if i + 1 < n { down.on(set(|l, i| l.swap(i, i + 1))) } else { down.disabled(true) },
            del.then(|| tool(t, Icon::Close, "从名单里去掉").on(set(|l, i| {
                l.remove(i);
            }))),
        ].gap(8.).pads(0., 14.).h(42.)
    }).collect()
}

/// 一个输入框加一个按钮。
fn adder(a: &mut App, key: &'static str, hint: &str, label: &str, go: fn(&mut App)) -> El {
    let t = a.ui.theme;
    let busy = a.is_busy(key);
    let ready = !a.val(key).trim().is_empty();
    let b = wait(btn(&t, label), busy, &t);
    let b = if busy { b } else { b.disabled(!ready).on(go) };
    row![input(&t, key).hint(hint).enter(go), b].gap(8.).pads(10., 14.)
}

fn add_ripper(a: &mut App) {
    let n = a.val("ripper").trim().to_string();
    if n.is_empty() {
        return;
    }
    let mut l = names(a.config.at("config"), "rippers");
    if !l.contains(&n) {
        l.push(n.clone());
    }
    let new: Vec<String> = names(a.config.at("config"), "rippersNew").into_iter().filter(|x| *x != n).collect();
    a.ui.edit("ripper").set("");
    a.save_all(vec![("rippers", json!(l)), ("rippersNew", json!(new))]);
}

fn add_site(a: &mut App) {
    let u = a.val("addsite").trim().to_string();
    if u.is_empty() {
        return;
    }
    a.blur();
    a.call("addsite", "/api/site/add", Some(json!({"URL": u})), |a, r| match r {
        Ok(v) => {
            a.ui.edit("addsite").set("");
            a.toast(&format!("已添加“{}”，读到 {} 条{}", v.s("name"), v.i("count"), if v.b("search") { "" } else { "。它不能按番名搜索，只看最新发布" }));
            a.load_config();
        }
        Err(e) => a.oops(&e),
    });
}

fn source(a: &mut App, c: &Value) -> El {
    let t = a.ui.theme;
    let cfg = c.at("config").clone();
    let order = ranked(&t, "order", &names(&cfg, "order"), |x| match x {
        "CR" => "CR（Crunchyroll）".into(),
        "B-Global" => "B-Global（哔哩哔哩国际版）".into(),
        "Baha" => "Baha（巴哈姆特动画疯）".into(),
        v => v.into(),
    }, false);
    let (have, new) = (names(&cfg, "rippers"), names(&cfg, "rippersNew"));
    let mut rippers = ranked(&t, "rippers", &have, |x| x.into(), true);
    for x in &new {
        let (h, n, x1, x2) = (have.clone(), new.clone(), x.clone(), x.clone());
        let n2 = new.clone();
        rippers.push(row![
            text("·").color(t.faint).mid().lines(1).w(18.),
            row![text(x).lines(1), tag("新发现", t.accent)].gap(8.).grow(),
            btn(&t, "排进名单").on(move |a| {
                let mut l = h.clone();
                l.push(x1.clone());
                a.save_all(vec![("rippers", json!(l)), ("rippersNew", json!(n.iter().filter(|v| **v != x1).collect::<Vec<_>>()))]);
            }),
            tool(&t, Icon::Close, "去掉").on(move |a| a.save("rippersNew", json!(n2.iter().filter(|v| **v != x2).collect::<Vec<_>>()))),
        ].gap(8.).pads(0., 14.).h(42.));
    }
    rippers.push(adder(a, "ripper", "组名", "添加", add_ripper));
    let good = many(a, "groups", "偏好的字幕组", "每行一个，越靠前加分越多", "");
    let bad = many(a, "block", "不要的组", "每行一个，这些组的资源一律不下", "");
    let wait = num(a, "waitHours", "主源晚到多久后改用备用源", "到时间主源还没更新，就先下别的来源", "小时");
    let up = toggle(a, c, "upgrade", "主源补上后自动换回", "只替换程序自己下载的备用文件");
    let poll = num(a, "pollMinutes", "多久读一遍", "快到更新时间时自动加快到 5 分钟", "分钟");
    let off = names(&cfg, "sitesOff");
    let mut sites: Vec<El> = vec![poll];
    for x in c.l("sites") {
        let (n, on) = (x.s("name").to_string(), x.b("on"));
        let sw = switch(a, &format!("site:{n}"), on);
        let (home, off, n1, n2) = (x.s("home").to_string(), off.clone(), n.clone(), n.clone());
        let go = tool(&t, Icon::Globe, "打开网站").on(move |_| os::open(&home));
        let del = x.b("custom").then(|| tool(&t, Icon::Trash, "删除这个站").on(move |a| {
            let n = n1.clone();
            ask(a, &format!("删除“{n}”？"), "以后不再读这个站，已下载的不受影响。", "删除", true, None, move |a, _| {
                a.act("/api/site/remove", json!({"Name": n}), "已删除");
                a.load_config();
            });
        }));
        let note = text(x.s("text")).px(12.5).color(if x.b("bad") { t.warn } else { t.soft }).lines(2);
        sites.push(row![col![row![text(&n).lines(1), x.b("custom").then(|| tag("自己添加", t.soft))].gap(8.), note].gap(1.).grow(), del, go, sw].gap(8.).pads(8., 14.).min_h(48.).over(t.hover.fade(0.5)).on(move |a| {
            let mut l: Vec<String> = off.iter().filter(|s| **s != n2).cloned().collect();
            if on {
                l.push(n2.clone());
            }
            a.save("sitesOff", json!(l));
        }));
    }
    sites.push(adder(a, "addsite", "网站首页或 RSS 地址，搜索地址里用 {q} 代替番名", "添加", add_site));
    sites.push(test(a, "sites", "现在全部读一遍", "/api/test/sites", |v| {
        let l = v.l("list");
        let bad: Vec<&str> = l.iter().filter(|x| x.b("bad")).map(|x| x.s("name")).collect();
        let n = l.iter().filter(|x| x.b("on")).count();
        Ok(if bad.is_empty() { format!("{n} 个站都正常") } else { format!("{} 个站正常，读不到：{}", n - bad.len(), bad.join("、")) })
    }));
    col![
        head(&t, "来源顺序", "从上往下选。同一级里再比字幕、画质、完整度和更新速度，条件一样时先发布的优先。选定后长期使用。"), group(&t, order),
        head(&t, "搬运组", "CR、B-Global、Baha 常有好几家同时发。同一个来源里按这里的顺序选，和字幕组分开排。新见到的组会自动加进来，没排过顺序的几家同级，由程序按字幕和画质挑。").trbl(10., 2., 0., 2.), group(&t, rippers),
        head(&t, "字幕组", "好几家都有时，先看画面有多精细（按文件大小和编码算，不选最小的），再看字幕和更新速度。").trbl(10., 2., 0., 2.), group(&t, vec![good, bad]),
        head(&t, "断更时", "").trbl(10., 2., 0., 2.), group(&t, vec![wait, up]),
        head(&t, "资源站", "像 RSS 订阅一样定时把每个站都读一遍。只要有一个站更新了，马上就能发现。").trbl(10., 2., 0., 2.), group(&t, sites),
    ].gap(10.)
}

/// 按当前样式画一帧示意图。
fn preview(a: &App, look: &Value) -> El {
    let _ = a;
    let (rx, ry) = (look.f("resX").max(1.) as f32, look.f("resY").max(1.) as f32);
    let (size, out, sh, mv) = (look.f("size") as f32, look.f("outline") as f32, look.f("shadow") as f32, look.f("marginV") as f32);
    let e = draw(move |c, r, al| {
        let sea = r.y + r.h * 0.62;
        c.fill(r, 10., rgb(0x24384a).a(al));
        c.push_clip(rect(r.x, r.y, r.w, sea - r.y));
        c.gradient(r, 10., rgb(0x6d8fb5).a(al), rgb(0x2e3f58).a(al));
        c.pop_clip();
        c.push_clip(r);
        c.fill(rect(r.x + r.w * 0.72, r.y + r.h * 0.18, r.h * 0.2, r.h * 0.2), r.h * 0.1, rgb(0xffe9c4).a(0.9 * al));
        let k = r.h / ry;
        let f = Font { size: (size * k / 1.45).max(4.), lh: (size * k).max(5.), semi: true };
        let s = "这次我一定要把钱赢回来";
        let w = c.extent(&f, s, f32::INFINITY).w;
        let (x, y) = (r.x + (r.w - w) / 2., r.bottom() - mv * k - f.lh);
        let o = out * k;
        if sh > 0. {
            c.text(&f, s, f32::INFINITY, x + sh * k, y + sh * k, rgb(0).a(0.8 * al));
        }
        for i in 0..16 {
            let (p, q) = (i as f32 * std::f32::consts::TAU / 16.).sin_cos();
            c.text(&f, s, f32::INFINITY, x + p * o, y + q * o, rgb(0).a(al));
        }
        c.text(&f, s, f32::INFINITY, x, y, rgb(0xffffff).a(al));
        c.pop_clip();
    });
    e.h(340. * (ry / rx).min(1.)).w(340.).r(10.)
}

fn sub(a: &mut App, c: &Value) -> El {
    let t = a.ui.theme;
    let look = c.at("config.subtitle.look").clone();
    let on = toggle(a, c, "subtitle.enabled", "自动处理字幕", "找到简体中文字幕，套用下面的样式，改成和视频相同的文件名");
    let font = string(a, "subtitle.look.font", "字体", "播放视频的电脑上要装有这个字体", "");
    let has_font = !c.s("font").is_empty();
    let get = has_font.then(|| line(&t, "AtlanYuey 圆体", "保存后右键它，选“为所有用户安装”", btn(&t, "保存字体文件…").on(|a| a.send("font", "/api/font", None, |a, r| match r {
        Ok(b) => if let Some(p) = os::save_font(b) {
            a.toast(&format!("已保存到 {}", p.display()));
        },
        Err(e) => a.oops(&e),
    }))));
    let s1 = num(a, "subtitle.look.size", "字号", "", "");
    let s2 = num(a, "subtitle.look.outline", "描边", "", "");
    let s3 = num(a, "subtitle.look.shadow", "阴影", "", "");
    let s4 = num(a, "subtitle.look.marginH", "左右边距", "", "");
    let s5 = num(a, "subtitle.look.marginV", "上下边距", "", "");
    let (fx, fy) = (field_of(a, "num:subtitle.look.resX", 84.), field_of(a, "num:subtitle.look.resY", 84.));
    let res = line(&t, "画布", "上面的数值都以这个画布为准", row![fx, text("×").color(t.soft), fy].gap(8.));
    let suffix = string(a, "subtitle.suffix", "文件名后缀", "留空时与视频完全同名，也可以填 .zh-CN", "留空");
    let def = c.at("defaultLook").clone();
    let same = look == def;
    let busy = a.is_busy("restyle");
    let apply = wait(btn(&t, "套用到已有字幕"), busy, &t);
    let apply = if busy { apply } else { apply.on(|a| {
        a.blur();
        a.call("restyle", "/api/restyle", Some(json!({})), |a, r| match r {
            Ok(v) => a.toast(&format!("已更新 {} 个字幕文件", v.i("count"))),
            Err(e) => a.oops(&e),
        })
    }) };
    let reset = btn(&t, "恢复脚本里的数值").disabled(same);
    let reset = if same { reset } else { reset.on(move |a| a.save("subtitle.look", def.clone())) };
    let ch = many(a, "subtitle.channels", "字幕频道", "Telegram 频道名或链接，每行一个", "");
    let pv = preview(a, &look);
    col![
        head(&t, "字幕", ""), group(&t, vec![on]),
        row![pv.own(At::Start), col![dim(&t, "示意效果。对白会改成你的样式；画面上的招牌、标题等保持原样，只按比例缩放。"), row![apply, reset].gap(8.).wrap()].gap(12.).grow().own(At::Start)].gap(16.).trbl(6., 0., 6., 0.),
        group(&t, vec![font].into_iter().chain(get).chain([s1, s2, s3, s4, s5, res]).collect()),
        group(&t, vec![suffix, ch]),
    ].gap(10.)
}

fn tg(a: &mut App, c: &Value) -> El {
    let t = a.ui.theme;
    let s = a.state.at("tg").clone();
    let err = s.s("error").to_string();
    let post = |p: &'static str| move |a: &mut App| a.act(p, json!({}), "");
    let login = match s.s("state") {
        "ready" => row![icon(Icon::Check, 18., t.good), text(format!("已登录：{}", if s.s("user").is_empty() { "你的账号" } else { s.s("user") })).grow(), btn(&t, "退出登录").on(|a| ask(a, "退出 Telegram？", "退出后不再自动下载频道里的字幕。", "退出", true, None, |a, _| a.act("/api/tg/logout", json!({}), "已退出")))].gap(10.).pads(12., 14.),
        "qr" => {
            // 二维码约 30 秒换一次，跟着刷新。
            let k = format!("qr:{}", date::now() / 4);
            let old = format!("qr:{}", date::now() / 4 - 1);
            let k = if a.ui.images.contains_key(&k) || !a.ui.images.contains_key(&old) { k } else {
                a.ui.wants.push(k);
                old
            };
            row![stack![spin(22., t.soft), img(k, Fit::Contain).full()].size(190., 190.).r(10.).bg(rgb(0xffffff)).line(t.line), col![text("用手机扫码登录").semi(), text("打开手机 Telegram → 设置 → 设备 → 扫描二维码").color(t.soft), dim(&t, "二维码会自动刷新")].gap(5.).grow()].gap(18.).pad(14.)
        }
        "password" => col![text("这个账号开了两步验证，请输入密码"), (!err.is_empty()).then(|| text(&err).color(t.bad)), row![field("tgpw").pass().pads(5., 10.).r(4.).bg(t.field).line(t.line).grow().enter(tg_pw), main_btn(&t, "确定").on(tg_pw)].gap(8.)].gap(8.).pad(14.),
        "login" => col![(!err.is_empty()).then(|| text(&err).color(t.bad)), row![main_btn(&t, "显示登录二维码").on(post("/api/tg/login"))]].gap(8.).pad(14.),
        "connecting" => row![spin(17., t.soft), text("正在连接 Telegram…").color(t.soft)].gap(9.).pad(14.),
        "error" => col![text(&err).color(t.bad), dim(&t, "会自动重试。国内网络要先在“网络”里设置代理。")].gap(4.).pad(14.),
        _ => row![dim(&t, "填好上面两项后，这里会出现登录按钮")].pad(14.),
    };
    let id = field_of(a, "num:tg.apiId", 300.);
    let hash = secret(a, c, "tg.apiHash", "tgHash", "api_hash", "");
    col![
        head(&t, "Telegram", "用你自己的账号，从字幕频道下载简体中文字幕。"),
        group(&t, vec![
            row![col![text("获取 api_id 和 api_hash"), dim(&t, "登录后点 API development tools，随便填个应用名创建，就能看到这两项")].grow(), btn(&t, "打开 my.telegram.org").on(|_| os::open("https://my.telegram.org/apps"))].gap(14.).pads(10., 14.),
            line(&t, "api_id", "", id), hash,
        ]),
        group(&t, vec![login]),
    ].gap(12.)
}

fn tg_pw(a: &mut App) {
    let p = a.val("tgpw").to_string();
    a.ui.edit("tgpw").set("");
    a.act("/api/tg/password", json!({"Password": p}), "");
}

pub fn new_code(a: &mut App) {
    a.call("code", "/api/pair/new", Some(json!({})), |a, r| match r {
        Ok(v) => a.code = Some((v.s("code").into(), date::parse(v.s("until")).unwrap_or(0))),
        Err(e) => a.oops(&e),
    });
}

/// 大号的配对码。
pub fn code_card(a: &mut App) -> El {
    let t = a.ui.theme;
    let left = a.code.as_ref().map_or(0, |c| c.1 - date::now());
    if left <= 0 {
        a.code = None;
        let busy = a.is_busy("code");
        let b = wait(main_btn(&t, "显示配对码"), busy, &t);
        return row![col![text("让另一台电脑连接到这里"), dim(&t, "在那台电脑上安装 AY-Anime，选“连接端”，它会自动找到这台主端，再输入配对码")].grow(), if busy { b } else { b.on(new_code) }].gap(14.).pads(12., 14.);
    }
    let s = a.code.as_ref().unwrap().0.clone();
    let digits: Vec<El> = s.chars().enumerate().map(|(i, c)| row![text(c.to_string()).px(26.).semi().mid().lines(1)].size(42., 54.).r(6.).bg(t.fill).middle().tip(if i == 0 { "" } else { "" })).collect();
    col![
        row![digits].gap(7.).own(At::Center),
        text(format!("在另一台电脑上选“连接端”，点这台主端，输入这 6 位数字。{} 分钟内有效，只能用一次。", left / 60 + 1)).px(13.).color(t.soft).mid(),
    ].gap(12.).pads(18., 14.)
}

fn device(a: &mut App, c: &Value) -> El {
    let t = a.ui.theme;
    let host = a.is_host();
    let me = if host {
        col![head(&t, "这台电脑是主端", "找资源、下载、配字幕都在这里进行，关掉窗口也会继续。"), group(&t, vec![code_card(a), row![dim(&t, "想让别的电脑当主端？").grow(), btn(&t, "更改用途…").on(super::guide::again)].gap(10.).pads(9., 14.)])].gap(10.)
    } else {
        let s = format!("{}（{}）", a.host_name(), a.prefs.addr);
        col![head(&t, "这台电脑是连接端", "只显示和操作主端，不在本机下载。"), group(&t, vec![line(&t, "已连接的主端", &s, btn(&t, "换一台主端…").on(super::guide::again))])].gap(10.)
    };
    let dev = a.devices.clone();
    let mut rows = vec![];
    for d in dev.as_array().into_iter().flatten() {
        let (id, name, me) = (d.s("id").to_string(), d.s("name").to_string(), d.b("me"));
        let n2 = name.clone();
        rows.push(row![icon(Icon::Laptop, 20., t.soft), col![row![text(name).lines(1), me.then(|| tag("这台", t.accent))].gap(7.), dim(&t, format!("{}，上次使用 {}", d.s("ip"), date::when(d.s("last")))).lines(1)].grow(), (!me).then(|| btn(&t, "移除").on(move |a| {
            let id = id.clone();
            ask(a, &format!("移除“{n2}”？"), "它会马上断开，要再用得重新配对。", "移除", true, None, move |a, _| {
                a.act("/api/devices/remove", json!({"ID": id}), "已移除");
                a.busy.remove("devices");
                a.load_devices();
            });
        }))].gap(12.).pads(9., 14.));
    }
    let list = if rows.is_empty() { None } else { Some(col![head(&t, "已配对的电脑", "").trbl(10., 2., 0., 2.), group(&t, rows)].gap(10.)) };
    let lan = toggle(a, c, "lan", "允许局域网里的设备连接", "关掉后只有主端自己能用");
    let port = num(a, "port", "端口", "一般不用改。连接端会自动找到新端口", "");
    let web = toggle(a, c, "web", "允许用浏览器打开", "手机或没装 AY-Anime 的电脑，用浏览器也能看进度、发图。其他设备要输入密码");
    let mut more = vec![lan, port, web];
    if c.at("config").b("web") {
        let urls: Vec<El> = c.l("lan").iter().filter_map(|u| u.as_str()).map(|u| {
            let s = u.to_string();
            row![text(u).px(13.).lines(1).grow(), tool(&t, Icon::Copy, "复制").on(move |a| {
                os::set_clip(&s);
                a.toast("已复制");
            })]
        }).collect();
        if !urls.is_empty() {
            more.push(col![text("浏览器地址"), urls].pads(9., 14.));
        }
        let has = c.at("has").b("password");
        let host = c.b("atHost");
        let old = (has && !host).then(|| field("oldpw").pass().hint("现在的密码").pads(5., 10.).r(4.).bg(t.field).line(t.line).w(140.));
        let new = field("newpw").pass().hint("至少 6 位").pads(5., 10.).r(4.).bg(t.field).line(t.line).w(140.).enter(set_pw);
        more.push(line(&t, if has { "更改访问密码" } else { "设置访问密码" }, if has { "改了以后，浏览器要重新登录" } else { "设好后其他设备才能打开" }, row![old, new, btn(&t, "保存").on(set_pw)].gap(8.)));
    }
    col![me, list, head(&t, "访问", "").trbl(10., 2., 0., 2.), group(&t, more), dim(&t, "只在家里的网络使用，不要把端口映射到公网。").trbl(0., 0., 0., 4.)].gap(10.)
}

fn set_pw(a: &mut App) {
    let (o, n) = (a.val("oldpw").to_string(), a.val("newpw").to_string());
    a.call("pw", "/api/password", Some(json!({"Old": o, "New": n})), |a, r| match r {
        Ok(_) => {
            a.ui.edit("oldpw").set("");
            a.ui.edit("newpw").set("");
            a.toast("密码已保存");
            a.load_config();
        }
        Err(e) => a.oops(&e),
    });
}

pub fn proxy_group(a: &mut App, c: &Value) -> El {
    let t = a.ui.theme;
    let mode = c.at("config.proxy").s("mode").to_string();
    let opts = [("system", "跟随系统"), ("none", "不使用"), ("custom", "指定地址")];
    let now = opts.iter().position(|o| o.0 == mode).unwrap_or(0);
    let seg = tabs(a, "proxy", &opts.map(|o| o.1.to_string()), now, move |a, i| a.save("proxy.mode", json!(opts[i].0)));
    let p = c.s("proxyNow");
    let note = if p.is_empty() { "现在没有使用代理".to_string() } else { format!("现在使用 {p}") };
    let url = (mode == "custom").then(|| string(a, "proxy.url", "代理地址", "支持 http 和 socks5", "http://127.0.0.1:7890"));
    group(&t, vec![line(&t, "代理", &note, seg)].into_iter().chain(url).collect())
}

fn net(a: &mut App, c: &Value) -> El {
    let t = a.ui.theme;
    let g = proxy_group(a, c);
    col![head(&t, "网络", "主端访问资源站、Telegram 和 AI 时用的代理。"), g].gap(10.)
}

fn note(a: &mut App, c: &Value) -> El {
    let t = a.ui.theme;
    let x = toggle(a, c, "notify.telegram", "发到 Telegram 收藏夹", "新的一集可以看了、换了来源或出错时通知");
    let w = string(a, "notify.webhook", "Webhook", "把通知发到这个地址，内容为 JSON", "https://…");
    col![head(&t, "通知", ""), group(&t, vec![x, w])].gap(10.)
}

fn about(a: &mut App, _c: &Value) -> El {
    let t: Theme = a.ui.theme;
    let v = a.state.s("version").to_string();
    let same = v.is_empty() || v == env!("CARGO_PKG_VERSION");
    let warn = (!same).then(|| tip(&t, Icon::Alert, t.warn, &format!("主端是 {v} 版，这台电脑是 {} 版。建议都装成同一个版本。", env!("CARGO_PKG_VERSION"))));
    col![
        col![logo(84.).own(At::Center), text(NAME).px(22.).semi().mid(), text(format!("版本 {}", env!("CARGO_PKG_VERSION"))).color(t.soft).mid()].gap(6.).pads(18., 0.),
        warn,
        group(&t, vec![
            row![text("项目主页").grow(), link(&t, "github.com/AtlanYuey/AY-Anime", |_| os::open("https://github.com/AtlanYuey/AY-Anime"))].pads(12., 14.),
            row![text("字体").grow(), link(&t, "AtlanYuey Sans（SIL OFL 1.1）", |_| os::open("https://github.com/AtlanYuey/AY-Fonts"))].pads(12., 14.),
            row![text("番剧资料").grow(), link(&t, "Bangumi 番组计划", |_| os::open("https://bgm.tv"))].pads(12., 14.),
            row![text("开源组件").grow(), link(&t, "查看许可", |_| if let Ok(p) = std::env::current_exe() { os::open(&p.with_file_name("licenses.txt").to_string_lossy()) })].pads(12., 14.),
        ])
    ].gap(12.)
}
