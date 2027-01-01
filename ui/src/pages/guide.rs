//! 首次启动的引导：先问这台电脑做什么，再一步步设好。
use super::*;
use crate::app::NAME;
use crate::find::{Found, PORT, discover};
use crate::link::{core_alive, stop_core};
use serde_json::{Value, json};
use std::time::Duration;

/// 从设置里回来重新选用途。
pub fn again(a: &mut App) {
    a.blur();
    a.sheets.clear();
    a.guide = true;
    a.step = 0;
    a.chosen = None;
    a.found.clear();
}

fn frame(a: &mut App, back: bool, title: &str, note: &str, body: El, foot: Vec<El>) -> El {
    let t = a.ui.theme;
    let k = a.ui.ease_from(&format!("page:guide{}{}", a.step, a.prefs.role), 0., 1.);
    let b = if back { tool(&t, Icon::Left, "返回").on(|a| {
        a.blur();
        a.step -= 1;
        if a.step == 0 && a.prefs.role == "client" {
            a.net.stop();
        }
    }) } else { row![chat::logo(20.), text(NAME).px(13.).semi().lines(1)].gap(10.) };
    let inner = col![
        text(title).px(24.).semi().mid(),
        text(note).color(t.soft).mid().max_w(520.).own(At::Center),
        col![body].trbl(16., 0., 0., 0.),
    ].gap(7.).max_w(640.).own(At::Center).grow().alpha(k).shift((1. - k) * 12.);
    col![
        row![b, space()].h(BAR).pads(0., 16.).grab(),
        col![inner].scroll("guide").grow_h().pads(12., 30.).just_mid(),
        row![foot].gap(10.).at_end().h(66.).pads(0., 24.)
    ].bg(t.page)
}

pub fn view(a: &mut App) -> El {
    match (a.step, a.prefs.role.as_str()) {
        (0, _) | (_, "") => role(a),
        (_, "client") => client(a),
        _ => host(a),
    }
}

fn role(a: &mut App) -> El {
    let t = a.ui.theme;
    let up = a.is_host() || os::data_dir().join("config.json").exists() || os::data_dir().with_file_name("ZhuiFan").join("config.json").exists();
    let big = |i: Icon, title: &str, note: &str, rec: Option<&str>, f: fn(&mut App)| {
        col![
            row![row![icon(i, 32., t.accent)].size(60., 60.).r(8.).bg(t.tint).middle(), space(), rec.map(|r| tag(r, t.accent).own(At::Start))],
            text(title).px(18.).semi().trbl(8., 0., 0., 0.),
            text(note).color(t.soft),
        ].gap(6.).pad(22.).r(8.).bg(t.card).line(if rec.is_some() { t.accent.a(0.6) } else { t.line }).over(t.hover).grow().own(At::Stretch).on(f)
    };
    let body = row![
        big(Icon::Host, "主端", "放在长期开机的电脑上，比如小主机。负责找资源、下载、配字幕，关掉窗口也在后台继续。", up.then_some("这台电脑装过，选这个"), |a| start_host(a)),
        big(Icon::Laptop, "连接端", "装在平时用的电脑上。自动找到家里的主端，看进度、聊天、发图、改设置，全部由主端执行。", None, |a| start_client(a)),
    ].gap(16.).stretch();
    let foot = if a.prefs.role.is_empty() { vec![] } else { vec![btn(&t, "不改了").h(34.).on(|a| {
        a.guide = false;
        a.connect();
    })] };
    frame(a, false, &format!("欢迎使用 {NAME}"), "这台电脑用来做什么？以后可以在设置里更改。", body, foot)
}

fn start_host(a: &mut App) {
    if a.prefs.role != "host" {
        a.notes.insert("fresh".into(), Ok(a.prefs.role.clone()));
    }
    a.prefs.role = "host".into();
    a.prefs.save();
    a.tray();
    a.step = 1;
    a.config = std::rc::Rc::new(Value::Null);
    a.connect();
}

fn start_client(a: &mut App) {
    if !core_alive() {
        return find(a);
    }
    ask(a, "改成连接端？", "这台电脑现在是主端。改成连接端后，它的后台程序会停下，不再在这台电脑上下载；记录和已下载的文件都会留着，以后可以改回来。", "改成连接端", false, None, |a, _| {
        a.net.stop();
        let tx = a.tx.clone();
        a.busy.insert("role".into());
        std::thread::spawn(move || {
            let r = stop_core();
            let _ = tx.send(Box::new(move |a: &mut App| {
                a.busy.remove("role");
                match r {
                    Ok(()) => {
                        // 还没连上就关掉的话，下次打开重新问用途，免得又当成主端启动。
                        a.prefs.role.clear();
                        a.prefs.save();
                        find(a);
                    }
                    Err(e) => a.oops(&e),
                }
            }));
            os::wake();
        });
    });
}
fn find(a: &mut App) {
    a.net.stop();
    a.prefs.role = "client".into();
    a.step = 1;
    a.chosen = None;
    a.found.clear();
    search(a);
}

