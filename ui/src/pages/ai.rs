//! 接入 AI：贴上密钥就认出是哪家，再点选模型。引导和设置里都用它。
use super::*;
use crate::app::Ai;
use serde_json::{Value, json};

/// 密钥输入框有变化。
pub fn typed(a: &mut App) {
    let key = a.val("ai:key").trim().to_string();
    a.ai.err.clear();
    if key.len() < 12 {
        a.ai.cands.clear();
        return;
    }
    if a.ai.provider.as_ref().is_some_and(|p| p.s("id") == "custom") {
        return;
    }
    a.call("", "/api/ai/detect", Some(json!({"Key": key})), move |a, r| {
        if a.val("ai:key").trim() != key {
            return;
        }
        let Ok(v) = r else { return };
        let l = v.l("providers").to_vec();
        if v.b("sure") {
            choose(a, l[0].clone());
        } else {
            // 已经点过服务商的，不再打扰。
            if a.ai.provider.is_none() {
                a.ai.all = l.is_empty();
            }
            a.ai.cands = l;
            if a.ai.provider.is_some() {
                models(a);
            } else {
                providers(a);
            }
        }
    });
}

fn providers(a: &mut App) {
    if a.ai.list.is_empty() {
        a.call("providers", "/api/ai/providers", None, |a, r| match r {
            Ok(v) => a.ai.list = v.as_array().cloned().unwrap_or_default(),
            Err(e) => a.oops(&e),
        });
    }
}

fn choose(a: &mut App, p: Value) {
    a.ai.all = false;
    a.ai.models = None;
    a.ai.err.clear();
    a.ui.edit("ai:find").set("");
    a.ui.scrolls.remove("ai:models");
    let id = p.s("id").to_string();
    a.ai.provider = Some(p.clone());
    if id == "custom" {
        a.focus("ai:base");
        return;
    }
    if !a.val("ai:key").trim().is_empty() || p.b("local") {
        models(a);
    } else {
        a.focus("ai:key");
    }
}

fn body(a: &App) -> Value {
    let p = a.ai.provider.as_ref().map(|p| p.s("id").to_string()).unwrap_or_default();
    let base = if p == "custom" { a.val("ai:base").trim() } else { "" };
    json!({"Provider": p, "Key": a.val("ai:key").trim(), "Base": base})
}

/// 读取这家的全部模型。
pub fn models(a: &mut App) {
    a.ai.models = None;
    a.busy.remove("ai:models");
    let b = body(a);
    let c = b.clone();
    a.call("ai:models", "/api/ai/models", Some(b), move |a, r| {
        if body(a) == c {
            a.ai.models = Some(r.map(|v| v.l("models").to_vec()));
        }
    });
}

fn use_model(a: &mut App, m: Value) {
    let mut b = body(a);
    b["Model"] = json!(m.s("id"));
    b["Vision"] = json!(m.b("vision"));
    a.ai.trying = m.s("id").into();
    a.ai.err.clear();
    a.call("ai:use", "/api/ai/use", Some(b), move |a, r| {
        a.ai.trying.clear();
        match r {
            Ok(_) => {
                a.ai = Ai { list: std::mem::take(&mut a.ai.list), ..Default::default() };
                a.ui.edit("ai:key").set("");
                a.toast("AI 已接入");
                a.load_config();
                a.refresh();
            }
            Err(e) => a.ai.err = e,
        }
    });
}

pub fn ready(a: &App) -> bool {
    !a.config.at("config.llm").s("kind").is_empty()
}

