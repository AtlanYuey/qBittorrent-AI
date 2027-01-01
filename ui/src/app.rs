//! 程序状态与事件处理。
use crate::el::*;
use crate::gfx::*;
use crate::http;
use crate::icons::Icon;
use crate::json::*;
use crate::find::Found;
use crate::link::*;
use crate::os;
use crate::pages;
use crate::theme;
use crate::widgets::item;
use serde_json::{Value, json};
use std::collections::{BTreeMap, HashMap, HashSet};
use std::io::Read;
use std::rc::Rc;
use std::sync::Arc;
use std::sync::mpsc::{Receiver, Sender, channel};
use std::time::{Duration, Instant};

pub type Job = Box<dyn FnOnce(&mut App) + Send>;

#[derive(Clone, Copy, PartialEq, Debug)]
pub enum Page {
    Chat,
    Shows,
    Show,
    Days,
    Events,
    Settings,
}

#[derive(Clone, Copy, PartialEq, Debug)]
pub enum Key {
    Left,
    Right,
    Up,
    Down,
    Home,
    End,
    PageUp,
    PageDown,
    Back,
    Del,
    Enter,
    Esc,
    Tab,
    Char(char),
}

#[derive(Clone, Copy, Default)]
pub struct Mods {
    pub ctrl: bool,
    pub shift: bool,
}

pub struct Toast {
    pub text: String,
    pub bad: bool,
    pub until: Instant,
    pub id: u32,
}

#[derive(Clone)]
pub struct Sheet {
    pub key: String,
    pub w: f32,
    pub view: Rc<dyn Fn(&mut App) -> El>,
}

#[derive(Clone)]
pub struct Item {
    pub icon: Option<Icon>,
    pub text: String,
    pub on: bool,
    pub bad: bool,
    pub act: Act,
}

pub struct Menu {
    pub at: Rect,
    pub items: Vec<Item>,
    pub right: bool,
}

pub struct Attach {
    pub key: String,
    pub id: Option<String>,
    pub err: Option<String>,
}

#[derive(Default)]
pub struct Ai {
    pub provider: Option<Value>,
    pub cands: Vec<Value>,
    pub list: Vec<Value>, // 全部服务商
    pub models: Option<Result<Vec<Value>, String>>,
    pub all: bool, // 展开全部服务商
    pub trying: String,
    pub err: String,
    pub edit: bool, // 正在添加或更换
    pub id: String, // 正在更换的是哪一个，空的是添加
    pub account: String, // 选中的 ChatGPT 账号
    pub login: Option<crate::signin::Login>,
}

#[derive(Default)]
pub struct Compare {
    pub show: String,
    pub n: f64,
    pub keys: Vec<String>,
    pub data: Option<Result<Value, String>>,
    pub verdict: Option<Result<Value, String>>,
}

pub struct App {
    pub ui: Ui,
    pub prefs: Prefs,
    pub net: Net,
    pub link: Link,
    pub page: Page,
    pub tree: El,
    pub state: Rc<Value>,
    pub config: Rc<Value>,
    pub show: Rc<Value>,
    pub show_id: String,
    pub tab: usize,
    pub all: bool, // “最近更新”里看全部，还是只看没看的
    pub section: usize,
    pub events: Rc<Value>,
    pub devices: Rc<Value>,
    pub alerts: bool,
    pub chat: BTreeMap<i64, Rc<Value>>,
    pub chat_more: usize,
    epoch: i64,
    pub attach: Vec<Attach>,
    pub toasts: Vec<Toast>,
    pub sheets: Vec<Sheet>,
    pub menu: Option<Menu>,
    pub busy: HashSet<String>,
    pub notes: HashMap<String, Result<String, String>>, // 各处测试按钮的结果
    pub ai: Ai,
    pub cmp: Compare,
    saves: std::collections::VecDeque<(Value, String)>, // 还没存完的设置
    config_no: u32,
    pub marked: Vec<String>, // 勾选要对比的字幕来源
    pub step: usize,         // 引导走到第几步
    pub guide: bool,         // 正在引导
    pub found: Vec<Found>,
    pub chosen: Option<Found>,
    pub code: Option<(String, i64)>,
    pub flag: bool, // 弹窗里的勾选框
    pub login: Option<bool>, // 连接端的图标是否在登录时出现，用到时才读
    pub glass: bool,
    pub last_rect: Rect,
    synced: HashMap<String, String>,
    fetching: HashMap<String, Option<Instant>>,
    loaded: Vec<(String, Arc<Vec<u8>>)>,
    pub local: HashMap<String, Arc<Vec<u8>>>,
    again: bool,
    polled: Instant,
    count: u32,
    pub tx: Sender<Job>,
    rx: Receiver<Job>,
}

