//! 配色，分浅色和深色。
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
    pub text: Color,
    pub soft: Color,
    pub faint: Color,
    pub accent: Color,
    pub on_accent: Color,
    pub tint: Color, // 强调色的浅底
    pub hover: Color,
    pub fill: Color, // 普通按钮
    pub good: Color,
    pub warn: Color,
    pub bad: Color,
    pub shade: f32,
}

pub fn light(glass: bool) -> Theme {
    Theme {
        dark: false,
        side: rgb(0xe9edee).a(if glass { 0.72 } else { 1. }),
        page: rgb(0xfbfcfc),
        card: rgb(0xffffff),
        float: rgb(0xffffff),
        field: rgb(0xffffff),
        line: rgb(0x0f2a28).a(0.11),
        text: rgb(0x1a2221),
        soft: rgb(0x5b6766),
        faint: rgb(0x8b9695),
        accent: rgb(0x0c8577),
        on_accent: rgb(0xffffff),
        tint: rgb(0x0c8577).a(0.11),
        hover: rgb(0x0f2a28).a(0.055),
        fill: rgb(0x0f2a28).a(0.07),
        good: rgb(0x1a8a4c),
        warn: rgb(0xa86200),
        bad: rgb(0xc93a32),
        shade: 1.,
    }
}

pub fn dark(glass: bool) -> Theme {
    Theme {
        dark: true,
        side: rgb(0x20282a).a(if glass { 0.68 } else { 1. }),
        page: rgb(0x181d1e),
        card: rgb(0x212829),
        float: rgb(0x293132),
        field: rgb(0x151a1b),
        line: rgb(0xffffff).a(0.1),
        text: rgb(0xecf1f0),
        soft: rgb(0xa5b1af),
        faint: rgb(0x778583),
        accent: rgb(0x2fbfac),
        on_accent: rgb(0x06211d),
        tint: rgb(0x2fbfac).a(0.17),
        hover: rgb(0xffffff).a(0.065),
        fill: rgb(0xffffff).a(0.1),
        good: rgb(0x55c98a),
        warn: rgb(0xe9ab4c),
        bad: rgb(0xf0827a),
        shade: 2.2,
    }
}
