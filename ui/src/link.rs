//! 与主端的连接：找到主端、保持连接、断开后自动恢复。
use crate::app::{App, Job};
use crate::http;
use crate::json::*;
use crate::os;
use serde_json::{Value, json};
use std::io::{BufRead, BufReader, Read};
use std::net::{Ipv4Addr, SocketAddr, ToSocketAddrs, UdpSocket};
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::mpsc::Sender;
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

pub const PORT: u16 = 8686;

/// 界面程序自己的设置，存在 ui.json。
#[derive(Clone, Default, Debug)]
pub struct Prefs {
    pub role: String, // host、client，空表示还没选过
    pub addr: String,
    pub token: String,
    pub host: String, // 主端编号，地址变了靠它找回来
    pub name: String,
    pub w: f32,
    pub h: f32,
    pub theme: String, // 空为跟随系统，light、dark
    pub quit: bool,    // 连接端关掉窗口就完全退出，不留在右下角
    pub told: bool,    // 已经提醒过它留在右下角
}

impl Prefs {
    pub fn load() -> Prefs {
        let v = std::fs::read(os::data_dir().join("ui.json")).ok().and_then(|b| serde_json::from_slice::<Value>(&b).ok()).unwrap_or(Value::Null);
        let t = |k: &str| v.s(k).to_string();
        Prefs { role: t("role"), addr: t("addr"), token: os::unprotect(v.s("token")), host: t("host"), name: t("name"), w: v.f("w") as f32, h: v.f("h") as f32, theme: t("theme"), quit: v.b("quit"), told: v.b("told") }
    }
    pub fn save(&self) {
        let v = json!({"role": self.role, "addr": self.addr, "token": os::protect(&self.token), "host": self.host, "name": self.name, "w": self.w, "h": self.h, "theme": self.theme, "quit": self.quit, "told": self.told});
        let _ = std::fs::create_dir_all(os::data_dir());
        let p = os::data_dir().join("ui.json");
        let tmp = p.with_extension("tmp");
        if std::fs::write(&tmp, v.to_string()).is_ok() {
            let _ = std::fs::rename(&tmp, &p);
        }
    }
}

#[derive(Clone, Default)]
pub struct Conn {
    pub addr: String,
    pub token: String,
}

#[derive(Clone, PartialEq, Debug)]
pub enum Link {
    Off,
    Wait,         // 正在连接
    On,
    Lost(String), // 断开了，后台在重试
    Denied(String),
}

/// 读本机后台程序留下的端口和密钥。
fn local() -> Option<Conn> {
    let v: Value = serde_json::from_slice(&std::fs::read(os::data_dir().join("core.json")).ok()?).ok()?;
    Some(Conn { addr: format!("127.0.0.1:{}", v.i("port")), token: v.s("key").into() })
}

/// 本机的后台程序是不是正在运行。
pub fn core_alive() -> bool {
    local().and_then(|c| c.addr.parse().ok()).is_some_and(|a| std::net::TcpStream::connect_timeout(&a, Duration::from_millis(400)).is_ok())
}
/// 停掉本机的后台程序，并取消它的开机自启。
pub fn stop_core() -> Result<(), String> {
    let Some(c) = local() else { return Ok(()) };
    let r = http::send(&c.addr, &c.token, "POST", "/api/exit", "application/json", b"{}", Duration::from_secs(5))?;
    if r.code != 200 {
        return Err("没能停掉这台电脑上的后台程序，请在右下角托盘里退出它".into());
    }
    for _ in 0..50 {
        if !core_alive() {
            break;
        }
        std::thread::sleep(Duration::from_millis(100));
    }
    Ok(())
}

pub struct Net {
    pub conn: Arc<Mutex<Conn>>,
    round: Arc<AtomicU64>,
    tx: Sender<Job>,
}

