//! 文本框的内容、光标、选区、撤销。
#[derive(Default, Clone)]
pub struct Edit {
    pub s: String,
    pub cur: usize,
    pub anchor: usize,
    /// 单行时的横向滚动，多行时的纵向滚动。
    pub off: f32,
    /// 输入法正在组字的内容，以及其中光标的字节位置。
    pub comp: Option<(String, usize)>,
    undo: Vec<(String, usize)>,
    redo: Vec<(String, usize)>,
    typing: bool,
}

fn class(c: char) -> u8 {
    match c {
        c if c.is_whitespace() => 0,
        c if c.is_ascii_punctuation() || "，。、；：？！“”‘’（）《》【】…—·".contains(c) => 1,
        c if c.is_ascii_alphanumeric() => 2,
        c if ('\u{3040}'..='\u{30ff}').contains(&c) => 3,
        _ => 4,
    }
}

pub struct View {
    pub s: String,
    pub cur: usize,
    pub sel: (usize, usize),
    pub comp: (usize, usize),
}

impl Edit {
    pub fn set(&mut self, s: &str) {
        *self = Edit { s: s.into(), cur: s.len(), anchor: s.len(), ..Default::default() };
    }
    pub fn sel(&self) -> (usize, usize) {
        (self.cur.min(self.anchor), self.cur.max(self.anchor))
    }
    pub fn selected(&self) -> &str {
        let (a, b) = self.sel();
        &self.s[a..b]
    }
    fn mark(&mut self, typing: bool) {
        if !(typing && self.typing) {
            self.undo.push((self.s.clone(), self.cur));
            if self.undo.len() > 200 {
                self.undo.remove(0);
            }
        }
        self.redo.clear();
        self.typing = typing;
    }
    pub fn insert(&mut self, t: &str) {
        let (a, b) = self.sel();
        self.mark(a == b && t.chars().count() == 1 && !t.trim().is_empty());
        self.s.replace_range(a..b, t);
        self.cur = a + t.len();
        self.anchor = self.cur;
    }
    pub fn step(&self, i: usize, fwd: bool, word: bool) -> usize {
        let next = |i: usize| self.s[i..].chars().next().map_or(i, |c| i + c.len_utf8());
        let prev = |i: usize| self.s[..i].chars().next_back().map_or(i, |c| i - c.len_utf8());
        if !word {
            return if fwd { next(i) } else { prev(i) };
        }
        let mut i = i;
        if fwd {
            let k = self.s[i..].chars().next().map(class);
            while i < self.s.len() && self.s[i..].chars().next().map(class) == k {
                i = next(i);
            }
            while self.s[i..].starts_with(' ') {
                i += 1;
            }
        } else {
            while self.s[..i].ends_with(' ') {
                i -= 1;
            }
            let k = self.s[..i].chars().next_back().map(class);
            while i > 0 && self.s[..i].chars().next_back().map(class) == k {
                i = prev(i);
            }
        }
        i
    }
    pub fn delete(&mut self, fwd: bool, word: bool) {
        let (mut a, mut b) = self.sel();
        if a == b {
            if fwd { b = self.step(b, true, word) } else { a = self.step(a, false, word) }
        }
        if a < b {
            self.mark(false);
            self.s.replace_range(a..b, "");
            self.cur = a;
            self.anchor = a;
        }
    }
    pub fn go(&mut self, i: usize, extend: bool) {
        self.cur = i.min(self.s.len());
        if !extend {
            self.anchor = self.cur;
        }
        self.typing = false;
    }
    pub fn arrow(&mut self, fwd: bool, word: bool, extend: bool) {
        let (a, b) = self.sel();
        let to = if a != b && !extend && !word { if fwd { b } else { a } } else { self.step(self.cur, fwd, word) };
        self.go(to, extend);
    }
    pub fn all(&mut self) {
        (self.anchor, self.cur) = (0, self.s.len());
    }
    pub fn word(&mut self, i: usize) {
        let k = self.s[i..].chars().next().or(self.s.chars().next_back()).map(class);
        let (mut a, mut b) = (i, i);
        while a > 0 && self.s[..a].chars().next_back().map(class) == k {
            a = self.step(a, false, false);
        }
        while b < self.s.len() && self.s[b..].chars().next().map(class) == k {
            b = self.step(b, true, false);
        }
        (self.anchor, self.cur) = (a, b);
    }
    pub fn undo(&mut self, redo: bool) {
        let (from, to) = if redo { (&mut self.redo, &mut self.undo) } else { (&mut self.undo, &mut self.redo) };
        if let Some((s, c)) = from.pop() {
            to.push((std::mem::replace(&mut self.s, s), self.cur));
            self.cur = c.min(self.s.len());
            self.anchor = self.cur;
        }
        self.typing = false;
    }
    /// 实际显示的内容：密码显示为圆点，组字内容插在光标处。
    pub fn view(&self, pass: bool) -> View {
        let map = |i: usize| if pass { self.s[..i].chars().count() * 3 } else { i };
        let mut s = if pass { "•".repeat(self.s.chars().count()) } else { self.s.clone() };
        let (a, b) = self.sel();
        let (mut cur, mut comp) = (map(self.cur), (0, 0));
        let sel = if self.comp.is_some() { (cur, cur) } else { (map(a), map(b)) };
        if let Some((t, i)) = &self.comp {
            s.insert_str(cur, t);
            comp = (cur, cur + t.len());
            cur += i;
        }
        View { s, cur, sel, comp }
    }
    pub fn unview(&self, i: usize, pass: bool) -> usize {
        if pass { self.s.char_indices().nth(i / 3).map_or(self.s.len(), |(p, _)| p) } else { i.min(self.s.len()) }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn edits() {
        let mut e = Edit::default();
        for c in "FX战士".chars() {
            e.insert(&c.to_string());
        }
        e.delete(false, false);
        assert_eq!(e.s, "FX战");
        e.undo(false);
        assert_eq!(e.s, "FX战士");
        e.undo(false);
        assert_eq!(e.s, "");
        e.undo(true);
        e.undo(true);
        assert_eq!(e.s, "FX战");
        e.set("我要追 Lycoris Recoil");
        e.word(14);
        assert_eq!(e.selected(), "Lycoris");
        e.insert("x");
        assert_eq!(e.s, "我要追 x Recoil");
        e.go(e.s.len(), false);
        e.delete(false, true);
        assert_eq!(e.s, "我要追 x ");
        e.set("密码1");
        e.cur = 3;
        let v = e.view(true);
        assert_eq!((v.s.as_str(), v.cur), ("•••", 3));
        assert_eq!(e.unview(6, true), 6);
        e.go(3, false);
        e.comp = Some(("ma".into(), 2));
        let v = e.view(false);
        assert_eq!((v.s.as_str(), v.cur, v.comp), ("密ma码1", 5, (3, 5)));
    }
}
