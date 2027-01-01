// 汇总安装包里用到的第三方组件的许可，写到标准输出。由 build.sh 调用。
// 找不到许可，或者是 GPL 一类会牵连整个程序的许可，就报错停下。
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

const mit = `Permission is hereby granted, free of charge, to any person obtaining a copy of this software and associated documentation files (the "Software"), to deal in the Software without restriction, including without limitation the rights to use, copy, modify, merge, publish, distribute, sublicense, and/or sell copies of the Software, and to permit persons to whom the Software is furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY, FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM, OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE SOFTWARE.`

var (
	file     = regexp.MustCompile(`(?i)^(licen[cs]e|copying|notice)`)
	copyleft = regexp.MustCompile(`(?i)GNU\s+(LESSER\s+|AFFERO\s+|LIBRARY\s+)?GENERAL\s+PUBLIC\s+LICENSE\s+Version`)
	texts    []string                // 许可原文，按出现顺序
	users    = map[string][]string{} // 原文 → 用它的组件
)

func add(name, text string) {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	if copyleft.MatchString(text) {
		log.Fatalf("%s 是 GPL 一类的许可，不能带进安装包", name)
	}
	if users[text] == nil {
		texts = append(texts, text)
	}
	users[text] = append(users[text], name)
}

// dir 收下一个文件夹里的许可；既有 MIT 又有别的时只用 MIT。
func dir(name, path string) {
	es, err := os.ReadDir(path)
	check(err)
	var l []string
	for _, e := range es {
		if !e.IsDir() && file.MatchString(e.Name()) {
			l = append(l, e.Name())
		}
	}
	if i := slices.IndexFunc(l, func(s string) bool { return strings.HasSuffix(strings.ToLower(s), "-mit") }); i >= 0 {
		l = l[i : i+1]
	}
	if len(l) == 0 {
		log.Fatalf("%s 没有许可文件", name)
	}
	for _, f := range l {
		b, err := os.ReadFile(filepath.Join(path, f))
		check(err)
		add(name, string(b))
	}
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func run(at string, name string, arg ...string) []byte {
	c := exec.Command(name, arg...)
	c.Dir, c.Stderr = at, os.Stderr
	c.Env = append(os.Environ(), "GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0")
	b, err := c.Output()
	check(err)
	return b
}

func golang() {
	b, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(run(".", "go", "env", "GOROOT"))), "LICENSE"))
	check(err)
	add("Go "+strings.TrimPrefix(runtime.Version(), "go"), string(b))
	seen := map[string]bool{}
	for l := range strings.Lines(string(run(".", "go", "list", "-deps", "-f", "{{with .Module}}{{if not .Main}}{{.Path}}\t{{.Version}}\t{{.Dir}}{{end}}{{end}}", "./cmd/ay-core"))) {
		if f := strings.Split(strings.TrimSpace(l), "\t"); len(f) == 3 && !seen[f[0]] {
			seen[f[0]] = true
			dir(f[0]+" "+f[1], f[2])
		}
	}
}

func rust() {
	add("Rust 标准库", "MIT License\n\nCopyright (c) The Rust Project Contributors\n\n"+mit)
	var m struct {
		Packages []struct{ ID, Name, Version, Manifest_path string }
		Resolve  struct {
			Root  string
			Nodes []struct {
				ID   string
				Deps []struct {
					Pkg       string
					Dep_kinds []struct{ Kind *string }
				}
			}
		}
	}
	check(json.Unmarshal(run("ui", "cargo", "metadata", "--locked", "--format-version", "1", "--filter-platform", "x86_64-pc-windows-gnu"), &m))
	// 只算编进程序的，编译时才用的不算。
	used := map[string]bool{m.Resolve.Root: true}
	for again := true; again; {
		again = false
		for _, n := range m.Resolve.Nodes {
			for _, d := range n.Deps {
				for _, k := range d.Dep_kinds {
					if used[n.ID] && k.Kind == nil && !used[d.Pkg] {
						used[d.Pkg], again = true, true
					}
				}
			}
		}
	}
	for _, p := range m.Packages {
		if used[p.ID] && p.ID != m.Resolve.Root {
			dir(p.Name+" "+p.Version, filepath.Dir(p.Manifest_path))
		}
	}
}

func main() {
	log.SetFlags(0)
	golang()
	rust()
	dir("OpenCC 词典", "internal/zh/dict")
	add("models.dev 的服务商目录", "MIT License\n\nCopyright (c) 2025 models.dev\n\n"+mit)
	var b bytes.Buffer
	b.WriteString("AY-Anime 用到了下面这些开源组件。字体的许可在 fonts\\OFL.txt。\n")
	for _, t := range texts {
		fmt.Fprintf(&b, "\n%s\n\n%s\n\n%s\n", strings.Repeat("=", 78), strings.Join(users[t], "\n"), t)
	}
	os.Stdout.WriteString(strings.ReplaceAll(b.String(), "\n", "\r\n"))
}
