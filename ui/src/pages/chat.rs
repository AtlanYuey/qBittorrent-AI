//! 对话：文字、图片、番剧清单。
use super::*;
use serde_json::{Value, json};
use std::rc::Rc;

const WIDE: f32 = 760.;

pub fn view(a: &mut App) -> El {
    let t = a.ui.theme;
    let mut tools = vec![tool(&t, Icon::Text, "给其他 AI 用的范本").on(template)];
    if !a.chat.is_empty() {
        tools.push(tool(&t, Icon::Trash, "清空对话").on(|a| ask(a, "清空对话？", "聊天记录和发过的图片会被删除，在追的番不受影响。", "清空", true, None, |a, _| a.act("/api/chat/clear", json!({}), ""))));
    }
    let all: Vec<Rc<Value>> = a.chat.values().cloned().collect();
    let skip = all.len().saturating_sub(a.chat_more);
    let mut l = vec![];
    if skip > 0 {
        l.push(row![btn(&t, "显示更早的消息").on(|a| a.chat_more += 60)].middle());
    }
    for m in &all[skip..] {
        l.push(if m.b("user") { mine(a, m) } else { reply(a, m) });
    }
    let body = if all.is_empty() {
        col![hello(a)].scroll("hello").grow_h().trbl(0., 24., 20., 24.).just_center()
    } else {
        col![todo(a, true), l].gap(22.).trbl(6., 0., 24., 0.).max_w(WIDE).own(At::Center).grow().wrap_scroll("chat")
    };
    col![bar(a, "添加番剧", tools), body, composer(a)]
}

impl El {
    fn just_center(mut self) -> El {
        self.just = At::Center;
        self
    }
    /// 把内容放进占满宽度的滚动区域，自己保持居中。
    fn wrap_scroll(self, key: &str) -> El {
        col![self].scroll(key).stick().grow_h().trbl(0., 24., 0., 24.)
    }
}

/// 还没完成的设置，点一下就去。`all` 为 false 时只列不做就下载不了的。
pub fn todo(a: &App, all: bool) -> Option<El> {
    let t = a.ui.theme;
    let s = &a.state;
    if s.is_null() {
        return None;
    }
    let mut l: Vec<El> = vec![];
    let mut add = |i: Icon, title: &str, note: &str, sec: usize| {
        l.push(row![icon(i, 18., t.warn), col![text(title).semi().px(13.), dim(&t, note)].grow(), text("去设置").px(13.).color(t.accent).lines(1), icon(Icon::Right, 13., t.accent)].gap(10.).pads(9., 14.).over(t.hover).on(move |a| a.settings(sec)));
    };
    if !s.at("setup").b("root") {
        add(Icon::Folder, "选择保存位置", "选好后才能开始下载", settings::GENERAL);
    }
    if !s.at("health").s("qbError").is_empty() {
        add(Icon::Download, "连接 qBittorrent", s.at("health").s("qbError"), settings::QB);
    }
    if all && !s.at("setup").b("ai") {
        add(Icon::Spark, "接入 AI", "能看图认番、听懂随意的说法、整理字幕来源", settings::AI);
    }
    if all && !["ready", "connecting"].contains(&s.at("tg").s("state")) {
        add(Icon::Send, "登录 Telegram", "没有中文字幕的来源，要从字幕频道找", settings::TG);
    }
    (!l.is_empty()).then(|| group(&t, l))
}

fn hello(a: &mut App) -> El {
    let t = a.ui.theme;
    let tile = |i: Icon, title: &str, note: &str, f: fn(&mut App)| col![icon(i, 24., t.accent), text(title).semi(), dim(&t, note)].gap(6.).pad(16.).r(8.).bg(t.card).line(t.line).over(t.hover).grow().own(At::Stretch).on(f);
    col![
        logo(64.).own(At::Center),
        text("想追什么？").px(24.).semi().mid(),
        text("告诉我番名，或者直接发一张图，我来找资源、下载、配好字幕。").color(t.soft).mid(),
        row![
            tile(Icon::Photo, "发一张图", "新番表、截图、收藏夹都行，图里的番一次全部找出来", pick_images),
            tile(Icon::Chat, "直接说", "比如“我要追 FX 战士久留美”，也可以一行写一部", |a| a.focus("say")),
            tile(Icon::Text, "让别的 AI 看图", "复制范本给你常用的 AI，把它的回答粘贴回来", template),
        ].gap(12.).trbl(16., 0., 6., 0.),
        todo(a, true),
    ].gap(8.).max_w(WIDE).own(At::Center).grow()
}

