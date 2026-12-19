//go:build windows && amd64

package ui

import (
	"fmt"
	"suchuan/internal/update"
)

type setting struct {
	key, title, detail, icon string
	on                       bool
	value                    string
}

func (p *paint) group(title string, x, y, w int, rows ...setting) int {
	p.t(title, x, y, w, 14, p.body, true)
	y += 19
	heights := make([]int, len(rows))
	h := 0
	for i, r := range rows {
		v := 54
		if r.detail != "" {
			v = 64
		}
		if r.key == "import" || r.key == "share" || r.key == "checkauto" {
			v = 62
		}
		if r.key == "policy" {
			v = 52
		}
		if r.value != "" && v == 54 {
			v = 56
		}
		h += v
		heights[i] = v
	}
	p.panel(x, y, w, h, 11, p.paper, p.line)
	for i, r := range rows {
		if i > 0 {
			p.divider(x+1, y, w-2)
		}
		cy := y + heights[i]/2
		tx := x + 16
		if r.icon != "" {
			p.icon(r.icon, x+25, cy, 18, p.secondary)
			tx = x + 47
		}
		tw := x + w - tx - 78
		switch {
		case r.key == "info":
			tw = x + w - tx - 15
		case r.value == "":
			p.toggle(r.key, x+w-52, cy, r.on, rect{x + 1, y, w - 2, heights[i]})
		case r.key == "purge" || r.key == "import":
			p.button(r.key, r.value, x+w-135, cy-17, 116, false)
			tw -= 68
		default:
			bw := max(89, 44+13*len([]rune(r.value)))
			edge := p.line
			if p.hit(r.key, x+w-16-bw, cy-16, bw, 32) {
				edge = p.blue
			}
			p.panel(x+w-16-bw, cy-16, bw, 32, 7, p.field, edge)
			p.t(r.value, x+w-6-bw, cy, bw-32, 13, p.body, false)
			p.icon("down", x+w-29, cy, 13, p.body)
			tw = x + w - 34 - bw - tx
		}
		if r.detail != "" {
			p.t(r.title, tx, cy-10, tw, 14, p.ink, false)
			p.t(r.detail, tx, cy+11, tw, 12, p.secondary, false)
		} else {
			p.t(r.title, tx, cy, tw, 14, p.ink, false)
		}
		y += heights[i]
	}
	return y + 31
}

var themeNames = []string{"跟随系统", "浅色", "深色"}
var modeNames = []string{"仅提醒我", "自动下载，下次启动时安装", "自动下载，空闲时重启速传"}