// ---- 主端 ----
fn host(a: &mut App) -> El {
    let t = a.ui.theme;
    let c = a.config.clone();
    if a.link != Link::On || c.is_null() {
        let m = match &a.link {
            Link::Lost(m) | Link::Denied(m) => m.clone(),
            _ => "第一次启动要几秒钟".into(),
        };
        return frame(a, true, "正在启动后台程序", &m, row![spin(30., t.accent)].middle().h(120.), vec![]);
    }
    let next = |label: &str| main_btn(&t, label).h(34.).pads(0., 24.).on(|a| {
        a.blur();
        a.step += 1;
    });
    let skip = || btn(&t, "以后再说").h(34.).on(|a| a.step += 1);
    let old = c.at("config").s("root").to_string();
    match a.step {
        1 => {
            let had = !old.is_empty();
            // 新选为主端的电脑，默认开机就在后台运行；从旧版升级来的保持原来的设置。
            if let Some(Ok(from)) = a.notes.remove("fresh")
                && (from == "client" || !had)
                && c.get("autostart").and_then(|x| x.as_bool()) == Some(false)
            {
                settings::set_autostart(a, true);
            }
            let root = settings::folder_row(a);
            let auto = settings::autostart(a, &c);
            let shows = a.state.l("shows").len();
            let note = if had && shows > 0 { format!("找到了原来的数据，{shows} 部番和全部设置都在，直接继续就行。") } else { "视频和字幕会按“年-月\\番名”自动分好文件夹。".into() };
            let body = col![group(&t, vec![root].into_iter().chain(auto).collect())];
            let n = next("继续").disabled(!had);
            frame(a, true, "下载到哪里？", &note, body, vec![if had { next("继续") } else { n }])
        }
        2 => {
            let g = settings::qb_group(a, &c);
            let h = a.state.at("health").clone();
            let ok = !h.s("qb").is_empty() && h.s("qbError").is_empty();
            let st = if ok { tip(&t, Icon::Check, t.good, &format!("已连接，版本 {}", h.s("qb"))) } else { tip(&t, Icon::Info, t.soft, "打开 qBittorrent 的“工具 → 选项 → Web UI”，勾选“Web 用户界面”，设好用户名和密码，再填到下面。") };
            frame(a, true, "连接 qBittorrent", "下载由它来完成，AY-Anime 会自动添加、改名、控制做种。", col![st, g].gap(12.), if ok { vec![next("继续")] } else { vec![skip(), next("继续")] })
        }
        3 => {
            let v = ai::view(a);
            let ok = ai::ready(a);
            frame(a, true, "接入 AI", "可以看图认番、听懂随意的说法、整理字幕来源。贴上密钥，点一下模型就好。", v, if ok { vec![next("继续")] } else { vec![skip()] })
        }
        _ => {
            if a.code.is_none() && !a.is_busy("code") {
                settings::new_code(a);
            }
            let card = group(&t, vec![settings::code_card(a)]);
            let tg = (a.state.at("tg").s("state") != "ready").then(|| tip(&t, Icon::Send, t.accent, "还可以在“设置 → Telegram”里登录，这样没有中文字幕的来源也能从字幕频道补上。"));
            frame(a, true, "主端准备好了", "要在别的电脑上控制它，就在那台电脑上装同一个 AY-Anime。不需要的话直接开始。", col![card, tg].gap(12.), vec![main_btn(&t, "开始使用").h(34.).pads(0., 24.).on(finish)])
        }
    }
}

fn finish(a: &mut App) {
    a.blur();
    a.guide = false;
    a.tray();
    a.step = 0;
    a.go(if a.state.l("shows").is_empty() && a.is_host() { Page::Chat } else { Page::Days });
}

// ---- 连接端 ----
fn search(a: &mut App) {
    if !a.busy.insert("find".into()) {
        return;
    }
    let tx = a.tx.clone();
    std::thread::spawn(move || {
        let l = discover(&os::computer(), Duration::from_millis(2500));
        let _ = tx.send(Box::new(move |a: &mut App| {
            a.busy.remove("find");
            // 找不到时保留上次的结果，避免列表闪烁。
            for f in l {
                match a.found.iter_mut().find(|x| x.id == f.id) {
                    Some(x) => *x = f,
                    None => a.found.push(f),
                }
            }
            if a.guide && a.prefs.role == "client" && a.step == 1 && a.chosen.is_none() {
                let tx = a.tx.clone();
                std::thread::spawn(move || {
                    std::thread::sleep(Duration::from_secs(2));
                    let _ = tx.send(Box::new(|a: &mut App| if a.guide && a.step == 1 && a.chosen.is_none() { search(a) }));
                    os::wake();
                });
            }
        }));
        os::wake();
    });
}

