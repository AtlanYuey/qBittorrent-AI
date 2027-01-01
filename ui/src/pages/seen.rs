//! 看过没有：哪些集更新了还没看，以及标记用的菜单。
use super::*;
use crate::date;
use serde_json::{Value, json};

/// 已经更新了：下好了、正在下，或者下载出错。
pub fn landed(e: &Value) -> bool {
    ["done", "downloading", "error"].contains(&e.s("state"))
}
/// 更新了还没看的集。
pub fn fresh(s: &Value) -> Vec<&Value> {
    s.l("eps").iter().filter(|e| landed(e) && !e.b("seen")).collect()
}

/// 还没更新的那一集什么时候播。
pub fn next(s: &Value) -> String {
    if s.b("paused") {
        return "已暂停".into();
    }
    match s.l("eps").iter().find(|e| !landed(e) && e.s("state") != "removed") {
        Some(e) if e.s("state") == "future" => date::soon(e.s("air")),
        Some(_) => "等资源".into(),
        None => String::new(),
    }
}
/// 按下一集的播出日期排，没有日期的在最后。
pub fn order(s: &Value) -> String {
    let e = s.l("eps").iter().find(|e| !landed(e) && e.s("state") != "removed");
    e.map(|e| e.s("air").to_string()).filter(|x| !x.is_empty()).unwrap_or("9".into())
}

fn mark(id: &str, eps: Vec<f64>, on: bool) -> impl Fn(&mut App) + 'static {
    let id = id.to_string();
    move |a| a.act("/api/seen", json!({"ID": id, "Eps": eps, "On": on}), if on { "已标为看过" } else { "已改回没看" })
}

/// 一部番的“已观看”菜单。好几集没看时，还可以选看到了哪一集。
pub fn menu(s: &Value) -> Vec<Item> {
    let id = s.s("id");
    let all = fresh(s);
    // 有能看的就只标能看的，还在下载的留着。
    let done: Vec<&Value> = all.iter().copied().filter(|e| e.s("state") == "done").collect();
    let l = if done.is_empty() { all } else { done };
    let n: Vec<f64> = l.iter().map(|e| e.f("n")).collect();
    let mut out = vec![];
    match l.len() {
        0 => {
            let old: Vec<&Value> = s.l("eps").iter().filter(|e| landed(e) && e.b("seen")).collect();
            if let Some(e) = old.last() {
                out.push(item(&format!("第 {} 集改回没看", e.s("label")), mark(id, vec![e.f("n")], false)).icon(Icon::Swap));
            }
            if old.len() > 1 {
                out.push(item(&format!("{} 集都改回没看", old.len()), mark(id, old.iter().map(|e| e.f("n")).collect(), false)));
            }
        }
        1 => out.push(item(&format!("已观看第 {} 集", l[0].s("label")), mark(id, n, true)).icon(Icon::Eye)),
        k => {
            out.push(item(&format!("{k} 集都已观看"), mark(id, n.clone(), true)).icon(Icon::Eye));
            for i in 0..k - 1 {
                out.push(item(&format!("看到第 {} 集", l[i].s("label")), mark(id, n[..=i].to_vec(), true)));
            }
        }
    }
    out
}

/// 单独一集的那一项。
pub fn one(id: &str, e: &Value) -> Option<Item> {
    landed(e).then(|| item(if e.b("seen") { "改回没看" } else { "已观看" }, mark(id, vec![e.f("n")], !e.b("seen"))).icon(if e.b("seen") { Icon::Swap } else { Icon::Eye }))
}

/// 列表里一部番的菜单：看过没有，加上常用的两项。
pub fn show_menu(a: &App, id: &str) -> Vec<Item> {
    let s = a.state.clone();
    let Some(x) = s.l("shows").iter().find(|x| x.s("id") == id) else { return vec![] };
    let mut l = menu(x);
    let (i1, i2, off) = (id.to_string(), id.to_string(), x.b("paused"));
    l.push(item("检查更新", move |a| a.act("/api/show/check", json!({"ID": i1}), "正在检查更新")).icon(Icon::Refresh));
    l.push(item(if off { "继续追" } else { "暂停" }, move |a| a.act(if off { "/api/show/resume" } else { "/api/show/pause" }, json!({"ID": i2}), if off { "已继续" } else { "已暂停" })).icon(if off { Icon::Play } else { Icon::Pause }));
    l
}