pub const NAME: &str = "AY-Anime";

impl App {
    pub fn new(glass: bool) -> App {
        let (tx, rx) = channel();
        let prefs = Prefs::load();
        let net = Net::new(tx.clone());
        let empty = Rc::new(Value::Null);
        let mut a = App {
            ui: Ui::new(theme::light(glass, None)),
            link: Link::Off,
            page: Page::Days,
            tree: new(Dir::Col),
            state: empty.clone(),
            config: empty.clone(),
            show: empty.clone(),
            show_id: String::new(),
            tab: 0,
            all: false,
            section: 0,
            events: empty.clone(),
            devices: empty,
            alerts: false,
            chat: BTreeMap::new(),
            chat_more: 40,
            epoch: 0,
            attach: vec![],
            toasts: vec![],
            sheets: vec![],
            menu: None,
            busy: HashSet::new(),
            notes: HashMap::new(),
            ai: Ai::default(),
            cmp: Compare::default(),
            marked: vec![],
            saves: Default::default(),
            config_no: 0,
            step: 0,
            guide: prefs.role.is_empty(),
            found: vec![],
            chosen: None,
            code: None,
            flag: false,
            login: None,
            glass,
            last_rect: Rect::default(),
            synced: HashMap::new(),
            fetching: HashMap::new(),
            loaded: vec![],
            local: HashMap::new(),
            again: false,
            polled: Instant::now(),
            count: 0,
            tx,
            rx,
            prefs,
            net,
        };
        a.retheme();
        if !a.guide {
            a.connect();
            a.tray();
        }
        a
    }
    pub fn retheme(&mut self) {
        let dark = match self.prefs.theme.as_str() {
            "dark" => true,
            "light" => false,
            _ => os::dark(),
        };
        let accent = os::accent();
        self.ui.theme = if dark { theme::dark(self.glass, accent) } else { theme::light(self.glass, accent) };
    }
    pub fn connect(&mut self) {
        self.link = Link::Wait;
        self.net.keep(self.prefs.clone());
    }
    pub fn is_host(&self) -> bool {
        self.prefs.role == "host"
    }
    pub fn is_client(&self) -> bool {
        self.prefs.role == "client" && !self.guide
    }
    /// 连接端关掉窗口后留在右下角；主端的图标由后台程序管。
    pub fn tray(&mut self) {
        let on = self.is_client() && !self.prefs.quit;
        os::tray(on);
        if !on {
            os::tray_login(Some(false));
        }
    }
    /// 主端的名字，用在“在 XX 上”这类说明里。
    pub fn host_name(&self) -> String {
        let n = self.state.s("host");
        if n.is_empty() { self.prefs.name.clone() } else { n.into() }
    }

