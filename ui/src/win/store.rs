//! 界面和右下角的图标都要用的：数据放在哪里、令牌怎么解密。
use std::path::PathBuf;
use windows::Win32::Foundation::*;
use windows::Win32::Security::Cryptography::*;

pub fn data_dir() -> PathBuf {
    if let Some(d) = std::env::var_os("AY_DATA") {
        return d.into();
    }
    PathBuf::from(std::env::var_os("APPDATA").unwrap_or_default()).join("AY-Anime")
}

fn crypt(b: &[u8], on: bool) -> Option<Vec<u8>> {
    unsafe {
        let i = CRYPT_INTEGER_BLOB { cbData: b.len() as u32, pbData: b.as_ptr() as *mut u8 };
        let mut o = CRYPT_INTEGER_BLOB::default();
        let r = if on { CryptProtectData(&i, None, None, None, None, CRYPTPROTECT_UI_FORBIDDEN, &mut o) } else { CryptUnprotectData(&i, None, None, None, None, CRYPTPROTECT_UI_FORBIDDEN, &mut o) };
        r.ok()?;
        let v = std::slice::from_raw_parts(o.pbData, o.cbData as usize).to_vec();
        LocalFree(Some(HLOCAL(o.pbData as _)));
        Some(v)
    }
}
/// 用当前 Windows 账号加密。
pub fn protect(s: &str) -> String {
    if s.is_empty() {
        return String::new();
    }
    crypt(s.as_bytes(), true).map(|v| v.iter().map(|b| format!("{b:02x}")).collect()).unwrap_or_default()
}
pub fn unprotect(s: &str) -> String {
    let v: Option<Vec<u8>> = (0..s.len() / 2).map(|i| u8::from_str_radix(s.get(i * 2..i * 2 + 2)?, 16).ok()).collect();
    v.filter(|v| !v.is_empty()).and_then(|v| crypt(&v, false)).and_then(|v| String::from_utf8(v).ok()).unwrap_or_default()
}

pub fn computer() -> String {
    std::env::var("COMPUTERNAME").unwrap_or_else(|_| "Windows 电脑".into())
}
