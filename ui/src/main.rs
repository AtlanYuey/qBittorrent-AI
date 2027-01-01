//! AY-Anime 的界面程序。用 Direct2D 和 DirectWrite 直接绘制，不含浏览器内核。
//! 关掉窗口就退出进程；找资源、下载、配字幕由后台程序 ay-core.exe 负责。
#![cfg_attr(all(windows, not(debug_assertions)), windows_subsystem = "windows")]

mod app;
mod date;
mod edit;
mod el;
mod find;
mod gfx;
mod http;
mod icons;
mod json;
mod link;
#[cfg_attr(windows, path = "win/os.rs")]
#[cfg_attr(not(windows), path = "os_stub.rs")]
mod os;
mod pages;
mod script;
mod signin;
#[cfg(not(windows))]
mod soft;
#[cfg(windows)]
#[path = "win/store.rs"]
mod store;
mod theme;
mod widgets;
#[cfg(windows)]
mod win;

pub fn option(name: &str) -> Option<String> {
    let l: Vec<String> = std::env::args().collect();
    l.iter().position(|x| x == name).and_then(|i| l.get(i + 1).cloned())
}

#[cfg(windows)]
fn main() {
    win::run();
}

/// 在 Linux 上按脚本运行，把界面存成图片。
#[cfg(not(windows))]
fn main() {
    use script::{Out, Script};
    if let Some(d) = option("--icon") {
        return icon(std::path::Path::new(&d));
    }
    let num = |n: &str, d: f32| option(n).and_then(|x| x.parse().ok()).unwrap_or(d);
    let (w, h, scale) = (num("--w", 1120.), num("--h", 760.), num("--scale", 1.));
    let fonts = std::path::PathBuf::from(option("--fonts").expect("要用 --fonts 指定字体文件夹"));
    let dir = std::path::PathBuf::from(option("--out").unwrap_or(".".into()));
    let mut s = Script::load(&option("--script").expect("要用 --script 指定脚本"));
    let mut c = soft::Soft::new(w as u32, h as u32, scale, &[fonts.join("AtlanYueySansSC-Regular.ttf"), fonts.join("AtlanYueySansSC-SemiBold.ttf")]);
    let mut a = app::App::new(false);
    a.ui.size = (w, h);
    a.ui.scale = scale;
    let mut ticked = std::time::Instant::now();
    loop {
        c.begin();
        let t0 = std::time::Instant::now();
        let busy = a.frame(&mut c);
        if ticked.elapsed().as_millis() > 500 {
            a.tick();
            ticked = std::time::Instant::now();
        }
        match s.step(&mut a, &mut c) {
            Out::Shot(n) => {
                // 等动画停下来再截图。
                for _ in 0..40 {
                    std::thread::sleep(std::time::Duration::from_millis(20));
                    c.begin();
                    a.frame(&mut c);
                }
                c.pix.save_png(dir.join(format!("{n}.png"))).unwrap();
            }
            Out::Mem => println!("画一帧用时 {:?}", t0.elapsed()),
            Out::Quit => break,
            Out::Wait => std::thread::sleep(std::time::Duration::from_millis(if busy { 15 } else { 40 })),
            Out::Next => {}
        }
    }
    std::process::exit(s.failed as i32);
}

/// 用界面里同一个图形生成 icon.ico 和 icon.png。
#[cfg(not(windows))]
fn icon(dir: &std::path::Path) {
    let all = [16u32, 20, 24, 32, 40, 48, 64, 128, 256];
    let pngs: Vec<Vec<u8>> = all
        .iter()
        .map(|&n| {
            let mut c = soft::Soft::new(n, n, 1., &[]);
            c.pix.fill(tiny_skia::Color::TRANSPARENT);
            // 四周留一点边，和其他 Windows 图标一样大小。
            let m = if n >= 32 { n as f32 / 24. } else { 0. };
            if let el::Kind::Draw(f) = pages::chat::logo(1.).kind {
                f(&mut c, gfx::rect(m, m, n as f32 - 2. * m, n as f32 - 2. * m), 1.);
            }
            c.pix.encode_png().unwrap()
        })
        .collect();
    let mut o = vec![0, 0, 1, 0, all.len() as u8, 0];
    let mut at = 6 + 16 * all.len() as u32;
    for (n, p) in all.iter().zip(&pngs) {
        let k = (*n % 256) as u8;
        o.extend([k, k, 0, 0, 1, 0, 32, 0]);
        o.extend((p.len() as u32).to_le_bytes());
        o.extend(at.to_le_bytes());
        at += p.len() as u32;
    }
    pngs.iter().for_each(|p| o.extend(p));
    std::fs::write(dir.join("icon.ico"), o).unwrap();
    std::fs::write(dir.join("icon.png"), pngs.last().unwrap()).unwrap();
}
