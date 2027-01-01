//! 连接端关掉窗口后留在右下角的图标，有新集时弹通知。单独一个小程序，不画界面，占用很小。
#![cfg_attr(windows, windows_subsystem = "windows")]

#[allow(dead_code)]
mod find;
#[allow(dead_code)]
mod http;
#[allow(dead_code)]
mod json;
mod news;
#[allow(dead_code)]
#[cfg_attr(windows, path = "win/store.rs")]
#[cfg_attr(not(windows), path = "os_stub.rs")]
mod store;

/// 在 Linux 上把通知打印出来，检查用。
#[cfg(not(windows))]
fn main() {
    news::watch(
        |a, b| {
            println!("{a} | {}", b.replace('\n', " / "));
            true
        },
        || {},
    )
}

#[cfg(windows)]
fn main() {
    let _ = unsafe { win::run() };
    std::process::exit(0);
}

#[cfg(windows)]
mod win {
    use std::os::windows::process::CommandExt;
    use std::sync::atomic::{AtomicU32, Ordering};
    use windows::Win32::Foundation::*;
    use windows::Win32::System::LibraryLoader::GetModuleHandleW;
    use windows::Win32::System::Memory::*;
    use windows::Win32::System::Threading::*;
    use windows::Win32::UI::Shell::*;
    use windows::Win32::UI::WindowsAndMessaging::*;
    use windows::core::*;

    const KEY_SELECT: u32 = NIN_SELECT | NINF_KEY;
    const CLICK: u32 = WM_APP + 1;
    /// 界面第一次关掉时发来，提醒一下它在哪里。
    const HINT: u32 = WM_APP + 2;
    static BAR: AtomicU32 = AtomicU32::new(0); // 任务栏重建时系统发的消息

    pub unsafe fn run() -> Result<()> {
        unsafe {
            let _one = CreateMutexW(None, false, w!("Local\\AYAnimeTray"))?;
            if GetLastError() == ERROR_ALREADY_EXISTS {
                return Ok(());
            }
            BAR.store(RegisterWindowMessageW(w!("TaskbarCreated")), Ordering::Relaxed);
            let inst: HINSTANCE = GetModuleHandleW(None)?.into();
            let class = w!("AYAnimeTray");
            RegisterClassExW(&WNDCLASSEXW { cbSize: size_of::<WNDCLASSEXW>() as u32, lpfnWndProc: Some(proc), hInstance: inst, lpszClassName: class, ..Default::default() });
            // 要收“任务栏重建”的广播，所以是普通的隐藏窗口。
            let h = CreateWindowExW(WS_EX_TOOLWINDOW, class, w!("AY-Anime"), WS_POPUP, 0, 0, 0, 0, None, None, Some(inst), None)?;
            add(h);
            let to = h.0 as isize;
            let _ = std::thread::Builder::new().stack_size(256 << 10).spawn(move || crate::news::watch(|a, b| say(HWND(to as _), a, b), || trim()));
            let mut m = MSG::default();
            while GetMessageW(&mut m, None, 0, 0).as_bool() {
                DispatchMessageW(&m);
            }
            Ok(())
        }
    }

