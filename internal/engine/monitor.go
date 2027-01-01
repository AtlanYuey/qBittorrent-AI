package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/AtlanYuey/AY-Anime/internal/qbit"
	"github.com/AtlanYuey/AY-Anime/internal/release"
)

var videoExt = map[string]bool{".mkv": true, ".mp4": true, ".ts": true, ".avi": true, ".m2ts": true, ".webm": true, ".flv": true, ".mov": true}

// Monitor 查看下载进度，完成后改名并交给字幕处理。
func (e *Engine) Monitor(ctx context.Context) {
	q := e.QB()
	list, err := q.List(ctx, tag)
	if ctx.Err() != nil {
		return
	}
	e.noteQB(ctx, q, err)
	if err != nil {
		return
	}
	e.mu.Lock()
	e.live = list
	e.mu.Unlock()
	e.changed()

	type job struct {
		id string
		n  float64
	}
	var jobs []job
	e.db.view(func(s *State) {
		for id, sh := range s.Shows {
			for _, x := range sh.Sorted() {
				if x.State == EpDownloading {
					jobs = append(jobs, job{id, x.N})
				}
			}
		}
	})
	for _, j := range jobs {
		if ctx.Err() != nil {
			return
		}
		func() {
			defer e.lock(j.id)()
			e.track(ctx, q, j.id, j.n, list)
		}()
	}
}

func (e *Engine) noteQB(ctx context.Context, q *qbit.Client, err error) {
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	e.mu.Lock()
	was, ver := e.qbErr, e.qbVer
	e.qbErr = msg
	tryStart := msg != "" && e.StartQB != nil && time.Now().After(e.startQBAt) && strings.HasPrefix(msg, "连不上")
	if tryStart {
		e.startQBAt = time.Now().Add(10 * time.Minute)
	}
	e.mu.Unlock()
	if tryStart && e.StartQB() {
		e.Log("info", "", "qBittorrent 没有运行，已自动启动")
		return
	}
	if msg != "" && was == "" {
		e.Log("error", "", "%s", msg)
	}
	if msg == "" && (was != "" || ver == "") {
		v, err := q.Version(ctx)
		if err == nil {
			e.mu.Lock()
			e.qbVer = v
			e.mu.Unlock()
			e.Log("info", "", "已连接 qBittorrent %s", v)
		}
	}
}

func (e *Engine) track(ctx context.Context, q *qbit.Client, id string, n float64, list map[string]qbit.Torrent) {
	sh := e.show(id)
	if sh == nil {
		return
	}
	x := sh.Eps[EpKey(n)]
	if x == nil || x.State != EpDownloading {
		return
	}
	now := e.now()
	t, ok := list[x.Hash]
	if !ok {
		// 刚添加的任务可能还没出现在列表里；再单独确认一次。
		if now.Sub(x.Added) < 2*time.Minute {
			return
		}
		if t, ok, _ = q.Get(ctx, x.Hash); !ok {
			if _, err := q.Version(ctx); err != nil {
				return
			}
			e.editEp(id, n, func(x *Ep) { x.State, x.Note = EpRemoved, "任务已在 qBittorrent 里被删除" })
			e.Log("warn", sh.Name, "第 %s 集的任务在 qBittorrent 里被删除，不再自动下载", EpLabel(n))
			return
		}
	}
	if x.Batch {
		if !e.setupBatch(ctx, q, sh, x) {
			return
		}
	}
	if t.Failed() {
		if x.Note == "" {
			note := "qBittorrent 报告文件出错，请检查磁盘空间和文件夹权限"
			e.editEp(id, n, func(x *Ep) { x.Note = note })
			e.Log("error", sh.Name, "第 %s 集：%s", EpLabel(n), note)
			e.notify(sh.Name, "第 "+EpLabel(n)+" 集下载出错："+note)
		}
		return
	}
	if t.Progress > x.Progress+0.0005 || (t.Progress < x.Progress && t.Progress > 0) {
		// 进度只在明显变化时写盘。
		if t.Progress-x.Progress > 0.05 || x.Progress == 0 || now.Sub(x.Moved) > 10*time.Minute {
			e.editEp(id, n, func(x *Ep) { x.Progress, x.Moved = t.Progress, now })
		}
	}
	// 排队、暂停、校验中的任务没有进度是正常的，不算没人做种。
	if s := t.State; (s != "stalledDL" && s != "downloading" && s != "metaDL" && s != "forcedDL" && s != "forcedMetaDL") && now.Sub(x.Moved) > 10*time.Minute {
		e.editEp(id, n, func(x *Ep) { x.Moved = now })
	}
	files, err := q.Files(ctx, x.Hash)
	if err != nil || len(files) == 0 {
		return
	}
	f := pick(files, x, n, sh)
	if f == nil {
		if t.Done() {
			e.editEp(id, n, func(x *Ep) { x.State, x.Note = EpError, "下载的内容里没有找到这一集的视频" })
			e.Log("error", sh.Name, "第 %s 集：下载的内容里没有找到视频文件", EpLabel(n))
		}
		return
	}
	if f.Progress < 1 || (!x.Batch && !t.Done()) || t.State == "moving" || t.State == "checkingUP" || t.State == "checkingDL" {
		return
	}
	e.finalize(ctx, q, sh, x, t, *f)
}

