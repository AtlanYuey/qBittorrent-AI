//! 各个页面。
use crate::app::*;
use crate::el::*;
use crate::gfx::*;
use crate::icons::Icon;
use crate::json::*;
use crate::link::Link;
use crate::logo::logo;
use crate::os;
use crate::widgets::*;
use crate::{col, row, stack};
use serde_json::Value;

pub mod ai;
pub mod chat;
pub mod days;
pub mod events;
pub mod guide;
pub mod seen;
pub mod settings;
pub mod shows;
pub mod subs;

/// 顶部一条的高度。右上角的窗口按钮和它一样高。
pub const BAR: f32 = 48.;
const CAP: f32 = 46.;
/// 侧栏从上到下的顺序，Ctrl+1 到 Ctrl+5 也按它。
pub const NAV: [Page; 5] = [Page::Days, Page::Shows, Page::Chat, Page::Events, Page::Settings];
pub const CAPS: f32 = CAP * 3.;

pub fn root(a: &mut App) -> El {
    let t = a.ui.theme;
    let body = if a.guide { guide::view(a) } else { shell(a) };
    let mut root = stack![body.full()].full();
    let sheets = a.sheets.clone();
    for (i, s) in sheets.iter().enumerate() {
        let k = a.ui.ease_from(&format!("sheet:{}", s.key), 0., 1.);
        let v = (s.view)(a);
        let h = a.ui.size.1 - 60.;
        let w = s.w.min(a.ui.size.0 - 60.);
        let e = col![v].w(w).max_h(h).bg(t.float).r(8.).line(t.line).shade(34.).clip().block().alpha(k).shift((1. - k) * 14.);
        root.kids.push(stack![e].full().bg(rgb(0).a(if t.dark { 0.45 } else { 0.24 } * k)).block().name(if i + 1 == sheets.len() { "sheet" } else { "" }));
    }
    root.kids.push(caps(a));
    if let Some(m) = menu(a) {
        root.kids.push(m);
    }
    if let Some(e) = tooltip(a) {
        root.kids.push(e);
    }
    let toasts: Vec<El> = a.toasts.iter().map(|x| (x.text.clone(), x.bad, x.id)).collect::<Vec<_>>().into_iter().map(|(s, bad, id)| {
        let k = a.ui.ease_from(&format!("toast:{id}"), 0., 1.);
        let i = if bad { icon(Icon::Alert, 17., t.warn) } else { icon(Icon::Check, 17., t.good) };
        row![i, text(s).max_w(520.)].gap(9.).pads(9., 15.).r(8.).bg(t.float).line(t.line).shade(16.).alpha(k).shift((1. - k) * 10.).own(At::Center)
    }).collect();
    if !toasts.is_empty() {
        root.kids.push(col![toasts].gap(8.).abs(20., NAN, 20., 88.));
    }
    root
}

fn menu(a: &mut App) -> Option<El> {
    let t = a.ui.theme;
    let m = a.menu.as_ref()?;
    let (at, right, items) = (m.at, m.right, m.items.clone());
    let k = a.ui.ease_from("menu", 0.3, 1.);
    let red = rgb(if t.dark { 0xff6259 } else { 0xc42b1c }); // 主题里的 bad 在深色下偏粉，这里要一眼看出是红的
    let any_icon = items.iter().any(|i| i.icon.is_some() || i.on);
    let long = items.len() > 14;
    let kids: Vec<El> = items.into_iter().map(|i| {
        let c = if i.bad { red } else { t.text };
        let mark = if i.on { icon(Icon::Check, 14., t.accent) } else if let Some(x) = i.icon { icon(x, 15., if i.bad { red } else { t.soft }) } else { row![].w(14.) };
        let act = i.act.clone();
        row![any_icon.then(|| row![mark].w(16.).middle()), text(i.text).lines(1).color(c)].gap(8.).pads(0., 10.).h(28.).r(4.).over(t.hover).on(move |a| {
            a.menu = None;
            act(a);
        })
    }).collect();
    let n = kids.len() as f32;
    let h = (n * 28. + 10.).min(if long { 420. } else { 1000. });
    let below = at.bottom() + 5. + h < a.ui.size.1 - 8.;
    let top = if below { at.bottom() + 5. } else { (at.y - 5. - h).max(8.) };
    let mut p = col![kids].pad(4.).r(8.).bg(t.float).line(t.line).shade(16.).block().alpha(k).min_w(at.w.max(150.)).max_w(420.);
    if long {
        p = p.scroll("menu").h(h);
    }
    let p = if right { p.abs(NAN, top, a.ui.size.0 - at.right(), NAN) } else { p.abs(at.x.min(a.ui.size.0 - 200.), top, NAN, NAN) };
    Some(stack![p].full().block().on(|a| a.menu = None))
}

