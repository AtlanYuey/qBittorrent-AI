//! 追番列表和单部详情。
use super::*;
use crate::date;
use serde_json::{Value, json};

pub fn ep_text(e: &Value) -> String {
    match e.s("state") {
        "future" => {
            let d = date::day(e.s("air"));
            if d.is_empty() { "还没播出".into() } else { format!("{d}播出") }
        }
        "downloading" => format!("下载中 {:.0}%", (e.at("live").f("progress") * 100.).floor()),
        "done" if lacks_sub(e) => "已下好，还缺字幕".into(),
        "done" => "可以看了".into(),
        "removed" => "已在 qBittorrent 里删除".into(),
        _ if !e.s("note").is_empty() => e.s("note").into(),
        _ => "还没有资源".into(),
    }
}
pub fn lacks_sub(e: &Value) -> bool {
    ["", "waiting", "failed"].contains(&e.at("sub").s("state"))
}

/// 一集一个小格，颜色表示状态。
fn cell(t: &Theme, e: &Value, size: f32) -> El {
    let st = e.s("state");
    let (bg, fg) = match st {
        // 看过的只留一圈边。
        _ if seen::landed(e) && e.b("seen") => (t.tint.a(0.), t.soft),
        "done" if lacks_sub(e) => (t.warn.a(0.2), t.warn),
        "done" => (t.accent.a(if t.dark { 0.85 } else { 0.9 }), t.on_accent),
        "downloading" => (t.accent.a(0.16), t.accent),
        "error" => (t.bad.a(0.16), t.bad),
        "future" => (t.fill.fade(0.5), t.faint),
        "removed" => (t.fill.fade(0.5), t.faint),
        _ => (t.fill, t.soft),
    };
    let k = if st == "downloading" { e.at("live").f("progress") as f32 } else { 0. };
    let ac = t.accent;
    let fill = (k > 0.).then(|| draw(move |c, r, al| c.fill(rect(r.x, r.y + r.h * (1. - k), r.w, r.h * k), 0., ac.a(0.35 * al))).full());
    stack![fill, text(e.s("label")).px(size * 0.44).semi().color(fg).lines(1)].size(size, size).r(size * 0.25).bg(bg).line(if seen::landed(e) && e.b("seen") { t.faint.a(0.5) } else { t.tint.a(0.) }).clip()
}
use crate::theme::Theme;

fn src(s: &Value) -> String {
    let (a, b) = (s.s("source"), s.s("group"));
    if a.is_empty() || a == b { b.into() } else if b.is_empty() { a.into() } else { format!("{a} · {b}") }
}

/// 一句话说明这部番现在怎样。
fn status(s: &Value) -> String {
    let eps = s.l("eps");
    let down: Vec<&Value> = eps.iter().filter(|e| e.s("state") == "downloading").collect();
    let speed: f64 = down.iter().map(|e| e.at("live").f("speed")).sum();
    if s.b("paused") {
        return "已暂停".into();
    }
    if !down.is_empty() {
        return format!("正在下载 {} 集{}", down.len(), if speed > 0. { format!("，{}/s", date::size(speed)) } else { String::new() });
    }
    if s.b("finished") {
        return "已追完".into();
    }
    if !s.s("note").is_empty() {
        return s.s("note").into();
    }
    if let Some(e) = eps.iter().find(|e| e.s("state") == "future") {
        return format!("第 {} 集 {}", e.s("label"), ep_text(e));
    }
    if s.l("eps").is_empty() { "正在读取剧集信息".into() } else { "等待更新".into() }
}

