//! 字幕来源：列出、对比、选定。
use super::*;
use crate::app::Compare;
use crate::date;
use crate::theme::Theme;
use serde_json::{Value, json};

pub fn name(s: &Value, key: &str) -> String {
    match key {
        "" | "auto" => return "自动选择".into(),
        "mkv" => return "视频内封字幕".into(),
        "hard" => return "画面自带字幕".into(),
        _ => {}
    }
    let x = s.l("subs").iter().find(|x| x.s("key") == key);
    x.map(full).unwrap_or_else(|| key.split('|').nth(1).unwrap_or(key).into())
}

fn full(x: &Value) -> String {
    if x.s("lang") == "cht" && x.s("where") == "telegram" { format!("{} 繁体", x.s("platform")) } else { x.s("platform").into() }
}

/// 每集一小格，有字幕的填上颜色。
fn cover_map(t: &Theme, s: &Value, x: &Value) -> El {
    let have = x.l("eps");
    let all: Vec<bool> = s.l("eps").iter().filter(|e| e.s("state") != "future").map(|e| have.iter().any(|n| n.as_f64() == Some(e.f("n")))).collect();
    let (on, off) = (t.accent, t.fill);
    let n = all.len().max(1);
    draw(move |c, r, al| {
        let w = ((r.w + 2.) / n as f32 - 2.).clamp(2., 9.);
        for (i, v) in all.iter().enumerate() {
            c.fill(rect(r.x + i as f32 * (w + 2.), r.y, w, r.h), 2., if *v { on } else { off }.fade(al));
        }
    }).size(150., 9.)
}

pub fn view(a: &mut App, s: &Value) -> El {
    let t = a.ui.theme;
    let id = s.s("id").to_string();
    let pick = s.s("subPick").to_string();
    let busy = s.b("subsBusy") || a.is_busy("scan");
    let i1 = id.clone();
    let scan = wait(icon_btn(&t, Icon::Search, if busy { "正在查找" } else { "重新查找" }), busy, &t).on(move |a| {
        a.call("scan", "/api/subs/scan", Some(json!({"ID": i1})), |a, r| match r {
            Ok(_) => a.load_show(),
            Err(e) => a.oops(&e),
        })
    });
    let scan = if busy { scan.disabled(true) } else { scan };
    let at = date::when(s.s("subsAt"));
    let intro = row![
        text(if at.is_empty() { "把能找到的字幕都列出来，由你决定用哪个。".to_string() } else { format!("{at}查找过。选定后，之后的每一集都用它；它还没出时先用别的顶上，出来后自动换。") }).px(13.).color(t.soft).grow(),
        scan
    ].gap(12.);
    let note = (!s.s("subsNote").is_empty()).then(|| tip(&t, Icon::Alert, t.warn, s.s("subsNote")));
    let use_it = |key: &str| {
        let (id, key) = (id.clone(), key.to_string());
        move |a: &mut App| a.act("/api/subs/pick", json!({"ID": id, "Key": key}), if key.is_empty() { "已恢复自动选择" } else { "已选定，已下好的集会马上换" })
    };
    let mut rows = vec![row![row![].w(17.), col![text("自动选择"), dim(&t, "先用视频内封的简体，没有就从频道里挑时间轴对得上的")].grow(), if pick.is_empty() { tag("正在用", t.accent) } else { btn(&t, "用这个").on(use_it("")) }].gap(12.).pads(10., 14.)];
    for x in s.l("subs") {
        let key = x.s("key").to_string();
        let on = a.marked.contains(&key);
        let used = s.l("eps").iter().filter(|e| e.at("sub").s("key") == key && e.s("state") == "done").count();
        let (k2, hard) = (key.clone(), key == "hard");
        let mut tags = vec![tag(if x.s("lang") == "cht" { "繁体" } else { "简体" }, if x.s("lang") == "cht" { t.warn } else { t.good })];
        for f in x.l("formats") {
            tags.push(tag(f.as_str().unwrap_or(""), t.soft));
        }
        if x.b("ai") {
            tags.push(tag("AI 归类", t.accent).tip("文件名认不出来，由 AI 判断平台和集数"));
        }
        let mut info = vec![format!("{} 集", x.l("eps").len())];
        let w = date::when(x.s("latest"));
        if !w.is_empty() && x.s("where") == "telegram" {
            info.push(format!("最新 {w}"));
        }
        if used > 0 {
            info.push(format!("{used} 集正在用"));
        }
        let mark = check(&t, on, "").w(17.);
        let mark = if hard { row![].w(17.) } else { mark.on(move |a| if let Some(i) = a.marked.iter().position(|x| *x == k2) {
            a.marked.remove(i);
        } else if a.marked.len() >= 4 {
            a.toast("一次最多对比 4 个");
        } else {
            a.marked.push(k2.clone());
        }).tip("勾选后对比") };
        rows.push(row![
            mark,
            col![row![text(x.s("platform")).semi().lines(1), tags].gap(7.), row![cover_map(&t, s, x), dim(&t, info.join("，")).lines(1)].gap(10.), text(x.s("sample")).px(12.).color(t.faint).lines(1)].gap(3.).grow(),
            if pick == key { tag("正在用", t.accent) } else { btn(&t, "用这个").on(use_it(&key)) }
        ].gap(12.).pads(10., 14.));
    }
    if s.l("subs").is_empty() {
        rows.push(row![dim(&t, if busy { "正在查找频道和视频里的字幕…" } else { "还没有找到。下好第一集、登录 Telegram 后会自动查找，也可以点“重新查找”。" })].pads(14., 14.));
    }
    let n = a.marked.len();
    let i2 = id.clone();
    let cmp = (s.l("subs").len() > 1).then(|| row![
        dim(&t, if n == 0 { "拿不准时，勾选几个来源放在一起看。".to_string() } else { format!("已勾选 {n} 个") }).grow(),
        main_btn(&t, "对比译文").disabled(n < 2).on(move |a| {
            let keys = a.marked.clone();
            compare(a, &i2, keys, None);
        })
    ].gap(10.));
    col![intro, note, group(&t, rows), cmp].gap(12.)
}