pub fn view(a: &mut App) -> El {
    let t = a.ui.theme;
    if ready(a) && !a.ai.edit {
        return current(a);
    }
    let has = ready(a);
    let p = a.ai.provider.clone();
    let custom = p.as_ref().is_some_and(|p| p.s("id") == "custom");
    let key = field("ai:key").pass().hint("粘贴 API 密钥，会自动认出是哪家").pads(8., 12.).r(9.).bg(t.field).line(t.line).grow().enter(|a| if a.ai.provider.is_some() { models(a) });
    let mut l: Vec<El> = vec![];
    if has {
        l.push(row![text("更换 AI").px(15.).semi().grow(), btn(&t, "取消").on(|a| {
            a.ai.edit = false;
            a.ai.provider = None;
            a.ai.models = None;
        })]);
    }
    let local = p.as_ref().is_some_and(|p| p.b("local"));
    if !local {
        l.push(row![key, icon_btn(&t, Icon::Copy, "粘贴").h(36.).on(|a| {
            if let Some(s) = os::clip_text() {
                a.ui.edit("ai:key").set(s.trim());
                typed(a);
            }
        })].gap(8.));
    }
    if let Some(p) = &p {
        let url = p.s("url").to_string();
        let what = if custom { "自定义接口".to_string() } else if local { format!("{}（在主端本机运行，不用密钥）", p.s("name")) } else { p.s("name").to_string() };
        l.push(row![
            icon(Icon::Check, 16., t.good),
            text(what).semi().lines(1),
            (!url.is_empty() && !local).then(|| link(&t, "去申请密钥", move |_| os::open(&url)).px(13.)),
            space(),
            btn(&t, "换一家").on(|a| {
                a.ai.provider = None;
                a.ai.models = None;
                a.ai.all = true;
                providers(a);
            }),
        ].gap(9.));
        if custom {
            l.push(row![field("ai:base").hint("接口地址，例如 https://api.example.com/v1").pads(8., 12.).r(9.).bg(t.field).line(t.line).grow().enter(models), main_btn(&t, "读取模型").h(36.).on(models)].gap(8.));
        }
        l.push(model_list(a));
    } else {
        if !a.ai.cands.is_empty() && !a.ai.all {
            let c: Vec<El> = a.ai.cands.clone().into_iter().map(|p| chip(&t, p)).collect();
            l.push(col![text("好几家的密钥都是这种格式，点一下你的是哪家").px(13.).color(t.soft), row![c].gap(8.).wrap()].gap(9.));
        }
        l.push(if a.ai.all { all(a) } else { row![link(&t, "从 280 多家服务商里选", |a| {
            a.ai.all = true;
            providers(a);
        })] });
    }
    if !a.ai.err.is_empty() {
        l.push(tip(&t, Icon::Alert, t.bad, &a.ai.err.clone()));
    }
    col![l].gap(12.)
}

use crate::theme::Theme;
fn chip(t: &Theme, p: Value) -> El {
    let n = p.s("name").to_string();
    row![text(n).px(13.).lines(1)].pads(0., 13.).h(32.).r(9.).bg(t.card).line(t.line).over(t.hover).on(move |a| choose(a, p.clone()))
}

fn all(a: &mut App) -> El {
    let t = a.ui.theme;
    providers(a);
    let q = a.val("ai:find").trim().to_lowercase();
    let hit = |p: &&Value| q.is_empty() || p.s("name").to_lowercase().contains(&q) || p.s("id").contains(&q);
    let top: Vec<El> = a.ai.list.iter().filter(|p| p.b("top")).filter(hit).cloned().map(|p| chip(&t, p)).collect();
    let rest: Vec<El> = a.ai.list.iter().filter(|p| !p.b("top")).filter(hit).cloned().map(|p| chip(&t, p)).collect();
    let none = (top.is_empty() && rest.is_empty()).then(|| if a.ai.list.is_empty() { row![spin(18., t.soft)] } else { row![dim(&t, "没有这个名字，可以用“自定义接口”")] });
    let title = |s: &str| text(s).px(12.).semi().color(t.faint);
    let custom = chip(&t, json!({"id": "custom", "name": "自定义接口", "kind": "openai"}));
    col![
        row![icon(Icon::Search, 15., t.faint), field("ai:find").hint("搜索服务商").grow()].gap(8.).pads(6., 11.).r(9.).bg(t.field).line(t.line),
        col![
            none,
            (!top.is_empty()).then(|| title("常用")), row![top, custom].gap(8.).wrap(),
            (!rest.is_empty()).then(|| title("更多")), row![rest].gap(8.).wrap(),
        ].gap(9.).scroll("ai:all").h(300.).trbl(2., 14., 8., 2.)
    ].gap(10.)
}