pub fn list(a: &mut App) -> El {
    let t = a.ui.theme;
    let s = a.state.clone();
    let shows = s.l("shows");
    let check = icon_btn(&t, Icon::Refresh, "检查更新").on(|a| a.act("/api/show/check", json!({}), "正在检查所有番的更新"));
    let add = icon_btn(&t, Icon::Plus, "添加番剧").on(|a| a.go(Page::Chat));
    if shows.is_empty() {
        let e = col![empty(&t, Icon::Shows, "还没有在追的番", "说出番名，或者发一张图，就会自动找资源"), row![main_btn(&t, "添加番剧").on(|a| a.go(Page::Chat))].middle()];
        return col![bar(a, "我的追番", vec![]), col![e].grow_h().just_mid()];
    }
    let w = a.ui.size.0 - 225. - 48.;
    let n = ((w + 14.) / 374.).floor().max(1.);
    let cw = ((w - (n - 1.) * 14.) / n).floor();
    let cards: Vec<El> = shows.iter().map(|x| {
        let id = x.s("id").to_string();
        let i2 = id.clone();
        let eps = x.l("eps");
        let skip = eps.iter().position(|e| e.s("state") != "done").unwrap_or(eps.len().saturating_sub(1)).saturating_sub(6).min(eps.len().saturating_sub(24));
        let cells: Vec<El> = eps.iter().skip(skip).take(24).map(|e| cell(&t, e, 23.).tip(&format!("第 {} 集：{}", e.s("label"), ep_text(e)))).collect();
        // 放不下时标出前后各省略了几集。
        let left = eps.len() - skip - cells.len();
        let hid = |n: usize| (n > 0).then(|| row![text(format!("+{n}")).px(11.).color(t.faint).lines(1)].middle().h(23.).pads(0., 2.));
        let source = x.at("source");
        let done = eps.iter().filter(|e| e.s("state") == "done").count();
        let total = if x.i("total") > 0 { x.i("total") as usize } else { eps.len() };
        row![
            cover(&t, x.s("image"), 84., 120., 8.),
            col![
                row![text(x.s("name")).px(15.).semi().lines(1).grow(), text(format!("{done}/{total}")).px(12.5).color(t.soft).lines(1)].gap(8.),
                row![(!source.is_null()).then(|| tag(&src(source), t.accent)), text(status(x)).px(12.5).color(t.soft).lines(1).grow()].gap(8.),
                row![hid(skip), cells, hid(left)].gap(4.).wrap().trbl(6., 0., 0., 0.),
            ].gap(4.).grow().own(At::Start)
        ].gap(14.).pad(12.).r(8.).bg(t.card).line(t.line).over(t.hover).w(cw).min_h(144.).alpha(if x.b("paused") || x.b("finished") { 0.7 } else { 1. }).on(move |a| a.open_show(&id)).alt(move |a| {
            let l = seen::show_menu(a, &i2);
            a.popup(l);
        })
    }).collect();
    col![bar(a, "我的追番", vec![add, check]), col![row![cards].gap(14.).wrap()].scroll("shows").grow_h().trbl(4., 24., 24., 24.)]
}

impl El {
    pub fn just_mid(mut self) -> El {
        self.just = At::Center;
        self
    }
}

