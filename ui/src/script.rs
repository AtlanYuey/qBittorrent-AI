//! 按脚本操作界面，用于自动测试。每行一条：
//!   wait 文字 [秒] / gone 文字 / click 文字 / rclick 文字 / hover 文字 / focus 输入框 / type 文字 / key Enter / clear
//!   image 文件 / paste 文字 / scroll 像素 / move x y / shot 名字 / sleep 毫秒 / mem / quit
use crate::app::*;
use crate::el::*;
use crate::gfx::*;
use std::time::{Duration, Instant};

pub struct Script {
    lines: Vec<String>,
    at: usize,
    since: Option<Instant>,
    pub failed: bool,
}

pub enum Out {
    Wait,
    Next,
    Shot(String),
    Mem,
    Quit,
}

fn seen(a: &App, s: &str) -> Option<Rect> {
    let mut best: Option<(usize, Rect, Rect)> = None;
    let (key, idx) = s.rsplit_once('#').and_then(|(k, n)| Some((k, n.parse::<usize>().ok()?))).unwrap_or((s, 0));
    let mut n = 0;
    a.tree.walk(&mut |e| {
        if e.name == "sheet" {
            // 有弹窗时只看弹窗里的。
            (best, n) = (None, 0);
        }
        let t = match &e.kind {
            Kind::Text(t) => &t.s,
            Kind::Field(f) if f.hint == key || f.key == key => &f.hint,
            _ if !e.tip.is_empty() && e.tip == key => &e.tip,
            _ if !e.name.is_empty() && e.name == key => &e.name,
            _ => return,
        };
        let exact = t == key || !matches!(e.kind, Kind::Text(_));
        if !(exact || t.contains(key)) {
            return;
        }
        let score = if exact { 0 } else { t.len() };
        if exact {
            if n == idx {
                best = Some((0, e.r, e.vis));
            }
            n += 1;
        } else if best.as_ref().is_none_or(|b| b.0 > score) {
            best = Some((score, e.r, e.vis));
        }
    });
    best.map(|b| if b.2.h > 2. { b.2 } else { b.1 })
}

impl Script {
    pub fn load(p: &str) -> Script {
        let s = std::fs::read_to_string(p).unwrap_or_else(|e| panic!("脚本打不开：{e}"));
        let lines = s.lines().map(|l| l.trim_start_matches('\u{feff}').trim().to_string()).filter(|l| !l.is_empty() && !l.starts_with("//")).collect();
        Script { lines, at: 0, since: None, failed: false }
    }
    fn fail(&mut self, a: &App, m: &str) -> Out {
        self.failed = true;
        println!("失败：{m}");
        let mut all = vec![];
        a.tree.walk(&mut |e| {
            if let Kind::Text(t) = &e.kind && e.vis.h > 0. {
                all.push(t.s.replace('\n', "⏎"));
            }
        });
        println!("界面上的文字：{}", all.join(" | "));
        self.at = self.lines.len();
        Out::Shot("failed".into())
    }
    pub fn step(&mut self, a: &mut App, c: &mut dyn Canvas) -> Out {
        let Some(l) = self.lines.get(self.at).cloned() else { return Out::Quit };
        let (cmd, arg) = l.split_once(' ').unwrap_or((&l, ""));
        let since = *self.since.get_or_insert_with(Instant::now);
        let mut limit = 25.;
        let mut arg = arg.trim().to_string();
        if cmd == "wait"
            && let Some((x, n)) = arg.rsplit_once(' ')
            && let Ok(n) = n.parse::<f32>()
        {
            limit = n;
            arg = x.trim().into();
        }
        let late = since.elapsed().as_secs_f32() > limit;
        let mut out = Out::Next;
        match cmd {
            "wait" | "click" | "rclick" | "hover" => match seen(a, &arg) {
                Some(r) => {
                    let (x, y) = r.center();
                    if cmd == "click" || cmd == "rclick" {
                        // 目标在滚动区域外时，先滚过去。
                        if (y > a.ui.size.1 - 4. || y < 4. || (a.tree.find(x, y).is_none() && a.tree.find_alt(x, y).is_none())) && !late {
                            if let Some(k) = a.tree.scroller(a.ui.size.0 * 0.6, a.ui.size.1 * 0.6).and_then(|e| e.scroll.clone())
                                && let Some(s) = a.ui.scrolls.get_mut(&k)
                                && s.max > 1.
                            {
                                s.want = (s.want + if y < a.ui.size.1 * 0.5 { -120. } else { 120. }).clamp(0., s.max);
                                return Out::Wait;
                            }
                        }
                        a.mouse_move(x, y, c);
                        a.mouse_down(x, y, cmd == "rclick", 1, false, c);
                        a.mouse_up(x, y);
                    } else if cmd == "hover" {
                        a.mouse_move(x, y, c);
                    }
                }
                None if late => return self.fail(a, &format!("等不到“{arg}”")),
                None => return Out::Wait,
            },
            "gone" => match seen(a, &arg) {
                Some(_) if late => return self.fail(a, &format!("“{arg}”一直没有消失")),
                Some(_) => return Out::Wait,
                None => {}
            },
            "focus" => a.focus(&arg),
            "type" => a.text(&arg.replace("\\n", "\n")),
            "clear" => {
                if let Some(k) = a.ui.focus.clone() {
                    a.ui.edit(&k).set("");
                }
            }
            "key" => {
                let k = match arg.as_str() {
                    "Enter" => Key::Enter,
                    "Esc" => Key::Esc,
                    "Tab" => Key::Tab,
                    "Back" => Key::Back,
                    x => {
                        let ch = x.trim_start_matches("Ctrl+").chars().next().unwrap_or(' ').to_ascii_lowercase();
                        a.key(Key::Char(ch), Mods { ctrl: true, shift: false }, c);
                        self.at += 1;
                        self.since = None;
                        return Out::Next;
                    }
                };
                a.key(k, Mods::default(), c);
            }
            "image" => match std::fs::read(&arg) {
                Ok(b) => a.add_image(b),
                Err(e) => return self.fail(a, &format!("{arg}：{e}")),
            },
            "paste" => {
                crate::os::set_clip(&arg.replace("\\n", "\n"));
                a.paste();
            }
            "scroll" => {
                let (x, y) = (a.ui.size.0 * 0.62, a.ui.size.1 * 0.55);
                a.wheel(x, y, arg.parse().unwrap_or(0.));
            }
            "move" => {
                let v: Vec<f32> = arg.split(' ').filter_map(|x| x.parse().ok()).collect();
                a.mouse_move(v[0], v[1], c);
            }
            "sleep" => {
                if since.elapsed() < Duration::from_millis(arg.parse().unwrap_or(0)) {
                    return Out::Wait;
                }
            }
            "shot" => out = Out::Shot(arg),
            "mem" => out = Out::Mem,
            "quit" => return Out::Quit,
            x => return self.fail(a, &format!("看不懂的命令 {x}")),
        }
        println!("✓ {l}");
        self.at += 1;
        self.since = None;
        out
    }
}