// pick 找出某一集对应的视频文件。
func pick(files []qbit.File, x *Ep, n float64, sh *Show) *qbit.File {
	var vids []qbit.File
	for _, f := range files {
		if videoExt[strings.ToLower(filepath.Ext(f.Name))] {
			vids = append(vids, f)
		}
	}
	sort.SliceStable(vids, func(a, b int) bool { return vids[a].Size > vids[b].Size })
	if len(vids) == 0 {
		return nil
	}
	if !x.Batch {
		return &vids[0]
	}
	sortN := n
	for _, p := range sh.Subject.Episodes {
		if p.Ep == n {
			sortN = p.Sort
		}
	}
	for _, want := range []float64{n, sortN} {
		for i, f := range vids {
			base := filepath.Base(filepath.FromSlash(f.Name))
			// 已经改过名的，或者文件名里的集数对得上。
			if release.EpisodeFromFile(base) == want {
				if s := release.SeasonOf(base); s > 0 && s != max(sh.Season, 1) {
					continue
				}
				return &vids[i]
			}
		}
	}
	return nil
}

// setupBatch 在合集拿到文件列表后，只勾选需要的集，再开始下载。返回 true 表示已就绪。
func (e *Engine) setupBatch(ctx context.Context, q *qbit.Client, sh *Show, x *Ep) bool {
	files, err := q.Files(ctx, x.Hash)
	if err != nil || len(files) == 0 {
		return false
	}
	if x.Adopted {
		return true
	}
	if x.BatchSet {
		return true
	}
	// 同一个合集可能同时服务几集。
	need := map[int]bool{}
	for _, y := range sh.Eps {
		if y.Hash == x.Hash {
			if f := pick(files, y, y.N, sh); f != nil {
				need[f.Index] = true
			}
		}
	}
	if len(need) == 0 {
		e.editEp(sh.ID, x.N, func(x *Ep) { x.State, x.Note = EpError, "合集里没有这一集" })
		_ = q.Delete(ctx, x.Hash, true)
		e.edit(sh.ID, func(s *Show) {
			s.Bad = append(s.Bad, x.Hash)
			for _, y := range s.Eps {
				if y.Hash == x.Hash {
					*y = Ep{N: y.N, State: EpWaiting, Born: y.Born, Seen: y.Seen}
				}
			}
			s.NextCheck = time.Time{}
		})
		return false
	}
	var off, on []int
	for _, f := range files {
		if need[f.Index] {
			if f.Priority == 0 {
				on = append(on, f.Index)
			}
		} else if f.Priority != 0 {
			off = append(off, f.Index)
		}
	}
	if q.SetFilePriority(ctx, x.Hash, off, 0) != nil || q.SetFilePriority(ctx, x.Hash, on, 1) != nil {
		return false
	}
	if err := q.Start(ctx, x.Hash); err != nil {
		return false
	}
	e.edit(sh.ID, func(s *Show) {
		for _, y := range s.Eps {
			if y.Hash == x.Hash {
				y.BatchSet = true
			}
		}
	})
	return true
}

// finalize 处理下载完的一集：替换旧版本、改名、登记，然后找字幕。
func (e *Engine) finalize(ctx context.Context, q *qbit.Client, sh *Show, x *Ep, t qbit.Torrent, f qbit.File) {
	c := e.cfg.Get()
	fail := func(note string) {
		if x.Note != note {
			e.editEp(sh.ID, x.N, func(x *Ep) { x.Note = note })
			e.Log("warn", sh.Name, "第 %s 集：%s", EpLabel(x.N), note)
		}
	}
	save := filepath.FromSlash(t.SavePath)
	cur := filepath.Join(save, filepath.FromSlash(f.Name))
	want := cur
	if !x.Adopted {
		name := FileBase(c.FileTemplate, sh.Name, sh.Season, x.N) + strings.ToLower(filepath.Ext(f.Name))
		want = filepath.Join(save, name)
		if o := x.Old; o != nil && o.Hash != x.Hash {
			// 先删旧版本，给新文件让出名字。
			if !o.Adopted && !o.Batch {
				if err := q.Delete(ctx, o.Hash, true); err != nil {
					return
				}
				for i := 0; i < 20 && exists(o.Video); i++ {
					time.Sleep(150 * time.Millisecond)
				}
				if exists(o.Video) && o.Video != cur {
					if err := os.Remove(o.Video); err != nil {
						fail("旧文件正在使用，关闭播放器后会自动替换")
						return
					}
				}
			}
			if o.Sub != "" {
				_ = os.Remove(o.Sub)
			}
			e.editEp(sh.ID, x.N, func(x *Ep) { x.Old = nil })
		}
		if f.Name != name {
			if exists(want) {
				fail(fmt.Sprintf("%s 已存在，没有覆盖；保留原文件名", name))
				want = cur
			} else if err := q.RenameFile(ctx, x.Hash, f.Name, name); err != nil {
				fail("改名失败，会自动重试：" + err.Error())
				return
			} else {
				for i := 0; i < 40 && !exists(want); i++ {
					time.Sleep(150 * time.Millisecond)
				}
			}
		}
	}
	if !exists(want) {
		fail("qBittorrent 显示已完成，但程序找不到文件 " + want + "，请确认两者在同一台电脑上")
		return
	}
	now := e.now()
	e.editEp(sh.ID, x.N, func(x *Ep) {
		x.State, x.Video, x.DoneAt, x.Progress, x.Old = EpDone, want, now, 1, nil
		if !strings.Contains(x.Note, "已存在") {
			x.Note = ""
		}
		x.Sub = Sub{Skip: x.Sub.Skip}
	})
	e.Log("good", sh.Name, "第 %s 集下载完成", EpLabel(x.N))
	e.subtitle(ctx, sh.ID, x.N, true)
}

func exists(p string) bool {
	if p == "" {
		return false
	}
	_, err := os.Stat(p)
	return err == nil
}
