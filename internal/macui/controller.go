// Package macui hosts the Mac desktop view and its restricted command bridge.
// Only summaries (never clipboard bytes or source paths) reach the web view.
package macui

import (
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"time"

	"suchuan/internal/core"
	"suchuan/internal/lan"
	"suchuan/internal/ui"
	"suchuan/internal/update"
)

//go:embed index.html
var page string

//go:embed style.css
var style string

//go:embed client.js
var script string

func document() string {
	image := func(name string, w int) string {
		return "data:image/png;base64," + base64.StdEncoding.EncodeToString(ui.Artwork(name, w))
	}
	return strings.NewReplacer("{{css}}", style, "{{js}}", script, "{{logo}}", image("logo", 128), "{{day}}", image("day", 1440), "{{night}}", image("night", 1440)).Replace(page)
}

type command struct {
	Op, ID, Value string
}
type device struct {
	ID, Name, IP, System  string
	Online, Send, Receive bool
}
type view struct {
	Name, IP, Version, Message           string
	Serial                               uint64
	First, Connecting, Prepare, Prepared bool
	CacheUsed                            int64
	Peers, Nearby                        []device
	Pair                                 *lan.Pairing
	Settings                             core.Preferences
	Update                               update.Status
	Rows                                 []core.Record
	Logs                                 []core.Note
}
type controller struct {
	engine            *core.Engine
	first, connecting bool
	ip, message       string
	refreshIP         time.Time
	serial            uint64
	events            chan func()
	canPrepare        func() bool
	prepare           func()
	openFolder        func(string) bool
	chooseFiles       func() error
	importUpdate      func()
	installRequested  bool
	deferUpgrade      bool
}

