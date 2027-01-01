//! 和 Windows 打交道的小功能：剪贴板、文件对话框、加密、启动后台程序。
use std::os::windows::process::CommandExt;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicIsize, Ordering};
use windows::Win32::Foundation::*;
use windows::Win32::Graphics::Gdi::{HBITMAP, HPALETTE};
use windows::Win32::Graphics::Imaging::*;
use windows::Win32::Security::Cryptography::*;
use windows::Win32::System::Com::*;
use windows::Win32::System::DataExchange::*;
use windows::Win32::System::Memory::*;
use windows::Win32::System::Ole::*;
use windows::Win32::System::Registry::*;
use windows::Win32::System::Time::*;
use windows::Win32::UI::Shell::Common::COMDLG_FILTERSPEC;
use windows::Win32::UI::Shell::*;
use windows::Win32::UI::WindowsAndMessaging::*;
use windows::core::*;

pub static HWND_MAIN: AtomicIsize = AtomicIsize::new(0);
pub const WM_WAKE: u32 = WM_APP + 1;

pub fn hwnd() -> HWND {
    HWND(HWND_MAIN.load(Ordering::Relaxed) as _)
}
fn post(m: u32, w: usize) {
    let h = hwnd();
    if !h.is_invalid() {
        unsafe {
            let _ = PostMessageW(Some(h), m, WPARAM(w), LPARAM(0));
        }
    }
}
/// 其他线程有结果了，让界面线程处理。
pub fn wake() {
    post(WM_WAKE, 0);
}
pub fn minimize() {
    post(WM_SYSCOMMAND, SC_MINIMIZE as usize);
}
pub fn maximize() {
    let up = unsafe { IsZoomed(hwnd()).as_bool() };
    post(WM_SYSCOMMAND, if up { SC_RESTORE } else { SC_MAXIMIZE } as usize);
}
pub fn quit() {
    post(WM_CLOSE, 0);
}