fn model_list(a: &mut App) -> El {
    let t = a.ui.theme;
    if a.is_busy("ai:models") {
        return row![spin(18., t.soft), text("正在读取模型…").color(t.soft)].gap(9.).middle().h(80.);
    }
    let l = match &a.ai.models {
        None => return new(Dir::Col),
        Some(Err(e)) => return tip(&t, Icon::Alert, t.bad, &e.clone()),
        Some(Ok(l)) => l.clone(),
    };
    let q = a.val("ai:model").trim().to_lowercase();
    let busy = !a.ai.trying.is_empty();
    let now = a.config.at("config.llm").s("model").to_string();
    let rows: Vec<El> = l.iter().filter(|m| q.is_empty() || m.s("id").to_lowercase().contains(&q) || m.s("name").to_lowercase().contains(&q)).take(200).map(|m| {
        let (id, name) = (m.s("id"), m.s("name"));
        let m2 = m.clone();
        let e = row![
            row![text(if name.is_empty() { id } else { name }).lines(1), (!name.is_empty() && name != id).then(|| text(id).px(12.).color(t.faint).lines(1))].gap(9.).grow(),
            m.b("best").then(|| tag("推荐", t.accent)),
            m.b("vision").then(|| tag("能看图", t.good)),
            if a.ai.trying == id { spin(15., t.accent) } else if now == id { icon(Icon::Check, 15., t.accent) } else { row![].w(15.) }
        ].gap(8.).pads(0., 14.).h(38.).over(t.hover);
        if busy { e } else { e.on(move |a| use_model(a, m2.clone())) }
    }).collect();
    let n = l.len();
    let none = rows.is_empty().then(|| row![dim(&t, "没有匹配的模型")].pad(14.));
    let find = (n > 8).then(|| row![icon(Icon::Search, 15., t.faint), field("ai:model").hint(&format!("在 {n} 个模型里搜索")).grow()].gap(8.).pads(6., 11.).r(9.).bg(t.field).line(t.line));
    let h = (rows.len() as f32 * 38.).clamp(40., 266.);
    col![
        text("点一下要用的模型。选能看图的，就可以直接发图给它认番。").px(13.).color(t.soft),
        find,
        col![col![rows, none].scroll("ai:models").h(h)].bg(t.card).r(11.).line(t.line).clip()
    ].gap(10.)
}

fn current(a: &mut App) -> El {
    let t = a.ui.theme;
    let c = a.config.at("config.llm").clone();
    let name = a.config.s("aiName").to_string();
    let vis = c.b("vision");
    let id = a.config.s("aiProvider").to_string();
    let base = c.s("baseUrl").to_string();
    let edit = move |a: &mut App, keep: bool| {
        a.ai = Ai { edit: true, list: std::mem::take(&mut a.ai.list), ..Default::default() };
        a.ui.edit("ai:key").set("");
        a.ui.edit("ai:base").set(&base);
        if keep {
            let p = a.ai.list.iter().find(|p| p.s("id") == id).cloned().unwrap_or_else(|| json!({"id": id, "name": a.config.s("aiName")}));
            a.ai.provider = Some(p);
            models(a);
        } else {
            a.ai.all = true;
            providers(a);
        }
    };
    let e2 = edit.clone();
    col![
        group(&t, vec![
            row![row![icon(Icon::Spark, 22., t.accent)].size(40., 40.).r(10.).bg(t.tint).middle(), col![text(if name.is_empty() { c.s("baseUrl").to_string() } else { name }).semi().lines(1), dim(&t, c.s("model")).lines(1)].grow(), if vis { tag("能看图", t.good) } else { tag("看不了图", t.warn) }].gap(12.).pad(14.),
            row![btn(&t, "换个模型").on(move |a| edit(a, true)), btn(&t, "换一家服务商").on(move |a| e2(a, false)), space(), btn(&t, "停用").on(|a| ask(a, "停用 AI？", "会删除保存的密钥。追番照常进行，但不能看图认番，也听不懂太随意的说法。", "停用", true, None, |a, _| {
                a.act("/api/ai/off", json!({}), "AI 已停用");
                a.load_config();
            }))].gap(8.).pads(10., 14.),
        ]),
        (!vis).then(|| tip(&t, Icon::Photo, t.warn, "这个模型看不了图。发图认番要换成标着“能看图”的模型，或者用对话页右上角的范本，让别的 AI 帮忙看。")),
    ].gap(12.)
}