fn tooltip(a: &mut App) -> Option<El> {
    let t = a.ui.theme;
    if a.menu.is_some() || a.ui.drag != Drag::None {
        return None;
    }
    let (x, y) = a.ui.mouse;
    let e = a.tree.find(x, y)?;
    if e.tip.is_empty() {
        return None;
    }
    let (r, s) = (e.r, e.tip.clone());
    let up = r.bottom() + 40. > a.ui.size.1;
    let b = text(s).px(12.).lines(1).color(t.text).pads(3., 8.).r(4.).bg(t.float).line(t.line).shade(8.);
    let (mid, w) = (r.center().0, a.ui.size.0);
    let y = if up { r.y - 32. } else { r.bottom() + 6. };
    let wide = 300.;
    Some(row![b].at_end().abs(NAN, y, NAN, NAN).w(wide).h(26.).shift(0.).own(At::Start)).map(|mut e| {
        e.just = At::Center;
        let l = (mid - wide / 2.).max(4.).min(w - wide - 4.);
        if mid - wide / 2. < 4. {
            e.just = At::Start;
        } else if mid + wide / 2. > w - 4. {
            e.just = At::End;
        }
        e.abs = Some([l, y, NAN, NAN]);
        e
    })
}

/// 右上角的最小化、最大化、关闭。
fn caps(a: &App) -> El {
    let t = a.ui.theme;
    let (mx, my) = a.ui.mouse;
    let hot = |i: f32| {
        let l = a.ui.size.0 - CAP * i;
        (0. ..BAR).contains(&my) && (l..l + CAP).contains(&mx)
    };
    let max = a.ui.max;
    let one = |i: f32, name: &'static str, f: fn(&mut App)| {
        let red = name == "close" && hot(i);
        let c = if red { rgb(0xffffff) } else if a.ui.active || hot(i) { t.text } else { t.faint };
        let mark = draw(move |v, r, al| {
            let c = c.fade(al);
            let (l, p, r, b) = (r.x, r.y, r.right(), r.bottom());
            match name {
                "min" => v.fill(rect(l, (p + b) / 2. - 0.5, r - l, 1.), 0., c),
                "max" if max => {
                    v.stroke(rect(l + 0.5, p + 2.5, 7., 7.), 1.5, 1., c);
                    let k = 24. / 10.;
                    v.path(&[Seg::Move(2.9 * k, 0.5 * k), Seg::Line(8.2 * k, 0.5 * k), Seg::Cubic(9. * k, 0.5 * k, 9.5 * k, k, 9.5 * k, 1.8 * k), Seg::Line(9.5 * k, 7.1 * k)], rect(l, p, 10., 10.), 1., c);
                }
                "max" => v.stroke(rect(l + 0.5, p + 0.5, r - l - 1., b - p - 1.), 1.5, 1., c),
                _ => {
                    v.path(&[Seg::Move(0.8, 0.8), Seg::Line(23.2, 23.2)], rect(l, p, r - l, b - p), 1.05, c);
                    v.path(&[Seg::Move(23.2, 0.8), Seg::Line(0.8, 23.2)], rect(l, p, r - l, b - p), 1.05, c);
                }
            }
        });
        let e = row![mark.size(10., 10.)].size(CAP, BAR).middle().on(f).name(name);
        if red { e.bg(rgb(0xc42b1c)) } else { e.over(t.hover) }
    };
    row![one(3., "min", |_| os::minimize()), one(2., "max", |_| os::maximize()), one(1., "close", |_| os::quit())].abs(NAN, 0., 0., NAN)
}

