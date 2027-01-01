//! 最近更新：在追的番按最近一次更新的日期往下排，每部只出现一次。
use super::*;
use crate::theme::Theme;
use serde_json::Value;

fn state(t: &Theme, r: &Value) -> El {
    let say = |c: Color, s: &str| text(s).px(12.5).color(c).lines(1);
    match r.s("state") {
        "ready" => row![icon(Icon::Check, 14., t.good), say(t.good, "可以看了")].gap(5.),
        "sub" => say(t.warn, "还缺字幕"),
        "down" => col![say(t.accent, &format!("下载中 {:.0}%", (r.f("progress") * 100.).floor())), meter(t, r.f("progress") as f32)].gap(4.).w(84.),
        _ => say(t.bad, "出错了"),
    }
}

fn line_of(t: &Theme, r: &Value, all: bool) -> El {
    let id = r.s("show").to_string();
    let (i1, i2) = (id.clone(), id.clone());
    let old = all && r.b("seen");
    let note = if r.s("state") == "error" { r.s("note") } else { "" };
    row![
        // 钟点写真实的；凌晨的算在前一天里，下面注明实际是几号。
        col![text(r.s("clock")).px(13.5).color(t.text).lines(1), (!r.s("real").is_empty()).then(|| text(r.s("real")).px(11.).lh(14.).color(t.faint).lines(1))].w(52.),
        cover(t, r.s("image"), 30., 42., 4.),
        col![
            text(r.s("name")).lines(1),
            row![text(format!("第 {} 集", r.s("eps"))).px(12.5).color(t.soft).lines(1), (!note.is_empty()).then(|| dim(t, note).lines(1).grow())].gap(7.),
        ].gap(1.).grow(),
        if old { row![icon(Icon::Eye, 14., t.soft), text("看过了").px(12.5).color(t.soft).lines(1)].gap(5.) } else { state(t, r) },
        tool(t, Icon::More, "更多操作").on(move |a| {
            let l = seen::show_menu(a, &i1);
            a.popup_right(l);
        }),
    ].gap(12.).trbl(7., 10., 7., 14.).min_h(56.).alpha(if old { 0.6 } else { 1. }).over(t.hover).on(move |a| a.open_show(&id)).alt(move |a| {
        let l = seen::show_menu(a, &i2);
        a.popup(l);
    })
}

/// 一集都还没更新的番，写上什么时候播。
fn wait_of(t: &Theme, s: &Value) -> El {
    let id = s.s("id").to_string();
    let i2 = id.clone();
    row![
        row![].w(52.),
        cover(t, s.s("image"), 30., 42., 4.),
        text(s.s("name")).lines(1).grow(),
        text(seen::next(s)).px(12.5).color(t.soft).lines(1),
    ].gap(12.).pads(7., 14.).min_h(56.).over(t.hover).on(move |a| a.open_show(&id)).alt(move |a| {
        let l = seen::show_menu(a, &i2);
        a.popup(l);
    })
}

pub fn view(a: &mut App) -> El {
    let t = a.ui.theme;
    let s = a.state.clone();
    // 主端还是旧版时没有 fresh，照旧全部列出来。
    let old = s.at("fresh").is_null();
    let all = a.all || old;
    let days = s.l(if all { "days" } else { "fresh" });
    let none = s.l("days").is_empty();
    let set = row![dim(&t, s.s("dayNote")).lines(1), link(&t, "调整", |a| a.settings(settings::GENERAL)).px(12.5)].gap(9.);
    let top = bar(a, "最近更新", vec![set]);
    let need = chat::todo(a, false);
    if none {
        let e = empty(&t, Icon::Days, "还没有更新", "每部番最近一次更新的日期和时间会列在这里");
        let add = s.l("shows").is_empty().then(|| row![main_btn(&t, "添加番剧").on(|a| a.go(Page::Chat))].middle());
        return col![top, col![need.map(|n| n.max_w(820.).own(At::Center)), col![e, add].grow_h().just_mid()].grow_h().trbl(4., 24., 24., 24.)];
    }
    let list: Vec<El> = days.iter().map(|d| {
        let near = match d.i("ago") {
            0 => "今天",
            1 => "昨天",
            _ => "",
        };
        let title = row![text(d.s("title")).px(15.).semi().lines(1), text(near).px(12.5).color(t.accent).lines(1)].gap(9.).trbl(0., 2., 0., 2.);
        col![title, group(&t, d.l("rows").iter().map(|r| line_of(&t, r, all)).collect())].gap(8.)
    }).collect();
    let n: usize = s.l("fresh").iter().map(|d| d.l("rows").len()).sum();
    let seg = (!old).then(|| tabs(a, "days:tab", &[if n > 0 { format!("没看的 {n}") } else { "没看的".into() }, "全部".into()], all as usize, |a, i| a.all = i == 1));
    let seg = seg.map(|e| row![e].max_w(820.).own(At::Center).stretch());
    let mut wait: Vec<&Value> = s.l("shows").iter().filter(|x| !x.l("eps").iter().any(seen::landed)).collect();
    wait.sort_by_key(|x| (x.b("paused"), seen::order(x)));
    let wait = (all && !old && !wait.is_empty()).then(|| {
        let title = row![text("还没更新").px(15.).semi().lines(1), text(format!("{} 部", wait.len())).px(12.5).color(t.soft).lines(1)].gap(9.).trbl(0., 2., 0., 2.);
        col![title, group(&t, wait.iter().map(|x| wait_of(&t, x)).collect())].gap(8.)
    });
    let list = if days.is_empty() { vec![empty(&t, Icon::Eye, "都看完了", "有新的一集更新，就会出现在这里。看过的在“全部”里。")] } else { list };
    col![top, col![col![need, seg, list, wait].gap(20.).max_w(820.).own(At::Center).grow()].scroll("days").grow_h().trbl(4., 24., 24., 24.)]
}
