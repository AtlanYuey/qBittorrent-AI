//! 更新表：每天更新了哪些番，今晚看哪些、明天看哪些。
use super::*;
use crate::theme::Theme;
use serde_json::Value;

fn state(t: &Theme, r: &Value) -> El {
    let say = |c: Color, s: &str| text(s).px(12.5).color(c).lines(1);
    match r.s("state") {
        "ready" => row![icon(Icon::Check, 14., t.good), say(t.good, "可以看了")].gap(5.),
        "sub" => say(t.warn, "还缺字幕"),
        "down" => col![say(t.accent, &format!("下载中 {:.0}%", (r.f("progress") * 100.).floor())), meter(t, r.f("progress") as f32)].gap(4.).w(84.),
        "error" => say(t.bad, "出错了"),
        "wait" => say(t.warn, "还没有资源"),
        _ => say(t.faint, "还没更新"),
    }
}

fn line_of(t: &Theme, r: &Value, wide: bool) -> El {
    let id = r.s("show").to_string();
    let soon = ["soon", "wait"].contains(&r.s("state"));
    let clock = if r.s("clock").is_empty() { "—" } else { r.s("clock") };
    let clock = if soon && !r.s("clock").is_empty() { format!("约 {clock}") } else { clock.to_string() };
    let note = if r.s("state") == "wait" || r.s("state") == "error" { r.s("note") } else { "" };
    row![
        text(clock).px(12.5).color(if soon { t.faint } else { t.soft }).lines(1).w(if wide { 58. } else { 40. }),
        cover(t, r.s("image"), 30., 42., 4.),
        col![
            text(r.s("name")).lines(1).color(if soon { t.soft } else { t.text }),
            row![text(format!("第 {} 集", r.s("eps"))).px(12.5).color(t.soft).lines(1), r.b("late").then(|| tag("补齐", t.soft)), (!note.is_empty()).then(|| dim(t, note).lines(1).grow())].gap(7.),
        ].gap(1.).grow(),
        state(t, r),
    ].gap(11.).pads(7., 14.).min_h(56.).over(t.hover).on(move |a| a.open_show(&id))
}

/// 今天、昨天：完整的一张卡片。
fn big(t: &Theme, d: &Value, when: &str, plan: &str, main: bool) -> El {
    let rows = d.l("rows");
    let (out, soon): (Vec<&Value>, Vec<&Value>) = rows.iter().partition(|r| r.s("state") != "soon");
    let got = rows.iter().filter(|r| !["soon", "wait"].contains(&r.s("state"))).count();
    let c = if main { t.accent } else { t.soft };
    let wide = rows.iter().any(|r| ["soon", "wait"].contains(&r.s("state")) && !r.s("clock").is_empty());
    let mut l = vec![row![
        text(plan).px(15.).semi().lines(1),
        text(format!("{when}更新的，{}", d.s("title"))).px(12.5).color(t.soft).lines(1).grow(),
        (got > 0).then(|| tag(&format!("{got} 部"), c)),
    ].gap(9.).pads(0., 14.).h(46.)];
    if out.is_empty() {
        l.push(row![dim(t, if main { "这一天没有更新" } else { "今天还没有更新" })].pads(14., 14.));
    }
    l.extend(out.into_iter().map(|r| line_of(t, r, wide)));
    if !soon.is_empty() {
        l.push(row![text(format!("今天还会更新 {} 部", soon.len())).px(12.).semi().color(t.faint).lines(1)].pads(0., 14.).h(32.));
        l.extend(soon.into_iter().map(|r| line_of(t, r, wide).alpha(0.75)));
    }
    group(t, l)
}

/// 更早的日子：一天一行小标签。
fn small(t: &Theme, d: &Value) -> El {
    let l: Vec<El> = d.l("rows").iter().map(|r| {
        let id = r.s("show").to_string();
        let c = match r.s("state") {
            "ready" => t.accent,
            "error" => t.bad,
            _ => t.warn,
        };
        let tip = format!("{}　第 {} 集{}　{}", r.s("clock"), r.s("eps"), if r.b("late") { "（补齐）" } else { "" }, match r.s("state") {
            "ready" => "可以看了",
            "sub" => "还缺字幕",
            "down" => "下载中",
            _ => "出错了",
        });
        row![text(r.s("name")).px(13.).lines(1).max_w(260.), text(r.s("eps")).px(12.5).semi().color(c).lines(1)].gap(7.).pads(0., 10.).h(28.).r(7.).bg(t.fill).over(t.hover).tip(&tip).on(move |a| a.open_show(&id))
    }).collect();
    row![text(d.s("title")).px(13.).color(t.soft).lines(1).w(112.).own(At::Start).shift(4.), row![l].gap(6.).wrap().grow()].gap(10.).pads(9., 14.).min_h(46.)
}

pub fn view(a: &mut App) -> El {
    let t = a.ui.theme;
    let s = a.state.clone();
    let days = s.l("days");
    let set = row![dim(&t, s.s("dayNote")).lines(1), link(&t, "调整", |a| a.settings(settings::GENERAL)).px(12.5)].gap(9.);
    let top = bar(a, "更新表", vec![set]);
    if s.l("shows").is_empty() || days.len() < 2 {
        return col![top, col![empty(&t, Icon::Days, "还没有更新记录", "追了番以后，每天下好的新集数会按天列在这里")].grow_h().just_mid()];
    }
    let w = a.ui.size.0 - 225. - 48.;
    let two = w >= 760.;
    let cw = if two { ((w - 14.) / 2.).floor() } else { w };
    let last = big(&t, &days[1], "昨天", "今天看", true).w(cw).own(At::Start);
    let now = big(&t, &days[0], "今天", "明天看", false).w(cw).own(At::Start);
    let pair = if two { row![last, now].gap(14.) } else { col![last, now].gap(14.) };
    let old: Vec<El> = days.iter().skip(2).map(|d| small(&t, d)).collect();
    let old = (!old.is_empty()).then(|| col![head(&t, "前几天", ""), group(&t, old)].gap(8.));
    col![top, col![pair, old].gap(20.).scroll("days").grow_h().trbl(4., 24., 24., 24.)]
}