    // ---- 网络 ----
    pub fn linked(&mut self, l: Link) {
        let was = self.link.clone();
        self.link = l;
        if self.link == Link::On {
            self.again = false;
            self.busy.clear();
            self.refresh();
            self.load_config();
            self.fetching.clear();
            if self.page == Page::Events {
                self.load_events();
            }
        } else if matches!(self.link, Link::Lost(_)) && was == Link::On {
            self.busy.clear();
        }
    }
    pub fn call(&mut self, key: &str, path: &str, body: Option<Value>, done: impl FnOnce(&mut App, Result<Value, String>) + Send + 'static) {
        let raw = body.map(|b| ("application/json", b.to_string().into_bytes()));
        self.send(key, path, raw, move |a, r| done(a, r.and_then(|b| serde_json::from_slice(&b).map_err(|_| "主端的回应看不懂".to_string()))));
    }
    pub fn send(&mut self, key: &str, path: &str, body: Option<(&'static str, Vec<u8>)>, done: impl FnOnce(&mut App, Result<Vec<u8>, String>) + Send + 'static) {
        if !key.is_empty() && !self.busy.insert(key.into()) {
            return;
        }
        let c = self.net.conn.lock().unwrap().clone();
        let (tx, key, path) = (self.tx.clone(), key.to_string(), path.to_string());
        std::thread::spawn(move || {
            let r = (|| {
                if c.addr.is_empty() {
                    return Err("还没有连上主端".to_string());
                }
                let (method, kind, data) = match &body {
                    Some((k, b)) => ("POST", *k, b.as_slice()),
                    None => ("GET", "", &b""[..]),
                };
                let mut r = http::send(&c.addr, &c.token, method, &path, kind, data, Duration::from_secs(200))?;
                let mut b = vec![];
                r.body.read_to_end(&mut b).map_err(|_| "和主端的连接中断了".to_string())?;
                if r.code != 200 {
                    let v: Value = serde_json::from_slice(&b).unwrap_or(Value::Null);
                    let e = v.s("error");
                    return Err(if e.is_empty() { format!("主端返回了错误 {}", r.code) } else { e.into() });
                }
                Ok(b)
            })();
            let _ = tx.send(Box::new(move |a: &mut App| {
                a.busy.remove(&key);
                done(a, r)
            }));
            os::wake();
        });
    }
    /// 执行一个操作，出错时提示；成功时提示 ok（可为空）。
    pub fn act(&mut self, path: &str, body: Value, ok: &str) {
        let ok = ok.to_string();
        self.call(&format!("{path}{body}"), path, Some(body), move |a, r| match r {
            Ok(_) => {
                if !ok.is_empty() {
                    a.toast(&ok);
                }
                a.refresh();
            }
            Err(e) => a.oops(&e),
        });
    }
    pub fn is_busy(&self, key: &str) -> bool {
        self.busy.contains(key)
    }
    pub fn toast(&mut self, text: &str) {
        self.note(text, false);
    }
    pub fn oops(&mut self, text: &str) {
        self.note(text, true);
    }
    fn note(&mut self, text: &str, bad: bool) {
        self.toasts.retain(|t| t.text != text);
        self.count += 1;
        let secs = 2.6 + text.chars().count() as f32 * 0.06 + if bad { 2. } else { 0. };
        self.toasts.push(Toast { text: text.into(), bad, until: Instant::now() + Duration::from_secs_f32(secs), id: self.count });
        if self.toasts.len() > 3 {
            self.toasts.remove(0);
        }
    }
    pub fn changed(&mut self) {
        self.refresh();
    }
    pub fn refresh(&mut self) {
        if self.is_busy("state") {
            self.again = true;
            return;
        }
        self.polled = Instant::now();
        self.call("state", "/api/state", None, |a, r| {
            if let Ok(v) = r {
                a.state = Rc::new(v);
            }
            if std::mem::take(&mut a.again) {
                a.refresh();
            }
        });
        if self.page == Page::Show {
            self.load_show();
        }
        if self.page == Page::Events {
            self.load_events();
        }
    }
    pub fn load_show(&mut self) {
        let id = self.show_id.clone();
        self.call("show", &format!("/api/show?id={}", http::escape(&id)), None, move |a, r| match r {
            Ok(v) if v.s("id") == a.show_id => a.show = Rc::new(v),
            Ok(_) => a.load_show(),
            Err(_) if a.page == Page::Show && a.link == Link::On => a.go(Page::Shows),
            Err(_) => {}
        });
    }
    pub fn load_events(&mut self) {
        self.call("events", "/api/events", None, |a, r| {
            if let Ok(v) = r {
                a.events = Rc::new(v);
            }
        });
    }
    pub fn load_config(&mut self) {
        // 只认最后一次请求的结果；还有没存完的设置时，主端给的还是旧的，存完会再读一次。
        self.config_no += 1;
        let no = self.config_no;
        self.call("", "/api/config", None, move |a, r| {
            if let Ok(v) = r
                && no == a.config_no
                && a.saves.is_empty()
            {
                a.config = Rc::new(v);
            }
        });
    }
    pub fn load_devices(&mut self) {
        self.call("devices", "/api/devices", None, |a, r| {
            if let Ok(v) = r {
                a.devices = Rc::new(v);
            }
        });
    }
    pub fn go(&mut self, p: Page) {
        self.blur();
        self.menu = None;
        if self.page != p {
            self.ui.forget("page");
        }
        self.page = p;
        match p {
            Page::Events => self.load_events(),
            Page::Settings => {
                self.load_config();
                self.load_devices();
            }
            Page::Chat => self.focus("say"),
            _ => {}
        }
    }
    pub fn open_show(&mut self, id: &str) {
        if self.show_id != id {
            self.show = Rc::new(Value::Null);
            self.show_id = id.into();
            self.tab = 0;
            self.marked.clear();
            self.ui.scrolls.remove("show");
        }
        self.go(Page::Show);
        self.load_show();
    }
    pub fn settings(&mut self, section: usize) {
        self.section = section;
        self.ui.scrolls.remove("set");
        self.sheets.clear();
        self.go(Page::Settings);
    }

    // ---- 对话 ----
    pub fn chat_push(&mut self, v: Value) {
        if v.i("epoch") != self.epoch {
            self.epoch = v.i("epoch");
            self.chat.clear();
        }
        for m in v.l("messages") {
            self.chat.insert(m.i("id"), Rc::new(m.clone()));
        }
    }
    pub fn add_image(&mut self, bytes: Vec<u8>) {
        if self.attach.len() >= 9 {
            self.oops("一次最多发 9 张图");
            return;
        }
        self.count += 1;
        let key = format!("local:{}", self.count);
        self.local.insert(key.clone(), Arc::new(bytes.clone()));
        self.attach.push(Attach { key: key.clone(), id: None, err: None });
        self.send("", "/api/chat/image", Some(("application/octet-stream", bytes)), move |a, r| {
            let r = r.and_then(|b| serde_json::from_slice::<Value>(&b).map_err(|e| e.to_string()));
            let bad = r.as_ref().err().cloned();
            if let Some(x) = a.attach.iter_mut().find(|x| x.key == key) {
                match r {
                    Ok(v) => x.id = Some(v.s("id").into()),
                    Err(e) => x.err = Some(e),
                }
            }
            if let Some(e) = bad {
                a.oops(&e);
            }
        });
        self.go(Page::Chat);
    }
    pub fn add_files(&mut self, l: Vec<std::path::PathBuf>) {
        let mut other = false;
        for p in l {
            let ext = p.extension().map(|e| e.to_string_lossy().to_lowercase()).unwrap_or_default();
            match std::fs::read(&p) {
                Ok(b) if ["png", "jpg", "jpeg", "webp", "bmp", "gif"].contains(&ext.as_str()) => self.add_image(b),
                Ok(b) if ext == "txt" || ext == "md" || ext == "json" => {
                    self.ui.edit("say").insert(&String::from_utf8_lossy(&b));
                    self.go(Page::Chat);
                }
                _ => other = true,
            }
        }
        if other {
            self.oops("只能发图片或文字文件");
        }
    }
    pub fn say(&mut self) {
        let text = self.val("say").trim().to_string();
        if self.attach.iter().any(|x| x.id.is_none() && x.err.is_none()) {
            self.toast("图片还在上传，稍等一下");
            return;
        }
        let ids: Vec<String> = self.attach.iter().filter_map(|x| x.id.clone()).collect();
        if text.is_empty() && ids.is_empty() {
            return;
        }
        self.call("say", "/api/chat", Some(json!({"Text": text, "Images": ids})), |a, r| match r {
            Ok(_) => {
                a.ui.edit("say").set("");
                a.attach.clear();
                a.local.clear();
                if let Some(s) = a.ui.scrolls.get_mut("chat") {
                    s.want = s.max;
                }
            }
            Err(e) => a.oops(&e),
        });
    }

    // ---- 设置 ----
    pub fn val(&self, key: &str) -> &str {
        self.ui.edits.get(key).map_or("", |e| &e.s)
    }
    /// 让设置输入框显示当前的值；用户改过还没保存的不动。
    pub fn bind(&mut self, key: &str) {
        let (kind, path) = key.split_once(':').unwrap_or(("", key));
        let v = self.config.at(&format!("config.{path}"));
        let now = match kind {
            "sec" => String::new(),
            "num" => v.as_f64().filter(|x| *x != 0. || path != "tg.apiId").map(|x| x.to_string()).unwrap_or_default(),
            "lst" => v.as_array().map(|l| l.iter().filter_map(|x| x.as_str()).collect::<Vec<_>>().join("\n")).unwrap_or_default(),
            _ => v.as_str().unwrap_or("").to_string(),
        };
        if self.ui.focus.as_deref() == Some(key) {
            return;
        }
        let old = self.synced.get(key).cloned().unwrap_or_default();
        if self.val(key) == old && old != now || !self.ui.edits.contains_key(key) {
            self.ui.edit(key).set(&now);
            self.synced.insert(key.into(), now);
        }
    }
    fn commit(&mut self, key: &str) {
        let Some((kind, path)) = key.split_once(':') else { return };
        if !["cfg", "num", "lst", "sec"].contains(&kind) {
            return;
        }
        let s = self.val(key).trim().to_string();
        if self.synced.get(key).is_some_and(|o| *o == s) || (kind == "sec" && s.is_empty()) {
            return;
        }
        let v = match kind {
            "num" => match s.parse::<f64>() {
                Ok(x) => json!(x),
                Err(_) => {
                    self.oops("这里要填数字");
                    return;
                }
            },
            "lst" => json!(s.lines().map(|x| x.trim()).filter(|x| !x.is_empty()).collect::<Vec<_>>()),
            _ => json!(s),
        };
        let v = if let (Some(x), true) = (v.as_f64(), kind == "num") { if x.fract() == 0. { json!(x as i64) } else { v } } else { v };
        self.save(path, v);
    }
    /// 改一项设置，立刻生效。
    pub fn save(&mut self, path: &str, v: Value) {
        self.save_all(vec![(path, v)]);
    }
    /// 几项设置一起改。
    pub fn save_all(&mut self, l: Vec<(&str, Value)>) {
        let mut c = Value::Null;
        let mut now = (*self.config).clone();
        let path = l.first().map_or("", |x| x.0).to_string();
        for (p, v) in l {
            put(&mut c, p, v.clone());
            put(&mut now, &format!("config.{p}"), v);
        }
        self.config = Rc::new(now);
        self.save_raw(json!({"config": c}), path);
    }
    /// 按先后顺序一个一个存，后改的不会被先改的盖掉。
    pub fn save_raw(&mut self, body: Value, path: String) {
        self.saves.push_back((body, path));
        if self.saves.len() == 1 {
            self.save_next();
        }
    }
    fn save_next(&mut self) {
        let Some((body, path)) = self.saves.front().cloned() else { return };
        self.call("", "/api/config", Some(body), move |a, r| {
            a.saves.pop_front();
            a.save_next();
            match r {
                Ok(_) => {
                    let keys: Vec<String> = a.ui.edits.keys().filter(|k| k.split_once(':').is_some_and(|(_, p)| p == path)).cloned().collect();
                    for k in keys {
                        let now = if k.starts_with("sec:") { String::new() } else { a.val(&k).to_string() };
                        if k.starts_with("sec:") {
                            a.ui.edit(&k).set("");
                        }
                        a.synced.insert(k, now);
                    }
                    a.refresh();
                }
                Err(e) => a.oops(&e),
            }
            a.load_config();
        });
    }

    // ---- 焦点与弹出层 ----
    pub fn focus(&mut self, key: &str) {
        if self.ui.focus.as_deref() != Some(key) {
            self.blur();
            self.ui.focus = Some(key.into());
        }
        self.ui.blink = Instant::now();
    }
    pub fn blur(&mut self) {
        if let Some(k) = self.ui.focus.take() {
            self.ui.edit(&k).comp = None;
            self.commit(&k);
        }
    }
    pub fn sheet(&mut self, key: &str, w: f32, view: impl Fn(&mut App) -> El + 'static) {
        self.blur();
        self.menu = None;
        self.ui.forget(&format!("sheet:{key}"));
        self.sheets.push(Sheet { key: key.into(), w, view: Rc::new(view) });
    }
    pub fn close(&mut self) {
        self.blur();
        self.sheets.pop();
    }
    /// 在刚点过的元素下面弹出菜单。
    pub fn popup(&mut self, items: Vec<Item>) {
        self.ui.forget("menu");
        self.menu = Some(Menu { at: self.last_rect, items, right: false });
    }
    pub fn popup_right(&mut self, items: Vec<Item>) {
        self.popup(items);
        self.menu.as_mut().unwrap().right = true;
    }

    // ---- 画面 ----
    pub fn jobs(&mut self) -> bool {
        let mut any = false;
        while let Ok(j) = self.rx.try_recv() {
            j(self);
            any = true;
        }
        any
    }
    /// 每半秒左右一次，返回是否要重画。
    pub fn tick(&mut self) -> bool {
        let now = Instant::now();
        let n = self.toasts.len();
        self.toasts.retain(|t| t.until > now);
        let live = self.state.l("shows").iter().any(|s| s.l("eps").iter().any(|e| e.s("state") == "downloading"));
        let every = if self.config.at("tg.state").as_str() == Some("qr") && self.page == Page::Settings { 2 } else if live { 3 } else { 60 };
        if self.link == Link::On && self.polled.elapsed() > Duration::from_secs(every) {
            self.refresh();
        }
        n != self.toasts.len() || self.ui.focus.is_some() && self.ui.active
    }
    /// 显卡重置后，图片都要重新载入。
    pub fn forget_images(&mut self) {
        self.ui.images.clear();
        self.fetching.clear();
    }
    pub fn drop_image(&mut self, key: &str) {
        self.fetching.remove(key);
        self.ui.images.remove(key);
    }
    fn fetch_images(&mut self) {
        for k in std::mem::take(&mut self.ui.wants) {
            if let Some(b) = self.local.get(&k) {
                if self.fetching.insert(k.clone(), None).is_none() {
                    self.loaded.push((k, b.clone()));
                    self.ui.busy = true;
                }
                continue;
            }
            match self.fetching.get(&k) {
                Some(None) => continue,
                Some(Some(t)) if t.elapsed() < Duration::from_secs(60) => continue,
                _ => {}
            }
            let (kind, x) = k.split_once(':').unwrap_or((&k, ""));
            let path = match kind {
                "cover" => format!("/api/image?u={}", http::escape(x)),
                "chat" => format!("/api/chat/image?s=1&id={}", http::escape(x)),
                "full" => format!("/api/chat/image?id={}", http::escape(x)),
                "qr" => "/api/tg/qr".into(),
                _ => continue,
            };
            self.fetching.insert(k.clone(), None);
            self.send("", &path, None, move |a, r| match r {
                Ok(b) => a.loaded.push((k, Arc::new(b))),
                Err(_) => {
                    a.fetching.insert(k, Some(Instant::now()));
                }
            });
        }
    }
    /// 画一帧，返回动画是否还没结束。
    pub fn frame(&mut self, c: &mut dyn Canvas) -> bool {
        self.jobs();
        self.ui.now = Instant::now();
        self.ui.busy = false;
        self.ui.spin = false;
        self.ui.wants.clear();
        for (k, b) in std::mem::take(&mut self.loaded) {
            let max = if k.starts_with("full:") { 2400 } else { (360. * self.ui.scale) as u32 };
            match c.load(&k, &b, max) {
                Some(s) => {
                    self.ui.images.insert(k, s);
                }
                None => {
                    self.fetching.insert(k, Some(Instant::now()));
                }
            }
        }
        if self.ui.images.len() > 220 {
            for k in std::mem::take(&mut self.ui.images).into_keys() {
                c.unload(&k);
                self.fetching.remove(&k);
            }
        }
        let mut t = pages::root(self);
        layout(&mut t, &mut self.ui, c);
        let (x, y) = self.ui.mouse;
        self.ui.hot = t.find(x, y).filter(|e| e.on.is_some()).map(|e| e.id);
        if !matches!(self.ui.drag, Drag::None | Drag::Click(_)) {
            self.ui.hot = None;
        }
        // 输入框被移走时，焦点也跟着消失。
        if let Some(k) = self.ui.focus.clone() && t.by_field(&k).is_none() && k != "say" {
            self.blur();
        }
        render(&t, &mut self.ui, c);
        if self.ui.hot.is_some() || !self.ui.drag.eq(&Drag::None) {
            // 鼠标停着时不需要重画
        }
        self.tree = t;
        self.fetch_images();
        self.ui.busy
    }

    // ---- 输入 ----
    pub fn mouse_move(&mut self, x: f32, y: f32, c: &mut dyn Canvas) {
        self.ui.mouse = (x, y);
        match self.ui.drag.clone() {
            Drag::Select(k, r, _) => {
                let i = self.point(&k, r, x, y, c);
                self.ui.edit(&k).cur = i;
            }
            Drag::Bar(k, y0, s0) => {
                if let Some(s) = self.ui.scrolls.get_mut(&k) {
                    let track = s.view - 6. - (s.view * s.view / (s.view + s.max)).max(28.);
                    s.want = (s0 + (y - y0) * s.max / track.max(1.)).clamp(0., s.max);
                    s.y = s.want;
                }
            }
            _ => {}
        }
    }
    fn point(&mut self, key: &str, r: Rect, x: f32, y: f32, c: &mut dyn Canvas) -> usize {
        let Some(e) = self.tree.by_field(key) else { return 0 };
        let Kind::Field(f) = &e.kind else { return 0 };
        let ed = self.ui.edits.entry(key.into()).or_default();
        let v = ed.view(f.pass);
        let (dx, dy) = if f.lines > 1 { (0., ed.off) } else { (ed.off, 0.) };
        let w = if f.lines > 1 { r.w } else { f32::INFINITY };
        let i = c.hit(&f.f, &v.s, w, x - r.x + dx, y - r.y + dy);
        ed.unview(i, f.pass)
    }
    pub fn mouse_down(&mut self, x: f32, y: f32, right: bool, clicks: u32, shift: bool, c: &mut dyn Canvas) {
        self.ui.mouse = (x, y);
        if let Some(e) = self.tree.scroller(x, y)
            && let (Some(k), false) = (&e.scroll, right)
        {
            let s = self.ui.scrolls.get(k).copied().unwrap_or_default();
            if s.max > 1. && x > e.r.right() - 12. {
                let b = bar(&e.r, &s);
                let from = if y < b.y || y > b.bottom() { ((y - e.r.y) / e.r.h * s.max).clamp(0., s.max) } else { s.y };
                self.ui.scrolls.get_mut(k).unwrap().want = from;
                self.ui.drag = Drag::Bar(k.clone(), y, from);
                return;
            }
        }
        if right {
            if let Some(Kind::Field(f)) = self.tree.find(x, y).map(|e| &e.kind) {
                let (key, pass) = (f.key.clone(), f.pass);
                self.focus(&key);
                self.last_rect = rect(x, y, 0., 0.);
                let some = !self.ui.edit(&key).selected().is_empty() && !pass;
                let mut l = vec![];
                if some {
                    l.push(item("剪切", |a| a.copy(true)));
                    l.push(item("复制", |a| a.copy(false)));
                }
                l.push(item("粘贴", |a| a.paste()));
                l.push(item("全选", move |a| a.ui.edit(&key).all()));
                self.popup(l);
            } else if self.menu.take().is_none()
                && let Some(f) = self.tree.find_alt(x, y).and_then(|e| e.alt.clone())
            {
                self.last_rect = rect(x, y, 0., 0.);
                f(self);
            }
            return;
        }
        let Some(e) = self.tree.find(x, y) else {
            self.blur();
            return;
        };
        let r = e.r;
        if let Kind::Field(f) = &e.kind {
            let (key, inner, pass) = (f.key.clone(), rect(r.x + e.pad[3], r.y + e.pad[0], r.w - e.pad[1] - e.pad[3], r.h - e.pad[0] - e.pad[2]), f.pass);
            self.focus(&key);
            let i = self.point(&key, inner, x, y, c);
            let ed = self.ui.edit(&key);
            match clicks {
                1 => ed.go(i, shift),
                2 if !pass => ed.word(i),
                _ => ed.all(),
            }
            self.ui.drag = Drag::Select(key, inner, clicks > 1);
            if clicks > 1 {
                self.ui.drag = Drag::None;
            }
            return;
        }
        let on = e.on.is_some();
        // 点输入区周围的空白不算离开输入框。
        if !e.name.starts_with("keep") {
            self.blur();
        }
        if on {
            self.ui.drag = Drag::Click(r);
        }
    }
    pub fn mouse_up(&mut self, x: f32, y: f32) {
        self.ui.mouse = (x, y);
        if let Drag::Click(r) = std::mem::take(&mut self.ui.drag)
            && let Some(e) = self.tree.find(x, y)
            && e.r == r
            && let Some(f) = e.on.clone()
        {
            self.last_rect = r;
            f(self);
        }
    }
    pub fn mouse_leave(&mut self) {
        if self.ui.drag == Drag::None {
            self.ui.mouse = (-1., -1.);
        }
    }
    pub fn wheel(&mut self, x: f32, y: f32, dy: f32) {
        self.menu = None;
        if let Some(k) = self.tree.scroller(x, y).and_then(|e| e.scroll.clone())
            && let Some(s) = self.ui.scrolls.get_mut(&k)
        {
            s.want = (s.want + dy).clamp(0., s.max);
        }
    }
    pub fn text(&mut self, s: &str) {
        let Some(k) = self.ui.focus.clone() else { return };
        let one = !matches!(self.tree.by_field(&k).map(|e| &e.kind), Some(Kind::Field(f)) if f.lines > 1);
        let t: String = s.replace("\r\n", "\n").replace('\r', "\n");
        let t = if one { t.replace('\n', " ") } else { t };
        let t: String = t.chars().filter(|c| !c.is_control() || *c == '\n' || *c == '\t').collect();
        if !t.is_empty() {
            self.ui.edit(&k).insert(&t);
            self.edited(&k);
        }
        self.ui.blink = Instant::now();
    }
    pub fn compose(&mut self, v: Option<(String, usize)>) {
        if let Some(k) = self.ui.focus.clone() {
            self.ui.edit(&k).comp = v.filter(|x| !x.0.is_empty());
        }
        self.ui.blink = Instant::now();
    }
    fn edited(&mut self, key: &str) {
        self.ui.blink = Instant::now();
        if key == "ai:key" {
            pages::ai::typed(self);
        }
    }
    fn copy(&mut self, cut: bool) {
        let Some(k) = self.ui.focus.clone() else { return };
        let e = self.ui.edit(&k);
        if !e.selected().is_empty() {
            os::set_clip(e.selected());
            if cut {
                e.delete(true, false);
                self.edited(&k);
            }
        }
    }
    pub fn paste(&mut self) {
        if self.page == Page::Chat && self.sheets.is_empty() && !self.guide {
            let l = os::clip_files();
            if !l.is_empty() {
                return self.add_files(l);
            }
        }
        if self.page == Page::Chat && self.sheets.is_empty() && !self.guide && let Some(b) = os::clip_image() {
            self.add_image(b);
            return;
        }
        if let Some(t) = os::clip_text() {
            if self.ui.focus.is_none() && self.page == Page::Chat && self.sheets.is_empty() && !self.guide {
                self.focus("say");
            }
            self.text(&t);
        }
    }
    pub fn key(&mut self, k: Key, m: Mods, c: &mut dyn Canvas) {
        if k == Key::Esc {
            if self.menu.is_some() {
                self.menu = None;
            } else if !self.sheets.is_empty() {
                self.close();
            } else if self.ui.focus.is_some() && self.ui.focus.as_deref() != Some("say") {
                self.blur();
            } else if self.page == Page::Show {
                self.go(Page::Shows);
            }
            return;
        }
        if m.ctrl && k == Key::Char('v') {
            return self.paste();
        }
        if m.ctrl && !self.guide && let Key::Char(d @ '1'..='5') = k {
            self.sheets.clear();
            return self.go(pages::NAV[d as usize - '1' as usize]);
        }
        let Some(key) = self.ui.focus.clone() else {
            let d = match k {
                Key::Down => 60.,
                Key::Up => -60.,
                Key::PageDown => 500.,
                Key::PageUp => -500.,
                Key::Home => -1e7,
                Key::End => 1e7,
                Key::Tab => return self.tab_to(m.shift),
                _ => return,
            };
            return self.wheel(self.ui.size.0 * 0.65, self.ui.size.1 * 0.5, d);
        };
        self.ui.blink = Instant::now();
        let Some(e) = self.tree.by_field(&key) else { return };
        let Kind::Field(f) = &e.kind else { return };
        let (lines, font, enter, pass) = (f.lines, f.f, f.enter.clone(), f.pass);
        let w = e.r.w - e.pad[1] - e.pad[3];
        let ed = self.ui.edits.entry(key.clone()).or_default();
        let before = ed.s.len();
        match k {
            Key::Left | Key::Right => ed.arrow(k == Key::Right, m.ctrl, m.shift),
            Key::Home if m.ctrl || lines == 1 => ed.go(0, m.shift),
            Key::End if m.ctrl || lines == 1 => ed.go(ed.s.len(), m.shift),
            Key::Up | Key::Down | Key::Home | Key::End if lines > 1 => {
                let (x, y) = c.caret(&font, &ed.s, w, ed.cur);
                let (x, dy) = match k {
                    Key::Up => (x, -0.5),
                    Key::Down => (x, 1.5),
                    Key::Home => (0., 0.5),
                    _ => (1e5, 0.5),
                };
                let ty = y + dy * font.lh;
                let i = if ty < 0. {
                    0
                } else if ty > c.extent(&font, &ed.s, w).h {
                    ed.s.len()
                } else {
                    c.hit(&font, &ed.s, w, x, ty)
                };
                ed.go(i, m.shift);
            }
            Key::Back => ed.delete(false, m.ctrl),
            Key::Del => ed.delete(true, m.ctrl),
            Key::Enter => {
                if lines > 1 && (enter.is_none() || m.shift || m.ctrl) {
                    self.text("\n");
                } else if let Some(f) = enter {
                    f(self);
                } else {
                    self.blur();
                }
                return;
            }
            Key::Tab => return self.tab_to(m.shift),
            Key::Char(x) if m.ctrl => match x {
                'a' => ed.all(),
                'c' | 'x' if !pass => self.copy(x == 'x'),
                'z' => ed.undo(m.shift),
                'y' => ed.undo(true),
                _ => {}
            },
            _ => {}
        }
        if self.ui.edit(&key).s.len() != before {
            self.edited(&key);
        }
    }
    fn tab_to(&mut self, back: bool) {
        let mut keys = vec![];
        // 有弹窗时只在弹窗里切换。
        let top = self.tree.kids.iter().rev().find(|k| k.name == "sheet").unwrap_or(&self.tree);
        top.walk(&mut |e| {
            if let Kind::Field(f) = &e.kind {
                keys.push(f.key.clone());
            }
        });
        if keys.is_empty() {
            return;
        }
        let at = self.ui.focus.as_ref().and_then(|k| keys.iter().position(|x| x == k));
        let n = keys.len();
        let i = match (at, back) {
            (Some(i), false) => (i + 1) % n,
            (Some(i), true) => (i + n - 1) % n,
            (None, _) => 0,
        };
        let k = keys[i].clone();
        self.focus(&k);
        self.ui.edit(&k).all();
    }
    /// 标题栏空白处：可以拖动窗口。
    pub fn is_grab(&self, x: f32, y: f32) -> bool {
        self.tree.find(x, y).is_some_and(|e| e.grab)
    }
    pub fn at_name(&self, name: &str) -> Option<Rect> {
        let mut r = None;
        self.tree.walk(&mut |e| {
            if e.name == name {
                r = Some(e.r);
            }
        });
        r
    }
}
