//! 接入 AI：贴上密钥就认出是哪家，再点选模型。引导和设置里都用它。
use super::*;
use crate::app::Ai;
use crate::signin;
use serde_json::{Value, json};

const GPT: &str = "chatgpt";
/// OpenAI 要求在用到套餐的地方给出这个页面。
pub const USAGE: &str = "https://chatgpt.com/settings/usage";

/// 用一个登录过的 ChatGPT 账号选模型。
fn with(a: &mut App, account: &str) {
    a.ai.account = account.into();
    choose(a, json!({"id": GPT, "name": "ChatGPT"}));
}

/// 登录完成。
pub fn signed(a: &mut App, v: &Value) {
    // 只是重新登录原来那个账号，模型不用再选。
    if a.state.l("ais").iter().any(|x| x.s("id") == a.ai.id && x.s("account") == v.s("account")) {
        close(a);
        return a.toast("已重新登录 ChatGPT");
    }
    a.ai.edit = true;
    with(a, v.s("account"));
    if v.b("first") {
        a.sheet("plan", 420., |a| {
            let t = a.ui.theme;
            panel("正在使用你的 ChatGPT 套餐", col![
                row![solid(Icon::ChatGpt, 34., t.text)].middle().trbl(4., 0., 6., 0.),
                text("选好模型后，AY-Anime 里用到它的地方都算在你的 ChatGPT 套餐里，AY-Anime 本身不收费。用了多少、最多让它用多少，可以在 ChatGPT 的设置里管理。").color(t.soft),
            ].gap(8.), vec![btn(&t, "管理用量").on(|_| os::open(USAGE)), main_btn(&t, "知道了").on(|a| a.close())])
        });
    }
}

/// 按 OpenAI 的样式要求：黑底或白底，带标志。
fn sign_btn(t: &Theme, label: &str) -> El {
    let (bg, fg) = if t.dark { (rgb(0xffffff), rgb(0x0d0d0d)) } else { (rgb(0x0d0d0d), rgb(0xffffff)) };
    row![solid(Icon::ChatGpt, 16., fg), text(label).lines(1).semi().color(fg)].gap(8.).trbl(0., 16., 0., 13.).h(34.).r(4.).bg(bg).over(fg.a(0.12)).middle()
}

/// 用 ChatGPT 账号登录的入口，或者正在等浏览器里登录完。
fn plan(a: &mut App) -> El {
    let t = a.ui.theme;
    if let Some(l) = &a.ai.login {
        let (url, open) = (l.url.clone(), l.paste);
        let mut rows: Vec<El> = vec![row![spin(18., t.soft), col![text("在浏览器里登录 ChatGPT").semi(), dim(&t, "登录并允许使用套餐后，这里会自动继续")].gap(1.).grow(), btn(&t, "重新打开").on(move |_| os::open(&url)), btn(&t, "取消").on(|a| if a.ai.id.is_empty() { a.ai.login = None } else { close(a) })].gap(10.)];
        if open {
            rows.push(row![field("ai:back").hint("粘贴 http://127.0.0.1 开头的网址").pads(8., 12.).r(4.).bg(t.field).line(t.line).grow().enter(signin::paste), wait(main_btn(&t, "确定").h(36.), a.is_busy("ai:back"), &t).on(signin::paste)].gap(8.));
        } else {
            rows.push(row![link(&t, "登录后页面打不开？", |a| {
                if let Some(l) = &mut a.ai.login {
                    l.paste = true;
                }
                a.focus("ai:back");
            }).px(13.)]);
        }
        return card(&t).pad(14.).gap(12.).kids(rows);
    }
    let busy = a.is_busy("ai:login");
    let known = a.state.l("accounts").to_vec();
    let mut rows = vec![row![
        col![text("用 ChatGPT 会员额度，不用填密钥").semi(), dim(&t, "Go、Plus、Pro 或 Business 账号都可以，用量算在你自己的套餐里")].gap(1.).grow(),
        wait(sign_btn(&t, if known.is_empty() { "使用 ChatGPT 登录" } else { "登录另一个账号" }), busy, &t).on(|a| signin::start(a, "")),
    ].gap(12.)];
    for x in known {
        let (id, id2, live) = (x.s("id").to_string(), x.s("id").to_string(), x.b("in"));
        let used = a.state.l("ais").iter().any(|y| y.s("account") == id);
        let mail = x.s("email").to_string();
        rows.push(row![
            solid(Icon::ChatGpt, 16., t.soft),
            text(if mail.is_empty() { "ChatGPT 账号" } else { &mail }).lines(1).grow(),
            if live { main_btn(&t, "选模型").on(move |a| with(a, &id)) } else { btn(&t, "重新登录").on(move |a| signin::start(a, &id)) },
            (!used).then(|| tool(&t, Icon::Close, "退出并移除这个账号").on(move |a| {
                a.call("ai:forget", "/api/ai/chatgpt/forget", Some(json!({"Account": id2})), |a, r| {
                    gone(a, r, "已移除");
                    a.refresh();
                })
            })),
        ].gap(9.));
    }
    card(&t).pad(14.).gap(11.).kids(rows)
}

