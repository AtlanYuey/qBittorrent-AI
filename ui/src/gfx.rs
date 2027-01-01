//! 绘图接口。Windows 上由 Direct2D / DirectWrite 实现，开发自检时由软件渲染实现。

#[derive(Clone, Copy, PartialEq, Debug, Default)]
pub struct Rect {
    pub x: f32,
    pub y: f32,
    pub w: f32,
    pub h: f32,
}

pub const fn rect(x: f32, y: f32, w: f32, h: f32) -> Rect {
    Rect { x, y, w, h }
}

impl Rect {
    pub fn has(&self, x: f32, y: f32) -> bool {
        x >= self.x && y >= self.y && x < self.x + self.w && y < self.y + self.h
    }
    pub fn inset(&self, d: f32) -> Rect {
        rect(self.x + d, self.y + d, (self.w - 2. * d).max(0.), (self.h - 2. * d).max(0.))
    }
    pub fn right(&self) -> f32 {
        self.x + self.w
    }
    pub fn bottom(&self) -> f32 {
        self.y + self.h
    }
    pub fn cut(&self, o: &Rect) -> Rect {
        let (x, y) = (self.x.max(o.x), self.y.max(o.y));
        rect(x, y, (self.right().min(o.right()) - x).max(0.), (self.bottom().min(o.bottom()) - y).max(0.))
    }
    pub fn center(&self) -> (f32, f32) {
        (self.x + self.w / 2., self.y + self.h / 2.)
    }
}

#[derive(Clone, Copy, PartialEq, Debug, Default)]
pub struct Color {
    pub r: f32,
    pub g: f32,
    pub b: f32,
    pub a: f32,
}

pub const fn rgb(hex: u32) -> Color {
    Color { r: (hex >> 16 & 255) as f32 / 255., g: (hex >> 8 & 255) as f32 / 255., b: (hex & 255) as f32 / 255., a: 1. }
}

impl Color {
    pub const fn a(self, a: f32) -> Color {
        Color { a, ..self }
    }
    pub fn fade(self, k: f32) -> Color {
        Color { a: self.a * k, ..self }
    }
    pub fn mix(self, o: Color, t: f32) -> Color {
        let f = |a: f32, b: f32| a + (b - a) * t;
        Color { r: f(self.r, o.r), g: f(self.g, o.g), b: f(self.b, o.b), a: f(self.a, o.a) }
    }
}

/// 一种字号。行高固定为 lh，文字在行内垂直居中。
#[derive(Clone, Copy, PartialEq, Debug)]
pub struct Font {
    pub size: f32,
    pub lh: f32,
    pub semi: bool,
}

#[derive(Clone, Copy, PartialEq, Debug, Default)]
pub struct Extent {
    pub w: f32,
    pub h: f32,
    pub lines: usize,
}

/// 路径的一段，坐标以 24×24 为一格。
#[derive(Clone, Copy, Debug)]
pub enum Seg {
    Move(f32, f32),
    Line(f32, f32),
    Cubic(f32, f32, f32, f32, f32, f32),
    Close,
}

#[derive(Clone, Copy, PartialEq)]
pub enum Fit {
    Cover,
    Contain,
}

pub trait Canvas {
    /// 文字排版后的尺寸；w 为折行宽度，f32::INFINITY 表示不折行。
    fn extent(&mut self, f: &Font, s: &str, w: f32) -> Extent;
    fn text(&mut self, f: &Font, s: &str, w: f32, x: f32, y: f32, c: Color);
    /// 第 i 个字节前面的光标位置（相对文字左上角）。
    fn caret(&mut self, f: &Font, s: &str, w: f32, i: usize) -> (f32, f32);
    /// 坐标对应的字节位置。
    fn hit(&mut self, f: &Font, s: &str, w: f32, x: f32, y: f32) -> usize;
    /// 选中 a..b 时要涂底色的区域。
    fn marks(&mut self, f: &Font, s: &str, w: f32, a: usize, b: usize) -> Vec<Rect>;

    fn fill(&mut self, r: Rect, radius: f32, c: Color);
    fn gradient(&mut self, r: Rect, radius: f32, top: Color, bottom: Color);
    fn stroke(&mut self, r: Rect, radius: f32, width: f32, c: Color);
    /// 画一个 24×24 的矢量图形，缩放到 r。width 为 0 时填充，否则描边。
    fn path(&mut self, p: &[Seg], r: Rect, width: f32, c: Color);
    /// 同上，填充从 a 点到 b 点的渐变色（坐标也以 24×24 为一格）。
    fn shade(&mut self, p: &[Seg], r: Rect, a: (f32, f32, Color), b: (f32, f32, Color));
    /// 载入图片，返回像素尺寸。max 为需要的最大边长（像素），更大的会缩小以节省内存。
    fn load(&mut self, key: &str, bytes: &[u8], max: u32) -> Option<(u32, u32)>;
    fn unload(&mut self, key: &str);
    fn image(&mut self, key: &str, r: Rect, radius: f32, fit: Fit, alpha: f32);
    fn push_clip(&mut self, r: Rect);
    fn pop_clip(&mut self);
}

/// 柔和的阴影：几层逐渐变大、变淡的圆角矩形。
pub fn shadow(c: &mut dyn Canvas, r: Rect, radius: f32, spread: f32, dy: f32, alpha: f32) {
    const N: i32 = 7;
    for i in 0..N {
        let t = i as f32 / (N - 1) as f32;
        let d = spread * (1. - t);
        let q = rect(r.x - d, r.y - d + dy, r.w + 2. * d, r.h + 2. * d);
        c.fill(q, radius + d, Color { r: 0., g: 0., b: 0., a: alpha / N as f32 * (0.5 + t) });
    }
}