pub fn logo(size: f32) -> El {
    draw(move |c, r, al| {
        c.gradient(r, r.w * 0.235, rgb(0x19b3a0).a(al), rgb(0x0a6a60).a(al));
        let white = rgb(0xffffff).a(al);
        // 小尺寸下只留播放三角，看得更清楚。
        if r.w <= 24. {
            c.path(&parse("M9 6.200C8.100 5.700 7.200 6.200 7.200 7.300V16.700C7.200 17.800 8.100 18.300 9 17.800L17.600 13C18.500 12.500 18.500 11.500 17.600 11Z"), r, 0., white);
            return;
        }
        c.path(&parse("M9.700 6.300C9 5.900 8.200 6.400 8.200 7.200V14.200C8.200 15 9 15.500 9.700 15.100L15.800 11.600C16.500 11.200 16.500 10.200 15.800 9.800Z"), r, 0., white);
        let w = r.w / 24.;
        for i in 0..3 {
            let col = if i == 2 { rgb(0xffc46b).a(al) } else { white };
            c.fill(rect(r.x + w * (6.4 + 3.9 * i as f32), r.y + w * 17.4, w * 3.4, w * 1.5), w * 0.75, col);
        }
    }).size(size, size)
}

pub fn pick_images(a: &mut App) {
    let l = os::pick_images();
    a.add_files(l);
}

/// 图片缩略图，点开看大图。
fn thumb(a: &mut App, id: &str, single: bool) -> El {
    let t = a.ui.theme;
    let key = format!("chat:{id}");
    let (w, h) = match a.ui.images.get(&key) {
        Some((w, h)) if single => {
            let k = (300. / *w as f32).min(260. / *h as f32).min(1.);
            ((*w as f32 * k).max(60.), (*h as f32 * k).max(40.))
        }
        _ => (120., 120.),
    };
    let full = id.to_string();
    img(key, Fit::Cover).size(w, h).r(8.).bg(t.fill).line(t.line).on(move |a| photo(a, &full))
}

fn photo(a: &mut App, id: &str) {
    let key = format!("full:{id}");
    let w = a.ui.size.0;
    a.sheet("photo", w, move |a| {
        let t = a.ui.theme;
        let (w, h) = a.ui.images.get(&key).copied().unwrap_or((600, 400));
        let k = ((a.ui.size.0 - 60.) / w as f32).min((a.ui.size.1 - 60.) / h as f32).min(1.);
        let e = stack![spin(26., t.soft), img(key.clone(), Fit::Contain).full()].size(w as f32 * k, h as f32 * k).own(At::Center);
        if let Some(s) = a.sheets.last_mut() {
            s.w = w as f32 * k;
        }
        e.on(|a| a.close())
    });
}

fn mine(a: &mut App, m: &Value) -> El {
    let t = a.ui.theme;
    let pics = m.l("images");
    let one = pics.len() == 1;
    let pics: Vec<El> = pics.iter().map(|x| thumb(a, x.as_str().unwrap_or(""), one)).collect();
    let pics = (!pics.is_empty()).then(|| {
        let mut r = row![pics].gap(6.).wrap().own(At::End);
        r.max.0 = 380.;
        r
    });
    let s = m.s("text").to_string();
    let copy = s.clone();
    let bubble = (!s.is_empty()).then(|| {
        row![
            tool(&t, Icon::Copy, "复制").on(move |a| {
                os::set_clip(&copy);
                a.toast("已复制");
            }).reveal(),
            text(s).color(t.text).lh(22.).max_w(560.).pads(9., 15.).r(8.).bg(t.fill),
        ].gap(6.).own(At::End).group()
    });
    col![pics, bubble].gap(6.)
}

