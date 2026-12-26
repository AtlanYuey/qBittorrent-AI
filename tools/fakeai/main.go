// 假的 AI 服务，只在自动测试和截图检查时使用：按请求内容返回固定的回答。
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"
)

type obj = map[string]any

func answer(body string) any {
	var r struct {
		Messages []struct {
			Role    string
			Content any
		}
	}
	_ = json.Unmarshal([]byte(body), &r)
	sys, last := "", ""
	for _, m := range r.Messages {
		s, ok := m.Content.(string)
		if !ok {
			b, _ := json.Marshal(m.Content)
			s = string(b)
		}
		if m.Role == "system" {
			sys += s
		} else {
			last = s
		}
	}
	show := func(t, o, d, s string) obj { return obj{"title": t, "origin": o, "date": d, "season": s} }
	act := func(a, t, src string) obj {
		return obj{"action": a, "title": t, "origin": "", "date": "", "season": "", "source": src}
	}
	switch {
	case strings.Contains(sys, "连接测试"):
		return obj{"ok": true}
	case strings.Contains(sys, "看图认番"):
		return obj{"reply": "这是一张秋季新番表，能看清 6 部，都是电视动画。", "track": false, "shows": []obj{
			show("FX战士久留美", "FX戦士くるみちゃん", "2026-10", "1"), show("葬送的芙莉莲", "葬送のフリーレン", "2023-09", ""),
			show("孤独摇滚！", "ぼっち・ざ・ろっく！", "2022-10", "1"), show("莉可丽丝", "リコリス・リコイル", "2022-07", "1"),
			show("迷宫饭", "ダンジョン飯", "2024-01", "1"), show("摇曳露营△", "ゆるキャン△", "2018-01", "1")}}
	case strings.Contains(sys, "folders 是用户自己建的文件夹名"):
		var in struct {
			Shows []struct {
				ID    int
				Names []string
			}
			Folders []struct {
				ID   int
				Name string
			}
		}
		_ = json.Unmarshal([]byte(last), &in)
		l := []obj{}
		for _, f := range in.Folders {
			for _, x := range in.Shows {
				if want := map[string]string{"地下城吃货": "迷宫饭", "露营少女": "摇曳露营"}[f.Name]; want != "" && strings.Contains(strings.Join(x.Names, " "), want) {
					l = append(l, obj{"show": x.ID, "folder": f.ID, "sure": true})
				}
			}
		}
		return obj{"pairs": l}
	case strings.Contains(sys, "字幕频道里的文件名"):
		var l []obj
		for i, s := range strings.Split(strings.TrimSpace(last), "\n") {
			ep := 1
			if m := regexp.MustCompile(`- (\d+)`).FindStringSubmatch(s); m != nil {
				_, _ = fmt.Sscan(m[1], &ep)
			}
			l = append(l, obj{"i": i + 1, "same": strings.Contains(s, "Kurumi"), "episode": ep, "platform": "桜都字幕组", "lang": "chs"})
		}
		return obj{"files": l}
	case strings.Contains(sys, "比较同一集动画"):
		return obj{"notes": []string{"语气自然，“爆仓”“杠杆”等术语用得准，前后一致。", "意思基本正确，但有几句偏书面，个别句子断行太长。"}, "best": 1, "text": "建议用第一份：术语更准确，读起来也更顺。第二份可以当备用。"}
	case strings.Contains(last, "不追") || strings.Contains(last, "删"):
		return obj{"reply": "要停止追这部番吗？点一下确认就好。", "actions": []obj{act("remove", "葬送的芙莉莲", "")}}
	case strings.Contains(last, "字幕"):
		return obj{"reply": "好的，我把字幕来源换一下。", "actions": []obj{act("sub", "FX 战士久留美", "Netflix")}}
	case strings.Contains(last, "推荐"):
		return obj{"reply": "想看轻松一点的话，可以试试这几部：\n- 摇曳露营△：慢节奏的户外日常\n- 孤独摇滚！：社恐少女组乐队，笑点很密\n\n看中哪部，点“开始追”就行。", "actions": []obj{
			{"action": "find", "title": "摇曳露营△", "origin": "ゆるキャン△", "date": "2018-01", "season": "1", "source": ""},
			{"action": "find", "title": "孤独摇滚！", "origin": "ぼっち・ざ・ろっく！", "date": "2022-10", "season": "1", "source": ""}}}
	}
	return obj{"reply": "《FX 战士久留美》目前播到第 12 集，已经全部下好，字幕也配齐了。", "actions": []obj{}}
}

// Handler 返回一个 OpenAI 兼容接口。
func handler(delay time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-key-0123456789" {
			http.Error(w, `{"error":{"message":"invalid api key"}}`, 401)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/models") {
			var l []obj
			for _, s := range []string{"demo-vl-max", "demo-chat-pro", "demo-chat-mini", "demo-reasoner", "demo-vl-lite", "demo-coder", "demo-long", "demo-flash", "demo-turbo", "demo-vl-silent", "demo-busy", "text-embedding-1"} {
				l = append(l, obj{"id": s})
			}
			_ = json.NewEncoder(w).Encode(obj{"data": l})
			return
		}
		b, _ := io.ReadAll(r.Body)
		if s := string(b); !strings.Contains(s, "连接测试") { // 这两个能接入，真用时就出毛病，用来看会不会换下一个
			if strings.Contains(s, `"model":"demo-vl-silent"`) {
				<-r.Context().Done()
				return
			} else if strings.Contains(s, `"model":"demo-busy"`) {
				http.Error(w, `{"error":{"message":"quota exceeded"}}`, 429)
				return
			}
		}
		out, _ := json.Marshal(answer(string(b)))
		if !strings.Contains(string(b), `"stream":true`) {
			_ = json.NewEncoder(w).Encode(obj{"choices": []obj{{"message": obj{"content": string(out)}, "finish_reason": "stop"}}})
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for l := []rune(string(out)); len(l) > 0; {
			n := min(len(l), 6)
			c, _ := json.Marshal(string(l[:n]))
			l = l[n:]
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", c)
			w.(http.Flusher).Flush()
			time.Sleep(delay)
		}
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	})
}

func main() {
	addr := flag.String("addr", "127.0.0.1:18999", "监听地址")
	delay := flag.Duration("delay", 15*time.Millisecond, "每段文字之间的间隔")
	flag.Parse()
	log.Fatal(http.ListenAndServe(*addr, handler(*delay)))
}
