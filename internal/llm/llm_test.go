package llm

import "testing"

func TestPartial(t *testing.T) {
	for in, want := range map[string]string{
		`{"reply": "你好`:                "你好",
		`{"reply":"第一行\n第二`:            "第一行\n第二",
		`{"reply":"引号\"里`:              `引号"里`,
		`{"reply":"半个转义\`:              "半个转义",
		`{"reply":"表情\ud83d`:           "表情",
		`{"reply":"完","actions":[{"a"`: "完",
		`{"rep`:                        "",
	} {
		if got := Partial(in, "reply"); got != want {
			t.Errorf("%s → %q，应为 %q", in, got, want)
		}
	}
}

func TestCatalog(t *testing.T) {
	for _, id := range []string{"anthropic", "openai", "google", "deepseek", "alibaba-cn", "volcengine", "ollama"} {
		p, ok := Find(id)
		if !ok || p.Base == "" || p.Name == "" {
			t.Error(id, p)
		}
	}
	for _, s := range keyShapes {
		for _, id := range s.ids {
			if _, ok := Find(id); !ok {
				t.Error("密钥规则指向了不存在的服务商：", id)
			}
		}
	}
	p, _ := Find("anthropic")
	l := p.models()
	rank(l)
	if l[0].ID != "claude-opus-5-6" || !l[0].Best || !l[0].Vision {
		t.Error(l[0])
	}
	if p, ok := ByBase("openai", "https://api.deepseek.com/v1"); !ok || p.ID != "deepseek" {
		t.Error("旧设置没有认出 DeepSeek")
	}
}