fn plain(s: &str) -> String {
    s.replace("**", "").replace('`', "").lines().map(|l| {
        let l2 = l.trim_start();
        if let Some(x) = l2.strip_prefix("- ").or(l2.strip_prefix("* ")) { format!("•  {x}") } else { l2.trim_start_matches('#').trim_start().to_string() }
    }).collect::<Vec<_>>().join("\n")
}

fn reply(a: &mut App, m: &Value) -> El {
    let t = a.ui.theme;
    let state = m.s("state");
    let s = plain(m.s("text"));
    let mut l: Vec<El> = vec![];
    if !s.trim().is_empty() {
        let c = if state == "error" { t.bad } else { t.text };
        l.push(text(s.trim()).lh(23.).color(c));
    }
    let wait = match state {
        "look" => "正在看图…",
        "think" => "正在想…",
        "search" => "正在查找番剧资料…",
        "folder" => "正在整理文件夹…",
        "write" if s.is_empty() => "正在回答…",
        _ => "",
    };
    if !wait.is_empty() {
        l.push(row![spin(15., t.accent), text(wait).color(t.soft), row![text("停止").px(12.5).color(t.soft)].pads(1., 9.).r(6.).bg(t.fill).over(t.hover).on(|a| a.act("/api/chat/stop", json!({}), ""))].gap(9.));
    }
    for n in m.l("notes") {
        l.push(row![icon(Icon::Check, 15., t.good).own(At::Start).shift(3.), text(n.as_str().unwrap_or("")).grow()].gap(8.));
    }
    if !m.l("found").is_empty() {
        l.push(found(a, m));
    }
    let id = m.i("id");
    for (i, q) in m.l("asks").iter().enumerate() {
        let name = q.s("name").to_string();
        l.push(match q.s("done") {
            "yes" => tip(&t, Icon::Check, t.good, &format!("已停止追《{name}》")),
            "no" => tip(&t, Icon::Info, t.soft, &format!("没有改动，继续追《{name}》")),
            _ => {
                let send = move |a: &mut App, yes: bool, files: bool| a.act("/api/chat/confirm", json!({"ID": id, "Item": i, "Yes": yes, "Files": files}), "");
                let n2 = name.clone();
                card(&t).pad(14.).gap(10.).kids(vec![
                    text(format!("确定不再追《{name}》吗？")),
                    row![
                        bad_btn("不追了").on(move |a| ask(a, &format!("不再追《{n2}》？"), "", "不追了", true, Some("同时删除已下载的视频和字幕"), move |a, files| send(a, true, files))),
                        btn(&t, "继续追").on(move |a| send(a, false, false)),
                    ].gap(8.),
                ])
            }
        });
    }
    match m.s("tip") {
        "vision" => l.push(row![btn(&t, "复制范本给其他 AI 看图").on(template), btn(&t, "换一个能看图的模型").on(|a| a.settings(settings::AI))].gap(8.).wrap()),
        "root" => l.push(row![main_btn(&t, "选择保存位置").on(|a| a.settings(settings::GENERAL))]),
        "ai" => l.push(row![main_btn(&t, "接入 AI").on(|a| a.settings(settings::AI))]),
        _ => {}
    }
    let copy = s.clone();
    let foot = (state.is_empty() && !s.is_empty()).then(|| {
        tool(&t, Icon::Copy, "复制").on(move |a| {
            os::set_clip(&copy);
            a.toast("已复制");
        }).reveal().own(At::Start)
    });
    row![logo(28.).own(At::Start), col![l].gap(11.).trbl(3., 0., 0., 0.).grow(), row![foot].w(28.).own(At::Start)].gap(12.).group()
}

impl El {
    pub fn kids(mut self, l: Vec<El>) -> El {
        self.kids.extend(l);
        self
    }
}

