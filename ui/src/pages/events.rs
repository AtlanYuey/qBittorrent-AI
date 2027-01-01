//! 运行记录：程序做过的每一件事。
use super::*;

pub fn view(a: &mut App) -> El {
    let t = a.ui.theme;
    let ev = a.events.clone();
    let all = ev.as_array().map_or(&[][..], |v| v);
    let bad = |l: &str| l == "warn" || l == "error";
    let n = all.iter().filter(|e| bad(e.s("level"))).count();
    let seg = tabs(a, "ev", &["全部".into(), if n > 0 { format!("需要留意 {n}") } else { "需要留意".into() }], a.alerts as usize, |a, i| {
        a.alerts = i == 1;
        a.ui.scrolls.remove("events");
    });
    let mut rows = vec![];
    for e in all.iter().filter(|e| !a.alerts || bad(e.s("level"))).take(300) {
        let (i, c) = match e.s("level") {
            "good" => (Icon::Check, t.good),
            "warn" => (Icon::Alert, t.warn),
            "error" => (Icon::Alert, t.bad),
            _ => (Icon::Info, t.faint),
        };
        let show = e.s("show");
        rows.push(row![
            icon(i, 16., c).own(At::Start).shift(2.),
            col![(!show.is_empty()).then(|| text(show).semi().px(13.).lines(1)), text(e.s("text"))].grow(),
            text(crate::date::when(e.s("time"))).px(12.5).color(t.faint).lines(1).own(At::Start).shift(1.),
        ].gap(11.).pads(9., 14.));
    }
    let body = if rows.is_empty() {
        empty(&t, Icon::Pulse, if a.alerts { "没有需要留意的事" } else { "还没有记录" }, "找到资源、下载完成、配好字幕、换来源时，都会记在这里")
    } else {
        group(&t, rows)
    };
    col![bar(a, "运行记录", vec![seg.own(At::Center)]), col![body.max_w(820.).own(At::Center).grow()].scroll("events").grow_h().trbl(4., 24., 24., 24.)]
}
