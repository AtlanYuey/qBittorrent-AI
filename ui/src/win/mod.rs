//! Windows 窗口：没有系统标题栏，整个窗口都由程序自己画；贴靠、缩放、系统菜单照常可用。
pub mod paint;

use crate::app::{App, Key, Mods, NAME, Page};
use crate::el::*;
use crate::os::{self, HWND_MAIN, WM_NEWS, WM_WAKE};
use crate::script::{Out, Script};
use paint::Paint;
use std::cell::RefCell;
use std::path::PathBuf;
use std::sync::atomic::Ordering;
use std::time::{Duration, Instant};
use windows::Win32::Foundation::*;
use windows::Win32::Graphics::Dwm::*;
use windows::Win32::Graphics::Gdi::*;
use windows::Win32::System::Com::*;
use windows::Win32::System::LibraryLoader::*;
use windows::Win32::System::ProcessStatus::*;
use windows::Win32::System::Threading::*;
use windows::Win32::UI::Controls::*;
use windows::Win32::UI::HiDpi::*;
use windows::Win32::UI::Input::Ime::*;
use windows::Win32::UI::Input::KeyboardAndMouse::*;
use windows::Win32::UI::Shell::*;
use windows::Win32::UI::WindowsAndMessaging::*;
use windows::core::*;

const CLASS: PCWSTR = w!("AYAnimeWindow");

struct Win {
    hwnd: HWND,
    app: App,
    paint: Paint,
    ticked: Instant,
    played: Instant,
    drawn: Instant,
    dark: Option<bool>,
    high: Option<u16>,
    click: (Instant, f32, f32, u32),
    ime: Option<bool>,
    track: bool,
    script: Option<Script>,
    out: PathBuf,
}

thread_local! {
    static WIN: RefCell<Option<Win>> = const { RefCell::new(None) };
}

fn alert(s: &str) {
    unsafe {
        MessageBoxW(None, &HSTRING::from(s), &HSTRING::from(NAME), MB_ICONERROR);
    }
}

pub fn run() {
    std::panic::set_hook(Box::new(|p| {
        let _ = std::fs::create_dir_all(os::data_dir());
        let _ = std::fs::write(os::data_dir().join("ui-error.log"), format!("{} {p}", env!("CARGO_PKG_VERSION")));
    }));
    if let Err(e) = unsafe { start() } {
        alert(&format!("界面启动失败：{e}"));
    }
}