fn found(a: &mut App, m: &Value) -> El {
    let t = a.ui.theme;
    let id = m.i("id");
    let l = m.l("found");
    let count = |s: &[&str]| l.iter().filter(|f| s.contains(&f.s("state"))).count();
    let (sure, ask, none, on) = (count(&["sure"]), count(&["pick"]), count(&["none", "error"]), count(&["tracking", "added"]));
    let finding = count(&["search", "adding"]);
    let mut say = vec![format!("共 {} 部", l.len())];
    for (n, s) in [(finding, "部正在处理"), (sure, "部可以开始追"), (ask, "部要你选一下"), (on, "部在追"), (none, "部没找到")] {
        if n > 0 {
            say.push(format!("{n} {s}"));
        }
    }
    let go = (sure > 1).then(|| main_btn(&t, &format!("全部开始追（{sure}）")).on(move |a| a.act("/api/chat/add", json!({"ID": id}), "")));
    let mut rows = vec![];
    if l.len() > 1 {
        rows.push(row![text(say.join("，")).semi().px(13.).grow(), go].gap(10.).pads(9., 14.).min_h(48.));
    }
    for (i, f) in l.iter().enumerate() {
        rows.push(found_row(a, id, i, f));
    }
    group(&t, rows)
}

fn found_row(a: &mut App, id: i64, i: usize, f: &Value) -> El {
    let t = a.ui.theme;
    let state = f.s("state");
    let choices = f.l("choices");
    let pick = f.i("pick");
    let sub = choices.iter().find(|c| c.i("id") == pick).or(if state == "pick" { None } else { choices.first() });
    let name = |c: &Value| if c.s("nameCn").is_empty() { c.s("name").to_string() } else { c.s("nameCn").to_string() };
    let info = |c: &Value| {
        let mut v = vec![];
        if !c.s("nameCn").is_empty() {
            v.push(c.s("name").to_string());
        }
        if !c.s("date").is_empty() {
            v.push(c.s("date").to_string());
        }
        if !c.s("platform").is_empty() && c.s("platform") != "TV" {
            v.push(c.s("platform").into());
        }
        if c.i("total") > 0 {
            v.push(format!("{} 集", c.i("total")));
        }
        v.join(" · ")
    };
    let choose = move |a: &mut App, s: i64| a.act("/api/chat/pick", json!({"ID": id, "Item": i, "Subject": s}), "");
    let title = sub.map(name).unwrap_or_else(|| if f.s("title").is_empty() { f.s("origin").into() } else { f.s("title").into() });
    let note = f.s("note").to_string();
    let line = match state {
        "pick" => "有几部相近，点一下你要的那部".to_string(),
        "none" => if note.is_empty() { "没有找到，可以打字告诉我它的原名".into() } else { note.clone() },
        "error" => note.clone(),
        "search" => "正在查找…".into(),
        _ => sub.map(info).unwrap_or_default(),
    };
    let off = state == "skip";
    let show = f.s("show").to_string();
    let others: Vec<(i64, String, bool)> = choices.iter().map(|c| (c.i("id"), format!("{}（{}）", name(c), if c.s("date").is_empty() { "日期不明" } else { c.s("date") }), c.i("id") == pick)).collect();
    let more = (["sure", "tracking"].contains(&state) && others.len() > 1).then(|| {
        tool(&t, Icon::Swap, "不是这部，换一个").on(move |a| {
            let l = others.iter().map(|(s, n, on)| { let s = *s; item(n, move |a| choose(a, s)).tick(*on) }).collect();
            a.popup_right(l);
        })
    });
    let first = choices.first().map_or(0, |c| c.i("id"));
    let ctl = match state {
        "search" | "adding" => row![spin(16., t.accent)],
        "sure" => row![more, tool(&t, Icon::Close, "不要这部").on(move |a| choose(a, 0)), main_btn(&t, "开始追").on(move |a| a.act("/api/chat/add", json!({"ID": id, "Items": [i]}), ""))],
        "added" | "tracking" => row![more, icon(Icon::Check, 15., t.good), text(if state == "added" { "已开始追" } else { "本来就在追" }).px(13.).color(t.good).lines(1), tool(&t, Icon::Right, "查看").on(move |a| a.open_show(&show))],
        "skip" if first == 0 => row![],
        "none" => row![tool(&t, Icon::Close, "不要这部").on(move |a| choose(a, 0))],
        "skip" => row![link(&t, "放回来", move |a| choose(a, if pick > 0 { pick } else { first }))],
        "error" if first > 0 => row![btn(&t, "再试").on(move |a| choose(a, if pick > 0 { pick } else { first }))],
        "pick" => row![tool(&t, Icon::Close, "都不是").on(move |a| choose(a, 0))],
        _ => row![],
    }.gap(6.);
    let c = if state == "error" { t.bad } else { t.soft };
    let extra = (["tracking", "added", "sure"].contains(&state) && !note.is_empty()).then(|| dim(&t, note).lines(2));
    let folder = (!f.s("folder").is_empty() && state != "skip").then(|| row![icon(Icon::Folder, 13., t.faint), text(f.s("folder")).px(12.).color(t.faint).lines(1).grow()].gap(5.).tip(f.s("dir")));
    let top = row![
        cover(&t, sub.map_or("", |c| c.s("image")), 38., 54., 5.),
        col![text(title).semi().lines(1).color(if off { t.faint } else { t.text }), text(line).px(12.5).color(c).lines(2), extra, folder].gap(1.).grow(),
        ctl
    ].gap(12.).alpha(if off { 0.55 } else { 1. });
    let grid = (state == "pick").then(|| {
        let l: Vec<El> = choices.iter().take(6).map(|c| {
            let s = c.i("id");
            row![cover(&t, c.s("image"), 32., 45., 4.), col![text(name(c)).px(13.).lines(1), text(format!("{} {}", c.s("date"), c.s("platform"))).px(12.).color(t.soft).lines(1)].w(168.)]
                .gap(9.).pad(7.).r(6.).bg(t.page).line(t.line).over(t.hover).on(move |a| choose(a, s))
        }).collect();
        row![l].gap(8.).wrap().trbl(0., 0., 4., 50.)
    });
    col![top, grid].gap(8.).pads(9., 14.)
}

