package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/AtlanYuey/AY-Anime/internal/bangumi"
	"github.com/AtlanYuey/AY-Anime/internal/config"
	"github.com/AtlanYuey/AY-Anime/internal/picker"
	"github.com/AtlanYuey/AY-Anime/internal/release"
)

// 每一集的状态。
const (
	EpWaiting     = "waiting"     // 还没有合适的资源，或在等主源
	EpDownloading = "downloading" // 已交给 qBittorrent
	EpDone        = "done"
	EpRemoved     = "removed" // 用户在 qBittorrent 里删掉了，不再自动下载
	EpError       = "error"
)

// 字幕的状态。
const (
	SubNone     = ""         // 视频还没好
	SubHard     = "hard"     // 画面自带，不能改样式
	SubEmbedded = "embedded" // 取自视频内封
	SubTelegram = "telegram"
	SubManual   = "manual"
	SubWaiting  = "waiting"
	SubFailed   = "failed"
	SubOff      = "off"
)

// Sub 是一集的字幕情况。
type Sub struct {
	State   string    `json:"state"`
	File    string    `json:"file"` // 完整路径
	From    string    `json:"from"` // 来自哪条轨道或哪个文件
	Detail  string    `json:"detail"`
	Shift   int       `json:"shift"`   // 自动校准的毫秒数
	Manual  int       `json:"manual"`  // 用户手动平移的毫秒数
	Checked bool      `json:"checked"` // 时间轴已与视频内的字幕核对
	Tries   int       `json:"tries"`
	Next    time.Time `json:"next"`
	Skip    []string  `json:"skip"` // 用户否决过的字幕
	Key     string    `json:"key"`  // 用的是哪个来源，见 SubSource.Key
	Redo    bool      `json:"redo"` // 要按新的选择重新配；完成前旧字幕继续用
	Temp    string    `json:"temp"` // 不为空时：指定的来源还没有这一集，现在这份是临时顶上的
}

// Inside 是视频里的一条中文字幕轨。
type Inside struct {
	Name   string `json:"name"`
	Lang   string `json:"lang"`
	Format string `json:"format"`
}

// Ep 是一集。
type Ep struct {
	N         float64      `json:"n"`
	State     string       `json:"state"`
	Note      string       `json:"note"`
	Hash      string       `json:"hash"`
	Title     string       `json:"title"`
	Info      release.Info `json:"info"`
	Published time.Time    `json:"published"`
	Fallback  bool         `json:"fallback"`
	Batch     bool         `json:"batch"`
	BatchSet  bool         `json:"batchSet"` // 合集里要下的文件已勾选
	Adopted   bool         `json:"adopted"`  // 任务原本就在 qBittorrent 里，不改名也不删除
	WaitTill  time.Time    `json:"waitTill"`
	Added     time.Time    `json:"added"`
	Born      time.Time    `json:"born"` // 算哪一天的更新：第一次拿到时那个资源的发布时间；很久以前的旧集按加入的时间算
	DoneAt    time.Time    `json:"doneAt"`
	Video     string       `json:"video"`
	Moved     time.Time    `json:"moved"` // 上次有下载进度的时间
	Progress  float64      `json:"progress"`
	Old       *Old         `json:"old,omitempty"` // 新文件下完后要删除的旧版本
	Sub       Sub          `json:"sub"`
	SubPick   string       `json:"subPick"` // 单独给这一集指定的字幕来源；auto 表示自动，空表示跟随整部番
	Inside    []Inside     `json:"inside"`
	Seen      bool         `json:"seen,omitempty"` // 用户标了“已观看”
}

// Old 是等待被替换的旧版本。
type Old struct {
	Hash    string `json:"hash"`
	Video   string `json:"video"`
	Sub     string `json:"sub"`
	Adopted bool   `json:"adopted"`
	Batch   bool   `json:"batch"`
}

