//! 配色，分浅色和深色。中性色取自 WinUI 的标准色板，强调色跟随 Windows 里选的颜色。
use crate::gfx::*;

#[derive(Clone, Copy)]
pub struct Theme {
    pub dark: bool,
    pub side: Color,  // 侧栏
    pub page: Color,  // 内容区
    pub card: Color,  // 分组卡片
    pub float: Color, // 弹窗、菜单
    pub field: Color,
    pub line: Color,
    pub edge: Color, // 输入框底边
    pub text: Color,
    pub soft: Color,
    pub faint: Color,
    pub accent: Color,
    pub on_accent: Color,
    pub tint: Color, // 强调色的浅底
    pub hover: Color,
    pub ctl: Color,  // 普通按钮
    pub fill: Color, // 进度条底、占位图
    pub good: Color,
    pub warn: Color,
    pub bad: Color,
    pub shade: f32,
}

/// 窗口的底色。侧栏有云母材质时只盖一半，没有时就是它。
pub fn base(dark: bool) -> Color {
    if dark { rgb(0x202020) } else { rgb(0xf3f3f3) }
}

/// `accent` 是系统的强调色：浅色模式用的和深色模式用的，读不到时用 Windows 默认的蓝色。
pub fn light(glass: bool, accent: Option<(u32, u32)>) -> Theme {
    let ac = rgb(accent.map_or(0x0067c0, |x| x.0));
    Theme {
        dark: false,
        side: base(false).a(if glass { 0.5 } else { 1. }),
        page: rgb(0xf9f9f9),
        card: rgb(0xffffff),
        float: rgb(0xfcfcfc),
        field: rgb(0xffffff),
        line: rgb(0).a(0.085),
        edge: rgb(0).a(0.45),
        text: rgb(0x1b1b1b),
        soft: rgb(0x606060),
        faint: rgb(0x8c8c8c),
        accent: ac,
        on_accent: ink_on(ac),
        tint: ac.a(0.1),
        hover: rgb(0).a(0.04),
        ctl: rgb(0xffffff).a(0.7),
        fill: rgb(0).a(0.06),
        good: rgb(0x0f7b0f),
        warn: rgb(0x9d5d00),
        bad: rgb(0xc42b1c),
        shade: 1.,
    }
}

pub fn dark(glass: bool, accent: Option<(u32, u32)>) -> Theme {
    let ac = rgb(accent.map_or(0x4cc2ff, |x| x.1));
    Theme {
        dark: true,
        side: base(true).a(if glass { 0.5 } else { 1. }),
        page: rgb(0x272727),
        card: rgb(0x323232),
        float: rgb(0x2c2c2c),
        field: rgb(0x1e1e1e).a(0.7),
        line: rgb(0xffffff).a(0.083),
        edge: rgb(0xffffff).a(0.545),
        text: rgb(0xffffff),
        soft: rgb(0xcfcfcf),
        faint: rgb(0x999999),
        accent: ac,
        on_accent: ink_on(ac),
        tint: ac.a(0.15),
        hover: rgb(0xffffff).a(0.06),
        ctl: rgb(0xffffff).a(0.07),
        fill: rgb(0xffffff).a(0.1),
        good: rgb(0x6ccb5f),
        warn: rgb(0xfce100),
        bad: rgb(0xff99a4),
        shade: 2.2,
    }
}

/// 写在强调色上的字用黑还是白，哪个清楚用哪个。
fn ink_on(c: Color) -> Color {
    let f = |x: f32| if x <= 0.04045 { x / 12.92 } else { ((x + 0.055) / 1.055).powf(2.4) };
    if 0.2126 * f(c.r) + 0.7152 * f(c.g) + 0.0722 * f(c.b) > 0.22 { rgb(0) } else { rgb(0xffffff) }
}