pub fn detail(a: &mut App) -> El {
    let t = a.ui.theme;
    let s = a.show.clone();
    let back = tool(&t, Icon::Left, "返回").on(|a| a.go(Page::Shows));
    if s.is_null() {
        return col![row![back].h(BAR).pads(0., 16.).grab(), row![spin(24., t.soft)].grow_h().middle()];
    }
    let id = s.s("id").to_string();
    let paused = s.b("paused");
    let source = s.at("source");
    let (i1, i2, i3, name) = (id.clone(), id.clone(), id.clone(), s.s("name").to_string());
    let next = date::when(s.s("nextCheck"));
    let last = date::when(s.s("lastCheck"));
    let mut when = if last.is_empty() { "还没有检查过".to_string() } else { format!("上次检查 {last}") };
    if !next.is_empty() && !paused {
        when += &format!("，下次 {next}");
    }
    let hero = row![
        cover(&t, s.s("image"), 122., 174., 10.),
        col![
            text(s.s("name")).px(23.).semi().lines(2),
            text(s.s("origin")).color(t.soft).lines(1),
            row![
                if source.is_null() { tag("还没有锁定来源", t.warn) } else { tag(&src(source), t.accent) },
                (!source.is_null()).then(|| dim(&t, format!("{}{}", source.s("sub"), if s.b("pinned") { "，由你指定" } else { "，自动选择" })).lines(1)),
            ].gap(8.).trbl(4., 0., 0., 0.),
            (!s.s("note").is_empty()).then(|| text(s.s("note")).px(12.5).color(t.warn).lines(2)),
            row![icon(Icon::Folder, 14., t.faint), dim(&t, s.s("dir")).lines(1).grow()].gap(6.).trbl(2., 0., 0., 0.),
            row![
                main_btn(&t, "检查更新").on(move |a| a.act("/api/show/check", json!({"ID": i1}), "正在检查更新")),
                icon_btn(&t, if paused { Icon::Play } else { Icon::Pause }, if paused { "继续追" } else { "暂停" }).on(move |a| a.act(if paused { "/api/show/resume" } else { "/api/show/pause" }, json!({"ID": i2}), if paused { "已继续" } else { "已暂停" })),
                // 不追了收在菜单里，点了还要再确认，免得误点。
                more_btn(&t).on(move |a| {
                    let (id, name) = (i3.clone(), name.clone());
                    let mut l = seen::menu(&a.show);
                    l.push(item("不追了…", move |a| {
                        let id = id.clone();
                        ask(a, &format!("不再追《{name}》？"), "以后的集不会再下载。", "不追了", true, Some("同时删除已下载的视频和字幕"), move |a, files| {
                            a.act("/api/show/remove", json!({"ID": id, "Files": files}), "已停止追这部番");
                            a.go(Page::Shows);
                        });
                    }).icon(Icon::Trash).bad());
                    a.popup(l);
                }),
                dim(&t, when).lines(1).grow()
            ].gap(8.).trbl(10., 0., 0., 0.),
        ].gap(3.).grow().own(At::Start)
    ].gap(20.);
    let subs = s.l("subs").len();
    let tracks = s.l("tracks").len();
    let seg = tabs(a, "tab", &["剧集".into(), if subs > 0 { format!("字幕来源 {subs}") } else { "字幕来源".into() }, if tracks > 0 { format!("视频来源 {tracks}") } else { "视频来源".into() }], a.tab, |a, i| a.tab = i);
    let body = match a.tab {
        1 => subs::view(a, &s),
        2 => tracks_view(a, &s),
        _ => episodes(a, &s),
    };
    col![row![back].h(BAR).pads(0., 16.).grab(), col![col![hero, seg, body].gap(16.).max_w(900.).own(At::Center).grow()].scroll("show").grow_h().trbl(0., 24., 28., 24.)]
}

fn episodes(a: &mut App, s: &Value) -> El {
    let t = a.ui.theme;
    let id = s.s("id").to_string();
    let mut rows = vec![];
    for e in s.l("eps") {
        let st = e.s("state");
        let live = e.at("live");
        let mut tags = vec![];
        if e.b("batch") {
            tags.push(tag("合集", t.soft));
        } else if e.b("fallback") {
            tags.push(tag("备用源", t.warn));
        }
        let name = if e.s("name").is_empty() { format!("第 {} 集", e.s("label")) } else { e.s("name").to_string() };
        let mut info = match st {
            "downloading" if !live.is_null() => format!("{:.0}%，{}/s，共 {}，{} 人做种", (live.f("progress") * 100.).floor(), date::size(live.f("speed")), date::size(live.f("size")), live.i("seeds")),
            "downloading" => "等待 qBittorrent".into(),
            "done" if !live.is_null() => format!("可以看了，做种中，分享率 {:.2}", live.f("ratio")),
            _ => ep_text(e),
        };
        let c = match st {
            "error" => t.bad,
            "done" if lacks_sub(e) => t.warn,
            _ => t.soft,
        };
        let bar = (st == "downloading").then(|| meter(&t, live.f("progress") as f32).trbl(3., 0., 3., 0.));
        let file = (!e.s("file").is_empty()).then(|| text(e.s("file")).px(12.).color(t.faint).lines(1));
        let title = (st == "downloading" && !e.s("title").is_empty()).then(|| text(e.s("title")).px(12.).color(t.faint).lines(1));
        let warn = (st == "done" && !e.s("note").is_empty()).then(|| text(e.s("note")).px(12.5).color(t.warn).lines(2));
        let sub = (st == "done").then(|| sub_info(&t, s, e));
        let act = (!["future", "waiting"].contains(&st)).then(|| {
            let (id, e) = (id.clone(), e.clone());
            tool(&t, Icon::More, "更多操作").on(move |a| {
                let l = ep_menu(&id, &e);
                a.popup_right(l);
            })
        });
        let (i2, e2) = (id.clone(), e.clone());
        let old = seen::landed(e) && e.b("seen");
        if old {
            match st {
                "done" if !lacks_sub(e) => info = info.replacen("可以看了", "看过了", 1),
                _ => tags.push(tag("看过了", t.soft)),
            }
        }
        let mut r = row![
            cell(&t, e, 36.),
            col![row![text(name).lines(1), tags].gap(7.), text(info).px(12.5).color(c).lines(2), bar, title, file, warn].gap(1.).grow(),
            sub,
            row![act].w(28.)
        ].gap(13.).pads(9., 14.).min_h(56.).alpha(if st == "future" || old { 0.62 } else { 1. });
        if !["future", "waiting"].contains(&st) {
            r = r.alt(move |a| {
                let l = ep_menu(&i2, &e2);
                a.popup(l);
            });
        }
        rows.push(r);
    }
    if rows.is_empty() {
        return empty(&t, Icon::Shows, "还没有剧集信息", "资料库里有了以后会自动出现");
    }
    group(&t, rows)
}

