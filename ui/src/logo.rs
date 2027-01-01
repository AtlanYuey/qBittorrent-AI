//! 程序图标：猫从电视后面探出头，两只手搭在屏幕上，手臂张开是 AY-Anime 的 A。
//! 界面直接画；exe、托盘、安装包和浏览器版的图标文件由 `--icon` 从这里生成。

use crate::{el::*, gfx::*};

/// 一个图形，坐标以 256×256 为一格。颜色从 a 点渐变到 b 点；line 大于 0 时描边，只用 a 的颜色。
struct Part(&'static str, f32, (f32, f32, u32), (f32, f32, u32));

const fn flat(d: &'static str, c: u32) -> Part {
    Part(d, 0., (0., 0., c), (0., 0., c))
}
const fn line(d: &'static str, w: f32, c: u32) -> Part {
    Part(d, w, (0., 0., c), (0., 0., c))
}

const FRAME: ((f32, f32, u32), (f32, f32, u32)) = ((60., 80., 0x2f7bd9), (190., 250., 0x133f86));
const SCREEN: ((f32, f32, u32), (f32, f32, u32)) = ((0., 100., 0x10386f), (0., 230., 0x081d42));
const ARMS: ((f32, f32, u32), (f32, f32, u32)) = ((0., 90., 0x4fb9fb), (0., 220., 0x2a8cee));
const HEAD: ((f32, f32, u32), (f32, f32, u32)) = ((0., 10., 0x8fdcff), (0., 112., 0x55bdfc));
const EYE: u32 = 0x0b2a58;
const PLAY: u32 = 0xff8fb5;

const BIG: &[Part] = &[
    Part("R8 78 240 158 42M65.2 226.900C66.9 223.1 71.4 221.5 75.1 223.200C78.9 224.9 80.5 229.4 78.8 233.100L72.8 246.100C71.1 249.9 66.6 251.5 62.9 249.800C59.1 248.1 57.5 243.6 59.2 239.900ZM177.2 233.100C175.5 229.4 177.1 224.9 180.9 223.200C184.6 221.5 189.1 223.1 190.8 226.900L196.8 239.900C198.5 243.6 196.9 248.1 193.1 249.800C189.4 251.5 184.9 249.9 183.2 246.100Z", 0., FRAME.0, FRAME.1),
    Part("R26 96 204 122 27", 0., SCREEN.0, SCREEN.1),
    Part("M92 80L33 168C17 193 28 219 52 219C68 219 77 209 82 196L116 106ZM164 80L223 168C239 193 228 219 204 219C188 219 179 209 174 196L140 106Z", 0., ARMS.0, ARMS.1),
    line("M44 203V211M58 204V212M198 204V212M212 203V211", 6.5, 0x0f5fc0),
    Part("M67 30C67 13 82 8 95 18L112 32Q118 37 125 37H131Q138 37 144 32L161 18C174 8 189 13 189 30V68C189 98 161 112 128 112C95 112 67 98 67 68Z", 0., HEAD.0, HEAD.1),
    flat("M80.4 51.500C78.2 51.7 76.4 50 76.5 47.800L77.5 30.800C77.6 29.5 78.4 28.3 79.7 27.800C80.9 27.3 82.3 27.5 83.3 28.400L100.3 43.400C101.4 44.3 101.8 45.7 101.3 47.100C100.9 48.4 99.8 49.3 98.4 49.500ZM175.6 51.500C177.8 51.7 179.6 50 179.5 47.800L178.5 30.800C178.4 29.5 177.6 28.3 176.3 27.800C175.1 27.3 173.7 27.5 172.7 28.400L155.7 43.400C154.6 44.3 154.2 45.7 154.7 47.100C155.1 48.4 156.2 49.3 157.6 49.500Z", 0xffb0cb),
    flat("O104 72 9O152 72 9", EYE),
    line("M119 87Q123.5 93 128 87Q132.5 93 137 87", 5., EYE),
    flat("M102.2 152C102.2 149.5 103.5 147.3 105.6 146.100C107.7 144.8 110.3 144.8 112.4 146L151.9 168C154.1 169.2 155.4 171.5 155.4 174C155.4 176.5 154.1 178.8 151.9 180L112.4 202C110.3 203.2 107.7 203.2 105.6 201.900C103.5 200.7 102.2 198.5 102.2 196Z", PLAY),
];

/// 32 像素以内用的：撑满整格，去掉嘴、爪子和耳朵里的颜色，眼睛和播放键放大。
const SMALL: &[Part] = &[
    Part("R3 76 250 176 46", 0., FRAME.0, FRAME.1),
    Part("R22 95 212 138 29", 0., SCREEN.0, SCREEN.1),
    Part("M90 78L24 168C8 194 21 224 47 224C64 224 73 214 78 200L113 108ZM166 78L232 168C248 194 235 224 209 224C192 224 183 214 178 200L143 108Z", 0., ARMS.0, ARMS.1),
    Part("M62 27C62 8 79 3 93 14L111 30Q117 35 124 35H132Q139 35 145 30L163 14C177 3 194 8 194 27V68C194 100 163 114 128 114C93 114 62 100 62 68Z", 0., HEAD.0, HEAD.1),
    flat("O101 72 12O155 72 12", EYE),
    flat("M95.9 155.300C95.9 152.4 97.5 149.7 100 148.200C102.5 146.7 105.6 146.7 108.2 148.100L156.1 174.800C158.7 176.2 160.3 179 160.3 182C160.3 185 158.7 187.8 156.1 189.200L108.2 215.900C105.6 217.3 102.5 217.3 100 215.800C97.5 214.3 95.9 211.6 95.9 208.700Z", PLAY),
];

pub fn logo(size: f32) -> El {
    draw(paint).size(size, size)
}

pub fn paint(c: &mut dyn Canvas, r: Rect, al: f32) {
    // 路径按 24 格缩放，这里换算成 256 格。
    let k = r.w / 256.;
    let q = rect(r.x, r.y, 24. * k, 24. * k);
    for Part(d, w, a, b) in if r.w <= 32. { SMALL } else { BIG } {
        let (p, ca, cb) = (parse(d), rgb(a.2).a(al), rgb(b.2).a(al));
        if ca == cb { c.path(&p, q, w * k, ca) } else { c.shade(&p, q, (a.0, a.1, ca), (b.0, b.1, cb)) }
    }
}

/// 浏览器版用的 SVG。
#[cfg(not(windows))]
pub fn svg(small: bool) -> String {
    let (mut defs, mut body) = (String::new(), String::new());
    for (i, Part(d, w, a, b)) in if small { SMALL } else { BIG }.iter().enumerate() {
        let d: String = parse(d)
            .iter()
            .map(|s| match s {
                Seg::Move(x, y) => format!("M{x} {y}"),
                Seg::Line(x, y) => format!("L{x} {y}"),
                Seg::Cubic(a, b, c, d, e, f) => format!("C{}", [a, b, c, d, e, f].map(|v| format!("{}", (v * 10.).round() / 10.)).join(" ")),
                Seg::Close => "Z".into(),
            })
            .collect();
        let ink = if a.2 == b.2 {
            format!("#{:06x}", a.2)
        } else {
            defs += &format!(r##"<linearGradient id="{i}" gradientUnits="userSpaceOnUse" x1="{}" y1="{}" x2="{}" y2="{}"><stop stop-color="#{:06x}"/><stop offset="1" stop-color="#{:06x}"/></linearGradient>"##, a.0, a.1, b.0, b.1, a.2, b.2);
            format!("url(#{i})")
        };
        body += &if *w > 0. {
            format!(r#"<path d="{d}" fill="none" stroke="{ink}" stroke-width="{w}" stroke-linecap="round" stroke-linejoin="round"/>"#)
        } else {
            format!(r#"<path d="{d}" fill="{ink}"/>"#)
        };
    }
    format!(r#"<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 256 256"><defs>{defs}</defs>{body}</svg>"#)
}