unsafe fn start() -> Result<()> {
    unsafe {
        let script = crate::option("--script");
        // 已经打开时，把那个窗口叫到前面。
        let _one = CreateMutexW(None, false, w!("Local\\AYAnimeWindow"))?;
        if GetLastError() == ERROR_ALREADY_EXISTS && script.is_none() {
            if let Ok(h) = FindWindowW(CLASS, None) {
                if IsIconic(h).as_bool() {
                    let _ = ShowWindow(h, SW_RESTORE);
                }
                let _ = SetForegroundWindow(h);
            }
            return Ok(());
        }
        let _ = SetProcessDpiAwarenessContext(DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2);
        CoInitializeEx(None, COINIT_APARTMENTTHREADED).ok()?;
        let inst: HINSTANCE = GetModuleHandleW(None)?.into();
        let icon = |n| LoadImageW(Some(inst), PCWSTR(1 as _), IMAGE_ICON, GetSystemMetrics(n), GetSystemMetrics(n), LR_DEFAULTCOLOR).map(|h| HICON(h.0)).unwrap_or_default();
        RegisterClassExW(&WNDCLASSEXW {
            cbSize: size_of::<WNDCLASSEXW>() as u32,
            lpfnWndProc: Some(proc),
            hInstance: inst,
            hIcon: icon(SM_CXICON),
            hIconSm: icon(SM_CXSMICON),
            hCursor: LoadCursorW(None, IDC_ARROW)?,
            lpszClassName: CLASS,
            ..Default::default()
        });
        let style = WS_OVERLAPPEDWINDOW;
        let h = CreateWindowExW(WS_EX_NOREDIRECTIONBITMAP, CLASS, &HSTRING::from(NAME), style, CW_USEDEFAULT, CW_USEDEFAULT, 800, 600, None, None, Some(inst), None)?;
        HWND_MAIN.store(h.0 as isize, Ordering::Relaxed);
        let glass = backdrop(h);
        let mut app = App::new(glass);
        let mut paint = Paint::new(h, &fonts())?;
        let arg = |n: &str| crate::option(n).and_then(|s| s.parse::<f32>().ok());
        let scale = arg("--scale").unwrap_or(GetDpiForWindow(h) as f32 / 96.);
        paint.scale = scale;
        app.ui.scale = scale;
        app.ui.active = true;
        let (w, hh) = (arg("--w").unwrap_or(if app.prefs.w > 0. { app.prefs.w } else { 1160. }), arg("--h").unwrap_or(if app.prefs.h > 0. { app.prefs.h } else { 780. }));
        // 居中，并且不超出屏幕。
        let mut mi = MONITORINFO { cbSize: size_of::<MONITORINFO>() as u32, ..Default::default() };
        let _ = GetMonitorInfoW(MonitorFromWindow(h, MONITOR_DEFAULTTOPRIMARY), &mut mi);
        let a = mi.rcWork;
        let (aw, ah) = (a.right - a.left, a.bottom - a.top);
        let (w, hh) = (((w * scale) as i32).min(aw), ((hh * scale) as i32).min(ah));
        SetWindowPos(h, None, a.left + (aw - w) / 2, a.top + (ah - hh) / 2, w, hh, SWP_NOZORDER | SWP_FRAMECHANGED | SWP_NOACTIVATE)?;
        DragAcceptFiles(h, true);
        let now = Instant::now();
        let win = Win {
            hwnd: h,
            app,
            paint,
            ticked: now,
            played: now,
            drawn: now,
            dark: None,
            high: None,
            click: (now, 0., 0., 0),
            ime: None,
            track: false,
            out: crate::option("--out").unwrap_or(".".into()).into(),
            script: script.map(|s| Script::load(&s)),
        };
        WIN.with(|c| *c.borrow_mut() = Some(win));
        // 先画好再显示，不闪白。
        with(|w| w.draw());
        let _ = ShowWindow(h, SW_SHOWDEFAULT);
        let _ = SetForegroundWindow(h);
        SetTimer(Some(h), 1, if crate::option("--script").is_some() { 30 } else { 500 }, None);
        let mut m = MSG::default();
        while GetMessageW(&mut m, None, 0, 0).as_bool() {
            let _ = TranslateMessage(&m);
            DispatchMessageW(&m);
        }
        let bad = WIN.with(|c| c.borrow().as_ref().is_some_and(|w| w.script.as_ref().is_some_and(|s| s.failed)));
        let _ = std::io::Write::flush(&mut std::io::stdout());
        // 直接结束：正常退出时显卡驱动可能还在等已经停掉的线程，会卡住不走。
        let _ = TerminateProcess(GetCurrentProcess(), bad as u32);
        Ok(())
    }
}

fn fonts() -> PathBuf {
    crate::option("--fonts").map(PathBuf::from).unwrap_or_else(|| os::exe_dir().join("fonts"))
}