func (v *screen) hasUpdate() bool {
	return v.version.Stage == "available" || v.version.Stage == "ready"
}
func (v *screen) settings(p *paint, x, w int) {
	p.t("应用设置", x, 98, w, 23, p.ink, true)
	p.divider(x, 167, w)
	tx := x
	for i, key := range []string{"general", "sync", "updates", "about"} {
		name := []string{"通用", "同步与缓存", "软件更新", "关于速传"}[i]
		width := len([]rune(name)) * 14
		col := p.secondary
		if p.hit("tab:"+key, tx-6, 128, width+12, 40) {
			col = p.ink
		}
		if v.tab == key {
			col = p.blue
			p.box(tx, 166, width, 2, 0, col)
		}
		p.t(name, tx, 146, width+9, 14, col, key == v.tab)
		if key == "updates" && v.hasUpdate() && v.tab != key {
			p.dot(tx+width+4, 137, 3, p.blue)
		}
		tx += width + 21
	}
	c := v.cfg
	switch v.tab {
	case "general":
		y := p.group("启动与运行", x, 203, w,
			setting{"auto", "开机自动启动", "登录 Windows 后在托盘运行", "power", v.auto, ""},
			setting{"tray", "关闭窗口后继续运行", "从系统托盘重新打开速传", "monitor", c.Tray, ""},
			setting{"reconnect", "自动重连", "设备恢复在线时重新建立连接", "refresh", c.Reconnect, ""},
			setting{"notice", "文件传输完成时通知我", "", "bell", c.Notify, ""})
		y = p.group("外观", x, y, w, setting{"theme", "应用主题", "", "theme", false, themeNames[c.Theme]})
		p.button("my2", "编辑本机", x, y-9, 104, false)
		p.button("exit", "退出速传", x+w-105, y-9, 105, false)
	case "sync":
		rows := []setting{}
		for i, k := range kindIDs {
			rows = append(rows, setting{k, kindNames[i], "", "", v.toggles()[i], ""})
		}
		rows = append(rows, setting{"png", "将截图与图片作为 PNG 文件粘贴", "粘贴至桌面或文件夹时生效", "", c.PNG, ""})
		y := p.group("同步内容", x, 200, w, rows...)
		p.group("临时缓存", x, y, w,
			setting{"quota", "缓存目标容量", "当前剪贴板可暂时超出，下载时预留 1 GB", "", false, pretty(int64(c.CacheMB) << 20)},
			setting{"days", "自动清理", "", "", false, fmt.Sprintf("%d 天后", c.Days)},
			setting{"purge", "已用 " + pretty(v.cache), "保留正在使用的内容和已粘贴的文件", "", false, "立即清理"})
	case "updates":
		v.updates(p, x, w)
	case "about":
		p.box(x, 187, w, 75, 11, p.soft)
		p.logo(x+17, 206, 36)
		p.t("速传", x+68, 214, w-210, 17, p.ink, true)
		p.t("Windows x64  ·  "+update.Version, x+68, 238, w-198, 12, p.secondary, false)
		p.button("tab:updates", "软件更新", x+w-113, 207, 96, false)
		y := p.group("使用方式", x, 295, w,
			setting{"info", "文字、表格和图片", "同步文字、常用格式和表格，粘贴时自动适配。", "text", false, ""},
			setting{"info", "截图", "可粘贴为图片，也可在桌面生成 PNG 文件。", "picture", false, ""},
			setting{"info", "文件与文件夹", "粘贴时传输。聊天或上传前可在传输记录中准备文件。", "folder", false, ""})
		p.icon("shield", x+9, y, 16, p.green)
		p.t("仅与已配对的电脑直连。敏感内容可先暂停同步。", x+25, y, w-155, 13, p.secondary, false)
		p.link("notices", "第三方软件声明", x+w-117, y, 117)
	}
}
func (v *screen) updates(p *paint, x, w int) {
	s := v.version
	c := v.cfg
	title := "速传 " + update.Version
	sub := "Windows x64    ·    试用版"
	key, label := "check", "检查更新"
	extra, more := "notes", "版本说明"
	switch s.Stage {
	case "checking":
		title = "正在检查更新"
		sub = "正在向已配对的局域网设备查询版本"
		key = "cancelupdate"
		label = "取消检查"
		extra = ""
	case "verify":
		title = "正在验证更新包"
		sub = "正在核对发布签名和文件摘要"
		key = ""
		label = "验证中"
		extra = ""
	case "download":
		title = "正在下载 " + s.Candidate.Manifest.Version
		sub = fmt.Sprintf("局域网直连   ·   %d%%", s.Percent)
		key = "cancelupdate"
		label = "取消下载"
		extra = ""
	case "current":
		title = "未发现新版本"
		sub = "已连接的电脑中没有更高版本"
	case "available":
		title = "发现新版本 " + s.Candidate.Manifest.Version
		sub = "当前 " + update.Version + "    ·    " + pretty(s.Candidate.Manifest.Size)
		key = "download"
		label = "下载更新"
		more = "更新内容"
	case "ready":
		title = "更新已就绪"
		sub = "版本 " + s.Candidate.Manifest.Version + " 已通过签名校验"
		key = "install"
		label = "重启速传并更新"
		more = "更新内容"
		if v.waiting {
			title = "等待空闲后更新"
			sub = "请等待传输结束，或复制新内容以替换待粘贴的文件"
			key = "defer"
			label = "下次启动再安装"
		}
	case "error":
		title = "更新未完成"
		sub = s.Message
		label = "重新检查"
		more = "更新记录"
		extra = "uphistory"
	default:
		if s.Message != "" {
			sub = s.Message
		}
	}
	p.wideBanner(x, 185, w, 145, true)
	p.t(title, x+24, 222, w-227, 22, p.ink, true)
	p.t(sub, x+24, 253, w-232, 13, p.body, false)
	if s.Stage == "download" {
		p.box(x+24, 269, 210, 4, 2, p.line)
		p.box(x+24, 269, s.Percent*210/100, 4, 2, p.blue)
	}
	bw := max(107, len([]rune(label))*14+31)
	p.button(key, label, x+24, 275, bw, true)
	if extra != "" {
		p.link(extra, more, x+28+bw, 293, 78)
	}
	y := p.group("自动更新", x, 355, w,
		setting{"checkauto", "自动检查更新", first("启动、设备上线时及每 6 小时检查", "仅在手动检查时查找新版本", c.Check), "refresh", c.Check, ""},
		setting{"policy", "发现新版本后", "", "download", false, modeNames[c.AutoMode]})
	sharing := "可导入通用包或单平台签名包"
	if s.Shared && c.Share {
		sharing = "允许其他电脑获取本机的 " + update.Version + " 更新包"
	}
	if s.MacRelay != "" {
		sharing = "已备好 Mac " + s.MacRelay + " 更新包"
		if s.Shared {
			sharing = "Windows " + update.Version + "  ·  macOS " + s.MacRelay
		}
	}
	y = p.group("局域网分发", x, y-9, w,
		setting{"import", "从本机导入", "导入一个通用包，Windows 和 Mac 自动选择各自版本", "drive", false, "导入更新包"},
		setting{"share", "向已配对设备分享更新包", sharing, "devices", c.Share, ""})
	info := "当前版本 " + update.Version + "    ·    仅局域网"
	if !s.Checked.IsZero() {
		info = "上次检查   " + s.Checked.Format("15:04") + "    ·    " + info
	}
	p.icon("shield", x+8, y-4, 16, p.secondary)
	p.t(info, x+23, y-4, w-136, 12, p.secondary, false)
	p.link("uphistory", "更新记录", x+w-82, y-4, 84)
}
func (v *screen) trayHeight() int {
	h := 619 - 36*(3-max(1, min(3, len(v.peers))))
	if len(v.peers) > 3 {
		h += 32
	}
	if v.hasUpdate() {
		h += 36
	}
	return h
}
func (v *screen) tray(p *paint) {
	w := p.W
	p.box(0, 0, w, p.H, 0, p.rail)
	p.logo(18, 20, 23)
	p.t("速传", 50, 31, 156, 16, p.ink, true)
	for i, k := range []string{"page:settings", "hide"} {
		x := w - 76 + 32*i
		if p.hit(k, x-2, 16, 30, 30) {
			p.box(x-2, 16, 30, 30, 6, p.selected)
		}
		p.icon([]string{"settings", "close"}[i], x+13, 31, 18, p.secondary)
	}
	title, sub := v.status()
	p.box(17, 60, w-34, 66, 10, p.sky)
	p.dot(33, 82, 4, p.green)
	p.t(title, 44, 82, w-170, 14, p.ink, true)
	if v.online() > 0 && !v.cfg.Paused {
		sub = fmt.Sprintf("已连接 %d 台设备", v.online())
	}
	p.t(sub, 29, 104, w-163, 12, p.secondary, false)
	p.button("pause", first("恢复同步", "暂停同步", v.cfg.Paused), w-135, 76, 105, false)
	y := 154
	if v.hasUpdate() {
		p.link("tab:updates", "软件更新  ·  "+v.version.Candidate.Manifest.Version+"  ›", 18, y, w-36)
		y += 36
	}
	p.t("我的设备", 18, y, 130, 14, p.ink, true)
	p.link("add", "＋ 添加设备", w-101, y, 89)
	y += 34
	for i, d := range v.peers {
		if i >= 3 {
			break
		}
		if p.hit("peer:"+d.ID, 17, y-17, w-34, 34) {
			p.box(17, y-17, w-34, 34, 7, p.selected)
		}
		p.computer(20, y-11, 29, laptop(d.Name), !d.Online())
		p.t(d.Name, 58, y, w-164, 13, p.ink, false)
		p.state(d, w-83, y)
		p.icon("right", w-28, y, 14, p.secondary)
		y += 36
	}
	if len(v.peers) == 0 {
		p.t("还没有配对设备", 20, y, w-45, 13, p.secondary, false)
		y += 36
	}
	if len(v.peers) > 3 {
		p.link("page:devices", fmt.Sprintf("全部 %d 台  ›", len(v.peers)), 16, y, 82)
		y += 32
	}
	p.t("同步内容", 19, y+4, 156, 12, p.secondary, true)
	y += 36
	for i, name := range kindNames {
		p.icon(kindIcons[i], 34, y, 26, p.ink)
		p.t(name, 59, y, w-140, 13, p.body, false)
		p.toggle(kindIDs[i], w-56, y, v.toggles()[i], rect{17, y - 19, w - 34, 39})
		y += 42
	}
	p.t("最近活动", 19, y, 164, 12, p.secondary, true)
	y += 31
	if len(v.rows) == 0 {
		p.t("暂无活动", 20, y, 155, 13, p.secondary, false)
	}
	for i, r := range v.rows {
		if i >= 2 {
			break
		}
		p.hit("row:"+r.Key, 17, y-16, w-34, 32)
		p.icon(iconFor(r.Label), 31, y, 21, p.ink)
		p.t(first("发往 ", "来自 ", r.Out)+r.Name+" · "+r.Label, 51, y, w-147, 13, p.body, false)
		p.right(age(r.At), w-86, y, 66, 12, p.secondary)
		y += 32
	}
	p.divider(17, p.H-63, w-34)
	p.button("show", "打开主窗口", 18, p.H-50, 120, true)
	p.link("exit", "退出速传", w-100, p.H-32, 90)
}
