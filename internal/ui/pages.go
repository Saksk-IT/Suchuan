//go:build windows && amd64

package ui

import (
	"fmt"
	"math"
	"net"
	"strconv"
	"strings"
	"suchuan/internal/core"
	"suchuan/internal/lan"
	"suchuan/internal/update"
	"time"
)

type screen struct {
	page, tab, modal, selected                  string
	offset, nearOffset                          int
	name, ip                                    string
	peers, near                                 []lan.Peer
	rows                                        []core.Record
	logs                                        []core.Note
	cfg                                         core.Preferences
	version                                     update.Status
	cache                                       int64
	canPrepare, prepared, preparing             bool
	auto, booting, maximized, waiting, oldAgent bool
	pair                                        *lan.Pairing
	toast                                       string
}

func (v *screen) online() int {
	n := 0
	for _, d := range v.peers {
		if d.Online() {
			n++
		}
	}
	return n
}
func (v *screen) status() (string, string) {
	title, sub := "同步运行中", fmt.Sprintf("已连接 %d 台设备    ·    局域网直连", v.online())
	switch {
	case v.cfg.Paused:
		title = "同步已暂停"
		sub = "恢复后仅同步新复制的内容"
	case len(v.peers) == 0:
		title = "等待配对"
		sub = "添加同一局域网下的 Windows 或 Mac 电脑"
	case v.online() == 0:
		title = "等待设备上线"
	case !v.cfg.Text && !v.cfg.Images && !v.cfg.Files:
		title = "同步已关闭"
	}
	return title, sub
}
func first(a, b string, ok bool) string {
	if ok {
		return a
	}
	return b
}
func pretty(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	case n < 1<<30:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
}
func age(at time.Time) string {
	n := int(time.Since(at).Minutes())
	if n < 1 {
		return "刚刚"
	}
	if n < 60 {
		return fmt.Sprintf("%d 分钟前", n)
	}
	if n < 1440 {
		return fmt.Sprintf("%d 小时前", n/60)
	}
	return at.Format("01-02")
}
func ip(addr string) string {
	if h, _, e := net.SplitHostPort(addr); e == nil {
		return h
	}
	return addr
}
func laptop(name string) bool {
	for _, s := range []string{"笔记本", "轻薄本", "laptop", "book", "notebook", "便携"} {
		if strings.Contains(strings.ToLower(name), s) {
			return true
		}
	}
	return false
}
func (v *screen) paint(p *paint, tray bool) {
	if tray {
		v.tray(p)
		return
	}
	p.box(0, 0, p.W, p.H, 0, p.rail)
	side := 197
	if p.W < 950 {
		side = 168
	}
	p.logo(22, 15, 26)
	p.t("速传", 57, 28, 100, 18, p.ink, true)
	if p.hit("security", p.W-235, 10, 95, 36) {
		p.box(p.W-235, 10, 95, 36, 6, p.selected)
	}
	p.icon("shield", p.W-216, 28, 16, p.green)
	p.t("加密传输", p.W-202, 28, 62, 12, p.secondary, false)
	for i, k := range []string{"min", "max", "close"} {
		x := p.W - 132 + i*44
		c := p.body
		if p.hit(k, x, 0, 44, 41) {
			bg := p.line
			if k == "close" {
				bg = 0xd43544
				c = 0xffffff
			}
			p.box(x, 0, 44, 41, 0, bg)
		}
		if k == "max" && v.maximized {
			k = "restore"
		}
		p.icon(k, x+22, 21, 16, c)
	}
	for i, k := range []string{"home", "devices", "history", "logs", "settings"} {
		y := 67 + i*49
		if i >= 3 {
			y = p.H - 188 + (i-3)*49
		}
		c := p.body
		hot := p.hit("page:"+k, 14, y, side-28, 44)
		if v.page == k {
			p.box(14, y, side-28, 44, 8, p.selected)
			p.box(14, y+13, 3, 18, 2, p.blue)
			c = p.blue
		} else if hot {
			p.box(14, y, side-28, 44, 8, p.line)
		}
		p.icon(k, 38, y+22, 19, c)
		p.t([]string{"同步概览", "我的设备", "传输记录", "诊断日志", "应用设置"}[i], 61, y+22, side-78, 14, c, v.page == k)
		if i == 4 && v.hasUpdate() && v.tab != "updates" {
			p.dot(side-26, y+12, 3, p.blue)
		}
	}
	p.divider(18, p.H-81, side-36)
	if p.hit("my", 12, p.H-72, side-24, 60) {
		p.box(12, p.H-72, side-24, 60, 8, p.line)
	}
	p.box(19, p.H-56, 34, 34, 10, p.selected)
	p.icon("monitor", 36, p.H-39, 18, p.blue)
	p.dot(49, p.H-26, 5, p.rail)
	p.dot(49, p.H-26, 3, p.green)
	p.t(v.name, 61, p.H-51, side-92, 13, p.ink, true)
	p.t(v.ip, 61, p.H-31, side-82, 11, p.secondary, false)
	p.icon("right", side-25, p.H-41, 14, p.body)
	p.panel(side, 55, p.W-side+15, p.H-55+15, 15, p.paper, p.line)
	pad := 28
	if p.W < 940 {
		pad = 18
	}
	x, w := side+pad+1, p.W-side-2*pad-2
	switch v.page {
	case "devices":
		v.devices(p, x, w)
	case "history":
		v.history(p, x, w)
	case "logs":
		v.logsView(p, x, w)
	case "settings":
		v.settings(p, x, w)
	default:
		v.home(p, x, w)
	}
	if v.modal != "" {
		p.overlay()
		v.dialog(p)
	}
	if v.toast != "" {
		w := min(p.W-20, max(210, 54+len([]rune(v.toast))*14))
		x := (p.W - w) / 2
		p.panel(x, 13, w, 39, 9, p.field, p.line)
		p.center(v.toast, x+7, 33, w-14, 13, p.body, false)
	}
}
func (v *screen) home(p *paint, x, w int) {
	y := 82
	h := min(162, max(122, p.H-567))
	p.wideBanner(x, y, w, h, false)
	title, sub := v.status()
	dot, bg := shade(0x10bc80), shade(0xc8ebe8)
	if v.cfg.Paused {
		dot = 0xf2a326
		bg = 0xfde6bc
	} else if v.online() == 0 || title == "同步已关闭" {
		dot = 0x8fa3bf
		bg = 0xd9e6f7
	}
	if p.paper == dark.paper {
		bg = 0x324b5d
	}
	p.dot(x+35, y+h/2-37, 11, bg)
	p.dot(x+35, y+h/2-37, 6, dot)
	p.t(title, x+54, y+h/2-37, 246, 24, p.ink, true)
	p.t(sub, x+26, y+h/2-6, 295, 13, p.body, false)
	action, label, sym := "pause", "暂停同步", "pause"
	if v.cfg.Paused {
		label = "恢复同步"
		sym = "play"
	} else if len(v.peers) == 0 {
		action = "add"
		label = "添加设备"
		sym = "add"
	}
	bx, by := x+26, y+h/2+18
	edge := p.line
	if p.hit(action, bx, by, 105, 35) {
		edge = p.blue
	}
	p.panel(bx, by, 105, 35, 7, p.field, edge)
	p.icon(sym, bx+22, by+17, 16, p.body)
	p.t(label, bx+36, by+17, 69, 13, p.body, false)
	dy := y + h + 33
	p.t("我的设备", x, dy, w-120, 16, p.ink, true)
	p.link("add", "＋ 添加设备", x+w-82, dy, 85)
	if len(v.peers) > 3 {
		p.link("page:devices", fmt.Sprintf("全部 %d 台  ›", len(v.peers)), x+w-177, dy, 88)
	}
	cw := (w - 26) / 3
	for i, d := range v.peers {
		if i > 2 {
			break
		}
		dx := x + i*(cw+13)
		top := dy + 24
		edge, bg := p.line, p.paper
		if p.hit("peer:"+d.ID, dx, top, cw, 82) {
			edge = p.blue
			bg = p.soft
		}
		p.panel(dx, top, cw, 82, 11, bg, edge)
		p.computer(dx+13, top+22, 48, laptop(d.Name), !d.Online())
		p.t(d.Name, dx+73, top+29, cw-96, 14, p.ink, true)
		p.state(d, dx+74, top+52)
		p.icon("right", dx+cw-21, top+41, 13, p.secondary)
	}
	if len(v.peers) == 0 {
		p.panel(x, dy+24, w, 82, 11, p.paper, p.line)
		p.computer(x+16, dy+46, 48, true, true)
		p.t("还没有配对设备", x+78, dy+54, w-208, 14, p.ink, true)
		p.t("在另一台电脑上运行速传，核对配对码后即可互传。", x+78, dy+76, w-205, 12, p.secondary, false)
		p.button("add2", "添加设备", x+w-114, dy+47, 96, true)
	}
	sy := dy + 139
	p.t("同步内容", x, sy, 185, 16, p.ink, true)
	p.box(x, sy+23, w, 61, 11, p.soft)
	for i := range 3 {
		l := x + i*w/3
		ww := w / 3
		if i > 0 {
			p.box(l, sy+39, 1, 29, 0, p.line)
		}
		p.icon(kindIcons[i], l+32, sy+54, 26, p.ink)
		p.t(kindNames[i], l+54, sy+54, ww-115, 14, p.body, false)
		p.toggle(kindIDs[i], l+ww-54, sy+54, v.toggles()[i], rect{l + 2, sy + 25, ww - 4, 57})
	}
	ry := sy + 117
	p.t("最近活动", x, ry, 154, 16, p.ink, true)
	p.link("page:history", "查看全部  ›", x+w-78, ry, 79)
	v.records(p, x, ry+16, w, 3, 0)
}