func newController(a *core.Engine, first bool) *controller {
	return &controller{engine: a, first: first, events: make(chan func(), 16)}
}
func (c *controller) flash(s string) { c.serial++; c.message = s }
func (c *controller) drain() {
	for {
		select {
		case fn := <-c.events:
			fn()
		default:
			return
		}
	}
}
func (c *controller) state() view {
	n := c.engine.Node
	if time.Since(c.refreshIP) > 10*time.Second {
		c.ip = lan.LocalIP()
		c.refreshIP = time.Now()
	}
	list := func(near bool) []device {
		dst := []device{}
		for _, p := range n.List(near) {
			host, _, _ := net.SplitHostPort(p.Addr)
			dst = append(dst, device{p.ID, p.Name, host, p.System(), p.Online(), p.Send, p.Receive})
		}
		return dst
	}
	rows, logs := c.engine.Snapshot()
	return view{CacheUsed: c.engine.CacheUsed(), Prepared: c.engine.PreparedDir() != "", Name: n.Name(), IP: c.ip, Version: update.Version, Message: c.message, Serial: c.serial, First: c.first, Connecting: c.connecting, Prepare: c.canPrepare != nil && c.canPrepare(), Peers: list(false), Nearby: list(true), Pair: n.Question(), Settings: c.engine.Settings(), Update: c.engine.Updates.State(), Rows: rows, Logs: logs}
}
func (c *controller) connect(addr, pin string) {
	n := c.engine.Node
	if c.connecting || n.Question() != nil {
		return
	}
	addr, e := lan.Endpoint(addr)
	if e != nil {
		c.flash("请输入有效的局域网 IPv4 地址")
		return
	}
	c.connecting = true
	go func() {
		err := n.Pair(addr, pin)
		c.events <- func() {
			c.connecting = false
			if err != nil {
				c.flash("配对未完成，请检查网络和对方的确认状态")
			} else {
				c.flash("配对成功，已建立加密连接")
			}
		}
	}()
}
func (c *controller) set(p core.Preferences) {
	old := c.engine.Settings()
	if c.engine.Set(p) != nil {
		c.flash("无法保存设置")
		return
	}
	if old.Paused != p.Paused {
		msg := "已恢复同步"
		if p.Paused {
			msg = "已暂停同步"
		}
		c.engine.Log(msg)
		c.flash(msg)
	}
}
func (c *controller) run(raw string) {
	var cmd command
	if len(raw) > 2048 || json.Unmarshal([]byte(raw), &cmd) != nil {
		return
	}
	e := c.engine
	n := e.Node
	p := e.Settings()
	switch cmd.Op {
	case "name":
		name := lan.Clean(cmd.Value)
		if name == "" || n.Rename(name) != nil {
			c.flash("无法保存本机名称")
			return
		}
		c.first = false
		c.flash("已保存本机名称")
	case "scan":
		n.Scan()
		c.flash("正在查找附近的设备")
	case "manual":
		c.connect(cmd.Value, "")
	case "pair":
		for _, v := range n.List(true) {
			if v.ID == cmd.ID {
				c.connect(v.Addr, v.ID)
				return
			}
		}
		c.flash("这台设备已离线，请刷新后重试")
	case "agree", "reject":
		if q := n.Question(); q != nil && q.Peer.ID == cmd.ID && q.Code == cmd.Value {
			n.Confirm(q.Code, cmd.Op == "agree")
		}
	case "pause":
		p.Paused = !p.Paused
		c.set(p)
	case "switch":
		var field *bool
		switch cmd.ID {
		case "Text":
			field = &p.Text
		case "Files":
			field = &p.Files
		case "Images":
			field = &p.Images
		case "PNG":
			field = &p.PNG
		case "Reconnect":
			field = &p.Reconnect
		case "Check":
			field = &p.Check
		case "Share":
			field = &p.Share
		default:
			return
		}
		*field = !*field
		c.set(p)
	case "theme", "quota", "days", "autoMode":
		options := map[string]map[string]int{
			"autoMode": {"0": 0, "1": 1, "2": 2},
			"theme":    {"0": 0, "1": 1, "2": 2},
			"quota":    {"256": 256, "1024": 1024, "2048": 2048, "4096": 4096},
			"days":     {"1": 1, "3": 3, "7": 7},
		}
		v, ok := options[cmd.Op][cmd.Value]
		if !ok {
			return
		}
		switch cmd.Op {
		case "autoMode":
			p.AutoMode = v
			c.deferUpgrade = false
		case "theme":
			p.Theme = v
		case "quota":
			p.CacheMB = v
		case "days":
			p.Days = v
		}
		c.set(p)
	case "rename", "send", "receive", "remove", "ping":
		peer, ok := n.Peer(cmd.ID)
		if !ok {
			return
		}
		switch cmd.Op {
		case "remove":
			if n.Remove(peer.ID) != nil {
				c.flash("移除失败")
				return
			}
			e.PermissionsChanged(peer.ID)
			e.Log("已撤销设备授权")
			c.flash("已移除设备")
			return
		case "ping":
			go func() {
				msg := "连接正常"
				if n.Ping(peer) != nil {
					msg = "连接失败，请检查网络或防火墙"
				}
				c.events <- func() { c.flash(msg) }
			}()
			return
		case "rename":
			peer.Name = lan.Clean(cmd.Value)
		case "send":
			peer.Send = !peer.Send
		case "receive":
			peer.Receive = !peer.Receive
		}
		if n.Set(peer) != nil {
			c.flash("无法保存设备设置")
			return
		}
		e.PermissionsChanged(peer.ID)
		if cmd.Op == "rename" {
			c.flash("已保存设备备注")
		}
	case "diagnose":
		c.flash("正在检查连接")
		go func() {
			peers := n.List(false)
			ok := 0
			for _, peer := range peers {
				if n.Ping(peer) == nil {
					ok++
				}
			}
			msg := fmt.Sprintf("检查完毕，%d 台可连接，%d 台未连接", ok, len(peers)-ok)
			e.Log(msg)
			c.events <- func() { c.flash(msg) }
		}()
	case "purge":
		go func() {
			size := e.Clean(true)
			c.events <- func() { c.flash(fmt.Sprintf("已清理闲置缓存，保留 %.1f MB", float64(size)/(1<<20))) }
		}()
	case "clear":
		e.Clear(cmd.ID == "logs")
	case "openFiles":
		path := e.PreparedDir()
		if path == "" || c.openFolder == nil || !c.openFolder(path) {
			c.flash("请先准备文件")
		}
	case "prepare":
		if c.canPrepare != nil && c.canPrepare() {
			c.prepare()
			c.flash("正在准备文件，请保持两台设备在线")
		}
	case "chooseFiles":
		if c.chooseFiles != nil {
			if err := c.chooseFiles(); err != nil {
				c.flash(err.Error())
				e.Log(err.Error())
			}
		}
	case "checkUpdate":
		e.Updates.Check()
	case "downloadUpdate":
		e.Updates.Download()
	case "cancelUpdate":
		e.Updates.Cancel()
	case "importUpdate":
		if c.importUpdate != nil && e.Updates.State().Stage != "ready" {
			c.importUpdate()
		}
	case "installUpdate":
		if e.Updates.State().Stage == "ready" {
			c.installRequested = true
			c.deferUpgrade = false
			c.flash("传输完成且没有待粘贴的文件后，速传将重新启动")
		}
	case "deferUpdate":
		if e.Updates.DeferInstall() == nil {
			c.installRequested = false
			c.deferUpgrade = true
			c.flash("将在下次启动时安装")
		}
	case "cancel":
		if cmd.ID != "" {
			e.Cancel(cmd.ID)
			c.flash("已请求取消传输")
		}
	}
}
