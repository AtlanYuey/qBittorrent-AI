//! 连接端：主端有新集可以看了就说一声。一直挂着一个请求，有消息时主端才回应，平时什么也不做。
use crate::json::*;
use crate::{find, http, store};
use serde_json::Value;
use std::io::Read;
use std::time::{Duration, Instant};

fn prefs() -> Value {
    std::fs::read(store::data_dir().join("ui.json")).ok().and_then(|b| serde_json::from_slice(&b).ok()).unwrap_or(Value::Null)
}

/// 一直等新集，有了就调用 show；图标还没放好时它返回 false，过一会儿再说。rest 在每次开始等之前调用。
pub fn watch(show: impl Fn(&str, &str) -> bool, rest: impl Fn()) -> ! {
    let mut at = At::default();
    let mut fails = 0;
    loop {
        rest();
        let begin = Instant::now();
        let wait = if at.ask(&show).is_some() {
            fails = 0;
            if begin.elapsed() < Duration::from_secs(1) { 2 } else { 0 }
        } else {
            // 主端关着，或者不在家里的网络时，越试越慢。
            fails = (fails + 1).min(5);
            (10u64 << fails).min(300)
        };
        std::thread::sleep(Duration::from_secs(wait));
    }
}

#[derive(Default)]
struct At {
    host: String,
    saved: String, // 界面记下的地址
    addr: String,  // 现在用的地址，主端换了 IP 时会不同
    sure: bool,    // 已经确认这个地址就是自己的主端
    seen: Option<i64>,
}

impl At {
    fn ask(&mut self, show: &impl Fn(&str, &str) -> bool) -> Option<()> {
        let p = prefs();
        if p.s("role") != "client" || p.s("host").is_empty() {
            return None;
        }
        let file = store::data_dir().join("news.txt");
        if self.host != p.s("host") || self.saved != p.s("addr") {
            let (host, addr) = (p.s("host").to_string(), p.s("addr").to_string());
            // 存的是“主端编号 说到第几条”，换了主端就重新开始。
            let seen = std::fs::read_to_string(&file).ok().and_then(|s| s.trim().strip_prefix(&host)?.trim().parse().ok());
            *self = At { host, saved: addr.clone(), addr, sure: false, seen };
        }
        if !self.sure {
            // 换了网络以后，同一个地址上可能是别人的设备：先问清楚是不是自己的主端，再交出令牌。
            if !self.is_host() {
                let me = store::computer();
                self.addr = find::discover(&me, Duration::from_millis(1500)).into_iter().find(|f| f.id == self.host)?.addr;
                if !self.is_host() {
                    return None;
                }
            }
            self.sure = true;
        }
        let path = self.seen.map_or("/api/news".into(), |n| format!("/api/news?after={n}"));
        let Some(v) = get(&self.addr, &store::unprotect(p.s("token")), &path, 300) else {
            self.sure = false;
            return None;
        };
        let last = v.get("last")?.as_i64()?;
        if !v.s("title").is_empty() && !prefs().b("mute") {
            while !show(v.s("title"), v.s("text")) {
                std::thread::sleep(Duration::from_secs(5));
            }
        }
        if self.seen != Some(last) {
            self.seen = Some(last);
            let _ = std::fs::write(&file, format!("{} {last}", self.host));
        }
        Some(())
    }
    fn is_host(&self) -> bool {
        get(&self.addr, "", "/api/session", 5).is_some_and(|v| v.s("id") == self.host)
    }
}

fn get(addr: &str, token: &str, path: &str, wait: u64) -> Option<Value> {
    let r = http::send(addr, token, "GET", path, "", b"", Duration::from_secs(wait)).ok()?;
    if r.code != 200 {
        return None;
    }
    let mut s = String::new();
    r.body.take(64 << 10).read_to_string(&mut s).ok()?;
    serde_json::from_str(&s).ok()
}