fn composer(a: &mut App) -> El {
    let t = a.ui.theme;
    let last = a.chat.values().last().cloned();
    let running = last.is_some_and(|m| !m.b("user") && !["", "error"].contains(&m.s("state")));
    let pics: Vec<El> = a.attach.iter().map(|x| {
        let k = x.key.clone();
        let veil = match (&x.id, &x.err) {
            (_, Some(_)) => Some(row![icon(Icon::Alert, 20., rgb(0xffffff))].full().r(10.).bg(rgb(0xb03028).a(0.6)).middle()),
            (None, _) => Some(row![spin(18., rgb(0xffffff))].full().r(10.).bg(rgb(0).a(0.35)).middle()),
            _ => None,
        };
        let del = row![icon(Icon::Close, 11., rgb(0xffffff))].size(18., 18.).r(9.).bg(rgb(0).a(0.6)).middle().abs(NAN, 4., 4., NAN).on(move |a| {
            a.attach.retain(|x| x.key != k);
            a.drop_image(&k);
        });
        stack![img(x.key.clone(), Fit::Cover).full().r(10.).bg(t.fill), veil, del].size(64., 64.)
    }).collect();
    let ready = !a.val("say").trim().is_empty() || !a.attach.is_empty();
    let busy = a.is_busy("say");
    let send = if running && !ready {
        row![solid(Icon::Stop, 16., t.on_accent)].bg(t.accent).on(|a| a.act("/api/chat/stop", json!({}), "")).tip("停止")
    } else {
        row![if busy { spin(15., t.on_accent) } else { icon(Icon::Up, 17., if ready { t.on_accent } else { t.faint }) }].bg(if ready { t.accent } else { t.fill }).on(|a| a.say()).tip("发送（回车）")
    }.size(32., 32.).r(4.).middle().own(At::End).name("keep-send");
    let hint = if a.state.at("setup").b("ai") { "说说想追什么，或者粘贴、拖入图片" } else { "输入番名，例如：我要追 FX 战士久留美" };
    let line = row![
        row![icon(Icon::Photo, 19., t.soft)].size(32., 32.).r(4.).over(t.hover).middle().own(At::End).tip("添加图片").name("keep-pic").on(pick_images),
        field("say").multi(9).px(14.5).hint(hint).enter(|a| a.say()).grow().trbl(5., 4., 5., 4.),
        send
    ].gap(4.);
    let focus = a.ui.focus.as_deref() == Some("say");
    let b = a.ui.ease("say-ring", focus as i32 as f32);
    let edge = t.line.mix(t.accent.a(0.75), b);
    // OpenAI 要求用到 ChatGPT 套餐时在输入框旁边说明。
    let plan = a.state.l("ais").iter().any(|x| x.b("now") && !x.s("account").is_empty()).then(|| {
        row![solid(Icon::ChatGpt, 12., t.faint), text("正在使用 ChatGPT 套餐").px(12.).color(t.faint).lines(1), link(&t, "管理用量", |_| os::open(super::ai::USAGE)).px(12.)].gap(6.).middle().trbl(0., 0., 10., 0.)
    });
    let has = plan.is_some();
    let bar = col![(!pics.is_empty()).then(|| row![pics].gap(8.).wrap().trbl(6., 6., 4., 6.)), line].gap(2.).pad(6.).r(8.).bg(t.card).line(edge).shade(7.).max_w(WIDE).own(At::Center).grow();
    col![col![bar].trbl(4., 24., if has { 8. } else { 18. }, 24.), plan]
}

