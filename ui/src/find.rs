//! 在局域网里找主端。
use crate::json::*;
use serde_json::Value;
use std::net::{Ipv4Addr, SocketAddr, ToSocketAddrs, UdpSocket};
use std::time::{Duration, Instant};

pub const PORT: u16 = 8686;

#[derive(Clone, Debug, PartialEq)]
pub struct Found {
    pub id: String,
    pub name: String,
    pub addr: String,
    pub version: String,
}

/// 在局域网里询问谁是主端。每块网卡都发一遍，避免只从虚拟网卡出去。
pub fn discover(me: &str, wait: Duration) -> Vec<Found> {
    let mut ips: Vec<Ipv4Addr> = vec![Ipv4Addr::UNSPECIFIED];
    if let Ok(l) = (me, 0).to_socket_addrs() {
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
