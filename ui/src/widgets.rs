//! 常用控件。
use crate::app::{App, Item};
use crate::el::*;
use crate::gfx::*;
use crate::icons::Icon;
use crate::theme::Theme;
use crate::{col, row, stack};
use std::rc::Rc;

pub const NAN: f32 = f32::NAN;

pub fn btn(t: &Theme, label: &str) -> El {
    row![text(label).lines(1).color(t.text)].pads(0., 14.).h(30.).r(4.).bg(t.ctl).line(t.line).over(t.hover).middle()
}
pub fn main_btn(t: &Theme, label: &str) -> El {
    row![text(label).lines(1).semi().color(t.on_accent)].pads(0., 16.).h(30.).r(4.).bg(t.accent).over(rgb(0xffffff).a(0.12)).middle()
}
pub fn bad_btn(label: &str) -> El {
    row![text(label).lines(1).semi().color(rgb(0xffffff))].pads(0., 16.).h(30.).r(4.).bg(rgb(0xc42b1c)).over(rgb(0xffffff).a(0.12)).middle()
}
/// 前面带图标的按钮。
pub fn icon_btn(t: &Theme, i: Icon, label: &str) -> El {
    row![icon(i, 15., t.soft), text(label).lines(1)].gap(6.).trbl(0., 13., 0., 10.).h(30.).r(4.).bg(t.ctl).line(t.line).over(t.hover).middle()
}
/// 和普通按钮一样有底色，但只有“更多”图标，点了弹出菜单。
pub fn more_btn(t: &Theme) -> El {
    row![icon(Icon::More, 16., t.soft)].size(34., 30.).r(4.).bg(t.ctl).line(t.line).over(t.hover).middle().tip("更多")
}
/// 只有图标的小按钮。
pub fn tool(t: &Theme, i: Icon, tip: &str) -> El {
    row![icon(i, 16., t.soft)].size(28., 28.).r(4.).over(t.hover).middle().tip(tip)
}
pub fn link(t: &Theme, label: &str, on: impl Fn(&mut App) + 'static) -> El {
    text(label).color(t.accent).lines(1).link(on)
}
/// 按钮正在处理时换成转圈。
pub fn wait(e: El, busy: bool, t: &Theme) -> El {
    if !busy {
        return e;
    }
    let mut e = e.disabled(true);
    e.kids.insert(0, spin(13., t.text));
    e.gap = 7.;
    e
}
pub fn tag(label: &str, c: Color) -> El {
    text(label).px(11.5).lh(18.).semi().color(c).lines(1).bg(c.a(0.13)).pads(0., 7.).r(4.)
}
pub fn dim(t: &Theme, s: impl Into<String>) -> El {
    text(s).px(12.5).color(t.soft)
}
pub fn switch(a: &mut App, key: &str, on: bool) -> El {
    let t = a.ui.theme;
    let k = a.ui.ease(&format!("sw:{key}"), on as i32 as f32);
    // 关：描边加小圆点；开：填满强调色。
    draw(move |c, r, al| {
        c.fill(r, r.h / 2., t.accent.fade(k * al));
        if k < 1. {
            c.stroke(rect(r.x + 0.5, r.y + 0.5, r.w - 1., r.h - 1.), r.h / 2. - 0.5, 1., t.faint.fade((1. - k) * al));
        }
        let d = 12.;
        let x = r.x + 4. + k * (r.w - 8. - d);
        c.fill(rect(x, r.y + (r.h - d) / 2., d, d), d / 2., t.soft.mix(t.on_accent, k).fade(al));
    })
    .size(40., 20.)
}
pub fn check(t: &Theme, on: bool, label: &str) -> El {
    let b = if on {
        row![icon(Icon::Check, 12., t.on_accent)].bg(t.accent)
    } else {
        row![].bg(t.field).line(t.edge)
    };
    row![b.size(17., 17.).r(4.).middle(), text(label).grow()].gap(8.)
}
pub fn meter(t: &Theme, v: f32) -> El {
    let (bg, fg) = (t.fill, t.accent);
    draw(move |c, r, al| {
        c.fill(r, r.h / 2., bg.fade(al));
        if v > 0. {
            c.fill(rect(r.x, r.y, (r.w * v.min(1.)).max(r.h), r.h), r.h / 2., fg.fade(al));
        }
    })
    .h(4.)
}
/// 单行输入框。
pub fn input(t: &Theme, key: &str) -> El {
    field(key).pads(5., 10.).r(4.).bg(t.field).line(t.line).grow()
}
/// 分段选择。
pub fn tabs(a: &mut App, key: &str, names: &[String], now: usize, on: impl Fn(&mut App, usize) + 'static) -> El {
    let t = a.ui.theme;
    let on = Rc::new(on);
    let kids: Vec<El> = names
        .iter()
        .enumerate()
        .map(|(i, n)| {
            let on = on.clone();
            let e = row![text(n).lines(1).px(13.).color(if i == now { t.text } else { t.soft })].pads(0., 14.).h(26.).r(4.).middle().on(move |a| on(a, i));
            if i == now { e.bg(if t.dark { rgb(0xffffff).a(0.13) } else { rgb(0xffffff) }).line(t.line) } else { e.over(t.hover) }
        })
        .collect();
    row![kids].gap(2.).pad(2.).r(6.).bg(t.fill.fade(0.7)).name(key).hug()
}
/// 弹出式选择。
pub fn select(t: &Theme, label: &str, items: impl Fn(&mut App) -> Vec<Item> + 'static) -> El {
    row![text(label).lines(1).grow(), icon(Icon::Down, 12., t.soft)].gap(8.).trbl(0., 9., 0., 12.).h(30.).r(4.).bg(t.ctl).line(t.line).over(t.hover).on(move |a| {
        let l = items(a);
        a.popup(l);
    })
}
pub fn item(text: &str, act: impl Fn(&mut App) + 'static) -> Item {
    Item { icon: None, text: text.into(), on: false, bad: false, act: Rc::new(act) }
}
impl Item {
    pub fn icon(mut self, i: Icon) -> Item {
        self.icon = Some(i);
        self
    }
    pub fn tick(mut self, on: bool) -> Item {
        self.on = on;
        self
    }
    /// 红色，用在删东西的操作上。
    pub fn bad(mut self) -> Item {
        self.bad = true;
        self
    }
}
pub fn card(t: &Theme) -> El {
    col![].bg(t.card).r(8.).line(t.line)
}
/// 分组卡片：每行之间有细线。
pub fn group(t: &Theme, rows: Vec<El>) -> El {
    let mut e = card(t);
    for (i, mut r) in rows.into_iter().enumerate() {
        if r.radius == 0. {
            r.inset = 4.;
        }
        if i > 0 {
            e.kids.push(col![row![].h(1.).bg(t.line).grow()].trbl(0., 14., 0., 14.));
        }
        e.kids.push(r);
    }
    e
}
/// 设置里的一行：左边标题和说明，右边控件。
pub fn line(t: &Theme, title: &str, note: &str, ctl: El) -> El {
    let l = col![text(title), (!note.is_empty()).then(|| dim(t, note))].gap(1.).grow().min_w(120.);
    row![l, ctl].gap(16.).pads(10., 14.).min_h(48.)
}
pub fn head(t: &Theme, title: &str, note: &str) -> El {
    col![text(title).px(15.).semi(), (!note.is_empty()).then(|| dim(t, note))].gap(2.).trbl(0., 2., 0., 2.)
}
pub fn cover(t: &Theme, url: &str, w: f32, h: f32, r: f32) -> El {
    let bg = row![icon(Icon::Shows, w * 0.3, t.faint)].bg(t.fill).r(r).middle().full();
    if url.is_empty() {
        return stack![bg].size(w, h);
    }
    stack![bg, img(format!("cover:{url}"), Fit::Cover).full().r(r)].size(w, h)
}
/// 一行提示：图标加文字。
pub fn tip(t: &Theme, i: Icon, c: Color, s: &str) -> El {
    row![icon(i, 16., c).own(At::Start).shift(2.), text(s).px(13.).color(t.text).grow()].gap(9.).pads(9., 12.).r(6.).bg(c.a(0.1))
}
pub fn empty(t: &Theme, i: Icon, title: &str, note: &str) -> El {
    col![icon(i, 40., t.faint).own(At::Center), text(title).px(15.).semi().mid(), text(note).color(t.soft).mid().max_w(420.).own(At::Center)].gap(8.).pads(50., 20.)
}
/// 弹窗的标准样子：标题、内容、底部按钮。
/// 弹窗的内容。按 Windows 的习惯，确定在左，取消在最右。
pub fn panel(title: &str, body: El, mut foot: Vec<El>) -> El {
    foot.reverse();
    let foot = (!foot.is_empty()).then(|| row![foot].gap(8.).at_end());
    col![text(title).px(16.).semi(), body, foot].gap(14.).pad(20.)
}
/// 询问一句话，可以带一个勾选框。
pub fn ask(a: &mut App, title: &str, note: &str, ok: &str, bad: bool, tick: Option<&str>, f: impl Fn(&mut App, bool) + 'static) {
    let (title, note, ok, tick, f) = (title.to_string(), note.to_string(), ok.to_string(), tick.map(|s| s.to_string()), Rc::new(f));
    a.flag = false;
    a.sheet("ask", 400., move |a| {
        let t = a.ui.theme;
        let f = f.clone();
        let go = if bad { bad_btn(&ok) } else { main_btn(&t, &ok) }.on(move |a| {
            let v = a.flag;
            a.close();
            f(a, v);
        });
        let tick = tick.as_ref().map(|s| check(&t, a.flag, s).on(|a| a.flag = !a.flag));
        panel(&title, col![(!note.is_empty()).then(|| text(&note).color(t.soft)), tick].gap(12.), vec![btn(&t, "取消").on(|a| a.close()), go])
    });
}
