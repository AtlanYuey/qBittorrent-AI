//! 软件渲染，只在开发时使用：把界面画成图片来检查。
use crate::gfx::*;
use cosmic_text::{Attrs, Buffer, Cursor, Family, FontSystem, Metrics, Shaping, SwashCache, SwashContent, Weight, Wrap, fontdb};
use std::collections::HashMap;
use std::hash::{Hash, Hasher};
use tiny_skia::*;

pub struct Soft {
    pub pix: Pixmap,
    scale: f32,
    fonts: FontSystem,
    glyphs: SwashCache,
    cache: HashMap<u64, Buffer>,
    images: HashMap<String, Pixmap>,
    clips: Vec<Rect>,
    mask: Option<Mask>,
}

type Rect = crate::gfx::Rect;
type Color = crate::gfx::Color;

fn paint(c: Color) -> Paint<'static> {
    let mut p = Paint { anti_alias: true, ..Default::default() };
    p.set_color(tiny_skia::Color::from_rgba(c.r.clamp(0., 1.), c.g.clamp(0., 1.), c.b.clamp(0., 1.), c.a.clamp(0., 1.)).unwrap());
    p
}

fn blend(a: (f32, f32, Color), b: (f32, f32, Color)) -> Paint<'static> {
    let q = |i: f32, c: Color| GradientStop::new(i, tiny_skia::Color::from_rgba(c.r, c.g, c.b, c.a).unwrap());
    let sh = LinearGradient::new(Point::from_xy(a.0, a.1), Point::from_xy(b.0, b.1), vec![q(0., a.2), q(1., b.2)], SpreadMode::Pad, Transform::identity());
    Paint { shader: sh.unwrap(), ..paint(a.2) }
}

fn build(segs: &[Seg]) -> Option<Path> {
    let mut b = PathBuilder::new();
    for s in segs {
        match *s {
            Seg::Move(x, y) => b.move_to(x, y),
            Seg::Line(x, y) => b.line_to(x, y),
            Seg::Cubic(a, c, d, e, f, g) => b.cubic_to(a, c, d, e, f, g),
            Seg::Close => b.close(),
        }
    }
    b.finish()
}

fn rounded(r: Rect, radius: f32) -> Option<Path> {
    if r.w <= 0. || r.h <= 0. {
        return None;
    }
    let mut v = vec![];
    round(&mut v, r.x, r.y, r.w, r.h, radius);
    build(&v)
}

impl Soft {
    pub fn new(w: u32, h: u32, scale: f32, fonts: &[std::path::PathBuf]) -> Soft {
        let mut db = fontdb::Database::new();
        for f in fonts {
            db.load_font_file(f).expect("字体打不开");
        }
        Soft {
            pix: Pixmap::new((w as f32 * scale) as u32, (h as f32 * scale) as u32).unwrap(),
            scale,
            fonts: FontSystem::new_with_locale_and_db("zh-CN".into(), db),
            glyphs: SwashCache::new(),
            cache: HashMap::new(),
            images: HashMap::new(),
            clips: vec![],
            mask: None,
        }
    }
    pub fn begin(&mut self) {
        self.pix.fill(tiny_skia::Color::from_rgba8(120, 150, 170, 255));
        if self.cache.len() > 4000 {
            self.cache.clear();
        }
    }
    fn t(&self) -> Transform {
        Transform::from_scale(self.scale, self.scale)
    }
    fn buf(&mut self, f: &Font, s: &str, w: f32) -> u64 {
        let mut h = std::collections::hash_map::DefaultHasher::new();
        (s, f.size.to_bits(), f.lh.to_bits(), f.semi, w.to_bits()).hash(&mut h);
        let k = h.finish();
        if !self.cache.contains_key(&k) {
            let mut b = Buffer::new(&mut self.fonts, Metrics::new(f.size, f.lh));
            b.set_wrap(if w.is_finite() { Wrap::WordOrGlyph } else { Wrap::None });
            b.set_size(w.is_finite().then_some(w), None);
            let a = Attrs::new().family(Family::Name("AtlanYuey Sans SC")).weight(if f.semi { Weight::SEMIBOLD } else { Weight::NORMAL });
            b.set_text(s, &a, Shaping::Advanced, None);
            b.shape_until_scroll(&mut self.fonts, false);
            self.cache.insert(k, b);
        }
        k
    }
    fn remask(&mut self) {
        self.mask = self.clips.last().map(|r| {
            let mut m = Mask::new(self.pix.width(), self.pix.height()).unwrap();
            if let Some(q) = tiny_skia::Rect::from_xywh(r.x, r.y, r.w.max(0.01), r.h.max(0.01)) {
                m.fill_path(&PathBuilder::from_rect(q), FillRule::Winding, false, self.t());
            }
            m
        });
    }
}