fn sub_info(t: &Theme, s: &Value, e: &Value) -> El {
    let x = e.at("sub");
    let (c, m) = match x.s("state") {
        "hard" => (t.text, "画面自带字幕".to_string()),
        "embedded" => (t.text, "视频内封字幕".into()),
        "manual" => (t.text, "你上传的字幕".into()),
        "telegram" => (t.text, subs::name(s, x.s("key"))),
        "waiting" => (t.warn, "正在找字幕".into()),
        "failed" => (t.warn, "没找到字幕".into()),
        "off" => (t.faint, "不处理字幕".into()),
        _ => (t.faint, "正在处理字幕".into()),
    };
    let mut d = x.s("detail").to_string();
    if x.f("manual") != 0. {
        d += &format!("，手动平移 {:+.1} 秒", x.f("manual") / 1000.);
    }
    if x.s("state") == "waiting" {
        let w = date::when(x.s("next"));
        if !w.is_empty() {
            d += &format!("，{w}再试");
        }
    }
    let temp = (!x.s("temp").is_empty()).then(|| text(format!("临时顶上：{}", x.s("temp"))).px(12.).color(t.warn).lines(2));
    col![row![icon(Icon::Caption, 15., c), text(m).px(13.).color(c).lines(1).grow()].gap(6.), (!d.is_empty()).then(|| dim(t, d).px(12.).lines(2)), temp].gap(1.).w(236.)
}

fn ep_menu(id: &str, e: &Value) -> Vec<Item> {
    let n = e.f("n");
    let label = e.s("label").to_string();
    let post = |path: &'static str, more: Value, ok: &'static str| {
        let id = id.to_string();
        move |a: &mut App| {
            let mut b = json!({"ID": id, "N": n});
            for (k, v) in more.as_object().into_iter().flatten() {
                b[k] = v.clone();
            }
            a.act(path, b, ok);
        }
    };
    let mut l: Vec<Item> = seen::one(id, e).into_iter().collect();
    if e.s("state") == "done" {
        let i2 = id.to_string();
        l.push(item("选字幕来源…", move |a| subs::pick_one(a, &i2, n)).icon(Icon::Caption));
        l.push(item("这份不好，自动换一个", post("/api/ep/othersub", json!({}), "正在找其他字幕")).icon(Icon::Swap));
        let i3 = id.to_string();
        l.push(item("用自己的字幕文件…", move |a| {
            let Some(p) = os::pick_sub() else { return };
            match std::fs::read(&p) {
                Ok(b) => a.act("/api/ep/upload", json!({"ID": i3, "N": n, "Name": p.file_name().map(|x| x.to_string_lossy().to_string()), "Data": crate::http::base64(&b)}), "字幕已更换"),
                Err(_) => a.oops("这个文件打不开"),
            }
        }).icon(Icon::Upload));
        if !e.at("sub").s("file").is_empty() {
            let i4 = id.to_string();
            l.push(item("调整字幕时间…", move |a| shift(a, &i4, n)).icon(Icon::Clock));
        }
    }
    let other = post("/api/ep/other", json!({}), "正在换种子");
    let l2 = label.clone();
    l.push(item("换一个种子…", move |a| {
        let f = other.clone();
        ask(a, "换一个种子？", &format!("会删除第 {l2} 集现在的文件，改用其他种子重新下载。"), "换种子", false, None, move |a, _| f(a));
    }).icon(Icon::Download));
    let redo = post("/api/ep/redo", json!({}), "正在重新下载");
    l.push(item("重新下载…", move |a| {
        let f = redo.clone();
        ask(a, "重新下载？", &format!("会删除第 {label} 集现在的文件，再下载一次。"), "重新下载", false, None, move |a, _| f(a));
    }).icon(Icon::Refresh));
    l
}

