//! 时间显示。主端给的是带时区的 RFC 3339。
use crate::os;

/// 从 1970-01-01 起的天数 → 年月日。
fn civil(z: i64) -> (i64, i64, i64) {
    let z = z + 719468;
    let era = z.div_euclid(146097);
    let doe = z.rem_euclid(146097);
    let yoe = (doe - doe / 1460 + doe / 36524 - doe / 146096) / 365;
    let doy = doe - (365 * yoe + yoe / 4 - yoe / 100);
    let mp = (5 * doy + 2) / 153;
    let m = if mp < 10 { mp + 3 } else { mp - 9 };
    (yoe + era * 400 + (m <= 2) as i64, m, doy - (153 * mp + 2) / 5 + 1)
}

fn days(y: i64, m: i64, d: i64) -> i64 {
    let y = if m <= 2 { y - 1 } else { y };
    let era = y.div_euclid(400);
    let yoe = y.rem_euclid(400);
    let doy = (153 * (if m > 2 { m - 3 } else { m + 9 }) + 2) / 5 + d - 1;
    era * 146097 + yoe * 365 + yoe / 4 - yoe / 100 + doy - 719468
}

/// RFC 3339 → Unix 秒；零值返回 None。
pub fn parse(s: &str) -> Option<i64> {
    let n = |a: usize, b: usize| s.get(a..b)?.parse::<i64>().ok();
    let (y, m, d) = (n(0, 4)?, n(5, 7)?, n(8, 10)?);
    if y < 1971 {
        return None;
    }
    let t = days(y, m, d) * 86400 + n(11, 13)? * 3600 + n(14, 16)? * 60 + n(17, 19)?;
    let z = s.get(19..)?.trim_start_matches(|c: char| c == '.' || c.is_ascii_digit());
    let off = if z.len() >= 6 { (z.get(1..3)?.parse::<i64>().ok()? * 3600 + z.get(4..6)?.parse::<i64>().ok()? * 60) * if z.starts_with('-') { -1 } else { 1 } } else { 0 };
    Some(t - off)
}

pub fn now() -> i64 {
    std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH).map_or(0, |d| d.as_secs() as i64)
}

/// “刚刚”“8 分钟前”“今天 21:30”“10月5日 08:12”。
pub fn when(s: &str) -> String {
    let Some(t) = parse(s) else { return String::new() };
    let n = now();
    let d = n - t;
    if (0..60).contains(&d) {
        return "刚刚".into();
    }
    if (60..3600).contains(&d) {
        return format!("{} 分钟前", d / 60);
    }
    if (-3600..0).contains(&d) {
        return format!("{} 分钟后", (-d / 60).max(1));
    }
    let off = os::utc_offset();
    let (l, ln) = (t + off, n + off);
    let hm = format!("{:02}:{:02}", l.rem_euclid(86400) / 3600, l.rem_euclid(3600) / 60);
    match l.div_euclid(86400) - ln.div_euclid(86400) {
        0 => format!("今天 {hm}"),
        -1 => format!("昨天 {hm}"),
        1 => format!("明天 {hm}"),
        _ => {
            let (y, m, d) = civil(l.div_euclid(86400));
            if y == civil(ln.div_euclid(86400)).0 { format!("{m}月{d}日 {hm}") } else { format!("{y}年{m}月{d}日") }
        }
    }
}

/// "2026-10-05" → "10月5日"。
pub fn day(s: &str) -> String {
    let n = |a: usize, b: usize| s.get(a..b).and_then(|x| x.parse::<u32>().ok());
    match (n(5, 7), n(8, 10)) {
        (Some(m), Some(d)) => format!("{m}月{d}日"),
        _ => String::new(),
    }
}

/// 播出日期写短一点："今天"、"明天"、六天以内写周几，更远的写 1/13。
pub fn soon(s: &str) -> String {
    short(s, (now() + os::utc_offset()).div_euclid(86400))
}
fn short(s: &str, today: i64) -> String {
    let n = |a: usize, b: usize| s.get(a..b).and_then(|x| x.parse::<i64>().ok());
    let (Some(y), Some(m), Some(d)) = (n(0, 4), n(5, 7), n(8, 10)) else { return String::new() };
    let at = days(y, m, d);
    match at - today {
        0 => "今天".into(),
        1 => "明天".into(),
        2..=6 => format!("周{}", ["四", "五", "六", "日", "一", "二", "三"][at.rem_euclid(7) as usize]),
        _ => format!("{m}/{d}"),
    }
}

pub fn size(n: f64) -> String {
    let (mut n, mut i) = (n, 0);
    while n >= 1000. && i < 4 {
        n /= 1024.;
        i += 1;
    }
    format!("{} {}", if n < 10. && i > 0 { format!("{n:.1}") } else { format!("{n:.0}") }, ["B", "KB", "MB", "GB", "TB"][i])
}

#[cfg(test)]
mod tests {
    #[test]
    fn dates() {
        assert_eq!(super::parse("2026-10-05T08:00:00+08:00"), Some(1791158400));
        assert_eq!(super::parse("2026-10-05T00:00:00.123456Z"), Some(1791158400));
        assert_eq!(super::parse("0001-01-01T00:00:00Z"), None);
        assert_eq!(super::civil(super::days(2028, 2, 29)), (2028, 2, 29));
        assert_eq!(super::day("2026-10-05"), "10月5日");
        let today = super::days(2027, 1, 1); // 周五
        for (s, w) in [("2027-01-01", "今天"), ("2027-01-02", "明天"), ("2027-01-03", "周日"), ("2027-01-07", "周四"), ("2027-01-08", "1/8"), ("2026-12-31", "12/31"), ("", "")] {
            assert_eq!(super::short(s, today), w);
        }
        assert_eq!(super::size(1.5e9), "1.4 GB");
    }
}