/// 字节位置 → (行号, 行内字节)。
fn split(s: &str, i: usize) -> Cursor {
    let line = s[..i].matches('\n').count();
    let at = s[..i].rfind('\n').map_or(0, |p| p + 1);
    Cursor::new(line, i - at)
}

fn join(s: &str, c: Cursor) -> usize {
    let start = if c.line == 0 { 0 } else { s.match_indices('\n').nth(c.line - 1).map_or(s.len(), |(p, _)| p + 1) };
    (start + c.index).min(s.len())
}

impl Canvas for Soft {
    fn extent(&mut self, f: &Font, s: &str, w: f32) -> Extent {
        let k = self.buf(f, s, w);
        let mut e = Extent::default();
        for r in self.cache[&k].layout_runs() {
            e.w = e.w.max(r.line_w);
            e.lines += 1;
        }
        e.lines = e.lines.max(1);
        e.w = e.w.ceil();
        e.h = e.lines as f32 * f.lh;
        e
    }
    fn text(&mut self, f: &Font, s: &str, w: f32, x: f32, y: f32, c: Color) {
        let k = self.buf(f, s, w);
        let clip = self.clips.last().copied().unwrap_or(rect(0., 0., 1e6, 1e6));
        let sc = self.scale;
        let (pw, ph) = (self.pix.width() as i32, self.pix.height() as i32);
        let (cx0, cy0) = (((clip.x * sc) as i32).max(0), ((clip.y * sc) as i32).max(0));
        let (cx1, cy1) = ((clip.right() * sc).min(pw as f32) as i32, (clip.bottom() * sc).min(ph as f32) as i32);
        let b = &self.cache[&k];
        let data = self.pix.pixels_mut();
        for run in b.layout_runs() {
            if y + run.line_top > clip.bottom() || y + run.line_top + run.line_height < clip.y {
                continue;
            }
            for g in run.glyphs {
                let p = g.physical((x * sc, (y + run.line_y) * sc), sc);
                let Some(img) = self.glyphs.get_image(&mut self.fonts, p.cache_key) else { continue };
                if img.content != SwashContent::Mask {
                    continue;
                }
                let (l, t) = (p.x + img.placement.left, p.y - img.placement.top);
                for j in 0..img.placement.height as i32 {
                    for i in 0..img.placement.width as i32 {
                        let (px, py) = (l + i, t + j);
                        if px < cx0 || py < cy0 || px >= cx1 || py >= cy1 {
                            continue;
                        }
                        let a = img.data[(j * img.placement.width as i32 + i) as usize] as f32 / 255. * c.a;
                        if a <= 0. {
                            continue;
                        }
                        let d = &mut data[(py * pw + px) as usize];
                        let m = |s: f32, o: u8| ((s * a * 255.) + o as f32 * (1. - a)).round().min(255.) as u8;
                        let na = m(1., d.alpha());
                        *d = PremultipliedColorU8::from_rgba(m(c.r, d.red()).min(na), m(c.g, d.green()).min(na), m(c.b, d.blue()).min(na), na).unwrap();
                    }
                }
            }
        }
    }
    fn caret(&mut self, f: &Font, s: &str, w: f32, i: usize) -> (f32, f32) {
        let k = self.buf(f, s, w);
        let c = split(s, i);
        let mut last = (0., c.line as f32 * f.lh);
        for r in self.cache[&k].layout_runs() {
            if r.line_i != c.line {
                continue;
            }
            for g in r.glyphs {
                if g.start == c.index {
                    return (g.x, r.line_top);
                }
                if g.end <= c.index {
                    last = (g.x + g.w, r.line_top);
                }
            }
            if r.glyphs.is_empty() {
                last = (0., r.line_top);
            }
        }
        last
    }
    fn hit(&mut self, f: &Font, s: &str, w: f32, x: f32, y: f32) -> usize {
        let k = self.buf(f, s, w);
        let y = y.max(0.);
        self.cache[&k].hit(x, y).map_or(s.len(), |c| join(s, c))
    }
    fn marks(&mut self, f: &Font, s: &str, w: f32, a: usize, b: usize) -> Vec<Rect> {
        let k = self.buf(f, s, w);
        let (a, b) = (split(s, a), split(s, b));
        let mut out = vec![];
        for r in self.cache[&k].layout_runs() {
            for (x, w) in r.highlight(a, b) {
                out.push(rect(x, r.line_top, w, r.line_height));
            }
        }
        out
    }
    fn fill(&mut self, r: Rect, radius: f32, c: Color) {
        if c.a > 0. && let Some(p) = rounded(r, radius) {
            let t = self.t();
            self.pix.fill_path(&p, &paint(c), FillRule::Winding, t, self.mask.as_ref());
        }
    }
    fn gradient(&mut self, r: Rect, radius: f32, a: Color, b: Color) {
        let Some(p) = rounded(r, radius) else { return };
        let t = self.t();
        self.pix.fill_path(&p, &blend((r.x, r.y, a), (r.x, r.bottom(), b)), FillRule::Winding, t, self.mask.as_ref());
    }
    fn stroke(&mut self, r: Rect, radius: f32, width: f32, c: Color) {
        if let Some(p) = rounded(r.inset(width / 2.), radius - width / 2.) {
            let t = self.t();
            self.pix.stroke_path(&p, &paint(c), &Stroke { width, ..Default::default() }, t, self.mask.as_ref());
        }
    }
    fn path(&mut self, p: &[Seg], r: Rect, width: f32, c: Color) {
        let Some(p) = build(p) else { return };
        let k = r.w / 24.;
        let t = self.t().pre_translate(r.x, r.y).pre_scale(k, k);
        if width > 0. {
            let s = Stroke { width: width / k, line_cap: LineCap::Round, line_join: LineJoin::Round, ..Default::default() };
            self.pix.stroke_path(&p, &paint(c), &s, t, self.mask.as_ref());
        } else {
            self.pix.fill_path(&p, &paint(c), FillRule::Winding, t, self.mask.as_ref());
        }
    }
    fn shade(&mut self, p: &[Seg], r: Rect, a: (f32, f32, Color), b: (f32, f32, Color)) {
        let Some(p) = build(p) else { return };
        let k = r.w / 24.;
        let t = self.t().pre_translate(r.x, r.y).pre_scale(k, k);
        self.pix.fill_path(&p, &blend(a, b), FillRule::Winding, t, self.mask.as_ref());
    }
    fn load(&mut self, key: &str, bytes: &[u8], max: u32) -> Option<(u32, u32)> {
        let mut i = image::load_from_memory(bytes).ok()?;
        let (w, h) = (i.width(), i.height());
        if w.max(h) > max {
            i = i.thumbnail(max, max);
        }
        let i = i.to_rgba8();
        let mut p = Pixmap::new(i.width(), i.height())?;
        for (d, s) in p.pixels_mut().iter_mut().zip(i.pixels()) {
            *d = ColorU8::from_rgba(s[0], s[1], s[2], s[3]).premultiply();
        }
        self.images.insert(key.into(), p);
        Some((w, h))
    }
    fn unload(&mut self, key: &str) {
        self.images.remove(key);
    }
    fn image(&mut self, key: &str, r: Rect, radius: f32, fit: Fit, alpha: f32) {
        let Some(i) = self.images.get(key) else { return };
        let (iw, ih) = (i.width() as f32, i.height() as f32);
        let k = if fit == Fit::Cover { (r.w / iw).max(r.h / ih) } else { (r.w / iw).min(r.h / ih) };
        let (w, h) = (iw * k, ih * k);
        let (x, y) = (r.x + (r.w - w) / 2., r.y + (r.h - h) / 2.);
        let mut p = paint(rgb(0));
        p.shader = Pattern::new(i.as_ref(), SpreadMode::Pad, FilterQuality::Bilinear, alpha, Transform::from_translate(x, y).pre_scale(k, k));
        let area = if fit == Fit::Cover { r } else { rect(x, y, w, h) };
        if let Some(q) = rounded(area, radius) {
            let t = self.t();
            self.pix.fill_path(&q, &p, FillRule::Winding, t, self.mask.as_ref());
        }
    }
    fn push_clip(&mut self, r: Rect) {
        let r = self.clips.last().map_or(r, |c| c.cut(&r));
        self.clips.push(r);
        self.remask();
    }
    fn pop_clip(&mut self) {
        self.clips.pop();
        self.remask();
    }
}