/// 选中项左边的小竖条，换页时滑过去。
pub fn pill(a: &mut App, key: &str, at: usize, step: f32, h: f32, (x, top): (f32, f32)) -> El {
    let c = a.ui.theme.accent;
    let y = a.ui.ease(key, at as f32 * step + (h - 16.) / 2.);
    row![].size(3., 16.).r(1.5).bg(c).abs(x, y + top, NAN, NAN)
}

/// 页面顶部的一条，可以拖动窗口。
pub fn bar(a: &App, title: &str, more: Vec<El>) -> El {
    let _ = a;
    row![text(title).px(15.).semi().lines(1).grow(), more].gap(8.).h(BAR).trbl(0., CAPS + 8., 0., 24.).grab()
}

fn shell(a: &mut App) -> El {
    let t = a.ui.theme;
    let s = a.state.clone();
    let page = a.page;
    let down: usize = s.l("shows").iter().map(|x| x.l("eps").iter().filter(|e| e.s("state") == "downloading").count()).sum();
    let nav = |i: Icon, name: &str, p: Page, badge: String| {
        let on = page == p || (p == Page::Shows && page == Page::Show);
        let c = if on { t.accent } else { t.soft };
        row![icon(i, 18., c), text(name).lines(1).color(t.text).grow(), (!badge.is_empty()).then(|| text(badge).px(12.).color(t.soft))]
            .gap(10.).pads(0., 10.).h(32.).r(4.).bg(if on { t.hover } else { t.tint.a(0.) }).over(t.hover).on(move |a| a.go(p))
    };
    let at = NAV.iter().position(|p| *p == if page == Page::Show { Page::Shows } else { page }).unwrap_or(0);
    let mark = pill(a, "nav", at, 34., 32., (12., 4.));
    let shows = s.l("shows");
    // 更新了还没看的排在上面；看过的、还没更新的收进“等更新”。
    let (new, mut rest): (Vec<&Value>, Vec<&Value>) = shows.iter().partition(|x| !seen::fresh(x).is_empty());
    rest.retain(|x| !x.b("finished"));
    rest.sort_by_key(|x| (x.b("paused"), seen::order(x)));
    let open = a.prefs.rest;
    let mut list = vec![];
    if !new.is_empty() {
        list.push(text(format!("没看的 {}", new.len())).px(12.).semi().color(t.faint).trbl(14., 0., 6., 10.));
    }
    let (k, n) = (new.len(), rest.len());
    for (i, x) in new.into_iter().chain(rest).enumerate() {
        if i == k {
            let e = row![text(format!("等更新 {n}")).px(12.).semi().color(t.faint).grow(), icon(if open { Icon::Above } else { Icon::Down }, 12., t.faint)];
            let e = e.pads(0., 10.).h(28.).r(4.).over(t.hover).on(|a| {
                a.prefs.rest = !a.prefs.rest;
                a.prefs.save();
            });
            list.push(col![e].trbl(8., 0., 2., 0.));
        }
        if i >= k && !open {
            break;
        }
        let id = x.s("id").to_string();
        let on = page == Page::Show && a.show_id == id;
        let live = x.l("eps").iter().any(|e| e.s("state") == "downloading");
        let i2 = id.clone();
        let count = seen::fresh(x).iter().filter(|e| e.s("state") == "done").count();
        let end = if i >= k {
            text(seen::next(x)).px(11.).color(t.faint).lines(1)
        } else if live {
            row![].size(6., 6.).r(3.).bg(t.accent)
        } else {
            text(count.max(1).to_string()).px(11.).lh(16.).semi().color(t.accent).lines(1).bg(t.accent.a(0.14)).pads(0., 6.).r(8.)
        };
        list.push(row![cover(&t, x.s("image"), 20., 28., 3.), text(x.s("name")).px(13.).lines(1).grow().color(if x.b("paused") { t.faint } else if i >= k { t.soft } else { t.text }), end]
            .gap(9.).pads(0., 10.).h(36.).r(4.).bg(if on { t.hover } else { t.tint.a(0.) }).over(t.hover).on(move |a| a.open_show(&id)).alt(move |a| {
                let l = seen::show_menu(a, &i2);
                a.popup(l);
            }));
    }
    let side = col![
        row![logo(20.), text(NAME).px(13.).semi().lines(1)].gap(10.).h(BAR).trbl(0., 0., 0., 21.).grab(),
        stack![col![
            nav(Icon::Days, "最近更新", Page::Days, String::new()),
            nav(Icon::Shows, "我的追番", Page::Shows, if shows.is_empty() { String::new() } else { shows.len().to_string() }),
            nav(Icon::Chat, "添加番剧", Page::Chat, String::new()),
            nav(Icon::Pulse, "运行记录", Page::Events, if down > 0 { format!("↓ {down}") } else { String::new() }),
            nav(Icon::Gear, "设置", Page::Settings, String::new()),
        ].gap(2.).own(At::Stretch).grow(), mark].trbl(4., 12., 2., 12.),
        col![list].gap(1.).trbl(0., 12., 8., 12.).scroll("side").grow_h(),
        status(a),
    ].w(224.).bg(t.side);
    let main = match page {
        Page::Chat => chat::view(a),
        Page::Days => days::view(a),
        Page::Shows => shows::list(a),
        Page::Show => shows::detail(a),
        Page::Events => events::view(a),
        Page::Settings => settings::view(a),
    };
    // 右边让出窗口按钮的位置。
    let lost = match &a.link {
        Link::Lost(m) => Some(row![spin(15., t.warn), text(m).px(13.).grow()].gap(9.).trbl(8., 150., 8., 16.).bg(t.warn.a(0.13))),
        Link::Denied(m) => Some(row![icon(Icon::Alert, 16., t.bad), text(m).px(13.).grow(), btn(&t, "重新配对").on(guide::again)].gap(9.).trbl(6., 150., 6., 16.).bg(t.bad.a(0.12))),
        _ => None,
    };
    let edge = row![row![].bg(t.line).grow()].w(1.).bg(t.page).stretch();
    row![side, edge, col![lost, main.full()].bg(t.page).grow()].stretch()
}

