//! 用 ChatGPT 账号登录：在浏览器里进行，完成后浏览器会打开本机的 127.0.0.1。
//! 主端上由后台程序接住；连接端上由这里接住，再转交给主端。
use crate::app::App;
use crate::http;
use crate::json::*;
use crate::link::Conn;
use crate::os;
use serde_json::{Value, json};
use std::io::{Read, Write};
use std::net::{TcpListener, TcpStream};
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::time::{Duration, Instant};

/// 一次正在进行的登录。丢掉它就不再等。
pub struct Login {
    pub id: String,
    pub url: String,
    pub paste: bool, // 展开了粘贴网址
    stop: Arc<AtomicBool>,
}

impl Drop for Login {
    fn drop(&mut self) {
        self.stop.store(true, Ordering::Relaxed);
    }
}

/// 开始登录。account 为空时登录新账号。
pub fn start(a: &mut App, account: &str) {
    a.ai.login = None;
    a.ai.err.clear();
    a.ui.edit("ai:back").set("");
    let stop = Arc::new(AtomicBool::new(false));
    let mut port = 0;
    if a.prefs.role == "client" {
        let conn = a.net.conn.lock().unwrap().clone();
        match listen(conn, stop.clone()) {
            Ok(p) => port = p,
            Err(_) => return a.oops("这台电脑不允许 AY-Anime 接收登录结果，请到主端上登录"),
        }
    }
    let quit = stop.clone();
    a.call("ai:login", "/api/ai/chatgpt/start", Some(json!({"Account": account, "Port": port})), move |a, r| match r {
        Ok(v) => {
            let (id, url) = (v.s("login").to_string(), v.s("url").to_string());
            if url.starts_with("https://") || cfg!(debug_assertions) {
                os::open(&url);
            }
            a.ai.login = Some(Login { id: id.clone(), url, paste: false, stop: quit });
            wait(a, id);
        }
        Err(e) => {
            quit.store(true, Ordering::Relaxed);
            a.ai.err = e;
        }
    });
}

fn wait(a: &mut App, id: String) {
    a.call("", "/api/ai/chatgpt/wait", Some(json!({"Login": id})), move |a, r| {
        if a.ai.login.as_ref().is_none_or(|l| l.id != id) {
            return; // 已经取消，或者重新开始了一次
        }
        match r {
            Ok(v) if v.b("wait") => wait(a, id),
            r => done(a, r),
        }
    });
}

/// 把用户粘贴的网址交给主端。
pub fn paste(a: &mut App) {
    let url = a.val("ai:back").trim().to_string();
    if url.is_empty() {
        return;
    }
    a.call("ai:back", "/api/ai/chatgpt/finish", Some(json!({"URL": url})), |a, r| match r {
        Ok(v) if a.ai.login.is_some() => done(a, Ok(v)),
        Ok(_) => {}
        Err(e) => a.oops(&e),
    });
}

fn done(a: &mut App, r: Result<Value, String>) {
    a.ai.login = None;
    match r {
        Ok(v) => {
            a.refresh();
            crate::pages::ai::signed(a, &v);
        }
        Err(e) => a.ai.err = e,
    }
}

/// 在本机等浏览器把结果带回来，返回端口。
fn listen(conn: Conn, stop: Arc<AtomicBool>) -> std::io::Result<u16> {
    let l = TcpListener::bind("127.0.0.1:0")?;
    l.set_nonblocking(true)?;
    let port = l.local_addr()?.port();
    std::thread::spawn(move || {
        let end = Instant::now() + Duration::from_secs(16 * 60);
        while !stop.load(Ordering::Relaxed) && Instant::now() < end {
            match l.accept() {
                Ok((s, _)) => {
                    let _ = serve(s, port, &conn);
                }
                Err(_) => std::thread::sleep(Duration::from_millis(150)),
            }
        }
    });
    Ok(port)
}

fn serve(mut s: TcpStream, port: u16, conn: &Conn) -> std::io::Result<()> {
    s.set_nonblocking(false)?;
    s.set_read_timeout(Some(Duration::from_secs(4)))?;
    let (mut head, mut buf) = (vec![], [0; 2048]);
    while !head.windows(4).any(|w| w == b"\r\n\r\n") && head.len() < 32 << 10 {
        match s.read(&mut buf)? {
            0 => break,
            n => head.extend_from_slice(&buf[..n]),
        }
    }
    let Some(path) = target(&String::from_utf8_lossy(&head), port) else {
        return s.write_all(b"HTTP/1.1 404 Not Found\r\nContent-Length: 0\r\nConnection: close\r\n\r\n");
    };
    let body = json!({"URL": path}).to_string();
    let r = http::send(&conn.addr, &conn.token, "POST", "/api/ai/chatgpt/finish", "application/json", body.as_bytes(), Duration::from_secs(100)).and_then(|mut r| {
        let mut b = vec![];
        r.body.read_to_end(&mut b).map_err(|_| "和主端的连接中断了".to_string())?;
        if r.code == 200 { Ok(()) } else { Err(serde_json::from_slice::<Value>(&b).map(|v| v.s("error").to_string()).unwrap_or_default()) }
    });
    let html = page(r.err().as_deref());
    write!(s, "HTTP/1.1 200 OK\r\nContent-Type: text/html; charset=utf-8\r\nContent-Length: {}\r\nCache-Control: no-store\r\nReferrer-Policy: no-referrer\r\nConnection: close\r\n\r\n{html}", html.len())
}