// Source 描述锁定的主源。
type Source struct {
	Key        string `json:"key"`
	Group      string `json:"group"`
	Source     string `json:"source"`
	Sub        string `json:"sub"`
	Resolution int    `json:"resolution"`

	Sites []string `json:"sites"` // 在哪些资源站上见过它，这些站读不到时不判断断更
}

func (s Source) String() string {
	n := s.Group
	if s.Source != "" {
		n = s.Source + " · " + n
	}
	return n + "（" + s.Sub + "）"
}

// Show 是一部在追的番。
type Show struct {
	ID        string          `json:"id"`
	Subject   bangumi.Subject `json:"subject"`
	Name      string          `json:"name"`
	Season    int             `json:"season"`
	Dir       string          `json:"dir"` // 完整路径
	Added     time.Time       `json:"added"`
	Paused    bool            `json:"paused"`
	Finished  bool            `json:"finished"`
	From      float64         `json:"from"` // 从第几集开始下
	Primary   *Source         `json:"primary"`
	Pinned    bool            `json:"pinned"` // 主源由用户指定
	Eps       map[string]*Ep  `json:"eps"`
	Tracks    []*picker.Track `json:"tracks"`
	LastCheck time.Time       `json:"lastCheck"`
	NextCheck time.Time       `json:"nextCheck"`
	Note      string          `json:"note"`
	Learned   []string        `json:"learned"` // 从发布标题里学到的罗马音
	Bad       []string        `json:"bad"`     // 没有人做种的任务
	SubjectAt time.Time       `json:"subjectAt"`

	SubPick  string              `json:"subPick"` // 用户指定的字幕来源，空表示自动
	Subs     []SubSource         `json:"subs"`
	SubsAt   time.Time           `json:"subsAt"`
	SubsNote string              `json:"subsNote"`
	SubAI    map[string]SubGuess `json:"subAI"`
}

// Sorted 按集数排序。
func (s *Show) Sorted() []*Ep {
	var l []*Ep
	for _, e := range s.Eps {
		l = append(l, e)
	}
	sort.Slice(l, func(a, b int) bool { return l[a].N < l[b].N })
	return l
}

// Event 是一条日志。
type Event struct {
	Time  time.Time `json:"time"`
	Level string    `json:"level"` // info、good、warn、error
	Show  string    `json:"show"`
	Text  string    `json:"text"`
}

// State 是持久化的全部状态。
type State struct {
	Shows   map[string]*Show `json:"shows"`
	Events  []Event          `json:"events"`
	News    []News           `json:"news"`
	Rippers []string         `json:"rippers"` // 自动发现过的搬运组，用户删掉以后不再加回来
}

type store struct {
	mu   sync.Mutex
	path string
	st   State
}

func openStore(dir string) (*store, error) {
	s := &store{path: filepath.Join(dir, "state.json"), st: State{Shows: map[string]*Show{}}}
	var firstErr error
	for _, p := range []string{s.path, s.path + ".bak"} {
		b, err := os.ReadFile(p)
		if err == nil {
			var st State
			if err = json.Unmarshal(b, &st); err == nil {
				if st.Shows == nil {
					st.Shows = map[string]*Show{}
				}
				s.st = st
				return s, nil
			}
		}
		if !errors.Is(err, os.ErrNotExist) && firstErr == nil {
			firstErr = err
		}
	}
	if firstErr != nil {
		return nil, fmt.Errorf("追番记录 %s 损坏，备份也无法读取：%w", s.path, firstErr)
	}
	return s, nil
}

func (s *store) view(f func(*State)) { s.mu.Lock(); defer s.mu.Unlock(); f(&s.st) }

func (s *store) update(f func(*State)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(&s.st)
	b, err := json.Marshal(s.st)
	if err != nil {
		return err
	}
	if old, err := os.ReadFile(s.path); err == nil && json.Valid(old) {
		_ = os.WriteFile(s.path+".bak", old, 0o644)
	}
	return config.WriteFile(s.path, b)
}

func clone[T any](v T) T {
	b, _ := json.Marshal(v)
	var out T
	_ = json.Unmarshal(b, &out)
	return out
}