fn client(a: &mut App) -> El {
    let t = a.ui.theme;
    if let Some(f) = a.chosen.clone() {
        let busy = a.is_busy("pair");
        let code = field("code").px(22.).hint("6 位配对码").pads(9., 16.).r(4.).bg(t.field).line(t.line).w(230.).enter(pair);
        let go = wait(main_btn(&t, "连接").h(51.).pads(0., 26.).r(4.), busy, &t);
        let err = a.notes.get("pair").and_then(|r| r.as_ref().err()).cloned();
        let body = col![
            row![code, if busy { go } else { go.on(pair) }].gap(10.).middle(),
            err.map(|e| tip(&t, Icon::Alert, t.bad, &e)),
            text("在主端打开 AY-Anime，到“设置 → 设备与访问”，点“显示配对码”。设过访问密码的话，也可以直接输入密码。").px(13.).color(t.soft).mid().max_w(420.).own(At::Center)
        ].gap(16.);
        return frame(a, false, &format!("连接到“{}”", f.name), &f.addr, body, vec![btn(&t, "选别的主端").h(34.).on(|a| {
            a.chosen = None;
            a.notes.remove("pair");
            search(a);
        })]);
    }
    let rows: Vec<El> = a.found.clone().into_iter().map(|f| {
        let g = f.clone();
        row![row![icon(Icon::Host, 22., t.accent)].size(42., 42.).r(6.).bg(t.tint).middle(), col![text(f.name).semi().lines(1), dim(&t, f.addr).lines(1)].grow(), icon(Icon::Right, 15., t.faint)].gap(13.).pads(11., 14.).over(t.hover).on(move |a| pick(a, g.clone()))
    }).collect();
    let list = if rows.is_empty() { card(&t).kids(vec![row![spin(20., t.accent), col![text("正在找家里的主端…"), dim(&t, "主端要开着机，并且和这台电脑在同一个网络里")].grow()].gap(14.).pads(18., 18.)]) } else { group(&t, rows) };
    let busy = a.is_busy("hello");
    let go = wait(btn(&t, "连接").h(30.), busy, &t);
    let manual = row![text("找不到？直接填主端的地址").px(13.).color(t.soft).lines(1), input(&t, "addr").hint("192.168.1.10").enter(by_addr), if busy { go } else { go.on(by_addr) }].gap(10.).trbl(6., 4., 0., 4.);
    frame(a, true, "选择主端", "会自动列出同一个网络里的主端。", col![list, manual].gap(14.), vec![])
}

fn pick(a: &mut App, f: Found) {
    a.chosen = Some(f);
    a.notes.remove("pair");
    a.ui.edit("code").set("");
    a.focus("code");
}

fn by_addr(a: &mut App) {
    let s = a.val("addr").trim().trim_start_matches("http://").trim_end_matches('/').to_string();
    if s.is_empty() {
        return;
    }
    let s = if s.contains(':') { s } else { format!("{s}:{}", PORT) };
    *a.net.conn.lock().unwrap() = crate::link::Conn { addr: s.clone(), token: String::new() };
    a.call("hello", "/api/session", None, move |a, r| match r {
        Ok(v) if v.s("app") == "ay-anime" => pick(a, Found { id: v.s("id").into(), name: v.s("name").into(), addr: s, version: v.s("version").into() }),
        Ok(_) => a.oops("这个地址上运行的不是 AY-Anime 2.0"),
        Err(e) => a.oops(&e),
    });
}

fn pair(a: &mut App) {
    let Some(f) = a.chosen.clone() else { return };
    let code = a.val("code").trim().to_string();
    if code.is_empty() {
        return;
    }
    *a.net.conn.lock().unwrap() = crate::link::Conn { addr: f.addr.clone(), token: String::new() };
    a.notes.remove("pair");
    a.call("pair", "/api/pair", Some(json!({"Code": code, "Name": os::computer()})), move |a, r| match r {
        Ok(v) => {
            a.prefs.addr = f.addr;
            a.prefs.token = v.s("token").into();
            a.prefs.host = v.s("id").into();
            a.prefs.name = v.s("name").into();
            a.prefs.save();
            a.ui.edit("code").set("");
            a.state = Default::default();
            a.config = Default::default();
            a.chat.clear();
            a.connect();
            a.toast(&format!("已连接到“{}”", a.prefs.name));
            finish(a);
        }
        Err(e) => {
            a.notes.insert("pair".into(), Err(e));
            a.focus("code");
            a.ui.edit("code").all();
        }
    });
}
