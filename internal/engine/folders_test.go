package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AtlanYuey/qBittorrent-AI/internal/bangumi"
	"github.com/AtlanYuey/qBittorrent-AI/internal/config"
	"github.com/AtlanYuey/qBittorrent-AI/internal/qbit"
	"github.com/AtlanYuey/qBittorrent-AI/internal/source"
)

func tree(t *testing.T, root string) string {
	t.Helper()
	var l []string
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if r, _ := filepath.Rel(root, p); err == nil && r != "." {
			l = append(l, filepath.ToSlash(r))
		}
		return nil
	})
	slices.Sort(l)
	return strings.Join(l, "\n")
}

// 用户预先建好了 2027-01 下面的文件夹，译名和正式名不全一样。
func TestFolders(t *testing.T) {
	subjects := []map[string]any{
		{"id": 1, "type": 2, "name": "勇者のクズ", "name_cn": "勇者之渣", "date": "2027-01-10", "infobox": []any{map[string]any{"key": "别名", "value": []any{map[string]any{"v": "勇者中的渣滓"}}}}},
		{"id": 2, "type": 2, "name": "綺麗にしてもらえますか。", "name_cn": "能帮我弄干净吗？", "date": "2027-01-05"},
		{"id": 3, "type": 2, "name": "正反対な君と僕 第2期", "name_cn": "", "date": "2027-01-11"},
		{"id": 4, "type": 2, "name": "人外教室の人間嫌い教師", "name_cn": "人外教室的讨厌人类教师", "date": "2026-12-28"},
		{"id": 5, "type": 2, "name": "FX戦士くるみちゃん", "name_cn": "FX战士久留美", "date": "2027-01-02"},
	}
	bgm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v0/search/subjects":
			b, _ := io.ReadAll(r.Body)
			var q struct {
				Keyword string `json:"keyword"`
			}
			_ = json.Unmarshal(b, &q)
			out := []any{}
			for _, s := range subjects {
				if x, _ := json.Marshal(s); strings.Contains(string(x), q.Keyword) || q.Keyword == "你的相反和我" && s["id"] == 3 {
					out = append(out, s)
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": out})
		case strings.HasPrefix(r.URL.Path, "/v0/subjects/"):
			for _, s := range subjects {
				if strings.HasSuffix(r.URL.Path, fmt.Sprint("/", s["id"])) {
					_ = json.NewEncoder(w).Encode(s)
				}
			}
		default:
			_, _ = io.WriteString(w, `{"total":0,"data":[]}`)
		}
	}))
	defer bgm.Close()
	bangumi.SetBase(bgm.URL)
	defer bangumi.SetBase("https://api.bgm.tv")

	asked := 0
	seen := `{"reply":"图里有六部。","track":false,"shows":[{"title":"勇者之渣","origin":"勇者のクズ","date":"2027-01","season":""},{"title":"能帮我弄干净吗","origin":"綺麗にしてもらえますか。","date":"2027-01","season":""},{"title":"相反的你和我 第二季","origin":"正反対な君と僕 第2期","date":"2027-01","season":"2"},{"title":"人外教室的讨厌人类教师","origin":"人外教室の人間嫌い教師","date":"2027-01","season":""},{"title":"还没有公布的新番","origin":"","date":"2027-01","season":""},{"title":"FX战士久留美","origin":"FX戦士くるみちゃん","date":"2027-01","season":""}]}`
	ai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		answer := seen
		if strings.Contains(string(b), "folders") {
			asked++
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
			var req struct{ Messages []struct{ Content any } }
			_ = json.Unmarshal(b, &req)
			_ = json.Unmarshal([]byte(fmt.Sprint(req.Messages[len(req.Messages)-1].Content)), &in)
			var pairs []string
			for _, s := range in.Shows {
				for _, f := range in.Folders {
					if s.Names[0] == "能帮我弄干净吗？" && f.Name == "可以帮我洗干净吗" || s.Names[0] == "人外教室的讨厌人类教师" && f.Name == "讨厌人类的老师" {
						pairs = append(pairs, fmt.Sprintf(`{"show":%d,"folder":%d,"sure":true}`, s.ID, f.ID))
					}
					if f.Name == "完全无关的文件夹" && s.Names[0] == "还没有公布的新番" {
						pairs = append(pairs, fmt.Sprintf(`{"show":%d,"folder":%d,"sure":false}`, s.ID, f.ID)) // 没有把握的不能算
					}
				}
			}
			answer = `{"pairs":[` + strings.Join(pairs, ",") + `]}`
		}
		c, _ := json.Marshal(answer)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", c)
	}))
	defer ai.Close()

	dir, root := t.TempDir(), t.TempDir()
	for _, d := range []string{"勇者中的渣滓", "可以帮我洗干净吗", "讨厌人类的老师", "完全无关的文件夹", "FX 战士久留美"} {
		if err := os.MkdirAll(filepath.Join(root, "2027-01", d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// 这个文件夹里有东西，而 qBittorrent 没连上：不能改名，也不能另建一个。
	_ = os.WriteFile(filepath.Join(root, "2027-01", "讨厌人类的老师", "PV.mp4"), []byte("x"), 0o644)
	cfg, _ := config.Open(dir)
	c := cfg.Get()
	c.Root, c.QB.URL = root, "http://127.0.0.1:1"
	c.AIs = []config.AI{{ID: "1", Kind: "openai", BaseURL: ai.URL, Key: "k", Model: "m", Vision: true}}
	if err := cfg.Set(c); err != nil {
		t.Fatal(err)
	}
	e, err := New(dir, cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	e.now = func() time.Time { return time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC) }
	e.Fetch = func(context.Context, source.Query, []source.Site) ([]source.Item, map[string]error) { return nil, nil }

	list := "清单\n勇者之渣 | 勇者のクズ | 2027-01 | \n能帮我弄干净吗 | 綺麗にしてもらえますか。 | 2027-01 | \n相反的你和我 第二季 | 正反対な君と僕 第2期 | 2027-01 | 2\n人外教室的讨厌人类教师 | 人外教室の人間嫌い教師 | 2027-01 | \n还没有公布的新番 | | 2027-01 | \nFX战士久留美 | FX戦士くるみちゃん | 2027-01 | "
	id, err := e.Chat.Send(list, nil)
	if err != nil {
		t.Fatal(err)
	}
	m := waitChat(t, e.Chat, id)
	want := `2027-01
2027-01/FX 战士久留美
2027-01/勇者之渣
2027-01/完全无关的文件夹
2027-01/相反的你和我 第二季
2027-01/能帮我弄干净吗
2027-01/讨厌人类的老师
2027-01/讨厌人类的老师/PV.mp4
2027-01/还没有公布的新番`
	if got := tree(t, root); got != want {
		for _, f := range m.Found {
			t.Logf("%s %s %d %q %q", f.Title, f.State, f.Pick, f.Dir, f.Folder)
		}
		t.Fatalf("文件夹不对：\n%s\n\n应为\n%s", got, want)
	}
	if asked != 1 || !slices.Contains(m.Notes, "文件夹：原来就有 2 个，改名 2 个，新建 2 个") {
		t.Errorf("问了 AI %d 次，%q", asked, m.Notes)
	}
	if len(e.Shows()) != 0 {
		t.Error("没说要追，只该准备文件夹")
	}
	// 开始追：用准备好的文件夹，不再重复问 AI；没认出来的那部不受影响。
	if err := e.Chat.Add(id, nil); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50 && len(e.Shows()) < 5; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	waitChat(t, e.Chat, id)
	got := map[string]string{}
	for _, sh := range e.Shows() {
		got[sh.ID] = sh.Name + "|" + filepath.Base(sh.Dir)
	}
	for id, w := range map[string]string{"b1": "勇者之渣|勇者之渣", "b2": "能帮我弄干净吗|能帮我弄干净吗", "b3": "相反的你和我 第二季|相反的你和我 第二季", "b4": "人外教室的讨厌人类教师|讨厌人类的老师", "b5": "FX 战士久留美|FX 战士久留美"} {
		if got[id] != w {
			t.Errorf("%s：%q，应为 %q", id, got[id], w)
		}
	}
	if tree(t, root) != want || asked != 1 {
		t.Errorf("开始追之后文件夹变了，或又问了 AI（%d 次）：\n%s", asked, tree(t, root))
	}
	// 用户说不要这一部：删掉刚建的空文件夹。
	if err := e.Chat.Pick(id, 4, 0); err != nil {
		t.Error(err)
	}
	if isDir(filepath.Join(root, "2027-01", "还没有公布的新番")) {
		t.Error("去掉以后，刚建的空文件夹应删掉")
	}
}

// 文件夹里有正在做种的任务：改名后任务继续做种，字幕等其他文件也跟着过去。
func TestRenameWithQB(t *testing.T) {
	if os.Getenv("QB_A") == "" {
		t.Skip("没有设置 QB_A")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	defer cancel()
	cfg, _ := config.Open(t.TempDir())
	c := cfg.Get()
	root := t.TempDir()
	c.Root, c.QB.URL, c.QB.User, c.QB.Pass = root, os.Getenv("QB_A"), "admin", "testpass"
	if err := cfg.Set(c); err != nil {
		t.Fatal(err)
	}
	e, err := New(t.TempDir(), cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	from, to := filepath.Join(root, "2027-01", "旧的译名"), filepath.Join(root, "2027-01", "新的 名字")
	q := e.QB()
	var hashes []string
	for i, sub := range []string{"", "特典"} {
		dir := filepath.Join(from, sub)
		_ = os.MkdirAll(dir, 0o755)
		name := fmt.Sprintf("第%d集.mkv", i+1)
		data := []byte(strings.Repeat(fmt.Sprint(time.Now().UnixNano()), 3000))
		_ = os.WriteFile(filepath.Join(dir, name), data, 0o644)
		body, h := torrent("http://127.0.0.1:1/announce", name, map[string][]byte{name: data}, []string{name})
		if err := q.Add(ctx, "", body, qbit.AddOptions{SavePath: dir, Ratio: -1, SeedMinutes: -1}); err != nil {
			t.Fatal(err)
		}
		hashes = append(hashes, h)
		defer func() { _ = q.Delete(context.Background(), h, true) }()
	}
	_ = os.WriteFile(filepath.Join(from, "第1集.ass"), []byte("x"), 0o644)
	for _, h := range hashes {
		for i := 0; ; i++ {
			if x, _, _ := q.Get(ctx, h); x.Done() {
				break
			} else if i > 100 {
				t.Fatalf("没有校验完：%+v", x)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	if err := e.renameDir(ctx, from, to); err != nil {
		t.Fatal(err)
	}
	want := "2027-01\n2027-01/新的 名字\n2027-01/新的 名字/特典\n2027-01/新的 名字/特典/第2集.mkv\n2027-01/新的 名字/第1集.ass\n2027-01/新的 名字/第1集.mkv"
	if got := tree(t, root); got != want {
		t.Errorf("%s\n应为\n%s", got, want)
	}
	for _, h := range hashes {
		x, ok, err := q.Get(ctx, h)
		if _, in := under(to, x.SavePath); !ok || err != nil || !x.Done() || x.Failed() || !in {
			t.Errorf("改名后任务不正常：%+v %v", x, err)
		}
	}
}

// 只差标点、空格的保留用户的写法；繁体的改成简体的正式名。
func TestFolderScript(t *testing.T) {
	e, _ := newEngine(t, "2026-12-26 20:00")
	root := t.TempDir()
	if err := e.cfg.Update(func(c *config.Config) { c.Root = root }); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"孤獨搖滾", "FX 战士 久留美"} {
		_ = os.MkdirAll(filepath.Join(root, "2027-01", d), 0o755)
	}
	a := &spot{id: 1, name: "孤独摇滚！", names: []string{"孤独摇滚！"}, date: "2027-01-03", sure: true}
	b := &spot{id: 2, name: "FX战士久留美", names: []string{"FX战士久留美"}, date: "2027-01-03", sure: true}
	e.place(context.Background(), []*spot{a, b})
	if got := tree(t, root); got != "2027-01\n2027-01/FX 战士 久留美\n2027-01/孤独摇滚！" {
		t.Error(got, a.err, b.err)
	}
}
