//! 和主端通信用的小型 HTTP/1.1 客户端。只在本机和局域网里用，不需要 TLS。
use std::io::{BufRead, BufReader, Read, Write};
use std::net::{TcpStream, ToSocketAddrs};
use std::time::Duration;

pub struct Reply {
    pub code: u16,
    pub body: Body,
}

pub enum Body {
    Sized(BufReader<TcpStream>, usize),
    Chunked(BufReader<TcpStream>, usize, bool),
    Close(BufReader<TcpStream>),
}

pub fn send(addr: &str, token: &str, method: &str, path: &str, kind: &str, data: &[u8], wait: Duration) -> Result<Reply, String> {
    let lost = |e: std::io::Error| match e.kind() {
        std::io::ErrorKind::TimedOut | std::io::ErrorKind::WouldBlock => "主端太久没有回应".to_string(),
        _ => "连不上主端".to_string(),
    };
    let to = addr.to_socket_addrs().map_err(|_| format!("地址不对：{addr}"))?.find(|a| a.is_ipv4()).ok_or("地址不对")?;
    let mut s = TcpStream::connect_timeout(&to, Duration::from_secs(4)).map_err(lost)?;
    let _ = s.set_nodelay(true);
    let _ = s.set_read_timeout(Some(wait));
    let _ = s.set_write_timeout(Some(Duration::from_secs(60)));
    let mut head = format!("{method} {path} HTTP/1.1\r\nHost: {addr}\r\nConnection: close\r\nX-ZF: 1\r\nContent-Length: {}\r\n", data.len());
    if !token.is_empty() {
        head += &format!("Authorization: Bearer {token}\r\n");
    }
    if !data.is_empty() {
        head += &format!("Content-Type: {kind}\r\n");
    }
    head += "\r\n";
    s.write_all(head.as_bytes()).map_err(lost)?;
    s.write_all(data).map_err(lost)?;
    let mut r = BufReader::new(s);
    let mut line = String::new();
    r.read_line(&mut line).map_err(lost)?;
    let code = line.split(' ').nth(1).and_then(|x| x.parse().ok()).ok_or("主端的回应看不懂")?;
    let (mut len, mut chunked) = (None, false);
    loop {
        line.clear();
        if r.read_line(&mut line).map_err(lost)? <= 2 {
            break;
        }
        let Some((k, v)) = line.split_once(':') else { continue };
        match k.to_ascii_lowercase().as_str() {
            "content-length" => len = v.trim().parse::<usize>().ok(),
            "transfer-encoding" => chunked = v.to_ascii_lowercase().contains("chunked"),
            _ => {}
        }
    }
    let body = match (chunked, len) {
        (true, _) => Body::Chunked(r, 0, false),
        (_, Some(n)) => Body::Sized(r, n),
        _ => Body::Close(r),
    };
    Ok(Reply { code, body })
}

impl Read for Body {
    fn read(&mut self, buf: &mut [u8]) -> std::io::Result<usize> {
        match self {
            Body::Close(r) => r.read(buf),
            Body::Sized(r, left) => {
                let n = buf.len().min(*left);
                if n == 0 {
                    return Ok(0);
                }
                let n = r.read(&mut buf[..n])?;
                if n == 0 {
                    return Err(std::io::ErrorKind::UnexpectedEof.into());
                }
                *left -= n;
                Ok(n)
            }
            Body::Chunked(r, left, end) => {
                if *end {
                    return Ok(0);
                }
                if *left == 0 {
                    let mut l = String::new();
                    r.read_line(&mut l)?;
                    if l.trim().is_empty() {
                        l.clear();
                        r.read_line(&mut l)?;
                    }
                    *left = usize::from_str_radix(l.trim().split(';').next().unwrap_or(""), 16).map_err(|_| std::io::Error::from(std::io::ErrorKind::UnexpectedEof))?;
                    if *left == 0 {
                        *end = true;
                        return Ok(0);
                    }
                }
                let n = buf.len().min(*left);
                let n = r.read(&mut buf[..n])?;
                if n == 0 {
                    return Err(std::io::ErrorKind::UnexpectedEof.into());
                }
                *left -= n;
                Ok(n)
            }
        }
    }
}

pub fn escape(s: &str) -> String {
    s.bytes().map(|b| if b.is_ascii_alphanumeric() || b"-_.~".contains(&b) { (b as char).to_string() } else { format!("%{b:02X}") }).collect()
}

pub fn base64(b: &[u8]) -> String {
    const T: &[u8; 64] = b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
    let mut s = String::with_capacity(b.len() * 4 / 3 + 4);
    for c in b.chunks(3) {
        let n = (c[0] as u32) << 16 | (*c.get(1).unwrap_or(&0) as u32) << 8 | *c.get(2).unwrap_or(&0) as u32;
        for i in 0..4 {
            s.push(if i <= c.len() { T[(n >> (18 - 6 * i) & 63) as usize] as char } else { '=' });
        }
    }
    s
}

#[cfg(test)]
mod tests {
    #[test]
    fn encodes() {
        assert_eq!(super::base64(b"any carnal pleas"), "YW55IGNhcm5hbCBwbGVhcw==");
        assert_eq!(super::base64(b"abc"), "YWJj");
        assert_eq!(super::escape("a b/番"), "a%20b%2F%E7%95%AA");
    }
}
