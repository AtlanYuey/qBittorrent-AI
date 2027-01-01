//! 界面元素：声明式地搭出一棵树，再排版、绘制、命中检测。每次重绘都重新搭一遍，状态放在 Ui 里。
use crate::app::App;
use crate::edit::Edit;
use crate::gfx::*;
use crate::icons::Icon;
use crate::theme::Theme;
use std::collections::HashMap;
use std::rc::Rc;
use std::time::Instant;

pub type Act = Rc<dyn Fn(&mut App)>;

#[derive(Clone, Copy, PartialEq)]
pub enum Len {
    Auto,
    Px(f32),
    Grow(f32),
}

#[derive(Clone, Copy, PartialEq)]
pub enum Dir {
    Row,
    Col,
    Stack,
}

#[derive(Clone, Copy, PartialEq)]
pub enum At {
    Start,
    Center,
    End,
    Stretch,
}

pub struct Txt {
    pub s: String,
    pub f: Font,
    pub c: Color,
    pub lines: usize,
    pub center: bool,
    pub underline: bool,
}

pub struct Field {
    pub key: String,
    pub hint: String,
    pub pass: bool,
    pub lines: usize,
    pub f: Font,
    pub enter: Option<Act>,
}

pub enum Kind {
    Box,
    Text(Txt),
    Icon(Icon, f32, Color, bool),
    Img(String, Fit),
    Field(Field),
    Spin(Color),
    Draw(Rc<dyn Fn(&mut dyn Canvas, Rect, f32)>),
}

pub struct El {
    pub dir: Dir,
    pub w: Len,
    pub h: Len,
    pub min: (f32, f32),
    pub max: (f32, f32),
    pub pad: [f32; 4], // 上右下左
    pub gap: f32,
    pub align: At,
    pub just: At,
    pub own: Option<At>,
    pub wrap: bool,
    pub bg: Color,
    pub over: Color, // 鼠标悬停时叠加的颜色
    pub inset: f32,  // 悬停的底色往里收多少，成为一块圆角
    pub radius: f32,
    pub line: (f32, Color),
    pub shade: f32,
    pub kind: Kind,
    pub kids: Vec<El>,
    pub scroll: Option<String>,
    pub stick: bool,
    pub on: Option<Act>,
    pub alt: Option<Act>, // 右键
    pub grab: bool,
    pub group: bool,
    pub reveal: bool,
    pub block: bool,
    pub clip: bool,
    pub hand: bool,
    pub off: bool,
    pub tip: String,
    pub name: String,
    pub abs: Option<[f32; 4]>, // 左上右下，NaN 表示不限
    pub alpha: f32,
    pub dy: f32,
    pub r: Rect,
    pub vis: Rect,
    pub id: u32,
    memo: Vec<(f32, (f32, f32))>,
}

pub trait Kids {
    fn put(self, v: &mut Vec<El>);
}
impl Kids for El {
    fn put(self, v: &mut Vec<El>) {
        v.push(self)
    }
}
impl Kids for Option<El> {
    fn put(self, v: &mut Vec<El>) {
        v.extend(self)
    }
}
impl Kids for Vec<El> {
    fn put(self, v: &mut Vec<El>) {
        v.extend(self)
    }
}

