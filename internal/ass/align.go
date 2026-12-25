package ass

import (
	"math"
	"sort"
	"strings"
	"time"
)

// Starts 返回每句对白的开始时间，用来对时间轴。
func (f *File) Starts() []time.Duration {
	seen := map[time.Duration]bool{}
	var out []time.Duration
	for _, e := range f.Events {
		if e.Comment || isSign(e) || e.End <= e.Start || seen[e.Start] {
			continue
		}
		seen[e.Start] = true
		out = append(out, e.Start)
	}
	sort.Slice(out, func(a, b int) bool { return out[a] < out[b] })
	return out
}

// Offset 比较两份字幕的开口时间，算出 sub 要平移多少才能对上 ref。
// match 是对上的比例；小于 0.35 时结果不可信。
func Offset(ref, sub []time.Duration, limit time.Duration) (d time.Duration, match float64) {
	if len(ref) < 20 || len(sub) < 20 {
		return 0, 0
	}
	const bin = 100 * time.Millisecond
	hist := map[int]int{}
	for _, s := range sub {
		i := sort.Search(len(ref), func(i int) bool { return ref[i] >= s-limit })
		for ; i < len(ref) && ref[i] <= s+limit; i++ {
			hist[int(math.Round(float64(ref[i]-s)/float64(bin)))]++
		}
	}
	best, bestN := 0, -1
	for k := range hist {
		n := hist[k-2] + hist[k-1] + 2*hist[k] + hist[k+1] + hist[k+2]
		if n > bestN || (n == bestN && abs(k) < abs(best)) {
			best, bestN = k, n
		}
	}
	center := time.Duration(best) * bin
	var diffs []time.Duration
	for _, s := range sub {
		i := sort.Search(len(ref), func(i int) bool { return ref[i] >= s+center })
		var near time.Duration = 1 << 62
		for _, j := range []int{i - 1, i} {
			if j >= 0 && j < len(ref) {
				if x := ref[j] - s; (x - center).Abs() < (near - center).Abs() {
					near = x
				}
			}
		}
		if (near - center).Abs() <= 350*time.Millisecond {
			diffs = append(diffs, near)
		}
	}
	if len(diffs) == 0 {
		return 0, 0
	}
	sort.Slice(diffs, func(a, b int) bool { return diffs[a] < diffs[b] })
	return diffs[len(diffs)/2].Round(10 * time.Millisecond), float64(len(diffs)) / float64(min(len(sub), len(ref)))
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// Line 是一句对白，用于预览和对比。
type Line struct {
	At   time.Duration
	Text string
}

// Lines 按时间列出全部对白，不含招牌和特效。
func (f *File) Lines() []Line {
	var out []Line
	for _, e := range f.Events {
		if e.Comment || drawing(e.Text) || isSign(e) {
			continue
		}
		t := strings.TrimSpace(plain(e.Text))
		if t == "" || len(out) > 0 && out[len(out)-1].Text == t && e.Start-out[len(out)-1].At < 2*time.Second {
			continue
		}
		out = append(out, Line{e.Start, t})
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].At < out[b].At })
	return out
}
