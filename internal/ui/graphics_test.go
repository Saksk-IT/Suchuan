//go:build windows && amd64

package ui

import (
	"os"
	"path/filepath"
	"runtime"
	"suchuan/internal/core"
	"suchuan/internal/lan"
	"testing"
	"time"
)

func TestWindowRendering(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	out := os.Getenv("SUCHUAN_SHOTS")
	snap := func(s screen, file string, pal palette, w, h int, scale float64, tray bool) {
		t.Helper()
		p := newPaint(w, h, scale, pal)
		s.paint(p, tray)
		if len(p.hits) < 3 {
			t.Fatal("expected controls")
		}
		if out != "" {
			os.MkdirAll(out, 0700)
			if e := p.save(filepath.Join(out, file+".png")); e != nil {
				t.Fatal(e)
			}
		} else {
			p.compose()
		}
	}
	s := screen{page: "home", name: "主力电脑", ip: "192.168.1.12", cfg: core.Preferences{Text: true, Images: true, Files: true, Tray: true, PNG: true, Notify: true, Reconnect: true, Check: true, Share: true, AutoMode: 1, CacheMB: 1024, Days: 1}}
	snap(s, "start", light, 1024, 718, 1, false)
	s.modal = "welcome"
	snap(s, "welcome", light, 1024, 718, 1, false)
	s.modal = ""
	for i, name := range []string{"工作笔记本", "客厅电脑", "备用笔记本"} {
		p := lan.Peer{ID: name, Name: name, Addr: "192.168.1.23:47861", Platform: []string{"darwin", "windows", ""}[i], Send: true, Receive: true, Seen: time.Now()}
		if i == 2 {
			p.Seen = time.Time{}
		}
		s.peers = append(s.peers, p)
	}
	for i, t := range []string{"截图", "文字", "文件夹"} {
		row := core.Record{Key: t, Label: t, Name: s.peers[i%2].Name, Status: "已同步", Out: i == 1, Size: 1258291, At: time.Now().Add(-time.Duration(i*2) * time.Minute)}
		if i == 2 {
			row.Status = "已传完"
			row.Size = 640 << 20
		}
		s.rows = append(s.rows, row)
	}
	snap(s, "overview", light, 1024, 718, 1, false)
	snap(s, "dark", dark, 1280, 898, 1.25, false)
	snap(s, "tray", light, 354, s.trayHeight(), 1, true)
	s.page = "devices"
	snap(s, "devices", light, 1024, 718, 1, false)
	s.page = "history"
	s.canPrepare = true
	snap(s, "prepare", light, 835, 704, 1, false)
	s.canPrepare = false
	s.prepared = true
	snap(s, "prepared", light, 1024, 718, 1, false)
	s.page = "settings"
	for _, page := range []string{"general", "sync", "updates", "about"} {
		s.tab = page
		snap(s, page, light, 1024, 718, 1, false)
	}
	s.tab = "updates"
	snap(s, "min", dark, 835, 704, 1, false)
}