fn shift(a: &mut App, id: &str, n: f64) {
    let id = id.to_string();
    a.ui.edit("shift").set("0");
    a.sheet("shift", 380., move |a| {
        let t = a.ui.theme;
        let step = |d: f64, s: &str| btn(&t, s).on(move |a| {
            let v = a.val("shift").trim().parse::<f64>().unwrap_or(0.) + d;
            a.ui.edit("shift").set(&format!("{:.1}", v).replace("-0.0", "0.0"));
        });
        let id = id.clone();
        panel("调整字幕时间", col![
            text("字幕出现得太早，就往后推；出现得太晚，就往前拉。").color(t.soft),
            row![step(-0.5, "−0.5"), step(-0.1, "−0.1"), input(&t, "shift"), text("秒"), step(0.1, "+0.1"), step(0.5, "+0.5")].gap(7.),
        ].gap(12.), vec![btn(&t, "取消").on(|a| a.close()), main_btn(&t, "调整").on(move |a| match a.val("shift").trim().parse::<f64>() {
            Ok(v) => {
                a.close();
                a.act("/api/ep/shift", json!({"ID": id, "N": n, "Ms": (v * 1000.).round() as i64}), "字幕时间已调整");
            }
            Err(_) => a.oops("请填写数字，例如 1.5"),
        })])
    });
}

fn tracks_view(a: &mut App, s: &Value) -> El {
    let t = a.ui.theme;
    let id = s.s("id").to_string();
    let now = s.at("source").s("key");
    let i1 = id.clone();
    let auto = !s.b("pinned");
    let mut rows = vec![row![icon(Icon::Spark, 18., t.accent), col![text("自动选择"), dim(&t, "按“设置 → 来源”里的顺序选，选定后长期使用，断更时自动换备用源")].grow(), if auto { tag("正在用", t.accent) } else { btn(&t, "恢复自动").on(move |a| a.act("/api/show/switch", json!({"ID": i1, "Key": ""}), "已恢复自动选择")) }].gap(12.).pads(10., 14.)];
    for (i, x) in s.l("tracks").iter().take(20).enumerate() {
        let key = x.s("key").to_string();
        let on = key == now;
        let mut l = vec![];
        for v in [x.s("sub").to_string(), if x.i("resolution") > 0 { format!("{}p", x.i("resolution")) } else { String::new() }, x.s("codec").into()] {
            if !v.is_empty() {
                l.push(v);
            }
        }
        let why: Vec<&str> = x.l("reasons").iter().filter_map(|r| r.as_str()).collect();
        let (id, n, name) = (id.clone(), src(x), s.s("name").to_string());
        rows.push(row![
            text((i + 1).to_string()).color(t.faint).mid().lines(1).w(18.),
            col![row![text(src(x)).semi().lines(1), text(l.join(" · ")).px(12.5).color(t.soft).lines(1)].gap(8.), dim(&t, why.join("，")).lines(2)].grow(),
            if on { tag("正在用", t.accent) } else {
                btn(&t, "改用").on(move |a| {
                    let (id, key) = (id.clone(), key.clone());
                    ask(a, "改用这个来源？", &format!("以后《{name}》都从“{n}”下载，已下载的集不变。"), "改用", false, None, move |a, _| a.act("/api/show/switch", json!({"ID": id, "Key": key}), "来源已更改"));
                })
            }
        ].gap(12.).pads(9., 14.));
    }
    if rows.len() == 1 {
        rows.push(row![dim(&t, "还没有找到资源，会持续检查")].pads(12., 14.));
    }
    group(&t, rows)
}