    fn data(h: HWND) -> NOTIFYICONDATAW {
        NOTIFYICONDATAW { cbSize: size_of::<NOTIFYICONDATAW>() as u32, hWnd: h, uID: 1, ..Default::default() }
    }
    fn put(to: &mut [u16], s: &str) {
        let n = to.len() - 1;
        for (a, b) in to[..n].iter_mut().zip(s.encode_utf16()) {
            *a = b;
        }
    }
    /// 把图标放到右下角。刚登录时任务栏可能还没准备好，过几秒再试。
    unsafe fn add(h: HWND) {
        unsafe {
            let inst: HINSTANCE = GetModuleHandleW(None).unwrap_or_default().into();
            let mut d = data(h);
            d.uFlags = NIF_MESSAGE | NIF_ICON | NIF_TIP | NIF_SHOWTIP;
            d.uCallbackMessage = CLICK;
            d.hIcon = LoadImageW(Some(inst), PCWSTR(1 as _), IMAGE_ICON, GetSystemMetrics(SM_CXSMICON), GetSystemMetrics(SM_CYSMICON), LR_SHARED).map(|i| HICON(i.0)).unwrap_or_default();
            put(&mut d.szTip, "AY-Anime");
            if Shell_NotifyIconW(NIM_ADD, &d).as_bool() {
                d.Anonymous.uVersion = NOTIFYICON_VERSION_4;
                let _ = Shell_NotifyIconW(NIM_SETVERSION, &d);
                SetTimer(Some(h), 2, 4000, None);
            } else {
                SetTimer(Some(h), 1, 3000, None);
            }
        }
    }
    /// 弹一条通知。图标还没放好时返回 false。
    unsafe fn say(h: HWND, title: &str, text: &str) -> bool {
        unsafe {
            let inst: HINSTANCE = GetModuleHandleW(None).unwrap_or_default().into();
            let mut d = data(h);
            d.uFlags = NIF_INFO;
            d.dwInfoFlags = NIIF_USER | NIIF_LARGE_ICON | NIIF_NOSOUND | NIIF_RESPECT_QUIET_TIME;
            d.hBalloonIcon = LoadImageW(Some(inst), PCWSTR(1 as _), IMAGE_ICON, GetSystemMetrics(SM_CXICON), GetSystemMetrics(SM_CYICON), LR_SHARED).map(|i| HICON(i.0)).unwrap_or_default();
            put(&mut d.szInfoTitle, title);
            put(&mut d.szInfo, text);
            Shell_NotifyIconW(NIM_MODIFY, &d).as_bool()
        }
    }
    /// 启动时用过的内存不会再用到，还给系统。
    unsafe fn trim() {
        unsafe {
            let _ = SetProcessWorkingSetSizeEx(GetCurrentProcess(), usize::MAX, usize::MAX, SETPROCESSWORKINGSETSIZEEX_FLAGS(0));
        }
    }
    unsafe fn window() -> Option<HWND> {
        unsafe { FindWindowW(w!("AYAnimeWindow"), None).ok() }
    }
    /// 打开界面。点通知来的，直接看“最近更新”。
    unsafe fn open(news: bool) {
        unsafe {
            if let Some(h) = window() {
                if news {
                    let _ = PostMessageW(Some(h), WM_APP + 2, WPARAM(0), LPARAM(0));
                }
                if IsIconic(h).as_bool() {
                    let _ = ShowWindow(h, SW_RESTORE);
                }
                let _ = SetForegroundWindow(h);
                return;
            }
            let Some(dir) = std::env::current_exe().ok().and_then(|p| p.parent().map(|d| d.to_path_buf())) else { return };
            if let Ok(c) = std::process::Command::new(dir.join("AY-Anime.exe")).current_dir(&dir).creation_flags(DETACHED_PROCESS.0).spawn() {
                let _ = AllowSetForegroundWindow(c.id());
            }
        }
    }
    unsafe fn menu(h: HWND, x: i32, y: i32) {
        unsafe {
            let Ok(m) = CreatePopupMenu() else { return };
            let _ = AppendMenuW(m, MF_STRING, 1, w!("打开 AY-Anime"));
            let _ = AppendMenuW(m, MF_SEPARATOR, 0, None);
            let _ = AppendMenuW(m, MF_STRING, 2, w!("退出"));
            let _ = SetMenuDefaultItem(m, 1, 0);
            // 不先放到前面的话，点别处时菜单不会消失。
            let _ = SetForegroundWindow(h);
            let k = TrackPopupMenuEx(m, (TPM_RETURNCMD | TPM_RIGHTBUTTON | TPM_BOTTOMALIGN).0, x, y, h, None);
            let _ = DestroyMenu(m);
            match k.0 {
                1 => open(false),
                2 => {
                    // 先收起图标，窗口关掉时就不会再提醒。
                    let w = window();
                    let _ = DestroyWindow(h);
                    if let Some(w) = w {
                        let _ = PostMessageW(Some(w), WM_CLOSE, WPARAM(0), LPARAM(0));
                    }
                }
                _ => {
                    SetTimer(Some(h), 2, 4000, None);
                }
            }
        }
    }

    extern "system" fn proc(h: HWND, m: u32, w: WPARAM, l: LPARAM) -> LRESULT {
        unsafe {
            match m {
                CLICK => match l.0 as u32 & 0xffff {
                    NIN_SELECT | KEY_SELECT => open(false), // 左键、键盘选中
                    NIN_BALLOONUSERCLICK => open(true),
                    WM_CONTEXTMENU => menu(h, (w.0 & 0xffff) as i16 as i32, (w.0 >> 16 & 0xffff) as i16 as i32),
                    _ => {}
                },
                HINT => {
                    say(h, "AY-Anime 留在了右下角", "有新集时会在这里提醒。点一下图标就能再打开，右键可以退出。不想留着的话，在“设置 → 通用”里关掉。");
                    SetTimer(Some(h), 2, 15000, None);
                }
                WM_TIMER => {
                    let _ = KillTimer(Some(h), w.0);
                    if w.0 == 1 { add(h) } else { trim() }
                }
                WM_DESTROY => {
                    let _ = Shell_NotifyIconW(NIM_DELETE, &data(h));
                    PostQuitMessage(0);
                }
                _ if m != 0 && m == BAR.load(Ordering::Relaxed) => add(h),
                _ => return DefWindowProcW(h, m, w, l),
            }
            LRESULT(0)
        }
    }
}
