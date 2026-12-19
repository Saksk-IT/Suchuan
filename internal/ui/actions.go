//go:build windows && amd64

package ui

import (
	_ "embed"
	"fmt"
	"golang.org/x/sys/windows"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"suchuan/internal/secure"

	"suchuan/internal/core"
	"suchuan/internal/lan"
)

//go:embed ThirdPartyNotices.txt
var notices []byte

func (a *app) pairTo(address, pin string) {
	addr, err := lan.Endpoint(address)
	if err != nil {
		a.flash("请输入正确的局域网 IPv4 地址")
		return
	}
	for _, p := range a.peers {
		if pin != "" && p.ID == pin {
			a.flash("这台电脑已经配对")
			return
		}
	}
	a.modal = "connecting"
	go func() {
		if err := a.engine.Node.Pair(addr, pin); err != nil {
			a.engine.Log("配对未完成，请检查地址、网络和配对码")
		}
		post.Call(a.main.h, wmPairDone, 0, 0)
	}()
}

const wmPairDone = wmPair + 23

func (a *app) apply(p core.Preferences) {
	if err := a.engine.Set(p); err != nil {
		a.flash("设置保存失败")
		return
	}
	if a.cfg.Paused != p.Paused {
		a.engine.Log(first("同步已暂停", "同步已恢复", p.Paused))
	}
	a.cfg = p
	a.trayIcon(1, "")
}
func (a *app) editName() bool {
	s := lan.Clean(a.input())
	if s == "" {
		a.flash("请输入设备名称")
		return false
	}
	n := a.engine.Node
	var err error
	if a.modal == "peer" {
		d, ok := n.Peer(a.selected)
		if !ok {
			return false
		}
		d.Name = s
		err = n.Set(d)
	} else {
		err = n.Rename(s)
	}
	if err != nil {
		a.flash("设备名称保存失败")
		return false
	}
	return true
}
func (a *app) action(id string) {
	key, param, _ := strings.Cut(id, ":")
	if a.trayVisible && key != "pause" && key != "text" && key != "images" && key != "files" && key != "hide" {
		a.bring()
	}
	a.main.focus = ""
	a.pop.focus = ""
	defer func() { a.refreshData(); a.invalidate() }()
	if a.modal == "verify" && key != "agree" && key != "dismiss" && key != "dismiss2" && key != "close" && key != "min" && key != "max" {
		return
	}
	n := a.engine.Node
	p := a.engine.Settings()
	switch key {
	case "show":
		a.bring()
	case "hide":
		a.hideTray()
	case "close":
		if p.Tray {
			show.Call(a.main.h, 0)
		} else {
			a.modal = "exit"
		}
	case "max":
		if a.maximized {
			show.Call(a.main.h, 9)
		} else {
			show.Call(a.main.h, 3)
		}
	case "min":
		show.Call(a.main.h, 6)
	case "page":
		a.page = param
		a.modal = ""
		a.offset = 0
		if param == "settings" && a.tab == "sync" {
			go a.engine.Clean(false)
		}
	case "tab":
		a.modal = ""
		a.page = "settings"
		a.tab = param
		if param == "sync" {
			go a.engine.Clean(false)
		}
	case "offset":
		a.offset, _ = strconv.Atoi(param)
	case "nearoffset":
		a.nearOffset, _ = strconv.Atoi(param)
	case "my", "my2":
		a.modal = "my"
	case "add", "add2":
		a.modal = "add"
		a.nearOffset = 0
	case "manual", "manual2":
		a.modal = "manual"
	case "refresh":
		a.nearOffset = 0
		n.Scan()
		a.flash("正在查找附近的电脑")
	case "pairManual":
		a.pairTo(a.input(), "")
	case "pair":
		for _, d := range a.near {
			if d.ID == param {
				a.pairTo(d.Addr, d.ID)
				break
			}
		}
	case "agree":
		if a.pair != nil {
			n.Confirm(a.pair.Code, true)
		}
	case "peer":
		a.modal = "peer"
		a.selected = param
	case "tx", "rx":
		d, ok := n.Peer(a.selected)
		if !ok {
			return
		}
		if key == "tx" {
			d.Send = !d.Send
		} else {
			d.Receive = !d.Receive
		}
		if n.Set(d) != nil {
			a.flash("权限保存失败")
		} else if !d.Send || !d.Receive {
			a.engine.PermissionsChanged(d.ID)
		}
	case "reconnectPeer":
		if d, ok := n.Peer(a.selected); ok {
			go n.Ping(d)
			a.flash("正在尝试重新连接")
		}
	case "rename", "welcomeSave", "later":
		if a.editName() {
			a.modal = ""
			if key == "welcomeSave" {
				a.modal = "add"
			}
		}
	case "dismiss", "dismiss2":
		if a.modal == "verify" && a.pair != nil {
			n.Confirm(a.pair.Code, false)
		}
		if a.modal == "delete" {
			a.modal = "peer"
		} else {
			a.modal = ""
		}
	case "delete", "exit", "clearhistory", "clearlogs", "policy", "quota", "days", "theme", "security", "notes", "uphistory":
		a.modal = key
	case "confirm":
		switch a.modal {
		case "delete":
			if n.Remove(a.selected) != nil {
				a.flash("移除失败")
				return
			}
			a.engine.PermissionsChanged(a.selected)
			a.engine.Log("已撤销设备授权")
		case "clearhistory":
			a.engine.Clear(false)
		case "clearlogs":
			a.engine.Clear(true)
		case "exit":
			destroy.Call(a.main.h)
			return
		}
		a.modal = ""
	case "choose":
		i, e := strconv.Atoi(param)
		if e != nil || i < 0 || i > 3 {
			return
		}
		switch a.modal {
		case "policy":
			p.AutoMode = i
			a.delayed = false
			a.manualInstall = false
			a.waiting = false
		case "quota":
			p.CacheMB = []int{256, 1024, 2048, 4096}[i]
		case "days":
			p.Days = []int{1, 3, 7}[i]
		case "theme":
			p.Theme = i
		}
		a.apply(p)
		a.modal = ""
		if a.tab == "sync" {
			go a.engine.Clean(false)
		}
	case "auto":
		if setAuto(!a.auto) != nil {
			a.flash("无法设置开机启动")
		} else {
			a.auto = autoStart()
		}
	case "openfiles":
		path := a.engine.PreparedDir()
		win, err := windows.GetWindowsDirectory()
		if path == "" || err != nil {
			a.flash("请先准备文件")
			return
		}
		cmd := exec.Command(filepath.Join(win, "explorer.exe"), path)
		if cmd.Start() != nil {
			a.flash("无法打开临时文件夹")
			return
		}
		cmd.Process.Release()
	case "prepare":
		if a.engine.PrepareFiles() {
			a.flash("正在准备文件，请保持两台设备在线")
		}
	case "purge":
		go a.engine.Clean(true)
		a.flash("正在清理闲置缓存，保留当前剪贴板内容")
	case "diagnose":
		go func() {
			total := 0
			peers := n.List(false)
			for _, d := range peers {
				if n.Ping(d) == nil {
					total++
				}
			}
			a.engine.Log(fmt.Sprintf("连接检查完成，%d 台可连接，%d 台未连接", total, len(peers)-total))
		}()
		a.flash("正在检查设备连接")
		a.offset = 0
	case "row":
		a.selected = param
		a.modal = "row"
	case "cancel-transfer":
		a.engine.Cancel(a.selected)
		a.flash("已请求取消传输")
	case "notices":
		dir, err := windows.GetSystemDirectory()
		path := filepath.Join(a.engine.Dir, "ThirdPartyNotices.txt")
		if err != nil || secure.Atomic(path, notices) != nil {
			a.flash("无法打开软件声明")
			return
		}
		cmd := exec.Command(filepath.Join(dir, "notepad.exe"), path)
		if cmd.Start() != nil {
			a.flash("无法打开软件声明")
			return
		}
		cmd.Process.Release()
	case "check":
		a.engine.Updates.Check()
	case "download":
		a.engine.Updates.Download()
	case "cancelupdate":
		a.engine.Updates.Cancel()
	case "import":
		if a.version.Stage == "ready" {
			a.flash("已有待安装更新，请先完成安装")
			return
		}
		if path := selectPackage(a.main.h); path != "" {
			a.engine.Updates.Import(path)
		}
	case "install":
		a.delayed = false
		a.manualInstall = true
		a.install()
	case "defer":
		if a.engine.Updates.DeferInstall() != nil {
			a.flash("无法保存安装时间，请检查目录权限")
			return
		}
		a.flash("已安排在下次启动时安装")
		a.manualInstall = false
		a.delayed = true
		a.waiting = false
	default:
		switch key {
		case "pause":
			if p.Paused && OldAgent() {
				a.modal = "conflict"
				return
			}
			p.Paused = !p.Paused
		case "text":
			p.Text = !p.Text
		case "images":
			p.Images = !p.Images
		case "files":
			p.Files = !p.Files
		case "reconnect":
			p.Reconnect = !p.Reconnect
		case "tray":
			p.Tray = !p.Tray
		case "notice":
			p.Notify = !p.Notify
		case "png":
			p.PNG = !p.PNG
		case "share":
			p.Share = !p.Share
		case "checkauto":
			p.Check = !p.Check
		default:
			return
		}
		a.apply(p)
	}
}