/// 侧栏底部：主端是谁、qBittorrent 和 Telegram 的状态。
fn status(a: &mut App) -> El {
    let t = a.ui.theme;
    let s = a.state.clone();
    let on = a.link == Link::On;
    let dot = |c: Color| row![].size(7., 7.).r(3.5).bg(c);
    let small = |c: Color, label: &str, sec: usize| row![dot(c), text(label).px(12.).lh(17.).lines(1).color(t.soft)].gap(7.).pads(3., 10.).r(6.).over(t.hover).on(move |a| a.settings(sec));
    let mut l = vec![];
    if on && !s.is_null() {
        let q = s.at("health");
        let (c, m) = if !q.s("qbError").is_empty() { (t.bad, "qBittorrent 没连上".to_string()) } else if q.s("qb").is_empty() { (t.faint, "正在连接 qBittorrent".into()) } else { (t.good, format!("qBittorrent {}", q.s("qb"))) };
        l.push(small(c, &m, settings::QB));
        let (c, m) = match s.at("tg").s("state") {
            "ready" => (t.good, "Telegram 已登录"),
            "error" => (t.bad, "Telegram 连不上"),
            "connecting" => (t.faint, "正在连接 Telegram"),
            _ => (t.warn, "Telegram 未登录"),
        };
        l.push(small(c, m, settings::TG));
        let bad = q.at("sites").as_object().map_or(0, |o| o.len());
        if bad > 0 {
            l.push(small(t.bad, &format!("{bad} 个资源站连不上"), settings::SOURCE));
        }
    }
    let name = if a.is_host() { "本机是主端".to_string() } else { format!("主端：{}", a.host_name()) };
    let i = if a.is_host() { Icon::Host } else { Icon::Laptop };
    let sub = match a.link {
        Link::On => None,
        Link::Wait => Some("正在连接…"),
        _ => Some("没有连上"),
    };
    col![
        row![].h(1.).bg(t.line),
        col![l, row![icon(i, 15., t.soft), text(name).px(12.).lh(17.).lines(1).color(t.soft).grow(), sub.map(|s| text(s).px(12.).color(t.warn).lines(1))].gap(7.).pads(3., 9.).r(6.).over(t.hover).on(|a| a.settings(settings::DEVICE))].trbl(7., 12., 10., 12.)
    ]
}
