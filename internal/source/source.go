// Package source 从各资源站查询发布列表。
package source

import (
	"encoding/base32"
	"encoding/hex"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/AtlanYuey/qBittorrent-AI/internal/release"
)

// Item 是一条发布。
type Item struct {
	Hash      string       `json:"hash"`
	Title     string       `json:"title"`
	Site      string       `json:"site"`  // 最先在哪个站看到的
	Sites     []string     `json:"sites"` // 哪些站上有
	Page      string       `json:"page"`
	Magnet    string       `json:"-"`
	Torrent   string       `json:"-"` // .torrent 地址
	Size      int64        `json:"size"`
	Published time.Time    `json:"published"`
	SubjectID int          `json:"subjectId"`
	Info      release.Info `json:"info"`
	Key       string       `json:"-"` // 比对标题用，见 zh.Key
}

// 站点只给出裸磁力链接时补上的公共 tracker，加快找到做种者的速度。
var trackers = []string{
	"http://nyaa.tracker.wf:7777/announce",
	"http://open.acgtracker.com:1096/announce",
	"http://t.nyaatracker.com:80/announce",
	"udp://tracker.opentrackr.org:1337/announce",
	"udp://open.stealth.si:80/announce",
	"udp://exodus.desync.com:6969/announce",
	"udp://tracker.torrent.eu.org:451/announce",
	"http://tracker.acgnx.se/announce",
}

// Link 返回交给 qBittorrent 的磁力链接。
func (it Item) Link() string {
	m := it.Magnet
	if m == "" {
		m = "magnet:?xt=urn:btih:" + it.Hash
	}
	if !strings.Contains(m, "&tr=") {
		m += "&dn=" + url.QueryEscape(it.Title)
		for _, t := range trackers {
			m += "&tr=" + url.QueryEscape(t)
		}
	}
	return m
}

var reHash = regexp.MustCompile(`(?i)btih:([0-9a-z]{32,40})`)
var reHex40 = regexp.MustCompile(`(?i)\b([0-9a-f]{40})\b`)

// HashOf 从磁力链接或地址里取 40 位十六进制哈希。
func HashOf(s string) string {
	if m := reHash.FindStringSubmatch(s); m != nil {
		h := m[1]
		if len(h) == 32 {
			b, err := base32.StdEncoding.DecodeString(strings.ToUpper(h))
			if err != nil {
				return ""
			}
			return hex.EncodeToString(b)
		}
		if len(h) == 40 {
			return strings.ToLower(h)
		}
	}
	if m := reHex40.FindStringSubmatch(s); m != nil {
		return strings.ToLower(m[1])
	}
	return ""
}
