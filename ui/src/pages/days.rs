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

fn line_of(t: &Theme, r: &Value) -> El {
    let id = r.s("show").to_string();
    let note = if r.s("state") == "error" { r.s("note") } else { "" };
    row![
        // 钟点写真实的；凌晨的算在前一天里，下面注明实际是几号。
        col![text(r.s("clock")).px(13.5).color(t.text).lines(1), (!r.s("real").is_empty()).then(|| text(r.s("real")).px(11.).lh(14.).color(t.faint).lines(1))].w(52.),
        cover(t, r.s("image"), 30., 42., 4.),
        col![
            text(r.s("name")).lines(1),
            row![text(format!("第 {} 集", r.s("eps"))).px(12.5).color(t.soft).lines(1), (!note.is_empty()).then(|| dim(t, note).lines(1).grow())].gap(7.),
        ].gap(1.).grow(),
        state(t, r),
    ].gap(12.).pads(7., 14.).min_h(56.).over(t.hover).on(move |a| a.open_show(&id))
}

pub fn view(a: &mut App) -> El {
    let t = a.ui.theme;
    let s = a.state.clone();
    let days = s.l("days");
    let set = row![dim(&t, s.s("dayNote")).lines(1), link(&t, "调整", |a| a.settings(settings::GENERAL)).px(12.5)].gap(9.);
    let top = bar(a, "最近更新", vec![set]);
    let need = chat::todo(a, false);
    if days.is_empty() {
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
        col![title, group(&t, d.l("rows").iter().map(|r| line_of(&t, r)).collect())].gap(8.)
    }).collect();
    col![top, col![col![need, list].gap(20.).max_w(820.).own(At::Center).grow()].scroll("days").grow_h().trbl(4., 24., 24., 24.)]
}
