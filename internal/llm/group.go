package llm

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/AtlanYuey/qBittorrent-AI/internal/netx"
)

// Group 是按先后排好的几个 AI：前一个没反应或出错，就换下一个。
type Group struct {
	List   []Client
	Health *Health
	Wait   time.Duration                    // 多久一点反应都没有就换，看图时翻倍；0 表示 45 秒
	Switch func(from, to Client, err error) // 换下一个之前调用，可以为空
}

// Enabled 表示至少接入了一个。
func (g Group) Enabled() bool { return len(g.List) > 0 }

// See 只留下能看图的。
func (g Group) See() Group {
	var l []Client
	for _, c := range g.List {
		if c.Vision {
			l = append(l, c)
		}
	}
	g.List = l
	return g
}

// Talk 同 Client.Talk。换了 AI 时 onText 会从头开始。
func (g Group) Talk(ctx context.Context, system string, turns []Turn, schema map[string]any, onText func(string)) (string, error) {
	wait := cmp.Or(g.Wait, 45*time.Second)
	for _, t := range turns {
		if len(t.Images) > 0 {
			wait *= 2
			break
		}
	}
	var out string
	err := g.run(ctx, wait, 4*time.Minute, func(ctx context.Context, c Client) (err error) {
		out, err = c.Talk(ctx, system, turns, schema, onText)
		return err
	})
	return out, err
}

// JSON 同 Client.JSON。回答解析不了时也会换下一个。
func (g Group) JSON(ctx context.Context, system, user string, schema map[string]any, out any) error {
	return g.run(ctx, cmp.Or(g.Wait, 45*time.Second), 2*time.Minute, func(ctx context.Context, c Client) error {
		return c.JSON(ctx, system, user, schema, out)
	})
}

func (g Group) run(ctx context.Context, wait, most time.Duration, f func(context.Context, Client) error) error {
	l := g.Health.order(g.List)
	if len(l) == 0 {
		return errors.New("还没有接入 AI")
	}
	var why []string
	for i, c := range l {
		last := i == len(l)-1
		err := attempt(ctx, c, wait, most, last, f)
		if err == nil {
			g.Health.good(c)
			return nil
		}
		if ctx.Err() != nil { // 用户点了停止，或者总时间到了
			return err
		}
		g.Health.fail(c, err)
		if len(l) == 1 {
			return fmt.Errorf("%s：%w", cmp.Or(c.Name, "AI"), err)
		}
		why = append(why, c.Name+" "+err.Error())
		if !last && g.Switch != nil {
			g.Switch(c, l[i+1], err)
		}
	}
	return fmt.Errorf("%d 个 AI 都没成功。%s", len(l), strings.Join(why, "；"))
}

var errSilent, errSlow = errors.New("没有反应"), errors.New("太慢")

// attempt 用一个 AI 试一次。wait 是多久收不到任何数据就算没反应，most 是最多给多久；后面没有别的可换时放宽。
func attempt(ctx context.Context, c Client, wait, most time.Duration, last bool, f func(context.Context, Client) error) error {
	if last {
		wait, most = max(wait, 3*time.Minute), 2*most
	}
	c.quick = !last
	ctx, quit := context.WithCancelCause(ctx)
	defer quit(nil)
	ctx, stop := context.WithTimeoutCause(ctx, most, errSlow)
	defer stop()
	p := &pulse{wait: wait, t: time.AfterFunc(wait, func() { quit(errSilent) })}
	defer p.t.Stop()
	err := f(context.WithValue(ctx, pulseKey{}, p), c)
	if err != nil {
		switch context.Cause(ctx) {
		case errSilent:
			return &Error{Kind: Down, Msg: fmt.Sprintf("%.0f 秒没有反应", wait.Seconds())}
		case errSlow:
			return &Error{Kind: Down, Msg: fmt.Sprintf("%.0f 分钟还没答完", most.Minutes())}
		}
	}
	return err
}

// pulse 在每次收到数据时重新计时。
type pulse struct {
	wait time.Duration
	t    *time.Timer
}

type pulseKey struct{}

type listener struct{ http.RoundTripper }

