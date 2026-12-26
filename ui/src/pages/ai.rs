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
    if !a.val("ai:key").trim().is_empty() || p.b("local") || saved(a, &id) {
        models(a);
    } else {
        a.focus("ai:key");
    }
}

/// 这一家已经存过密钥，可以直接再加一个模型。
fn saved(a: &App, id: &str) -> bool {
    a.state.l("ais").iter().any(|x| x.s("provider") == id)
}

fn body(a: &App) -> Value {
    let p = a.ai.provider.as_ref().map(|p| p.s("id").to_string()).unwrap_or_default();
    let base = if p == "custom" { a.val("ai:base").trim() } else { "" };
    json!({"ID": a.ai.id, "Provider": p, "Key": a.val("ai:key").trim(), "Base": base})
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
                a.toast(if a.ai.id.is_empty() { "AI 已接入" } else { "已换好" });
                close(a);
                a.refresh();
            }
            Err(e) => a.ai.err = e,
        }
    });
}

pub fn ready(a: &App) -> bool {
    !a.state.l("ais").is_empty()
}

fn close(a: &mut App) {
    a.ai = Ai { list: std::mem::take(&mut a.ai.list), ..Default::default() };
    a.ui.edit("ai:key").set("");
    a.ui.edit("ai:model").set("");
}

pub fn view(a: &mut App) -> El {
    let t = a.ui.theme;
    let has = ready(a);
    if has && !a.ai.edit {
        return list(a);
    }
    let p = a.ai.provider.clone();
    let custom = p.as_ref().is_some_and(|p| p.s("id") == "custom");
    let key = field("ai:key").pass().hint(if p.as_ref().is_some_and(|p| saved(a, p.s("id"))) { "已保存密钥，要换才填" } else { "粘贴 API 密钥，会自动认出是哪家" }).pads(8., 12.).r(9.).bg(t.field).line(t.line).grow().enter(|a| if a.ai.provider.is_some() { models(a) });
    let mut l: Vec<El> = vec![];
    if has {
        l.push(row![text(if a.ai.id.is_empty() { "再加一个 AI" } else { "更换" }).px(15.).semi().grow(), btn(&t, "取消").on(close)]);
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
    let now = a.state.l("ais").iter().find(|x| x.s("id") == a.ai.id).map(|x| x.s("model").to_string()).unwrap_or_default();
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

/// 已接入的 AI，从上往下用。
fn list(a: &mut App) -> El {
    let t = a.ui.theme;
    let l = a.state.l("ais").to_vec();
    let n = l.len();
    let ids: Vec<String> = l.iter().map(|x| x.s("id").to_string()).collect();
    let swap = |i: usize, j: usize| {
        let mut v = ids.clone();
        v.swap(i, j);
        move |a: &mut App| {
            a.call("ai:order", "/api/ai/order", Some(json!({"IDs": v})), |a, r| match r {
                Ok(_) => a.refresh(),
                Err(e) => a.oops(&e),
            })
        }
    };
    let mut rows: Vec<El> = l.iter().enumerate().map(|(i, x)| {
        let (up, down) = (tool(&t, Icon::Above, "上移"), tool(&t, Icon::Down, "下移"));
        let (x1, id, name) = (x.clone(), x.s("id").to_string(), format!("{} 的 {}", x.s("name"), x.s("model")));
        let note = x.s("text");
        row![
            text((i + 1).to_string()).color(t.faint).mid().lines(1).w(18.),
            col![
                row![text(x.s("name")).semi().lines(1), if x.b("vision") { tag("能看图", t.good) } else { tag("看不了图", t.soft) }, (n > 1 && x.b("now")).then(|| tag("正在用", t.accent))].gap(8.),
                dim(&t, x.s("model")).lines(1),
                (!note.is_empty()).then(|| text(note).px(12.5).color(if x.b("bad") { t.warn } else { t.soft }).lines(2)),
            ].gap(1.).grow(),
            (n > 1).then(|| if i > 0 { up.on(swap(i, i - 1)) } else { up.disabled(true) }),
            (n > 1).then(|| if i + 1 < n { down.on(swap(i, i + 1)) } else { down.disabled(true) }),
            btn(&t, "更换").on(move |a| {
                close(a);
                (a.ai.edit, a.ai.id) = (true, x1.s("id").into());
                a.ui.edit("ai:base").set(if x1.s("provider") == "custom" { x1.s("base") } else { "" });
                let p = a.ai.list.iter().find(|p| p.s("id") == x1.s("provider")).cloned();
                a.ai.provider = Some(p.unwrap_or_else(|| json!({"id": x1.s("provider"), "name": x1.s("name"), "local": x1.b("local")})));
                models(a);
            }),
            tool(&t, Icon::Trash, "删除").on(move |a| {
                let id = id.clone();
                let last = a.state.l("ais").len() == 1;
                let note = if last { "会删除保存的密钥。追番照常进行，但不能看图认番，也听不懂太随意的说法。" } else { "会删除为它保存的密钥，其他 AI 不受影响。" };
                ask(a, &format!("删除 {name}？"), note, "删除", true, None, move |a, _| {
                    a.act("/api/ai/remove", json!({"ID": id}), "已删除");
                    a.refresh();
                });
            }),
        ].gap(8.).pads(9., 14.)
    }).collect();
    rows.push(row![btn(&t, "再加一个 AI").on(|a| {
        close(a);
        (a.ai.edit, a.ai.all) = (true, true);
        a.ui.edit("ai:base").set("");
        providers(a);
        a.focus("ai:key");
    }), dim(&t, if n > 1 { "同一家也可以加好几个模型" } else { "现在只有一个，它没反应时没有别的可换" }).lines(1)].gap(12.).pads(10., 14.));
    let mut more: Vec<El> = vec![];
    if n > 1 {
        more.push(settings::num(a, "aiWait", "多久没反应就换下一个", "看图时会等两倍的时间；一直在回答的不会打断", "秒"));
    }
    more.push(settings::test(a, "aitest", "全部测一遍", "/api/test/ai", |v| {
        let bad: Vec<&str> = v.l("bad").iter().filter_map(|x| x.as_str()).collect();
        if bad.is_empty() { Ok("都能用".into()) } else { Err(bad.join("；")) }
    }));
    let blind = !l.iter().any(|x| x.b("vision"));
    col![
        group(&t, rows),
        group(&t, more),
        blind.then(|| tip(&t, Icon::Photo, t.warn, "这里的模型都看不了图。发图认番要再加一个标着“能看图”的，或者用对话页右上角的范本，让别的 AI 帮忙看。")),
    ].gap(12.)
}