pub fn data_dir() -> PathBuf {
    if let Some(d) = std::env::var_os("AY_DATA") {
        return d.into();
    }
    PathBuf::from(std::env::var_os("APPDATA").unwrap_or_default()).join("AY-Anime")
}
pub fn exe_dir() -> PathBuf {
    std::env::current_exe().ok().and_then(|p| p.parent().map(Path::to_path_buf)).unwrap_or_default()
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
pub fn utc_offset() -> i64 {
    unsafe {
        let mut t = TIME_ZONE_INFORMATION::default();
        let k = GetTimeZoneInformation(&mut t);
        let more = if k == 2 { t.DaylightBias } else { t.StandardBias };
        -((t.Bias + more) as i64) * 60
    }
}
pub fn dark() -> bool {
    let (mut v, mut n) = (1u32, 4u32);
    unsafe {
        let _ = RegGetValueW(HKEY_CURRENT_USER, w!("Software\\Microsoft\\Windows\\CurrentVersion\\Themes\\Personalize"), w!("AppsUseLightTheme"), RRF_RT_REG_DWORD, None, Some(&mut v as *mut u32 as _), Some(&mut n));
    }
    v == 0
}
/// 系统的强调色：浅色模式用深一档的，深色模式用浅两档的，和 WinUI 一样。
pub fn accent() -> Option<(u32, u32)> {
    let (mut v, mut n) = ([0u8; 32], 32u32);
    let r = unsafe { RegGetValueW(HKEY_CURRENT_USER, w!("Software\\Microsoft\\Windows\\CurrentVersion\\Explorer\\Accent"), w!("AccentPalette"), RRF_RT_REG_BINARY, None, Some(v.as_mut_ptr() as _), Some(&mut n)) };
    let c = |i: usize| (v[i * 4] as u32) << 16 | (v[i * 4 + 1] as u32) << 8 | v[i * 4 + 2] as u32;
    (r.is_ok() && n == 32).then(|| (c(4), c(1)))
}
pub fn start_core() -> std::result::Result<(), String> {
    let p = exe_dir().join("ay-core.exe");
    if !p.exists() {
        return Err("找不到后台程序 ay-core.exe，请重新安装 AY-Anime".into());
    }
    let mut c = std::process::Command::new(p);
    c.arg("--tray");
    if let Some(d) = std::env::var_os("AY_DATA") {
        c.arg("--data").arg(d);
    }
    c.current_dir(exe_dir()).creation_flags(0x8).spawn().map(|_| ()).map_err(|e| format!("后台程序启动失败：{e}"))
}
// ---- 连接端的右下角图标，见 tray.rs ----
fn tray_window() -> Option<HWND> {
    unsafe { FindWindowW(w!("AYAnimeTray"), None).ok() }
}
/// 让右下角的图标出现或收起。
pub fn tray(on: bool) {
    match tray_window() {
        Some(h) if !on => unsafe {
            let _ = PostMessageW(Some(h), WM_CLOSE, WPARAM(0), LPARAM(0));
        },
        None if on => {
            let _ = std::process::Command::new(exe_dir().join("ay-tray.exe")).current_dir(exe_dir()).creation_flags(0x8).spawn();
        }
        _ => {}
    }
}
/// 告诉用户窗口收到右下角了，返回图标在不在。
pub fn tray_hint() -> bool {
    tray_window().is_some_and(|h| unsafe { PostMessageW(Some(h), WM_APP + 2, WPARAM(0), LPARAM(0)) }.is_ok())
}
/// 读取或设置连接端的图标在登录时出现。主端的开机自启由后台程序管。
pub fn tray_login(set: Option<bool>) -> bool {
    let (key, name) = (w!("Software\\Microsoft\\Windows\\CurrentVersion\\Run"), w!("AY-Anime"));
    unsafe {
        let mut b = [0u16; 600];
        let mut n = size_of_val(&b) as u32;
        let r = RegGetValueW(HKEY_CURRENT_USER, key, name, RRF_RT_REG_SZ, None, Some(b.as_mut_ptr() as _), Some(&mut n));
        let now = r.is_ok() && String::from_utf16_lossy(&b).contains("ay-tray.exe");
        match set {
            Some(true) => {
                let v: Vec<u16> = format!("\"{}\"", exe_dir().join("ay-tray.exe").display()).encode_utf16().chain([0]).collect();
                RegSetKeyValueW(HKEY_CURRENT_USER, key, name, REG_SZ.0, Some(v.as_ptr() as _), v.len() as u32 * 2).is_ok()
            }
            Some(false) => {
                if now {
                    let _ = RegDeleteKeyValueW(HKEY_CURRENT_USER, key, name);
                }
                false
            }
            None => now,
        }
    }
}
pub fn open(s: &str) {
    unsafe {
        ShellExecuteW(Some(hwnd()), w!("open"), &HSTRING::from(s), None, None, SW_SHOWNORMAL);
    }
}

// ---- 剪贴板 ----
struct Clip;
impl Clip {
    fn open() -> Option<Clip> {
        for _ in 0..10 {
            if unsafe { OpenClipboard(Some(hwnd())) }.is_ok() {
                return Some(Clip);
            }
            std::thread::sleep(std::time::Duration::from_millis(15));
        }
        None
    }
    fn bytes(&self, f: u32) -> Option<Vec<u8>> {
        unsafe {
            let h = HGLOBAL(GetClipboardData(f).ok()?.0);
            let p = GlobalLock(h);
            if p.is_null() {
                return None;
            }
            let v = std::slice::from_raw_parts(p as *const u8, GlobalSize(h)).to_vec();
            let _ = GlobalUnlock(h);
            Some(v)
        }
    }
}
impl Drop for Clip {
    fn drop(&mut self) {
        unsafe {
            let _ = CloseClipboard();
        }
    }
}
pub fn clip_text() -> Option<String> {
    let b = Clip::open()?.bytes(CF_UNICODETEXT.0 as u32)?;
    let w: Vec<u16> = b.chunks_exact(2).map(|c| u16::from_le_bytes([c[0], c[1]])).take_while(|c| *c != 0).collect();
    Some(String::from_utf16_lossy(&w)).filter(|s| !s.is_empty())
}
pub fn set_clip(s: &str) {
    let w: Vec<u16> = s.replace("\r\n", "\n").replace('\n', "\r\n").encode_utf16().chain([0]).collect();
    let Some(_c) = Clip::open() else { return };
    unsafe {
        let _ = EmptyClipboard();
        if let Ok(h) = GlobalAlloc(GMEM_MOVEABLE, w.len() * 2) {
            let p = GlobalLock(h) as *mut u16;
            if !p.is_null() {
                std::ptr::copy_nonoverlapping(w.as_ptr(), p, w.len());
                let _ = GlobalUnlock(h);
                // 交出去以后由系统释放。
                let _ = SetClipboardData(CF_UNICODETEXT.0 as u32, Some(HANDLE(h.0)));
            }
        }
    }
}
/// 剪贴板里的截图或复制的图片，转成 PNG。
pub fn clip_image() -> Option<Vec<u8>> {
    unsafe {
        let c = Clip::open()?;
        let f = RegisterClipboardFormatW(w!("PNG"));
        if f != 0
            && let Some(b) = c.bytes(f)
            && b.starts_with(b"\x89PNG")
        {
            return Some(b);
        }
        let h = GetClipboardData(CF_BITMAP.0 as u32).ok()?;
        let wic: IWICImagingFactory = CoCreateInstance(&CLSID_WICImagingFactory, None, CLSCTX_INPROC_SERVER).ok()?;
        let b = wic.CreateBitmapFromHBITMAP(HBITMAP(h.0), HPALETTE::default(), WICBitmapIgnoreAlpha).ok()?;
        let s: IWICBitmapSource = b.cast().ok()?;
        crate::win::paint::encode(&wic, &s).ok()
    }
}
/// 在资源管理器里复制的文件。
pub fn clip_files() -> Vec<PathBuf> {
    unsafe {
        let Some(_c) = Clip::open() else { return vec![] };
        GetClipboardData(CF_HDROP.0 as u32).map(|h| dropped(HDROP(h.0))).unwrap_or_default()
    }
}
pub fn dropped(d: HDROP) -> Vec<PathBuf> {
    unsafe {
        let n = DragQueryFileW(d, u32::MAX, None);
        (0..n)
            .map(|i| {
                let mut b = vec![0u16; DragQueryFileW(d, i, None) as usize + 1];
                let k = DragQueryFileW(d, i, Some(&mut b)) as usize;
                PathBuf::from(String::from_utf16_lossy(&b[..k]))
            })
            .collect()
    }
}

// ---- 文件对话框 ----
fn path_of(i: &IShellItem) -> Option<PathBuf> {
    unsafe {
        let p = i.GetDisplayName(SIGDN_FILESYSPATH).ok()?;
        let s = p.to_string().ok();
        CoTaskMemFree(Some(p.0 as _));
        s.map(PathBuf::from)
    }
}
fn choose(title: PCWSTR, more: FILEOPENDIALOGOPTIONS, kinds: &[COMDLG_FILTERSPEC]) -> Vec<PathBuf> {
    let run = || -> Result<Vec<PathBuf>> {
        unsafe {
            let d: IFileOpenDialog = CoCreateInstance(&FileOpenDialog, None, CLSCTX_INPROC_SERVER)?;
            d.SetTitle(title)?;
            d.SetOptions(d.GetOptions()? | more | FOS_FORCEFILESYSTEM)?;
            if !kinds.is_empty() {
                d.SetFileTypes(kinds)?;
            }
            d.Show(Some(hwnd()))?;
            let l = d.GetResults()?;
            Ok((0..l.GetCount()?).filter_map(|i| path_of(&l.GetItemAt(i).ok()?)).collect())
        }
    };
    run().unwrap_or_default()
}
pub fn pick_images() -> Vec<PathBuf> {
    choose(w!("选择图片"), FOS_ALLOWMULTISELECT, &[COMDLG_FILTERSPEC { pszName: w!("图片"), pszSpec: w!("*.png;*.jpg;*.jpeg;*.webp;*.bmp;*.gif") }])
}
pub fn pick_sub() -> Option<PathBuf> {
    choose(w!("选择字幕文件"), FILEOPENDIALOGOPTIONS(0), &[COMDLG_FILTERSPEC { pszName: w!("字幕"), pszSpec: w!("*.ass;*.ssa;*.srt;*.vtt") }]).pop()
}
pub fn pick_folder() -> Option<String> {
    choose(w!("选择保存位置"), FOS_PICKFOLDERS, &[]).pop().map(|p| p.to_string_lossy().into_owned())
}
pub fn save_font(b: Vec<u8>) -> Option<PathBuf> {
    let run = || -> Result<PathBuf> {
        unsafe {
            let d: IFileSaveDialog = CoCreateInstance(&FileSaveDialog, None, CLSCTX_INPROC_SERVER)?;
            d.SetFileTypes(&[COMDLG_FILTERSPEC { pszName: w!("字体"), pszSpec: w!("*.ttf") }])?;
            d.SetDefaultExtension(w!("ttf"))?;
            d.SetFileName(w!("AtlanYueySansRSC-SemiBold.ttf"))?;
            d.Show(Some(hwnd()))?;
            path_of(&d.GetResult()?).ok_or(E_FAIL.into())
        }
    };
    let p = run().ok()?;
    std::fs::write(&p, b).ok()?;
    Some(p)
}