/// 只给一集选来源。
pub fn pick_one(a: &mut App, id: &str, n: f64) {
    let id = id.to_string();
    a.sheet("subpick", 460., move |a| {
        let t = a.ui.theme;
        let s = a.show.clone();
        let e = s.l("eps").iter().find(|e| e.f("n") == n).cloned().unwrap_or(Value::Null);
        let now = e.at("sub").s("key").to_string();
        let one = |key: &str, title: String, note: String, on: bool| {
            let (id, key) = (id.clone(), key.to_string());
            row![col![text(title).lines(1), dim(&t, note).lines(1)].grow(), on.then(|| icon(Icon::Check, 16., t.accent))].gap(10.).pads(8., 14.).over(t.hover).on(move |a| {
                a.close();
                a.act("/api/subs/pick", json!({"ID": id, "N": n, "Key": key}), "正在换字幕");
            })
        };
        let mut rows = vec![one("", "自动选择".into(), "按默认顺序挑".into(), false)];
        let mut keys = vec![];
        for x in s.l("subs") {
            if x.l("eps").iter().any(|v| v.as_f64() == Some(n)) {
                rows.push(one(x.s("key"), full(x), x.s("sample").into(), now == x.s("key")));
                if x.s("key") != "hard" {
                    keys.push(x.s("key").to_string());
                }
            }
        }
        let i2 = id.clone();
        let cmp = (keys.len() > 1).then(|| btn(&t, "先对比译文").on(move |a| {
            a.close();
            compare(a, &i2, keys.iter().take(4).cloned().collect(), Some(n));
        }));
        panel(&format!("第 {} 集用哪个字幕", e.s("label")), col![group(&t, rows)].scroll("subpick").max_h(420.), vec![btn(&t, "取消").on(|a| a.close())].into_iter().chain(cmp).collect())
    });
}

fn load(a: &mut App) {
    a.cmp.data = None;
    a.cmp.verdict = None;
    a.ui.scrolls.remove("cmp");
    let (n, keys) = (a.cmp.n, a.cmp.keys.clone());
    a.busy.remove("cmp");
    a.call("cmp", "/api/subs/compare", Some(json!({"ID": a.cmp.show, "N": n, "Keys": keys.clone()})), move |a, r| {
        if a.cmp.n == n && a.cmp.keys == keys {
            a.cmp.data = Some(r);
        }
    });
}