/// 从请求里取出登录结果的路径；不是发给这里的都不理会。
fn target(head: &str, port: u16) -> Option<String> {
    let path = head.strip_prefix("GET ")?.split(' ').next()?;
    let host = head.lines().find_map(|l| l.split_once(':').filter(|(k, _)| k.eq_ignore_ascii_case("host")).map(|(_, v)| v.trim()))?;
    (host == format!("127.0.0.1:{port}") && path.starts_with("/auth/callback?")).then(|| path.to_string())
}

fn page(err: Option<&str>) -> String {
    let (title, text) = match err {
        None => ("登录完成", "可以关掉这个页面，回到 AY-Anime 选模型了。".to_string()),
        Some(e) => ("没有登录成功", e.replace('&', "&amp;").replace('<', "&lt;")),
    };
    format!(
        "<!doctype html><html lang=\"zh-CN\"><meta charset=\"utf-8\"><title>AY-Anime</title><style>:root{{color-scheme:light dark}}body{{font:16px/1.7 \"Segoe UI\",\"Microsoft YaHei\",sans-serif;display:grid;place-content:center;min-height:90vh;margin:0 24px;text-align:center}}h1{{font-size:22px;margin:0 0 6px}}p{{margin:0;opacity:.75;max-width:32em}}</style><h1>{title}</h1><p>{text}</p></html>"
    )
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::io::{BufRead, BufReader};

    #[test]
    fn only_the_result() {
        let ok = "GET /auth/callback?code=c&state=s HTTP/1.1\r\nHost: 127.0.0.1:5000\r\n\r\n";
        assert_eq!(target(ok, 5000).as_deref(), Some("/auth/callback?code=c&state=s"));
        assert!(target(ok, 5001).is_none());
        assert!(target("GET /favicon.ico HTTP/1.1\r\nHost: 127.0.0.1:5000\r\n\r\n", 5000).is_none());
        assert!(target("GET /auth/callback?x HTTP/1.1\r\nHost: evil.example:5000\r\n\r\n", 5000).is_none());
        assert!(target("POST /auth/callback?x HTTP/1.1\r\nHost: 127.0.0.1:5000\r\n\r\n", 5000).is_none());
    }

    /// 假主端收到转交的结果，浏览器看到完成页面。
    #[test]
    fn hands_over() {
        let host = TcpListener::bind("127.0.0.1:0").unwrap();
        let addr = host.local_addr().unwrap().to_string();
        let got = std::thread::spawn(move || {
            let (mut s, _) = host.accept().unwrap();
            let mut r = BufReader::new(s.try_clone().unwrap());
            let (mut head, mut len) = (String::new(), 0);
            loop {
                let mut l = String::new();
                r.read_line(&mut l).unwrap();
                if let Some(v) = l.strip_prefix("Content-Length: ") {
                    len = v.trim().parse().unwrap();
                }
                if l.len() <= 2 {
                    break;
                }
                head += &l;
            }
            let mut b = vec![0; len];
            r.read_exact(&mut b).unwrap();
            s.write_all(b"HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\n{}").unwrap();
            head + &String::from_utf8(b).unwrap()
        });
        let stop = Arc::new(AtomicBool::new(false));
        let port = listen(Conn { addr, token: "tok".into() }, stop.clone()).unwrap();
        let mut s = TcpStream::connect(("127.0.0.1", port)).unwrap();
        write!(s, "GET /auth/callback?code=c&state=s HTTP/1.1\r\nHost: 127.0.0.1:{port}\r\n\r\n").unwrap();
        let mut page = String::new();
        s.read_to_string(&mut page).unwrap();
        assert!(page.contains("登录完成"), "{page}");
        let sent = got.join().unwrap();
        assert!(sent.starts_with("POST /api/ai/chatgpt/finish ") && sent.contains("Bearer tok") && sent.ends_with(r#"{"URL":"/auth/callback?code=c&state=s"}"#), "{sent}");
        stop.store(true, Ordering::Relaxed);
    }
}