/// 解析 SVG 路径，支持 M L H V C S Q Z 及其小写形式，另加 O cx cy r（圆）和 R x y w h r（圆角矩形）。
pub fn parse(d: &str) -> Vec<Seg> {
    let mut out = vec![];
    let mut nums: Vec<f32> = vec![];
    let (mut x, mut y, mut sx, mut sy) = (0f32, 0f32, 0f32, 0f32);
    let mut cmd = ' ';
    let mut last = None; // 上一段曲线的第二个控制点，S 用它的对称点接着画
    let mut run = |cmd: char, n: &[f32], out: &mut Vec<Seg>| {
        let rel = cmd.is_lowercase();
        let k = match cmd.to_ascii_uppercase() {
            'M' | 'L' => 2,
            'H' | 'V' => 1,
            'C' => 6,
            'Q' | 'S' => 4,
            'O' => 3,
            'R' => 5,
            'Z' => {
                out.push(Seg::Close);
                (x, y) = (sx, sy);
                return;
            }
            _ => return,
        };
        for (i, a) in n.chunks_exact(k).enumerate() {
            let (ox, oy) = if rel { (x, y) } else { (0., 0.) };
            let was = last.take();
            match cmd.to_ascii_uppercase() {
                'M' if i == 0 => {
                    (x, y) = (ox + a[0], oy + a[1]);
                    (sx, sy) = (x, y);
                    out.push(Seg::Move(x, y));
                }
                'M' | 'L' => {
                    (x, y) = (ox + a[0], oy + a[1]);
                    out.push(Seg::Line(x, y));
                }
                'H' => {
                    x = ox + a[0];
                    out.push(Seg::Line(x, y));
                }
                'V' => {
                    y = oy + a[0];
                    out.push(Seg::Line(x, y));
                }
                'C' => {
                    out.push(Seg::Cubic(ox + a[0], oy + a[1], ox + a[2], oy + a[3], ox + a[4], oy + a[5]));
                    last = Some((ox + a[2], oy + a[3]));
                    (x, y) = (ox + a[4], oy + a[5]);
                }
                'S' => {
                    let (px, py) = was.unwrap_or((x, y));
                    out.push(Seg::Cubic(2. * x - px, 2. * y - py, ox + a[0], oy + a[1], ox + a[2], oy + a[3]));
                    last = Some((ox + a[0], oy + a[1]));
                    (x, y) = (ox + a[2], oy + a[3]);
                }
                'Q' => {
                    let (qx, qy, ex, ey) = (ox + a[0], oy + a[1], ox + a[2], oy + a[3]);
                    out.push(Seg::Cubic(x + (qx - x) * 2. / 3., y + (qy - y) * 2. / 3., ex + (qx - ex) * 2. / 3., ey + (qy - ey) * 2. / 3., ex, ey));
                    (x, y) = (ex, ey);
                }
                'O' => round(out, a[0] - a[2], a[1] - a[2], a[2] * 2., a[2] * 2., a[2]),
                'R' => round(out, a[0], a[1], a[2], a[3], a[4]),
                _ => {}
            }
        }
    };
    let b = d.as_bytes();
    let mut i = 0;
    while i < b.len() {
        let c = b[i] as char;
        if c.is_ascii_alphabetic() {
            run(cmd, &nums, &mut out);
            nums.clear();
            cmd = c;
            i += 1;
        } else if c.is_ascii_digit() || c == '-' || c == '.' {
            let s = i;
            let mut dot = c == '.';
            i += 1;
            while i < b.len() && (b[i].is_ascii_digit() || (b[i] == b'.' && !dot)) {
                dot |= b[i] == b'.';
                i += 1;
            }
            nums.push(d[s..i].parse().unwrap_or(0.));
        } else {
            i += 1;
        }
    }
    run(cmd, &nums, &mut out);
    out
}

pub fn round(out: &mut Vec<Seg>, x: f32, y: f32, w: f32, h: f32, r: f32) {
    let r = r.min(w / 2.).min(h / 2.);
    let k = r * 0.4477; // 1 - 0.5523
    out.push(Seg::Move(x + r, y));
    out.push(Seg::Line(x + w - r, y));
    out.push(Seg::Cubic(x + w - k, y, x + w, y + k, x + w, y + r));
    out.push(Seg::Line(x + w, y + h - r));
    out.push(Seg::Cubic(x + w, y + h - k, x + w - k, y + h, x + w - r, y + h));
    out.push(Seg::Line(x + r, y + h));
    out.push(Seg::Cubic(x + k, y + h, x, y + h - k, x, y + h - r));
    out.push(Seg::Line(x, y + r));
    out.push(Seg::Cubic(x, y + k, x + k, y, x + r, y));
    out.push(Seg::Close);
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn smooth() {
        // S 等同于把上一个控制点对称过来的 C。
        let same = |a: &str, b: &str| assert_eq!(format!("{:?}", parse(a)), format!("{:?}", parse(b)));
        same("M2 2C2 4 4 6 6 6S10 4 10 2", "M2 2C2 4 4 6 6 6C8 6 10 4 10 2");
        same("M2 2c0 2 2 4 4 4s4-2 4-4", "M2 2C2 4 4 6 6 6C8 6 10 4 10 2");
        same("M2 2S4 4 6 6", "M2 2C2 2 4 4 6 6");
    }
}
