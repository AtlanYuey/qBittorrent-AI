//! 读 JSON 的简写：取不到就给空值，不会出错。
use serde_json::Value;

pub trait J {
    fn s(&self, k: &str) -> &str;
    fn f(&self, k: &str) -> f64;
    fn i(&self, k: &str) -> i64;
    fn b(&self, k: &str) -> bool;
    fn l(&self, k: &str) -> &[Value];
    fn at(&self, path: &str) -> &Value;
}

impl J for Value {
    fn s(&self, k: &str) -> &str {
        self.at(k).as_str().unwrap_or("")
    }
    fn f(&self, k: &str) -> f64 {
        self.at(k).as_f64().unwrap_or(0.)
    }
    fn i(&self, k: &str) -> i64 {
        self.at(k).as_f64().unwrap_or(0.) as i64
    }
    fn b(&self, k: &str) -> bool {
        self.at(k).as_bool().unwrap_or(false)
    }
    fn l(&self, k: &str) -> &[Value] {
        self.at(k).as_array().map_or(&[], |v| v)
    }
    fn at(&self, path: &str) -> &Value {
        path.split('.').fold(self, |v, k| v.get(k).unwrap_or(&Value::Null))
    }
}

/// 按路径写入，例如 "subtitle.look.size"。
pub fn put(v: &mut Value, path: &str, x: Value) {
    let mut at = v;
    for k in path.split('.') {
        if !at.is_object() {
            *at = Value::Object(Default::default());
        }
        at = at.as_object_mut().unwrap().entry(k).or_insert(Value::Null);
    }
    *at = x;
}