/// 给其他 AI 用的范本：复制过去，再把回答粘贴回来。
pub fn template(a: &mut App) {
    a.notes.remove("template");
    a.call("template", "/api/chat/template", None, |a, r| {
        a.notes.insert("template".into(), r.map(|v| v.s("text").to_string()));
    });
    a.ui.edit("reply").set("");
    a.sheet("template", 640., |a| {
        let t = a.ui.theme;
        let body = match a.notes.get("template") {
            Some(Ok(s)) => {
                let s = s.clone();
                let c = s.clone();
                col![col![text(s).px(12.5).color(t.soft)].scroll("tpl").h(170.).pad(12.).r(6.).bg(t.fill), row![main_btn(&t, "复制范本").on(move |a| {
                    os::set_clip(&c);
                    a.toast("范本已复制，把它和图片一起发给你的 AI");
                })]].gap(10.)
            }
            Some(Err(e)) => tip(&t, Icon::Alert, t.bad, e),
            None => row![spin(18., t.soft)].h(100.).middle(),
        };
        let step = |n: &str, s: &str| row![row![text(n).px(12.).semi().color(t.on_accent).lines(1)].size(20., 20.).r(10.).bg(t.accent).middle(), text(s).semi().grow()].gap(9.);
        let ready = !a.val("reply").trim().is_empty();
        panel("让别的 AI 看图，再把结果交给我", col![
            text("接入的模型看不了图时用这个办法。范本说明了回答的格式，我能准确认出每一部。").color(t.soft),
            step("1", "复制范本，和图片一起发给你常用的 AI"),
            body,
            step("2", "把它的回答粘贴到这里"),
            field("reply").multi(6).hint("AY-ANIME v1 …").pads(8., 11.).r(4.).bg(t.field).line(t.line).min_h(96.),
        ].gap(12.), vec![btn(&t, "关闭").on(|a| a.close()), main_btn(&t, "识别").disabled(!ready).on(|a| {
            let s = a.val("reply").to_string();
            a.close();
            a.ui.edit("say").set(&s);
            a.go(Page::Chat);
            a.say();
        })])
    });
}