/// Windows 11 上让侧栏透出云母材质，返回是否可用。
unsafe fn backdrop(h: HWND) -> bool {
    unsafe {
        let _ = DwmExtendFrameIntoClientArea(h, &MARGINS { cxLeftWidth: 0, cxRightWidth: 0, cyTopHeight: 1, cyBottomHeight: 0 });
        let round = DWMWCP_ROUND;
        let _ = DwmSetWindowAttribute(h, DWMWA_WINDOW_CORNER_PREFERENCE, &round as *const _ as _, 4);
        let kind = DWMSBT_MAINWINDOW;
        if DwmSetWindowAttribute(h, DWMWA_SYSTEMBACKDROP_TYPE, &kind as *const _ as _, 4).is_err() {
            return false;
        }
        let _ = DwmExtendFrameIntoClientArea(h, &MARGINS { cxLeftWidth: -1, cxRightWidth: -1, cyTopHeight: -1, cyBottomHeight: -1 });
        // 系统不要再画它自己的标题文字和图标。
        let o = WTA_OPTIONS { dwFlags: WTNCA_NODRAWCAPTION | WTNCA_NODRAWICON, dwMask: WTNCA_NODRAWCAPTION | WTNCA_NODRAWICON };
        let _ = SetWindowThemeAttribute(h, WTA_NONCLIENT, &o as *const _ as _, size_of::<WTA_OPTIONS>() as u32);
        true
    }
}

fn with<T>(f: impl FnOnce(&mut Win) -> T) -> Option<T> {
    // 打开系统对话框期间界面正被占用，这时的消息交给系统默认处理。
    WIN.with(|c| c.try_borrow_mut().ok().and_then(|mut w| w.as_mut().map(f)))
}

fn xy(l: LPARAM) -> (i32, i32) {
    ((l.0 & 0xffff) as i16 as i32, (l.0 >> 16 & 0xffff) as i16 as i32)
}
unsafe fn frame_size(h: HWND) -> i32 {
    unsafe {
        let d = GetDpiForWindow(h);
        GetSystemMetricsForDpi(SM_CYSIZEFRAME, d) + GetSystemMetricsForDpi(SM_CXPADDEDBORDER, d)
    }
}

extern "system" fn proc(h: HWND, m: u32, w: WPARAM, l: LPARAM) -> LRESULT {
    unsafe {
        let def = || DefWindowProcW(h, m, w, l);
        match m {
            // 去掉系统标题栏，保留左右和下面的缩放边。
            WM_NCCALCSIZE if w.0 != 0 => {
                let p = &mut *(l.0 as *mut NCCALCSIZE_PARAMS);
                let top = p.rgrc[0].top;
                let r = def();
                p.rgrc[0].top = top;
                if IsZoomed(h).as_bool() {
                    p.rgrc[0].top += frame_size(h);
                    // 任务栏自动隐藏时让出底边，否则鼠标移到底部唤不出它。
                    let mut b = APPBARDATA { cbSize: size_of::<APPBARDATA>() as u32, ..Default::default() };
                    if SHAppBarMessage(ABM_GETSTATE, &mut b) as u32 & ABS_AUTOHIDE != 0 {
                        p.rgrc[0].bottom -= 2;
                    }
                }
                r
            }
            WM_ERASEBKGND => LRESULT(1),
            WM_GETMINMAXINFO => {
                let k = GetDpiForWindow(h).max(96) as i32;
                (*(l.0 as *mut MINMAXINFO)).ptMinTrackSize = POINT { x: 860 * k / 96, y: 580 * k / 96 };
                LRESULT(0)
            }
            WM_DPICHANGED => {
                let r = &*(l.0 as *const RECT);
                with(|v| {
                    v.paint.scale = (w.0 & 0xffff) as f32 / 96.;
                    v.app.ui.scale = v.paint.scale;
                    v.app.forget_images();
                });
                let _ = SetWindowPos(h, None, r.left, r.top, r.right - r.left, r.bottom - r.top, SWP_NOZORDER | SWP_NOACTIVATE);
                LRESULT(0)
            }
            WM_NCHITTEST => {
                let r = def();
                if r.0 != HTCLIENT as isize {
                    return r;
                }
                let (x, y) = xy(l);
                with(|v| v.hit(x, y)).map(|k| LRESULT(k as isize)).unwrap_or(r)
            }
            // 组字内容由程序自己画在输入框里，候选窗仍用输入法的。
            WM_IME_SETCONTEXT => DefWindowProcW(h, m, w, LPARAM(l.0 & !(ISC_SHOWUICOMPOSITIONWINDOW as isize))),
            WM_DESTROY => {
                PostQuitMessage(0);
                LRESULT(0)
            }
            WM_CLOSE => {
                with(|v| {
                    // 连接端关掉窗口后图标还在右下角，第一次时说一声。
                    if v.app.is_client() && !v.app.prefs.told && v.script.is_none() && os::tray_hint() {
                        v.app.prefs.told = true;
                        v.app.prefs.save();
                    }
                    v.keep();
                });
                let _ = DestroyWindow(h);
                LRESULT(0)
            }
            _ => match with(|v| v.on(m, w, l)).flatten() {
                Some(r) => LRESULT(r),
                None => def(),
            },
        }
    }
}