/// 退出登录的结果。OpenAI 没收到时，要告诉用户怎样自己断开。
fn gone(a: &mut App, r: Result<Value, String>, ok: &str) {
    match r {
        Ok(v) if v.get("told").is_some_and(|x| x == false) => a.oops("已从这里删除，但没能通知 OpenAI。可以到 ChatGPT 的“设置 → 安全与登录”里断开 AY-Anime"),
        Ok(_) => a.toast(ok),
        Err(e) => a.oops(&e),
    }
}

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
    if !a.val("ai:key").trim().is_empty() || p.b("local") || id == GPT || saved(a, &id) {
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
    if p == GPT {
        return json!({"ID": a.ai.id, "Provider": p, "Account": a.ai.account});
    }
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
    a.notes.remove("aitest");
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
    let gpt = p.as_ref().is_some_and(|p| p.s("id") == GPT);
    let key = field("ai:key").pass().hint(if p.as_ref().is_some_and(|p| saved(a, p.s("id"))) { "已保存密钥，要换才填" } else { "粘贴 API 密钥，会自动认出是哪家" }).pads(8., 12.).r(4.).bg(t.field).line(t.line).grow().enter(|a| if a.ai.provider.is_some() { models(a) });
    let mut l: Vec<El> = vec![];
    if has && a.ai.login.is_none() {
        l.push(row![text(if a.ai.id.is_empty() { "再加一个 AI" } else { "更换" }).px(15.).semi().grow(), btn(&t, "取消").on(close)]);
    }
    let local = p.as_ref().is_some_and(|p| p.b("local"));
    if p.is_none() || a.ai.login.is_some() {
        l.push(plan(a));
        if a.ai.login.is_some() {
            return col![l].gap(12.);
        }
        l.push(dim(&t, "或者用 API 密钥").trbl(4., 0., 0., 2.));
    }
    if !local && !gpt {
        l.push(row![key, icon_btn(&t, Icon::Copy, "粘贴").h(36.).on(|a| {
            if let Some(s) = os::clip_text() {
                a.ui.edit("ai:key").set(s.trim());
                typed(a);
            }
        })].gap(8.));
    }
    if let Some(p) = &p {
        let url = p.s("url").to_string();
        let mail = a.state.l("accounts").iter().find(|x| x.s("id") == a.ai.account).map(|x| x.s("email").to_string()).unwrap_or_default();
        let what = if gpt { format!("ChatGPT 套餐　{mail}") } else if custom { "自定义接口".to_string() } else if local { format!("{}（在主端本机运行，不用密钥）", p.s("name")) } else { p.s("name").to_string() };
        l.push(row![
            if gpt { solid(Icon::ChatGpt, 16., t.text) } else { icon(Icon::Check, 16., t.good) },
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
            l.push(row![field("ai:base").hint("接口地址，例如 https://api.example.com/v1").pads(8., 12.).r(4.).bg(t.field).line(t.line).grow().enter(models), main_btn(&t, "读取模型").h(36.).on(models)].gap(8.));
        }
        l.push(model_list(a));
        if gpt && matches!(a.ai.models, Some(Err(_))) {
            let id = a.ai.account.clone();
            l.push(row![sign_btn(&t, "重新登录").on(move |a| signin::start(a, &id))]);
        }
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
    row![text(n).px(13.).lines(1)].pads(0., 13.).h(32.).r(4.).bg(t.card).line(t.line).over(t.hover).on(move |a| choose(a, p.clone()))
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
        row![icon(Icon::Search, 15., t.faint), field("ai:find").hint("搜索服务商").grow()].gap(8.).pads(6., 11.).r(4.).bg(t.field).line(t.line),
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
    let find = (n > 8).then(|| row![icon(Icon::Search, 15., t.faint), field("ai:model").hint(&format!("在 {n} 个模型里搜索")).grow()].gap(8.).pads(6., 11.).r(4.).bg(t.field).line(t.line));
    let h = (rows.len() as f32 * 38.).clamp(40., 266.);
    col![
        text("点一下要用的模型。选能看图的，就可以直接发图给它认番。").px(13.).color(t.soft),
        find,
        col![col![rows, none].scroll("ai:models").h(h)].bg(t.card).r(8.).line(t.line).clip()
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
        let (x1, x2, id, name) = (x.clone(), x.clone(), x.s("id").to_string(), format!("{} 的 {}", x.s("name"), x.s("model")));
        let note = x.s("text");
        let plan = !x.s("account").is_empty();
        let (acc, acc2) = (x.s("account").to_string(), x.s("account").to_string());
        row![
            text((i + 1).to_string()).color(t.faint).mid().lines(1).w(18.),
            col![
                row![text(x.s("name")).semi().lines(1), plan.then(|| tag("会员额度", t.accent)), if x.b("vision") { tag("能看图", t.good) } else { tag("看不了图", t.soft) }, (n > 1 && x.b("now")).then(|| tag("正在用", t.accent))].gap(8.),
                row![dim(&t, if x.s("email").is_empty() { x.s("model").to_string() } else { format!("{}　{}", x.s("model"), x.s("email")) }).lines(1), plan.then(|| link(&t, "管理用量", |_| os::open(USAGE)).px(12.5))].gap(10.),
                (!note.is_empty()).then(|| text(note).px(12.5).color(if x.b("bad") { t.warn } else { t.soft }).lines(2)),
            ].gap(1.).grow(),
            (n > 1).then(|| if i > 0 { up.on(swap(i, i - 1)) } else { up.disabled(true) }),
            (n > 1).then(|| if i + 1 < n { down.on(swap(i, i + 1)) } else { down.disabled(true) }),
            x.b("login").then(|| sign_btn(&t, "重新登录").h(30.).on(move |a| {
                close(a);
                a.ai.edit = true;
                (a.ai.id, a.ai.account) = (x2.s("id").into(), acc2.clone());
                signin::start(a, &acc2);
            })),
            btn(&t, "更换").on(move |a| {
                close(a);
                if x1.b("login") {
                    (a.ai.edit, a.ai.all, a.ai.id) = (true, true, x1.s("id").into());
                    return providers(a);
                }
                a.ai.account = acc.clone();
                (a.ai.edit, a.ai.id) = (true, x1.s("id").into());
                a.ui.edit("ai:base").set(if x1.s("provider") == "custom" { x1.s("base") } else { "" });
                let p = a.ai.list.iter().find(|p| p.s("id") == x1.s("provider")).cloned();
                a.ai.provider = Some(p.unwrap_or_else(|| json!({"id": x1.s("provider"), "name": x1.s("name"), "local": x1.b("local")})));
                models(a);
            }),
            tool(&t, Icon::Trash, "删除").on(move |a| {
                let id = id.clone();
                let l = a.state.l("ais");
                let last = l.len() == 1;
                let acc = l.iter().find(|x| x.s("id") == id).map(|x| x.s("account")).unwrap_or_default();
                let note = if !acc.is_empty() {
                    if l.iter().filter(|x| x.s("account") == acc).count() > 1 { "这个 ChatGPT 账号还有别的模型在用，会保持登录。" } else { "会同时退出这个 ChatGPT 账号，以后可以再登录。" }
                } else if last { "会删除保存的密钥。追番照常进行，但不能看图认番，也听不懂太随意的说法。" } else { "会删除为它保存的密钥，其他 AI 不受影响。" };
                ask(a, &format!("删除 {name}？"), note, "删除", true, None, move |a, _| {
                    a.call("ai:remove", "/api/ai/remove", Some(json!({"ID": id})), |a, r| {
                        gone(a, r, "已删除");
                        a.refresh();
                    });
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
        blind.then(|| tip(&t, Icon::Photo, t.warn, "这里的模型都看不了图。发图认番要再加一个标着“能看图”的，或者用“添加番剧”页右上角的范本，让别的 AI 帮忙看。")),
    ].gap(12.)
}
