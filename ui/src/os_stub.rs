//! 在 Linux 上开发时的系统接口替身。
use std::path::PathBuf;
use std::sync::Mutex;

static CLIP: Mutex<(String, Option<Vec<u8>>)> = Mutex::new((String::new(), None));

pub fn wake() {}
pub fn data_dir() -> PathBuf {
    std::env::var_os("AY_DATA").map(PathBuf::from).unwrap_or_else(|| "/tmp/ay-anime".into())
}
pub fn protect(s: &str) -> String {
    s.into()
}
pub fn unprotect(s: &str) -> String {
    s.into()
}
pub fn computer() -> String {
    "BOOK-PC".into()
}
pub fn utc_offset() -> i64 {
    8 * 3600
}
pub fn dark() -> bool {
    std::env::var_os("AY_DARK").is_some()
}
pub fn accent() -> Option<(u32, u32)> {
    None
}
pub fn start_core() -> Result<(), String> {
    Ok(())
}
pub fn tray(_: bool) {}
pub fn tray_login(set: Option<bool>) -> bool {
    set.unwrap_or(false)
}
pub fn clip_text() -> Option<String> {
    Some(CLIP.lock().unwrap().0.clone()).filter(|s| !s.is_empty())
}
pub fn set_clip(s: &str) {
    CLIP.lock().unwrap().0 = s.into();
}
pub fn clip_image() -> Option<Vec<u8>> {
    CLIP.lock().unwrap().1.take()
}
pub fn clip_files() -> Vec<PathBuf> {
    vec![]
}
/// 设了 AY_OPEN 时用 curl 走一遍，检查登录流程用。
pub fn open(url: &str) {
    if std::env::var_os("AY_OPEN").is_some() {
        let _ = std::process::Command::new("curl").args(["-sL", "--noproxy", "*", "-o", "/dev/null", url]).spawn();
    }
}
pub fn pick_images() -> Vec<PathBuf> {
    vec![]
}
pub fn pick_sub() -> Option<PathBuf> {
    None
}
pub fn pick_folder() -> Option<String> {
    None
}
pub fn minimize() {}
pub fn maximize() {}
pub fn quit() {}
pub fn save_font(_: Vec<u8>) -> Option<PathBuf> {
    None
}