#[macro_export]
macro_rules! row { ($($k:expr),* $(,)?) => {{ #[allow(unused_mut)] let mut e = $crate::el::new($crate::el::Dir::Row); $($crate::el::Kids::put($k, &mut e.kids);)* e }}; }
#[macro_export]
macro_rules! col { ($($k:expr),* $(,)?) => {{ #[allow(unused_mut)] let mut e = $crate::el::new($crate::el::Dir::Col); $($crate::el::Kids::put($k, &mut e.kids);)* e }}; }
#[macro_export]
macro_rules! stack { ($($k:expr),* $(,)?) => {{ #[allow(unused_mut)] let mut e = $crate::el::new($crate::el::Dir::Stack); $($crate::el::Kids::put($k, &mut e.kids);)* e }}; }

const NONE: Color = Color { r: 0., g: 0., b: 0., a: 0. };

pub fn new(dir: Dir) -> El {
    El {
        dir,
        w: Len::Auto,
        h: Len::Auto,
        min: (0., 0.),
        max: (f32::INFINITY, f32::INFINITY),
        pad: [0.; 4],
        gap: 0.,
        align: if dir == Dir::Col { At::Stretch } else { At::Center },
        just: if dir == Dir::Stack { At::Center } else { At::Start },
        own: None,
        wrap: false,
        bg: NONE,
        over: NONE,
        inset: 0.,
        radius: 0.,
        line: (0., NONE),
        shade: 0.,
        kind: Kind::Box,
        kids: vec![],
        scroll: None,
        stick: false,
        on: None,
        alt: None,
        grab: false,
        group: false,
        reveal: false,
        block: false,
        clip: false,
        hand: false,
        off: false,
        tip: String::new(),
        name: String::new(),
        abs: None,
        alpha: 1.,
        dy: 0.,
        r: Rect::default(),
        vis: Rect::default(),
        id: 0,
        memo: vec![],
    }
}

pub fn text(s: impl Into<String>) -> El {
    let f = Font { size: 13.5, lh: 20., semi: false };
    El { kind: Kind::Text(Txt { s: s.into(), f, c: NONE, lines: 0, center: false, underline: false }), ..new(Dir::Row) }
}

pub fn icon(i: Icon, size: f32, c: Color) -> El {
    El { kind: Kind::Icon(i, (size / 24. * 1.75).max(1.25), c, false), w: Len::Px(size), h: Len::Px(size), ..new(Dir::Row) }
}

pub fn solid(i: Icon, size: f32, c: Color) -> El {
    El { kind: Kind::Icon(i, 0., c, true), w: Len::Px(size), h: Len::Px(size), ..new(Dir::Row) }
}

pub fn img(key: impl Into<String>, fit: Fit) -> El {
    El { kind: Kind::Img(key.into(), fit), ..new(Dir::Row) }
}

pub fn spin(size: f32, c: Color) -> El {
    El { kind: Kind::Spin(c), w: Len::Px(size), h: Len::Px(size), ..new(Dir::Row) }
}

pub fn draw(f: impl Fn(&mut dyn Canvas, Rect, f32) + 'static) -> El {
    El { kind: Kind::Draw(Rc::new(f)), ..new(Dir::Row) }
}

pub fn space() -> El {
    new(Dir::Row).grow()
}

pub fn field(key: impl Into<String>) -> El {
    let f = Font { size: 13.5, lh: 20., semi: false };
    El { kind: Kind::Field(Field { key: key.into(), hint: String::new(), pass: false, lines: 1, f, enter: None }), ..new(Dir::Row) }
}

macro_rules! set { ($($n:ident($($a:ident: $t:ty),*) $s:ident => $b:expr;)*) => { $(pub fn $n(mut self, $($a: $t),*) -> El { let $s = &mut self; $b; self })* }; }

impl El {
    set! {
        w(v: f32) s => s.w = Len::Px(v);
        h(v: f32) s => s.h = Len::Px(v);
        size(a: f32, b: f32) s => { s.w = Len::Px(a); s.h = Len::Px(b) };
        grow() s => s.w = Len::Grow(1.);
        grow_h() s => s.h = Len::Grow(1.);
        full() s => { s.w = Len::Grow(1.); s.h = Len::Grow(1.) };
        min_w(v: f32) s => s.min.0 = v;
        min_h(v: f32) s => s.min.1 = v;
        max_w(v: f32) s => s.max.0 = v;
        max_h(v: f32) s => s.max.1 = v;
        pad(v: f32) s => s.pad = [v; 4];
        pads(y: f32, x: f32) s => s.pad = [y, x, y, x];
        trbl(t: f32, r: f32, b: f32, l: f32) s => s.pad = [t, r, b, l];
        gap(v: f32) s => s.gap = v;
        wrap() s => s.wrap = true;
        stretch() s => s.align = At::Stretch;
        middle() s => { s.align = At::Center; s.just = At::Center };
        at_end() s => s.just = At::End;
        own(a: At) s => s.own = Some(a);
        hug() s => s.own = Some(At::Start);
        bg(c: Color) s => s.bg = c;
        over(c: Color) s => s.over = c;
        r(v: f32) s => s.radius = v;
        line(c: Color) s => s.line = (1., c);
        shade(v: f32) s => s.shade = v;
        clip() s => s.clip = true;
        group() s => s.group = true;
        reveal() s => s.reveal = true;
        block() s => s.block = true;
        grab() s => s.grab = true;
        tip(t: &str) s => s.tip = t.into();
        name(t: &str) s => s.name = t.into();
        alpha(v: f32) s => s.alpha = v;
        shift(v: f32) s => s.dy = v;
        stick() s => s.stick = true;
        abs(l: f32, t: f32, r: f32, b: f32) s => s.abs = Some([l, t, r, b]);
    }
    pub fn scroll(mut self, key: impl Into<String>) -> El {
        self.scroll = Some(key.into());
        self.clip = true;
        self
    }
    pub fn on(mut self, f: impl Fn(&mut App) + 'static) -> El {
        self.on = Some(Rc::new(f));
        self
    }
    /// 点右键时做什么，一般是弹出菜单。
    pub fn alt(mut self, f: impl Fn(&mut App) + 'static) -> El {
        self.alt = Some(Rc::new(f));
        self
    }
    pub fn disabled(mut self, v: bool) -> El {
        if v {
            self.off = true;
            self.alpha = 0.45;
            self.on = None;
            self.over = NONE;
        }
        self
    }
    fn txt(mut self, f: impl Fn(&mut Txt)) -> El {
        if let Kind::Text(t) = &mut self.kind {
            f(t);
        }
        self
    }
    pub fn px(mut self, size: f32) -> El {
        match &mut self.kind {
            Kind::Text(t) => (t.f.size, t.f.lh) = (size, (size * 1.48).round()),
            Kind::Field(t) => (t.f.size, t.f.lh) = (size, (size * 1.48).round()),
            _ => {}
        }
        self
    }
    pub fn semi(self) -> El {
        self.txt(|t| t.f.semi = true)
    }
    pub fn color(self, c: Color) -> El {
        self.txt(|t| t.c = c)
    }
    pub fn lines(self, n: usize) -> El {
        self.txt(|t| t.lines = n)
    }
    pub fn mid(self) -> El {
        self.txt(|t| t.center = true)
    }
    pub fn lh(self, v: f32) -> El {
        self.txt(|t| t.f.lh = v)
    }
    fn fld(mut self, f: impl FnOnce(&mut Field)) -> El {
        if let Kind::Field(t) = &mut self.kind {
            f(t);
        }
        self
    }
    pub fn hint(self, s: &str) -> El {
        self.fld(|f| f.hint = s.into())
    }
    pub fn pass(self) -> El {
        self.fld(|f| f.pass = true)
    }
    pub fn multi(self, n: usize) -> El {
        self.fld(|f| f.lines = n)
    }
    pub fn enter(self, a: impl Fn(&mut App) + 'static) -> El {
        self.fld(|f| f.enter = Some(Rc::new(a)))
    }
    pub fn link(self, on: impl Fn(&mut App) + 'static) -> El {
        let mut e = self.on(on);
        e.hand = true;
        e
    }
}

#[derive(Default, Clone, Copy)]
pub struct Scroll {
    pub y: f32,
    pub want: f32,
    pub max: f32,
    pub view: f32,
    ready: bool,
}

/// 与页面内容无关的界面状态。
pub struct Ui {
    pub theme: Theme,
    pub size: (f32, f32),
    pub scale: f32,
    pub mouse: (f32, f32),
    pub focus: Option<String>,
    pub edits: HashMap<String, Edit>,
    pub scrolls: HashMap<String, Scroll>,
    pub images: HashMap<String, (u32, u32)>,
    pub wants: Vec<String>, // 画的时候缺的图片
    pub active: bool,       // 窗口在前台
    pub max: bool,          // 窗口已最大化
    pub busy: bool,         // 有动画在进行，要继续画
    pub spin: bool, // 有转圈的动画，每秒画十来帧就够
    pub now: Instant,
    pub start: Instant,
    pub blink: Instant,
    pub caret: Rect, // 光标在窗口里的位置，给输入法用
    pub drag: Drag,
    pub hot: Option<u32>,
    anims: HashMap<String, (f32, f32, Instant)>,
    clamps: HashMap<u64, (Rc<str>, Extent)>,
    icons: HashMap<Icon, Rc<Vec<Seg>>>,
}

#[derive(Default, Clone, PartialEq)]
pub enum Drag {
    #[default]
    None,
    Click(Rect),
    Select(String, Rect, bool),
    Bar(String, f32, f32),
}

const EASE: f32 = 0.2;

impl Ui {
    pub fn new(theme: Theme) -> Ui {
        let now = Instant::now();
        Ui {
            theme,
            size: (1120., 760.),
            scale: 1.,
            mouse: (-1., -1.),
            focus: None,
            edits: HashMap::new(),
            scrolls: HashMap::new(),
            images: HashMap::new(),
            wants: vec![],
            active: true,
            max: false,
            busy: false,
            spin: false,
            now,
            start: now,
            blink: now,
            caret: Rect::default(),
            drag: Drag::None,
            hot: None,
            anims: HashMap::new(),
            clamps: HashMap::new(),
            icons: HashMap::new(),
        }
    }
    /// 朝 to 平滑过渡的值；第一次出现时直接等于 to。
    pub fn ease(&mut self, key: &str, to: f32) -> f32 {
        self.ease_from(key, to, to)
    }
    pub fn ease_from(&mut self, key: &str, from: f32, to: f32) -> f32 {
        let now = self.now;
        let e = self.anims.entry(key.into()).or_insert((from, to, now));
        let at = |e: &(f32, f32, Instant)| {
            let t = ((now - e.2).as_secs_f32() / EASE).min(1.);
            let k = 1. - (1. - t).powi(3);
            (e.0 + (e.1 - e.0) * k, t >= 1.)
        };
        if e.1 != to {
            *e = (at(e).0, to, now);
        }
        let (v, done) = at(e);
        self.busy |= !done;
        v
    }
    pub fn forget(&mut self, prefix: &str) {
        self.anims.retain(|k, _| !k.starts_with(prefix));
    }
    pub fn edit(&mut self, key: &str) -> &mut Edit {
        self.edits.entry(key.into()).or_default()
    }
    fn clamp(&mut self, c: &mut dyn Canvas, t: &Txt, w: f32) -> (Rc<str>, Extent) {
        use std::hash::{Hash, Hasher};
        let mut h = std::collections::hash_map::DefaultHasher::new();
        (&t.s, t.f.size.to_bits(), t.f.semi, t.lines, w.to_bits(), t.f.lh.to_bits()).hash(&mut h);
        let k = h.finish();
        if let Some(v) = self.clamps.get(&k) {
            return v.clone();
        }
        let one = t.lines == 1;
        let wrap = if one { f32::INFINITY } else { w };
        let mut e = c.extent(&t.f, &t.s, wrap);
        let mut s: Rc<str> = t.s.as_str().into();
        let fits = |e: &Extent| if one { e.w <= w + 0.6 } else { e.lines <= t.lines };
        if t.lines > 0 && !fits(&e) {
            let cuts: Vec<usize> = t.s.char_indices().map(|(i, _)| i).collect();
            let (mut lo, mut hi) = (0, cuts.len());
            while lo + 1 < hi {
                let m = (lo + hi) / 2;
                let q = format!("{}…", t.s[..cuts[m]].trim_end());
                if fits(&c.extent(&t.f, &q, wrap)) { lo = m } else { hi = m }
            }
            let q = format!("{}…", t.s[..cuts.get(lo).copied().unwrap_or(0)].trim_end());
            e = c.extent(&t.f, &q, wrap);
            s = q.as_str().into();
        }
        if self.clamps.len() > 6000 {
            self.clamps.clear();
        }
        self.clamps.insert(k, (s.clone(), e));
        (s, e)
    }
}

pub struct Ctx<'a> {
    pub ui: &'a mut Ui,
    pub c: &'a mut dyn Canvas,
    next: u32,
}

fn measure(e: &mut El, aw: f32, cx: &mut Ctx) -> (f32, f32) {
    if let Some(m) = e.memo.iter().find(|m| m.0 == aw) {
        return m.1;
    }
    let w = match e.w {
        Len::Px(p) => p,
        _ => aw,
    }
    .min(e.max.0)
    .max(e.min.0);
    let (px, py) = (e.pad[1] + e.pad[3], e.pad[0] + e.pad[2]);
    let iw = (w - px).max(0.);
    let (cw, ch) = match &e.kind {
        Kind::Text(t) => {
            let x = cx.ui.clamp(cx.c, t, iw).1;
            (x.w, x.h)
        }
        Kind::Field(f) => {
            let lines = if f.lines > 1 {
                let v = cx.ui.edit(&f.key).view(f.pass);
                cx.c.extent(&f.f, &v.s, iw).lines.clamp(1, f.lines)
            } else {
                1
            };
            (60., lines as f32 * f.f.lh)
        }
        Kind::Box => size(e, iw, cx),
        _ => (0., 0.),
    };
    let ww = match e.w {
        Len::Px(p) => p,
        _ => cw + px,
    }
    .min(e.max.0)
    .max(e.min.0);
    let hh = match e.h {
        Len::Px(p) => p,
        _ => ch + py,
    }
    .min(e.max.1)
    .max(e.min.1);
    e.memo.push((aw, (ww, hh)));
    (ww, hh)
}

fn size(e: &mut El, iw: f32, cx: &mut Ctx) -> (f32, f32) {
    let gap = e.gap;
    match e.dir {
        Dir::Col => {
            let (mut w, mut h, mut n) = (0f32, 0., 0);
            for k in e.kids.iter_mut().filter(|k| k.abs.is_none()) {
                let m = measure(k, iw, cx);
                w = w.max(m.0);
                h += m.1;
                n += 1;
            }
            (w, h + gap * (n as f32 - 1.).max(0.))
        }
        Dir::Row if e.wrap => {
            let (mut w, mut h) = (0f32, 0f32);
            for (_, r) in flow(e, iw, cx) {
                w = w.max(r.right());
                h = h.max(r.bottom());
            }
            (w, h)
        }
        Dir::Row => {
            let ws = widths(e, iw, cx);
            let (mut w, mut h) = (0., 0f32);
            let mut n = 0;
            for (k, kw) in e.kids.iter_mut().filter(|k| k.abs.is_none()).zip(ws) {
                let m = measure(k, kw, cx);
                w += m.0.min(kw);
                h = h.max(m.1);
                n += 1;
            }
            (w + gap * (n as f32 - 1.).max(0.), h)
        }
        Dir::Stack => {
            let (mut w, mut h) = (0f32, 0f32);
            for k in e.kids.iter_mut().filter(|k| k.abs.is_none()) {
                let m = measure(k, iw, cx);
                w = w.max(m.0);
                h = h.max(m.1);
            }
            (w, h)
        }
    }
}

fn widths(e: &mut El, iw: f32, cx: &mut Ctx) -> Vec<f32> {
    let mut out = vec![];
    let (mut used, mut grow, mut soft) = (0., 0., 0.);
    for k in e.kids.iter_mut().filter(|k| k.abs.is_none()) {
        let w = match k.w {
            Len::Px(p) => p.min(k.max.0),
            Len::Auto => {
                let w = measure(k, iw, cx).0;
                if !matches!(k.kind, Kind::Icon(..)) {
                    soft += w - k.min.0;
                }
                w
            }
            Len::Grow(g) => {
                grow += g;
                0.
            }
        };
        used += w;
        out.push(w);
    }
    let rest = iw - used - e.gap * (out.len() as f32 - 1.).max(0.);
    let kids = e.kids.iter().filter(|k| k.abs.is_none());
    for (k, w) in kids.zip(out.iter_mut()) {
        match k.w {
            Len::Grow(g) if rest > 0. => *w = (rest * g / grow).clamp(k.min.0, k.max.0.max(k.min.0)),
            Len::Auto if rest < 0. && soft > 0. => *w = (*w + rest * (*w - k.min.0) / soft).max(k.min.0),
            _ => {}
        }
    }
    out
}

fn flow(e: &mut El, iw: f32, cx: &mut Ctx) -> Vec<(usize, Rect)> {
    let gap = e.gap;
    let (mut x, mut y, mut lh) = (0., 0., 0f32);
    let mut out = vec![];
    for (i, k) in e.kids.iter_mut().enumerate().filter(|(_, k)| k.abs.is_none()) {
        let m = measure(k, iw, cx);
        let w = m.0.min(iw);
        if x > 0. && x + w > iw + 0.5 {
            x = 0.;
            y += lh + gap;
            lh = 0.;
        }
        out.push((i, rect(x, y, w, m.1)));
        x += w + gap;
        lh = lh.max(m.1);
    }
    out
}

/// 把 e 放进 r，并依次放好里面的元素。
pub fn place(e: &mut El, r: Rect, vis: Rect, cx: &mut Ctx) {
    e.id = cx.next;
    cx.next += 1;
    let r = rect(r.x, r.y + e.dy, r.w, r.h);
    e.r = r;
    e.vis = vis.cut(&r);
    let vis = if e.clip { e.vis } else { vis };
    let inner = rect(r.x + e.pad[3], r.y + e.pad[0], (r.w - e.pad[1] - e.pad[3]).max(0.), (r.h - e.pad[0] - e.pad[2]).max(0.));
    let mut off = 0.;
    let mut spots: Vec<(usize, Rect)> = vec![];
    let gap = e.gap;
    match e.dir {
        Dir::Col => {
            let (mut used, mut grow, mut n) = (0., 0., 0);
            let mut hs = vec![];
            for (i, k) in e.kids.iter_mut().enumerate().filter(|(_, k)| k.abs.is_none()) {
                let how = k.own.unwrap_or(e.align);
                let kw = match k.w {
                    Len::Px(p) => p,
                    Len::Grow(_) => inner.w,
                    Len::Auto if how == At::Stretch => inner.w,
                    Len::Auto => measure(k, inner.w, cx).0.min(inner.w),
                }
                .min(k.max.0);
                let kh = match k.h {
                    Len::Px(p) => p,
                    Len::Grow(g) if e.scroll.is_none() => {
                        grow += g;
                        0.
                    }
                    _ => measure(k, kw, cx).1,
                };
                used += kh;
                n += 1;
                let x = match how {
                    At::Center => (inner.w - kw) / 2.,
                    At::End => inner.w - kw,
                    _ => 0.,
                };
                hs.push((i, x, kw, kh));
            }
            let total = used + gap * (n as f32 - 1.).max(0.);
            let rest = inner.h - total;
            if let Some(key) = &e.scroll {
                let s = cx.ui.scrolls.entry(key.clone()).or_default();
                let max = (total - inner.h).max(0.);
                let bottom = !s.ready || s.want >= s.max - 3.;
                if e.stick && bottom && s.max != max {
                    if !s.ready {
                        s.y = max;
                    }
                    s.want = max;
                }
                (s.max, s.view, s.ready) = (max, r.h, true);
                s.want = s.want.clamp(0., max);
                if (s.want - s.y).abs() > 0.5 {
                    s.y += (s.want - s.y) * 0.35;
                    cx.ui.busy = true;
                } else {
                    s.y = s.want;
                }
                s.y = s.y.clamp(0., max);
                off = s.y.round();
            }
            let mut y = match e.just {
                At::Center if grow == 0. => (rest / 2.).max(0.),
                At::End if grow == 0. => rest.max(0.),
                _ => 0.,
            };
            for (i, x, kw, mut kh) in hs {
                let k = &e.kids[i];
                if let (Len::Grow(g), None) = (k.h, &e.scroll) {
                    kh = (rest.max(0.) * g / grow).clamp(k.min.1, k.max.1);
                }
                spots.push((i, rect(inner.x + x, inner.y + y - off, kw, kh)));
                y += kh + gap;
            }
        }
        Dir::Row if e.wrap => {
            for (i, q) in flow(e, inner.w, cx) {
                spots.push((i, rect(inner.x + q.x, inner.y + q.y, q.w, q.h)));
            }
        }
        Dir::Row => {
            let ws = widths(e, inner.w, cx);
            let total: f32 = ws.iter().sum::<f32>() + gap * (ws.len() as f32 - 1.).max(0.);
            let rest = (inner.w - total).max(0.);
            let mut x = match e.just {
                At::Center => rest / 2.,
                At::End => rest,
                _ => 0.,
            };
            let align = e.align;
            for ((i, k), w) in e.kids.iter_mut().enumerate().filter(|(_, k)| k.abs.is_none()).zip(ws) {
                let how = k.own.unwrap_or(align);
                let h = match k.h {
                    Len::Px(p) => p,
                    Len::Grow(_) => inner.h,
                    Len::Auto if how == At::Stretch => inner.h,
                    Len::Auto => measure(k, w, cx).1,
                };
                let y = match how {
                    At::Center => (inner.h - h) / 2.,
                    At::End => inner.h - h,
                    _ => 0.,
                };
                spots.push((i, rect(inner.x + x, inner.y + y, w, h)));
                x += w + gap;
            }
        }
        Dir::Stack => {
            let (align, just) = (e.align, e.just);
            for (i, k) in e.kids.iter_mut().enumerate().filter(|(_, k)| k.abs.is_none()) {
                let m = measure(k, inner.w, cx);
                let w = if matches!(k.w, Len::Grow(_)) { inner.w.min(k.max.0) } else { m.0.min(inner.w) };
                let h = if matches!(k.h, Len::Grow(_)) { inner.h.min(k.max.1) } else if m.0 > w { measure(k, w, cx).1 } else { m.1 };
                let f = |a: At, s: f32| match a {
                    At::Center => s / 2.,
                    At::End => s,
                    _ => 0.,
                };
                spots.push((i, rect(inner.x + f(just, inner.w - w), inner.y + f(k.own.unwrap_or(align), inner.h - h), w, h)));
            }
        }
    }
    for (i, k) in e.kids.iter_mut().enumerate() {
        if let Some([l, t, rr, b]) = k.abs {
            let aw = if l.is_nan() || rr.is_nan() { r.w } else { r.w - l - rr };
            let m = measure(k, aw, cx);
            let w = if l.is_nan() || rr.is_nan() { m.0 } else { aw };
            let h = if t.is_nan() || b.is_nan() { m.1 } else { r.h - t - b };
            let x = if l.is_nan() { if rr.is_nan() { r.x + (r.w - w) / 2. } else { r.right() - rr - w } } else { r.x + l };
            let y = if t.is_nan() { if b.is_nan() { r.y + (r.h - h) / 2. } else { r.bottom() - b - h } } else { r.y + t };
            spots.push((i, rect(x, y, w, h)));
        }
    }
    for (i, q) in spots {
        place(&mut e.kids[i], q, vis, cx);
    }
}

pub fn layout(root: &mut El, ui: &mut Ui, c: &mut dyn Canvas) {
    let r = rect(0., 0., ui.size.0, ui.size.1);
    place(root, r, r, &mut Ctx { ui, c, next: 1 });
}

impl El {
    fn live(&self) -> bool {
        self.on.is_some() || self.block || self.grab || matches!(self.kind, Kind::Field(_))
    }
    /// 坐标下最上层的可交互元素。
    pub fn find(&self, x: f32, y: f32) -> Option<&El> {
        if self.clip && !self.vis.has(x, y) {
            return None;
        }
        for k in self.kids.iter().rev() {
            if let Some(e) = k.find(x, y) {
                return Some(e);
            }
        }
        (self.live() && self.vis.has(x, y)).then_some(self)
    }
    /// 坐标下最内层能点右键的元素；被弹窗盖住时返回弹窗。
    pub fn find_alt(&self, x: f32, y: f32) -> Option<&El> {
        if self.clip && !self.vis.has(x, y) {
            return None;
        }
        for k in self.kids.iter().rev() {
            if let Some(e) = k.find_alt(x, y) {
                return Some(e);
            }
        }
        ((self.alt.is_some() || self.block) && self.vis.has(x, y)).then_some(self)
    }
    /// 坐标下最内层的滚动区域。
    pub fn scroller(&self, x: f32, y: f32) -> Option<&El> {
        if self.clip && !self.vis.has(x, y) {
            return None;
        }
        for k in self.kids.iter().rev() {
            if let Some(e) = k.scroller(x, y) {
                return Some(e);
            }
            if k.block && k.vis.has(x, y) {
                return Some(k);
            }
        }
        (self.scroll.is_some() && self.vis.has(x, y)).then_some(self)
    }
    pub fn walk<'a>(&'a self, f: &mut dyn FnMut(&'a El)) {
        f(self);
        for k in &self.kids {
            k.walk(f);
        }
    }
    pub fn by_field(&self, key: &str) -> Option<&El> {
        if matches!(&self.kind, Kind::Field(f) if f.key == key) {
            return Some(self);
        }
        self.kids.iter().find_map(|k| k.by_field(key))
    }
}

struct Look {
    alpha: f32,
    seen: bool,
    vis: Rect,
}

pub fn render(root: &El, ui: &mut Ui, c: &mut dyn Canvas) {
    let l = Look { alpha: 1., seen: true, vis: rect(0., 0., ui.size.0, ui.size.1) };
    draw_el(root, ui, c, &l);
}

fn draw_el(e: &El, ui: &mut Ui, c: &mut dyn Canvas, l: &Look) {
    let r = e.r;
    if r.bottom() < l.vis.y - 40. || r.y > l.vis.bottom() + 40. || r.right() < l.vis.x - 40. || r.x > l.vis.right() + 40. {
        return;
    }
    let seen = l.seen || (e.group && e.vis.has(ui.mouse.0, ui.mouse.1) && ui.drag == Drag::None);
    if e.reveal && !l.seen {
        return;
    }
    let a = l.alpha * e.alpha;
    let hot = e.on.is_some() && ui.hot == Some(e.id);
    if e.shade > 0. {
        let k = 0.05 + 0.15 * (e.shade / 16.).min(1.); // 贴着底面的元素影子要淡
        shadow(c, r, e.radius, e.shade, e.shade * 0.3, k * a * ui.theme.shade);
    }
    if e.bg.a > 0. {
        c.fill(r, e.radius, e.bg.fade(a));
    }
    if hot && e.over.a > 0. {
        let k = if matches!(ui.drag, Drag::Click(q) if q == r) { 1.7 } else { 1. };
        let q = rect(r.x + e.inset, r.y + e.inset, r.w - 2. * e.inset, r.h - 2. * e.inset);
        c.fill(q, if e.inset > 0. { 8. } else { e.radius }, e.over.fade(a * k));
    }
    let t = ui.theme;
    let inner = rect(r.x + e.pad[3], r.y + e.pad[0], (r.w - e.pad[1] - e.pad[3]).max(0.), (r.h - e.pad[0] - e.pad[2]).max(0.));
    match &e.kind {
        Kind::Text(x) => {
            let (s, m) = ui.clamp(c, x, inner.w);
            let col = if x.c.a == 0. { t.text } else { x.c }.fade(a);
            let w = if x.lines == 1 { f32::INFINITY } else { inner.w };
            let dx = if x.center { ((inner.w - m.w) / 2.).max(0.) } else { 0. };
            if x.center && m.lines > 1 {
                // 多行居中：逐行画。
                let mut at = 0;
                for i in 0..m.lines {
                    let end = if i + 1 == m.lines { s.len() } else { c.hit(&x.f, &s, w, 1e5, (i as f32 + 0.5) * x.f.lh) };
                    let part = s[at..end.max(at)].trim_matches(['\n', ' ']);
                    let q = c.extent(&x.f, part, f32::INFINITY);
                    c.text(&x.f, part, f32::INFINITY, inner.x + (inner.w - q.w) / 2., inner.y + i as f32 * x.f.lh, col);
                    at = end.max(at);
                }
            } else {
                c.text(&x.f, &s, w, (inner.x + dx).round(), inner.y, col);
            }
            if x.underline || (hot && e.hand) {
                c.fill(rect(inner.x + dx, inner.y + x.f.lh - 3., m.w, 1.), 0., col);
            }
        }
        Kind::Icon(i, w, col, solid) => {
            let p = ui.icons.entry(*i).or_insert_with(|| Rc::new(parse(i.data()))).clone();
            c.path(&p, inner, if *solid { 0. } else { *w }, col.fade(a));
        }
        Kind::Img(key, fit) => {
            if ui.images.contains_key(key) {
                let k = ui.ease_from(&format!("img:{key}"), 0., 1.);
                c.image(key, inner, e.radius, *fit, a * k);
            } else {
                ui.wants.push(key.clone());
            }
        }
        Kind::Spin(col) => {
            ui.spin = true;
            let n = ((ui.now - ui.start).as_secs_f32() * 11.) as usize;
            let (cx, cy) = inner.center();
            let k = inner.w / 2.;
            for i in 0..8 {
                let (s, q) = (i as f32 * std::f32::consts::TAU / 8.).sin_cos();
                let age = (n + 8 - i) % 8;
                let seg = [Seg::Move(12. + s * 5., 12. - q * 5.), Seg::Line(12. + s * 10.5, 12. - q * 10.5)];
                c.path(&seg, rect(cx - k, cy - k, 2. * k, 2. * k), (k * 0.2).max(1.3), col.fade(a * (1. - age as f32 * 0.11)));
            }
        }
        Kind::Draw(f) => f(c, inner, a),
        Kind::Field(f) => draw_field(f, e, inner, ui, c, a),
        Kind::Box => {}
    }
    if e.clip {
        c.push_clip(r);
    }
    let vis = if e.clip { l.vis.cut(&r) } else { l.vis };
    for k in &e.kids {
        draw_el(k, ui, c, &Look { alpha: a, seen: if e.group { seen } else { l.seen }, vis });
    }
    if let Some(key) = &e.scroll {
        let s = ui.scrolls.get(key).copied().unwrap_or_default();
        let held = matches!(&ui.drag, Drag::Bar(k, ..) if k == key);
        if s.max > 1. && (held || e.vis.has(ui.mouse.0, ui.mouse.1)) {
            let b = bar(&r, &s);
            let wide = held || ui.mouse.0 > r.right() - 14.;
            let w = if wide { 7. } else { 5. };
            c.fill(rect(r.right() - w - 3., b.y, w, b.h), w / 2., t.text.a(if wide { 0.42 } else { 0.22 } * a));
        }
    }
    if e.clip {
        c.pop_clip();
    }
    if e.line.0 > 0. {
        c.stroke(r, e.radius, e.line.0, e.line.1.fade(a));
    }
}

/// 滚动条滑块的位置。
pub fn bar(r: &Rect, s: &Scroll) -> Rect {
    let h = (r.h * r.h / (r.h + s.max)).max(28.);
    rect(r.right() - 12., r.y + 3. + (r.h - 6. - h) * (s.y / s.max.max(1.)), 12., h)
}

/// 输入框的底边：沿着圆角，平时一条细线，正在输入时加粗成强调色。
fn base(c: &mut dyn Canvas, e: &El, h: f32, col: Color) {
    c.push_clip(rect(e.r.x, e.r.bottom() - h, e.r.w, h));
    c.fill(rect(e.r.x, e.r.bottom() - 2. * e.radius.max(h), e.r.w, 2. * e.radius.max(h)), e.radius, col);
    c.pop_clip();
}

fn draw_field(f: &Field, e: &El, inner: Rect, ui: &mut Ui, c: &mut dyn Canvas, a: f32) {
    let t = ui.theme;
    let on = ui.focus.as_deref() == Some(&f.key);
    let v = ui.edit(&f.key).view(f.pass);
    let wrap = if f.lines > 1 { inner.w } else { f32::INFINITY };
    let (cx, cy) = c.caret(&f.f, &v.s, wrap, v.cur);
    let mut off = ui.edit(&f.key).off;
    if f.lines > 1 {
        let full = c.extent(&f.f, &v.s, wrap).h;
        off = off.min(full - inner.h).max(cy + f.f.lh - inner.h).min(cy).max(0.);
    } else {
        let full = c.extent(&f.f, &v.s, wrap).w;
        off = off.min(full + 2. - inner.w).max(cx + 2. - inner.w).min(cx).max(0.);
    }
    ui.edit(&f.key).off = off;
    let (ox, oy) = if f.lines > 1 { (inner.x, inner.y - off) } else { (inner.x - off, inner.y) };
    c.push_clip(rect(inner.x - 1., inner.y - 1., inner.w + 2., inner.h + 2.));
    if v.s.is_empty() {
        c.text(&f.f, &f.hint, f32::INFINITY, inner.x, inner.y, t.faint.fade(a));
    } else {
        if on && v.sel.0 < v.sel.1 {
            for m in c.marks(&f.f, &v.s, wrap, v.sel.0, v.sel.1) {
                c.fill(rect(ox + m.x, oy + m.y, m.w, m.h), 2., t.accent.a(0.28 * a));
            }
        }
        c.text(&f.f, &v.s, wrap, ox, oy, t.text.fade(a));
        if v.comp.1 > v.comp.0 {
            for m in c.marks(&f.f, &v.s, wrap, v.comp.0, v.comp.1) {
                c.fill(rect(ox + m.x, oy + m.bottom() - 2., m.w, 1.2), 0., t.text.fade(a * 0.7));
            }
        }
    }
    c.pop_clip();
    if on {
        ui.caret = rect(ox + cx, oy + cy, 1.5, f.f.lh);
        let ms = (ui.now - ui.blink).as_millis() % 1060;
        if ui.active && ms < 560 && v.sel.0 == v.sel.1 {
            c.fill(rect((ox + cx).round(), oy + cy + 2., 1.5, f.f.lh - 4.), 0.5, t.accent.fade(a));
        }
        if e.line.0 > 0. {
            base(c, e, 2., t.accent.fade(a));
        }
    } else if e.line.0 > 0. {
        base(c, e, 1., t.edge.fade(a));
    }
}