var kindNames = []string{"文字与表格", "截图与图片", "文件与文件夹"}
var kindIDs = []string{"text", "images", "files"}
var kindIcons = []string{"text", "picture", "folder"}

func (v *screen) toggles() []bool { return []bool{v.cfg.Text, v.cfg.Images, v.cfg.Files} }
func (p *paint) state(d lan.Peer, x, y int) {
	s := "在线"
	col := p.green
	dot := shade(0x10b67f)
	switch {
	case !d.Online():
		s = "离线"
		col = p.secondary
		dot = 0xaeb9ca
	case !d.Send && !d.Receive:
		s = "已停用"
		col = p.secondary
		dot = 0xaeb9ca
	case !d.Send:
		s = "仅接收"
	case !d.Receive:
		s = "仅发送"
	}
	p.dot(x+3, y, 3, dot)
	p.t(s, x+13, y, 61, 12, col, false)
}
func peerAddress(d lan.Peer) string {
	addr := ip(d.Addr)
	if system := d.System(); system != "" {
		return system + "  ·  " + addr
	}
	return addr
}

func (p *paint) peerRow(d lan.Peer, id string, x, y, w int, near bool) {
	bg, edge := p.paper, p.line
	if p.hit(id, x, y, w, 70) {
		bg = p.soft
		edge = p.blue
	}
	p.panel(x, y, w, 70, 10, bg, edge)
	p.computer(x+16, y+16, 46, laptop(d.Name), !near && !d.Online())
	p.t(d.Name, x+78, y+24, w-185, 14, p.ink, true)
	p.t(peerAddress(d), x+78, y+45, w-139, 12, p.secondary, false)
	if near {
		p.right("配对", x+w-99, y+35, 60, 13, p.blue)
	} else {
		p.state(d, x+w-99, y+35)
	}
	p.icon("right", x+w-24, y+35, 15, p.secondary)
}
func (v *screen) devices(p *paint, x, w int) {
	p.t("我的设备", x, 98, w-160, 23, p.ink, true)
	p.t(fmt.Sprintf("已连接 %d 台设备，共配对 %d 台", v.online(), len(v.peers)), x, 128, w-120, 13, p.secondary, false)
	p.button("add", "＋ 添加设备", x+w-103, 92, 103, true)
	p.t("本机", x, 171, w, 14, p.body, true)
	bg := p.soft
	if p.hit("my2", x, 190, w, 71) {
		bg = p.selected
	}
	p.box(x, 190, w, 71, 11, bg)
	p.computer(x+15, 206, 48, laptop(v.name), false)
	p.t(v.name, x+78, 214, w-120, 14, p.ink, true)
	p.t("Windows  ·  "+v.ip, x+78, 235, w-120, 12, p.secondary, false)
	p.right("编辑", x+w-76, 225, 58, 13, p.blue)
	p.t("已配对的设备", x, 291, w, 14, p.body, true)
	n := max(1, (p.H-365)/75)
	start := pageStart(v.offset, n, len(v.peers))
	if len(v.peers) == 0 {
		p.empty("点击右上角的「添加设备」开始配对", x, 310, w, 90)
	}
	for i, d := range v.peers[start:] {
		if i >= n {
			break
		}
		p.peerRow(d, "peer:"+d.ID, x, 311+i*75, w, false)
	}
	py := min(311+max(1, min(n, len(v.peers)))*75+30, p.H-24)
	p.icon("shield", x+8, py, 16, p.secondary)
	p.t("仅在已配对的设备之间同步。可单独设置发送与接收权限。", x+23, py, w-184, 12, p.secondary, false)
	p.pager(x+w-146, py, start, n, len(v.peers), "")
}
func pageStart(start, step, n int) int {
	if n <= 0 {
		return 0
	}
	return min(max(start, 0), (n-1)/step*step)
}
func (p *paint) pager(x, y, start, n, total int, prefix string) {
	if total <= n {
		return
	}
	if start > 0 {
		p.link(prefix+"offset:"+strconv.Itoa(start-n), "‹", x, y, 30)
	}
	p.center(fmt.Sprintf("%d / %d", start/n+1, (total+n-1)/n), x+32, y, 70, 12, p.secondary, false)
	if start+n < total {
		p.link(prefix+"offset:"+strconv.Itoa(start+n), "›", x+105, y, 30)
	}
}
func (p *paint) empty(s string, x, y, w, h int) {
	p.box(x, y, w, h, 10, p.soft)
	p.icon("history", x+w/2, y+h/2-14, 24, p.secondary)
	p.center(s, x+12, y+h/2+15, w-24, 13, p.secondary, false)
}
func iconFor(label string) string {
	if label == "文字" || label == "表格" || label == "富文本" {
		return "text"
	}
	if label == "图片" || label == "截图" {
		return "picture"
	}
	return "folder"
}
func (v *screen) records(p *paint, x, y, w, n, start int) {
	if len(v.rows) == 0 {
		p.empty("复制后，最近的同步状态会显示在这里", x, y+6, w, min(120, p.H-y-18))
		return
	}
	for i, r := range v.rows[start:] {
		if i >= n {
			break
		}
		top := y + i*53
		cy := top + 26
		if i > 0 {
			p.divider(x+4, top, w-8)
		}
		if p.hit("row:"+r.Key, x, top, w, 53) {
			p.box(x, top+1, w, 51, 7, p.soft)
		}
		p.icon(iconFor(r.Label), x+18, cy, 28, p.ink)
		p.t(r.Label, x+42, cy, 50, 14, p.ink, false)
		if r.Label != "文字" {
			p.t(pretty(r.Size), x+50+len([]rune(r.Label))*14, cy, 95, 12, p.secondary, false)
		}
		ax := x + w*35/100
		symbol, c := "in", p.green
		if r.Out {
			symbol = "out"
			c = p.blue
		}
		p.icon(symbol, ax+8, cy, 16, c)
		p.t(first("发往 ", "来自 ", r.Out)+r.Name, ax+23, cy, w*28/100-30, 13, p.body, false)
		sx := x + w*63/100
		if r.Status == "传输中" {
			pct := min(1, float64(r.Done)/math.Max(1, float64(r.Size)))
			p.t(fmt.Sprintf("传输 %.0f%%", pct*100), sx, cy-6, 95, 12, p.blue, false)
			p.box(sx, cy+9, w/7, 4, 2, p.line)
			p.box(sx, cy+9, int(pct*float64(w/7)), 4, 2, p.blue)
		} else {
			icon, col := "check", p.green
			switch r.Status {
			case "已中断", "空间不足", "读取失败", "需升级", "清单过大":
				icon = "warn"
				col = p.red
			case "已发出", "部分完成":
				icon = "history"
				col = p.blue
			case "已替换", "未接收", "已取消":
				icon = "warn"
				col = p.secondary
			}
			p.icon(icon, sx+8, cy, 15, col)
			p.t(r.Status, sx+21, cy, 76, 13, col, false)
		}
		p.right(age(r.At), x+w-112, cy, 81, 12, p.secondary)
		p.icon("right", x+w-11, cy, 14, p.secondary)
	}
}
func (v *screen) history(p *paint, x, w int) {
	p.t("传输记录", x, 98, w, 23, p.ink, true)
	hint := "仅记录类型、设备和传输状态"
	if v.prepared {
		hint = "可按 Ctrl+V 粘贴，或打开文件夹拖入上传区"
		p.button("openfiles", "打开文件夹", x+w-225, 92, 113, true)
	} else if v.canPrepare {
		hint = "可直接粘贴到文件夹、聊天和网页，大文件可先准备"
		p.button("prepare", "准备文件", x+w-216, 92, 104, true)
	} else if v.preparing {
		hint = "正在准备文件，请保持两台设备在线"
	}
	p.t(hint, x, 128, w-235, 13, p.secondary, false)
	p.button("clearhistory", "清空记录", x+w-101, 92, 100, false)
	n := max(1, (p.H-220)/53)
	start := pageStart(v.offset, n, len(v.rows))
	v.records(p, x, 158, w, n, start)
	p.pager(x+w/2-70, p.H-36, start, n, len(v.rows), "")
}
func (v *screen) logsView(p *paint, x, w int) {
	p.t("诊断日志", x, 98, w, 23, p.ink, true)
	p.t("不保存剪贴板正文、图片、文件路径或配对码", x, 128, w, 13, p.secondary, false)
	p.button("diagnose", "检查连接", x+w-101, 92, 100, false)
	p.t("本次运行", x, 178, 150, 16, p.ink, true)
	p.link("clearlogs", "清空日志", x+w-78, 178, 77)
	n := max(1, (p.H-254)/43)
	start := pageStart(v.offset, n, len(v.logs))
	for i, r := range v.logs[start:] {
		if i >= n {
			break
		}
		cy := 219 + i*43
		p.t(r.At.Format("15:04:05"), x, cy, 70, 12, p.secondary, false)
		p.icon("check", x+83, cy, 16, p.green)
		p.t(r.Message, x+103, cy, w-111, 13, p.body, false)
		p.divider(x, cy+21, w)
	}
	if len(v.logs) == 0 {
		p.empty("本次运行暂无日志", x, 211, w, 102)
	}
	p.pager(x+w/2-70, p.H-36, start, n, len(v.logs), "")
}