impl Net {
    pub fn new(tx: Sender<Job>) -> Net {
        Net { conn: Default::default(), round: Default::default(), tx }
    }
    pub fn stop(&self) {
        self.round.fetch_add(1, Ordering::SeqCst);
    }
    /// 开始（或重新开始）保持连接。
    pub fn keep(&self, p: Prefs) {
        let me = self.round.fetch_add(1, Ordering::SeqCst) + 1;
        let (conn, round, tx) = (self.conn.clone(), self.round.clone(), self.tx.clone());
        std::thread::spawn(move || {
            let post = |f: Job| {
                let _ = tx.send(f);
                os::wake();
            };
            let set = |l: Link| post(Box::new(move |a: &mut App| a.linked(l)));
            let alive = || round.load(Ordering::SeqCst) == me;
            let host = p.role == "host";
            let mut addr = p.addr.clone();
            let mut tried: Option<Instant> = None;
            let begin = Instant::now();
            let mut was = false;
            while alive() {
                let c = if host { local().unwrap_or_default() } else { Conn { addr: addr.clone(), token: p.token.clone() } };
                let r = if c.addr.is_empty() { Err(String::new()) } else { http::send(&c.addr, &c.token, "GET", "/api/stream?chat=1", "", b"", Duration::from_secs(70)) };
                match r {
                    Ok(r) if r.code == 200 => {
                        *conn.lock().unwrap() = c;
                        set(Link::On);
                        was = true;
                        listen(r.body, &alive, &post);
                        if alive() {
                            set(Link::Lost("和主端的连接断开了，正在重新连接".into()));
                        }
                    }
                    Ok(mut r) => {
                        let mut s = String::new();
                        let _ = r.body.read_to_string(&mut s);
                        let msg = serde_json::from_str::<Value>(&s).map(|v| v.s("error").to_string()).unwrap_or_default();
                        // 本机密钥每次启动都换，读到旧的就再等等。
                        if !host || begin.elapsed() > Duration::from_secs(20) {
                            set(Link::Denied(if msg.is_empty() { format!("主端拒绝了连接（{}）", r.code) } else { msg }));
                            return;
                        }
                    }
                    Err(e) if host => {
                        if tried.is_none_or(|t| t.elapsed() > Duration::from_secs(20)) {
                            tried = Some(Instant::now());
                            if let Err(e) = os::start_core() {
                                set(Link::Lost(e));
                            }
                        }
                        if begin.elapsed() > Duration::from_secs(30) && !was {
                            set(Link::Lost(if e.is_empty() { "后台程序没有启动，正在重试".into() } else { e }));
                        }
                    }
                    Err(e) => {
                        // 主端可能换了 IP，按编号在局域网里找。
                        match discover(Duration::from_millis(1500)).into_iter().find(|f| f.id == p.host) {
                            Some(f) if f.addr != addr => {
                                addr = f.addr.clone();
                                post(Box::new(move |a: &mut App| {
                                    a.prefs.addr = f.addr;
                                    a.prefs.save();
                                }));
                                continue;
                            }
                            _ => set(Link::Lost(format!("{e}，请确认它开着机并且在同一个网络里。会一直自动重试"))),
                        }
                    }
                }
                for _ in 0..if host { 3 } else { 20 } {
                    if alive() {
                        std::thread::sleep(Duration::from_millis(100));
                    }
                }
            }
        });
    }
}

fn listen(body: http::Body, alive: &dyn Fn() -> bool, post: &dyn Fn(Job)) {
    let mut r = BufReader::new(body);
    let (mut line, mut event) = (String::new(), String::new());
    while alive() {
        line.clear();
        if !matches!(r.read_line(&mut line), Ok(n) if n > 0) {
            return;
        }
        let l = line.trim_end();
        if let Some(e) = l.strip_prefix("event: ") {
            event = e.into();
        } else if let Some(d) = l.strip_prefix("data: ") {
            if event == "chat" {
                if let Ok(v) = serde_json::from_str::<Value>(d) {
                    post(Box::new(move |a: &mut App| a.chat_push(v)));
                }
            } else {
                post(Box::new(|a: &mut App| a.changed()));
            }
        } else if l.is_empty() {
            event.clear();
        }
    }
}

#[derive(Clone, Debug, PartialEq)]
pub struct Found {
    pub id: String,
    pub name: String,
    pub addr: String,
    pub version: String,
}

/// 在局域网里询问谁是主端。每块网卡都发一遍，避免只从虚拟网卡出去。
pub fn discover(wait: Duration) -> Vec<Found> {
    let mut ips: Vec<Ipv4Addr> = vec![Ipv4Addr::UNSPECIFIED];
    if let Ok(l) = (os::computer().as_str(), 0).to_socket_addrs() {
        ips.extend(l.filter_map(|a| if let SocketAddr::V4(a) = a { Some(*a.ip()) } else { None }).filter(|i| !i.is_loopback()));
    }
    let mut socks = vec![];
    for ip in ips {
        let Ok(s) = UdpSocket::bind((ip, 0)) else { continue };
        let _ = s.set_broadcast(true);
        let _ = s.set_nonblocking(true);
        let mut to = vec![Ipv4Addr::BROADCAST];
        let o = ip.octets();
        if ip.is_private() {
            to.push(Ipv4Addr::new(o[0], o[1], o[2], 255));
        }
        if ip.is_unspecified() {
            to.push(Ipv4Addr::LOCALHOST);
        }
        socks.push((s, to));
    }
    let mut out: Vec<Found> = vec![];
    let begin = Instant::now();
    let mut asked = 0;
    let mut buf = [0u8; 1024];
    while begin.elapsed() < wait {
        if begin.elapsed().as_millis() >= asked * 500 {
            asked += 1;
            for (s, to) in &socks {
                for t in to {
                    let _ = s.send_to(b"AY-ANIME?1", (*t, PORT));
                }
            }
        }
        for (s, _) in &socks {
            while let Ok((n, from)) = s.recv_from(&mut buf) {
                let Ok(v) = serde_json::from_slice::<Value>(&buf[..n]) else { continue };
                if v.s("app") != "ay-anime" {
                    continue;
                }
                let f = Found { id: v.s("id").into(), name: v.s("name").into(), addr: format!("{}:{}", from.ip(), v.i("port")), version: v.s("version").into() };
                match out.iter_mut().find(|x| x.id == f.id) {
                    Some(x) if x.addr.starts_with("127.") => *x = f,
                    Some(_) => {}
                    None => out.push(f),
                }
            }
        }
        std::thread::sleep(Duration::from_millis(30));
    }
    out
}