pub fn compare(a: &mut App, id: &str, keys: Vec<String>, n: Option<f64>) {
    // 默认看这些来源都有的、最新的一集。
    let s = a.show.clone();
    let has = |n: f64| keys.iter().filter(|k| s.l("subs").iter().any(|x| x.s("key") == **k && x.l("eps").iter().any(|v| v.as_f64() == Some(n)))).count();
    let done: Vec<f64> = s.l("eps").iter().filter(|e| e.s("state") == "done").map(|e| e.f("n")).collect();
    let best = done.iter().copied().max_by_key(|x| (has(*x), (*x * 10.) as i64));
    let Some(n) = n.or(best) else {
        a.oops("下好至少一集后才能对比");
        return;
    };
    a.cmp = Compare { show: id.into(), n, keys, data: None, verdict: None };
    load(a);
    a.sheet("compare", 1040., |a| {
        let t = a.ui.theme;
        let s = a.show.clone();
        let n = a.cmp.n;
        let eps: Vec<(f64, String)> = s.l("eps").iter().filter(|e| e.s("state") == "done").map(|e| (e.f("n"), e.s("label").to_string())).collect();
        let label = eps.iter().find(|e| e.0 == n).map_or(String::new(), |e| e.1.clone());
        let which = select(&t, &format!("第 {label} 集"), move |a| {
            let now = a.cmp.n;
            eps.iter().map(|(v, l)| { let v = *v; item(&format!("第 {l} 集"), move |a| {
                a.cmp.n = v;
                load(a);
            }).tick(v == now) }).collect()
        }).w(110.);
        let judging = a.is_busy("judge");
        let ai = a.state.at("setup").b("ai");
        let judge = ai.then(|| wait(icon_btn(&t, Icon::Spark, if judging { "AI 正在比较" } else { "让 AI 评价" }), judging, &t).on(|a| {
            let (n, keys) = (a.cmp.n, a.cmp.keys.clone());
            a.cmp.verdict = None;
            a.call("judge", "/api/subs/judge", Some(json!({"ID": a.cmp.show, "N": n, "Keys": keys.clone()})), move |a, r| {
                if a.cmp.n == n && a.cmp.keys == keys {
                    a.cmp.verdict = Some(r);
                }
            });
        }));
        let judge = judge.map(|e| if judging { e.disabled(true) } else { e });
        let top = row![text("对比译文").px(16.).semi().grow(), judge, which, tool(&t, Icon::Close, "关闭").on(|a| a.close())].gap(10.);
        let body = match &a.cmp.data {
            None => row![spin(22., t.soft), text("正在取字幕并对齐时间…").color(t.soft)].gap(10.).middle().h(300.),
            Some(Err(e)) => row![tip(&t, Icon::Alert, t.bad, e)].h(120.),
            Some(Ok(d)) => {
                let d = d.clone();
                let v = a.cmp.verdict.clone();
                let good = v.as_ref().and_then(|v| v.as_ref().ok()).cloned();
                let heads: Vec<El> = d.l("names").iter().enumerate().map(|(i, n)| {
                    let key = a.cmp.keys.get(i).cloned().unwrap_or_default();
                    let id = a.cmp.show.clone();
                    let err = d.l("errs").get(i).and_then(|e| e.as_str()).unwrap_or("").to_string();
                    let say = good.as_ref().and_then(|g| g.l("notes").get(i).and_then(|x| x.as_str().map(|s| s.to_string()))).unwrap_or_default();
                    let best = good.as_ref().is_some_and(|g| g.at("best").as_i64() == Some(i as i64));
                    let on = s.s("subPick") == key;
                    col![
                        row![text(n.as_str().unwrap_or("")).semi().lines(1), best.then(|| tag("AI 推荐", t.accent)), space(), if on { tag("正在用", t.accent) } else { btn(&t, "用这个").h(26.).on(move |a| {
                            a.close();
                            a.act("/api/subs/pick", json!({"ID": id, "Key": key}), "已选定，已下好的集会马上换");
                        }) }].gap(7.),
                        (!err.is_empty()).then(|| dim(&t, err).color(t.warn)),
                        (!say.is_empty()).then(|| dim(&t, say)),
                    ].gap(3.).grow().own(At::Start)
                }).collect();
                let sum = match &v {
                    Some(Ok(g)) if !g.s("text").is_empty() => Some(tip(&t, Icon::Spark, t.accent, g.s("text"))),
                    Some(Err(e)) => Some(tip(&t, Icon::Alert, t.bad, e)),
                    _ => None,
                };
                let rows: Vec<El> = d.l("rows").iter().enumerate().map(|(i, r)| {
                    let at = r.f("at");
                    let cells: Vec<El> = r.l("cells").iter().map(|c| {
                        let s = c.as_str().unwrap_or("");
                        if s.is_empty() { text("—").color(t.faint).grow().own(At::Start) } else { text(s).grow().own(At::Start) }
                    }).collect();
                    row![text(format!("{:02}:{:02}", at as i64 / 60, at as i64 % 60)).px(12.).color(t.faint).lines(1).w(46.).own(At::Start).shift(1.), cells].gap(14.).pads(5., 12.).bg(if i % 2 == 0 { t.hover.fade(0.6) } else { t.hover.a(0.) })
                }).collect();
                let none = rows.is_empty().then(|| row![dim(&t, "没有可以对比的文字")].pad(20.));
                col![sum, row![row![].w(46.), heads].gap(14.).pads(0., 12.), col![rows, none].scroll("cmp").grow_h().r(9.).line(t.line)].gap(12.).grow_h()
            }
        };
        let h = a.ui.size.1 - 90.;
        col![top, body.max_h(h - 80.)].gap(14.).pad(18.).h(h)
    });
}
