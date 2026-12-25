package tg

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
)

// fakeServer 按 Telegram 的协议结构作答，用来验证搜索、匹配和下载。
type fakeServer struct{ queries []string }

func (f *fakeServer) Invoke(_ context.Context, in bin.Encoder, out bin.Decoder) error {
	var res bin.Encoder
	switch r := in.(type) {
	case *tg.ContactsResolveUsernameRequest:
		if r.Username != "anime_chinese_subtitles" {
			return fmt.Errorf("频道名没有正确解析：%s", r.Username)
		}
		res = &tg.ContactsResolvedPeer{Peer: &tg.PeerChannel{ChannelID: 7}, Chats: []tg.ChatClass{&tg.Channel{ID: 7, AccessHash: 99, Title: "x", Photo: &tg.ChatPhotoEmpty{}}}}
	case *tg.MessagesSearchRequest:
		f.queries = append(f.queries, r.Q)
		p, ok := r.Peer.(*tg.InputPeerChannel)
		if !ok || p.AccessHash != 99 {
			return fmt.Errorf("频道访问参数不对")
		}
		var ms []tg.MessageClass
		for i, n := range []string{"CHS_FX戰士久留美 12_Crunchyroll.ass", "CHT_FX戰士久留美 12_Crunchyroll.ass", "CHS_FX戰士久留美 12_Viu.srt", "CHS_FX戰士久留美 11_Crunchyroll.ass"} {
			doc := &tg.Document{ID: int64(i + 1), AccessHash: 5, FileReference: []byte{1}, MimeType: "text/plain", Size: 10, DCID: 2, Attributes: []tg.DocumentAttributeClass{&tg.DocumentAttributeFilename{FileName: n}}}
			media := &tg.MessageMediaDocument{}
			media.SetDocument(doc)
			m := &tg.Message{ID: i + 1, PeerID: &tg.PeerChannel{ChannelID: 7}, Date: 1766000000}
			m.SetMedia(media)
			ms = append(ms, m)
		}
		ms = append(ms, &tg.MessageEmpty{ID: 50})
		res = &tg.MessagesMessagesBox{Messages: &tg.MessagesChannelMessages{Count: len(ms), Messages: ms}}
	case *tg.UploadGetFileRequest:
		loc, ok := r.Location.(*tg.InputDocumentFileLocation)
		if !ok {
			return fmt.Errorf("下载位置不对")
		}
		body := fmt.Sprintf("file-%d", loc.ID)
		if r.Offset > 0 {
			body = ""
		}
		res = &tg.UploadFileBox{File: &tg.UploadFile{Type: &tg.StorageFilePartial{}, Bytes: []byte(body)}}
	default:
		return fmt.Errorf("没想到的请求 %T", in)
	}
	var b bin.Buffer
	switch x := res.(type) {
	case *tg.MessagesMessagesBox:
		res = x.Messages
	case *tg.UploadFileBox:
		res = x.File
	}
	if err := res.Encode(&b); err != nil {
		return err
	}
	return out.Decode(&b)
}

func TestFindAndDownload(t *testing.T) {
	f := &fakeServer{}
	m := New(t.TempDir())
	m.api = tg.NewClient(f)
	m.st.State = "ready"
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	w := Want{Names: []string{"FX战士久留美"}, Season: 1, Episode: 12}
	l, err := m.Find(ctx, []string{"https://t.me/s/anime_chinese_subtitles"}, w, []string{"FX戰士久留美"}, time.Time{}, "CR")
	if err != nil || len(l) != 3 {
		t.Fatalf("%v %d", err, len(l))
	}
	if l[0].Name != "CHS_FX戰士久留美 12_Crunchyroll.ass" {
		t.Error("应优先选同平台的简体 ASS：", l[0].Name)
	}
	b, err := m.Download(ctx, l[0])
	if err != nil || !strings.HasPrefix(string(b), "file-1") {
		t.Errorf("%v %q", err, b)
	}
}
