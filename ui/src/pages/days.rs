//! 更新表：在追的番按最近一次更新的日期往下排，每部只出现一次。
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
        text(r.s("clock")).px(13.).color(t.soft).lines(1).w(44.),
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
    let top = bar(a, "更新表", vec![set]);
    if days.is_empty() {
        return col![top, col![empty(&t, Icon::Days, "还没有更新记录", "每部番最近一次更新的日期和时间会列在这里")].grow_h().just_mid()];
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
    col![top, col![col![list].gap(20.).max_w(820.).own(At::Center).grow()].scroll("days").grow_h().trbl(4., 24., 24., 24.)]
}