impl Win {
    fn pos(&self, x: i32, y: i32) -> (f32, f32) {
        (x as f32 / self.paint.scale, y as f32 / self.paint.scale)
    }
    fn screen(&self, x: i32, y: i32) -> (f32, f32) {
        let mut p = POINT { x, y };
        unsafe {
            let _ = ScreenToClient(self.hwnd, &mut p);
        }
        self.pos(p.x, p.y)
    }
    fn hit(&mut self, x: i32, y: i32) -> u32 {
        let (x, y) = self.screen(x, y);
        let (w, _) = self.app.ui.size;
        if !self.app.ui.max && y < 6. {
            return if x < 10. { HTTOPLEFT } else if x > w - 10. { HTTOPRIGHT } else { HTTOP };
        }
        // 鼠标停在最大化按钮上时，Windows 11 会弹出贴靠布局。
        if self.app.at_name("max").is_some_and(|r| r.has(x, y)) {
            return HTMAXBUTTON;
        }
        if self.app.is_grab(x, y) && self.app.menu.is_none() { HTCAPTION } else { HTCLIENT }
    }
    /// 关闭前记住窗口大小。
    fn keep(&mut self) {
        if !self.app.ui.max && self.script.is_none() && !self.app.prefs.role.is_empty() {
            let mut r = RECT::default();
            unsafe {
                if !IsIconic(self.hwnd).as_bool() && GetWindowRect(self.hwnd, &mut r).is_ok() {
                    self.app.prefs.w = (r.right - r.left) as f32 / self.paint.scale;
                    self.app.prefs.h = (r.bottom - r.top) as f32 / self.paint.scale;
                    self.app.prefs.save();
                }
            }
        }
    }
    fn ask(&self) {
        unsafe {
            let _ = InvalidateRect(Some(self.hwnd), None, false);
        }
    }
    fn draw(&mut self) {
        unsafe {
            if IsIconic(self.hwnd).as_bool() {
                return;
            }
            let mut r = RECT::default();
            let _ = GetClientRect(self.hwnd, &mut r);
            let (w, h) = ((r.right - r.left) as u32, (r.bottom - r.top) as u32);
            self.app.ui.size = (w as f32 / self.paint.scale, h as f32 / self.paint.scale);
            self.app.ui.max = IsZoomed(self.hwnd).as_bool();
            // 动画不超过每秒约 120 帧。
            if let Some(d) = Duration::from_millis(8).checked_sub(self.drawn.elapsed()) {
                std::thread::sleep(d);
            }
            self.drawn = Instant::now();
            match self.paint.begin(w, h) {
                Ok(true) => self.app.forget_images(),
                Ok(false) => {}
                Err(_) => {
                    // 显卡正在重置，稍后定时器会再画。
                    self.paint.lose();
                    return;
                }
            }
            let busy = self.app.frame(&mut self.paint);
            if !self.paint.end() || busy {
                self.ask();
            } else if self.app.ui.spin {
                SetTimer(Some(self.hwnd), 2, 90, None);
            }
            let dark = self.app.ui.theme.dark;
            if self.dark != Some(dark) {
                self.dark = Some(dark);
                let v = BOOL::from(dark);
                let _ = DwmSetWindowAttribute(self.hwnd, DWMWA_USE_IMMERSIVE_DARK_MODE, &v as *const _ as _, 4);
            }
            // 没有输入框时关掉输入法，免得按键被它吃掉。
            let on = self.app.ui.focus.is_some();
            if self.ime != Some(on) {
                self.ime = Some(on);
                let _ = ImmAssociateContextEx(self.hwnd, HIMC::default(), if on { IACE_DEFAULT } else { 0 });
            }
        }
    }
    fn tick(&mut self) {
        self.ticked = Instant::now();
        if self.app.tick() {
            self.ask();
        }
    }
    fn mods(&self) -> Mods {
        let d = |k: VIRTUAL_KEY| unsafe { GetKeyState(k.0 as i32) < 0 };
        Mods { ctrl: d(VK_CONTROL) && !d(VK_MENU), shift: d(VK_SHIFT) }
    }
    fn down(&mut self, x: f32, y: f32) {
        let now = Instant::now();
        let gap = Duration::from_millis(unsafe { GetDoubleClickTime() } as u64);
        let c = self.click;
        let n = if now - c.0 < gap && (x - c.1).abs() < 4. && (y - c.2).abs() < 4. { c.3 % 3 + 1 } else { 1 };
        self.click = (now, x, y, n);
        let shift = self.mods().shift;
        self.app.mouse_down(x, y, false, n, shift, &mut self.paint);
    }
    fn watch(&mut self, nc: bool) {
        if !self.track {
            self.track = true;
            let mut t = TRACKMOUSEEVENT { cbSize: size_of::<TRACKMOUSEEVENT>() as u32, dwFlags: if nc { TME_LEAVE | TME_NONCLIENT } else { TME_LEAVE }, hwndTrack: self.hwnd, dwHoverTime: 0 };
            unsafe {
                let _ = TrackMouseEvent(&mut t);
            }
        }
    }
    fn ime_text(&self, c: HIMC, k: IME_COMPOSITION_STRING) -> String {
        unsafe {
            let n = ImmGetCompositionStringW(c, k, None, 0);
            if n <= 0 {
                return String::new();
            }
            let mut b = vec![0u16; n as usize / 2];
            ImmGetCompositionStringW(c, k, Some(b.as_mut_ptr() as _), n as u32);
            String::from_utf16_lossy(&b)
        }
    }
    /// 候选窗跟着光标走。
    fn ime_place(&self) {
        unsafe {
            let c = ImmGetContext(self.hwnd);
            if c.is_invalid() {
                return;
            }
            let r = self.app.ui.caret;
            let k = self.paint.scale;
            let p = POINT { x: (r.x * k) as i32, y: (r.y * k) as i32 };
            let area = RECT { left: p.x, top: p.y, right: p.x + 2, bottom: ((r.y + r.h) * k) as i32 };
            let _ = ImmSetCompositionWindow(c, &COMPOSITIONFORM { dwStyle: CFS_POINT, ptCurrentPos: p, rcArea: area });
            let _ = ImmSetCandidateWindow(c, &CANDIDATEFORM { dwIndex: 0, dwStyle: CFS_EXCLUDE, ptCurrentPos: p, rcArea: area });
            let _ = ImmReleaseContext(self.hwnd, c);
        }
    }
    /// 处理一条消息；返回 None 时交给系统默认处理。
    fn on(&mut self, m: u32, w: WPARAM, l: LPARAM) -> Option<isize> {
        let (x, y) = {
            let p = xy(l);
            self.pos(p.0, p.1)
        };
        match m {
            WM_PAINT => {
                unsafe {
                    let _ = ValidateRect(Some(self.hwnd), None);
                }
                self.draw();
                // 连续重画时系统不发定时器消息，在这里补上。
                if self.script.is_some() && self.played.elapsed() > Duration::from_millis(40) {
                    self.play();
                }
                if self.ticked.elapsed() > Duration::from_millis(600) {
                    self.tick();
                }
                return Some(0);
            }
            WM_SIZE => {
                if w.0 as u32 == SIZE_MINIMIZED { self.paint.trim() } else { self.draw() }
                return Some(0);
            }
            WM_TIMER if w.0 == 2 => {
                let _ = unsafe { KillTimer(Some(self.hwnd), 2) };
            }
            WM_TIMER => {
                if self.script.is_some() {
                    self.play();
                    if self.ticked.elapsed() < Duration::from_millis(500) {
                        return Some(0);
                    }
                }
                self.tick();
                return Some(0);
            }
            WM_WAKE => {}
            WM_NEWS if !self.app.guide => self.app.go(Page::Days),
            WM_ACTIVATE => {
                self.app.ui.active = w.0 & 0xffff != 0;
                self.ask();
                return None;
            }
            WM_SETTINGCHANGE | WM_DWMCOLORIZATIONCOLORCHANGED => self.app.retheme(),
            WM_MOUSEMOVE => {
                self.watch(false);
                if (x, y) == self.app.ui.mouse {
                    return Some(0);
                }
                self.app.mouse_move(x, y, &mut self.paint);
            }
            WM_NCMOUSEMOVE => {
                self.watch(true);
                let p = xy(l);
                let (x, y) = self.screen(p.0, p.1);
                if (x, y) != self.app.ui.mouse {
                    self.app.mouse_move(x, y, &mut self.paint);
                    self.ask();
                }
                return None;
            }
            WM_MOUSELEAVE | WM_NCMOUSELEAVE => {
                self.track = false;
                self.app.mouse_leave();
            }
            WM_LBUTTONDOWN => {
                unsafe { SetCapture(self.hwnd) };
                self.down(x, y);
            }
            WM_LBUTTONUP => {
                unsafe {
                    let _ = ReleaseCapture();
                }
                self.app.mouse_up(x, y);
            }
            WM_RBUTTONUP => self.app.mouse_down(x, y, true, 1, false, &mut self.paint),
            // 最大化按钮属于“非客户区”，点击要自己处理。
            WM_NCLBUTTONDOWN | WM_NCLBUTTONDBLCLK if w.0 as u32 == HTMAXBUTTON => {}
            WM_NCLBUTTONUP if w.0 as u32 == HTMAXBUTTON => os::maximize(),
            WM_NCLBUTTONDOWN => {
                if self.app.menu.take().is_some() {
                    self.ask();
                }
                return None;
            }
            WM_MOUSEWHEEL => {
                let p = xy(l);
                let (x, y) = self.screen(p.0, p.1);
                let d = (w.0 >> 16 & 0xffff) as i16 as f32 / 120.;
                self.app.wheel(x, y, -d * 110.);
            }
            WM_SETCURSOR => {
                if (l.0 & 0xffff) as u32 != HTCLIENT {
                    return None;
                }
                let (x, y) = self.app.ui.mouse;
                let id = match self.app.tree.find(x, y) {
                    Some(e) if matches!(e.kind, Kind::Field(_)) => IDC_IBEAM,
                    Some(e) if e.hand => IDC_HAND,
                    _ => IDC_ARROW,
                };
                unsafe {
                    if let Ok(c) = LoadCursorW(None, id) {
                        SetCursor(Some(c));
                    }
                }
                return Some(1);
            }
            WM_KEYDOWN => {
                let md = self.mods();
                let k = match VIRTUAL_KEY(w.0 as u16) {
                    VK_LEFT => Key::Left,
                    VK_RIGHT => Key::Right,
                    VK_UP => Key::Up,
                    VK_DOWN => Key::Down,
                    VK_HOME => Key::Home,
                    VK_END => Key::End,
                    VK_PRIOR => Key::PageUp,
                    VK_NEXT => Key::PageDown,
                    VK_BACK => Key::Back,
                    VK_DELETE => Key::Del,
                    VK_RETURN => Key::Enter,
                    VK_ESCAPE => Key::Esc,
                    VK_TAB => Key::Tab,
                    VK_INSERT if md.shift => return self.key(Key::Char('v'), Mods { ctrl: true, shift: false }),
                    VK_INSERT if md.ctrl => return self.key(Key::Char('c'), md),
                    v if md.ctrl && (0x30..=0x5a).contains(&v.0) => Key::Char((v.0 as u8 as char).to_ascii_lowercase()),
                    _ => return None,
                };
                return self.key(k, md);
            }
            WM_CHAR => {
                let u = w.0 as u16;
                let s = if (0xd800..0xdc00).contains(&u) {
                    self.high = Some(u);
                    return Some(0);
                } else if let Some(h) = self.high.take().filter(|_| (0xdc00..0xe000).contains(&u)) {
                    String::from_utf16_lossy(&[h, u])
                } else {
                    String::from_utf16_lossy(&[u])
                };
                if u < 0x20 || u == 0x7f {
                    return Some(0);
                }
                self.app.text(&s);
            }
            WM_IME_STARTCOMPOSITION => {
                self.ime_place();
                return Some(0);
            }
            WM_IME_COMPOSITION => {
                let c = unsafe { ImmGetContext(self.hwnd) };
                if c.is_invalid() {
                    return None;
                }
                let f = l.0 as u32;
                if f & GCS_RESULTSTR.0 != 0 {
                    let s = self.ime_text(c, GCS_RESULTSTR);
                    self.app.compose(None);
                    self.app.text(&s);
                }
                if f & GCS_COMPSTR.0 != 0 {
                    let s = self.ime_text(c, GCS_COMPSTR);
                    let at = unsafe { ImmGetCompositionStringW(c, GCS_CURSORPOS, None, 0) }.max(0) as usize;
                    let mut n = 0;
                    let i = s.char_indices().find(|(_, ch)| { let hit = n >= at; n += ch.len_utf16(); hit }).map_or(s.len(), |x| x.0);
                    self.app.compose(Some((s, i)));
                } else if f & GCS_RESULTSTR.0 == 0 {
                    self.app.compose(None);
                }
                unsafe {
                    let _ = ImmReleaseContext(self.hwnd, c);
                }
                self.draw();
                self.ime_place();
                return Some(0);
            }
            WM_IME_ENDCOMPOSITION => self.app.compose(None),
            WM_DROPFILES => {
                let d = HDROP(w.0 as _);
                let l = os::dropped(d);
                unsafe { DragFinish(d) };
                if !self.app.guide {
                    self.app.add_files(l);
                }
            }
            _ => return None,
        }
        self.ask();
        Some(0)
    }
    fn key(&mut self, k: Key, m: Mods) -> Option<isize> {
        self.app.key(k, m, &mut self.paint);
        self.ask();
        Some(0)
    }
    /// 按脚本操作一步。
    fn play(&mut self) {
        self.played = Instant::now();
        let mut s = self.script.take().unwrap();
        let o = s.step(&mut self.app, &mut self.paint);
        self.script = Some(s);
        self.ask();
        match o {
            Out::Shot(n) => {
                let p = self.out.join(format!("{n}.png"));
                let back = crate::theme::base(self.app.ui.theme.dark);
                for _ in 0..20 {
                    self.draw();
                    std::thread::sleep(Duration::from_millis(20));
                }
                let app = &mut self.app;
                if let Err(e) = self.paint.shot(&p, back, &mut |c| {
                    app.frame(c);
                }) {
                    println!("截图失败：{e}");
                }
            }
            Out::Mem => unsafe {
                let mut m = PROCESS_MEMORY_COUNTERS_EX2 { cb: size_of::<PROCESS_MEMORY_COUNTERS_EX2>() as u32, ..Default::default() };
                let _ = GetProcessMemoryInfo(GetCurrentProcess(), &mut m as *mut _ as _, m.cb);
                println!("内存：专用 {:.1} MB，专用工作集 {:.1} MB，工作集 {:.1} MB；软件渲染：{}", m.PrivateUsage as f64 / 1e6, m.PrivateWorkingSetSize as f64 / 1e6, m.WorkingSetSize as f64 / 1e6, self.paint.warp);
            },
            Out::Quit => unsafe { PostQuitMessage(0) },
            _ => {}
        }
    }
}