func (l listener) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := l.RoundTripper.RoundTrip(r)
	if p, ok := r.Context().Value(pulseKey{}).(*pulse); ok && err == nil {
		p.t.Reset(p.wait)
		resp.Body = &heard{resp.Body, p}
	}
	return resp, err
}

type heard struct {
	io.ReadCloser
	p *pulse
}

func (h *heard) Read(b []byte) (int, error) {
	n, err := h.ReadCloser.Read(b)
	if n > 0 {
		h.p.t.Reset(h.p.wait)
	}
	return n, err
}

var slow = &http.Client{Transport: listener{netx.Slow.Transport}}

// 出错的几种情况。
const (
	Once = iota // 只是这一次不行，例如拒绝回答，下次照常先用它
	Down        // 服务没反应、出错或太忙，先歇一会儿
	Fix         // 密钥、余额、模型有问题，要用户处理
)

// Error 是带原因的错误。
type Error struct {
	Kind int
	Msg  string
	Wait time.Duration // 服务要求等多久，0 表示没说
}

func (e *Error) Error() string { return e.Msg }

// Health 记住每个 AI 的近况：刚出过错的先排到后面，过一会儿再回头用它。
type Health struct {
	Changed func()                 // 近况有变化
	Broken  func(name, why string) // 出了要用户处理的问题，同一个问题只报一次

	mu  sync.Mutex
	m   map[string]Status
	now func() time.Time // 测试时替换
}

// Status 是一个 AI 的近况。
type Status struct {
	OK    time.Time // 上次正常回答的时间
	Err   string    // 不为空表示现在有问题
	Kind  int
	Until time.Time // 到这时再试
	fails int
}

func (h *Health) time() time.Time {
	if h.now != nil {
		return h.now()
	}
	return time.Now()
}

// Get 返回一个 AI 的近况。
func (h *Health) Get(id string) Status {
	if h == nil {
		return Status{}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.m[id]
}

// Resting 表示它刚出过错，现在先用后面的。
func (h *Health) Resting(id string) bool {
	return h != nil && h.Get(id).Until.After(h.time())
}

// Set 直接记下一次测试的结果，之前的不算。
func (h *Health) Set(c Client, err error) {
	h.mu.Lock()
	delete(h.m, c.ID)
	h.mu.Unlock()
	if err == nil {
		h.good(c)
	} else {
		h.fail(c, err)
	}
}

// Clear 忘掉一个 AI 之前的近况。
func (h *Health) Clear(id string) {
	h.mu.Lock()
	delete(h.m, id)
	h.mu.Unlock()
	if h.Changed != nil {
		h.Changed()
	}
}

// order 把正在歇着的排到最后：前面的都不行时，还是会试它们。
func (h *Health) order(l []Client) []Client {
	var ok, rest []Client
	for _, c := range l {
		if h.Resting(c.ID) {
			rest = append(rest, c)
		} else {
			ok = append(ok, c)
		}
	}
	return append(ok, rest...)
}

func (h *Health) put(id string, s Status) {
	h.mu.Lock()
	if h.m == nil {
		h.m = map[string]Status{}
	}
	h.m[id] = s
	h.mu.Unlock()
	if h.Changed != nil {
		h.Changed()
	}
}

func (h *Health) good(c Client) {
	if h != nil {
		h.put(c.ID, Status{OK: h.time()})
	}
}

func (h *Health) fail(c Client, err error) {
	var e *Error
	if h == nil || !errors.As(err, &e) || e.Kind == Once {
		return
	}
	s, now := h.Get(c.ID), h.time()
	news := s.Err != e.Msg
	if !s.Until.After(now) { // 几件事同时失败只算一次
		s.fails++
	}
	wait := []time.Duration{3 * time.Minute, 10 * time.Minute, 30 * time.Minute}[min(s.fails, 3)-1]
	if e.Kind == Fix {
		wait = 30 * time.Minute
	}
	if e.Wait > 0 {
		wait = min(max(e.Wait, 10*time.Second), time.Hour)
	}
	s.Err, s.Kind, s.Until = e.Msg, e.Kind, now.Add(wait)
	h.put(c.ID, s)
	if news && e.Kind == Fix && h.Broken != nil {
		h.Broken(c.Name, e.Msg)
	}
}
