//go:build windows && amd64

package ui

import (
	"fmt"
	"strconv"
	"strings"

	"suchuan/internal/update"
)

func dialogHeight(modal string) int {
	switch modal {
	case "welcome":
		return 416
	case "peer":
		return 463
	case "add":
		return 455
	case "verify":
		return 386
	case "my":
		return 300
	case "row", "security":
		return 360
	case "manual":
		return 275
	case "uphistory":
		return 430
	case "theme", "quota", "days", "policy":
		return 295
	case "notes":
		return 245
	}
	return 208
}
func (v *screen) editBounds(w, h int) (rect, bool) {
	x := (w-422)/2 + 24
	y := (h - dialogHeight(v.modal)) / 2
	switch v.modal {
	case "manual":
		return rect{x + 2, y + 123, 369, 34}, true
	case "my", "peer":
		return rect{x + 2, y + 178, 369, 34}, true
	case "welcome":
		return rect{x + 2, y + 236, 369, 34}, true
	}
	return rect{}, false
}
func (p *paint) message(x, y, w int, s string) {
	p.box(x, y, w, 61, 9, p.soft)
	p.icon("shield", x+19, y+22, 16, p.secondary)
	p.text = append(p.text, label{s, rect{x + 36, y + 11, w - 47, 46}, 13, false, p.body, 8})
}
func (p *paint) detail(k, v string, x, y, w int) {
	p.t(k, x, y, 110, 13, p.secondary, false)
	p.right(v, x+116, y, w-116, 13, p.body)
}
func (v *screen) dialog(p *paint) {
	w, h := 422, dialogHeight(v.modal)
	x, y := (p.W-w)/2, (p.H-h)/2
	for i := 7; i > 0; i-- {
		p.DrawRoundedRectangle(float64(x-i), float64(y-i+4), float64(w+2*i), float64(h+2*i), 16)
		p.SetRGBA(.02, .09, .21, .025)
		p.Fill()
	}
	p.panel(x, y, w, h, 15, p.paper, p.line)
	x += 24
	w -= 48
	if p.hit("dismiss", x+w-25, y+14, 30, 30) {
		p.box(x+w-25, y+14, 30, 30, 6, p.soft)
	}
	p.icon("close", x+w-10, y+29, 17, p.secondary)
	title := func(s string) { p.t(s, x, y+31, w-32, 17, p.ink, true) }
	ok := func(id, s string) { p.button(id, s, x+w-93, y+h-57, 93, true) }
	cancel := func() { p.button("dismiss2", "取消", x+w-184, y+h-57, 80, false) }
	switch v.modal {
	case "welcome":
		title("欢迎使用速传")
		p.wideBanner(x, y+63, w, 101, false)
		p.logo(x+23, y+89, 46)
		p.t("给本机取个名字，方便其他电脑在局域网中识别。", x, y+186, w, 13, p.body, false)
		p.t("本机名称", x, y+217, w, 13, p.body, false)
		p.t("开机自动启动", x, y+311, w-60, 14, p.body, false)
		p.toggle("auto", x+w-36, y+311, v.auto, rect{x, y + 290, w, 42})
		p.button("later", "稍后配对", x+w-199, y+h-57, 94, false)
		ok("welcomeSave", "添加设备")
	case "add", "manual":
		title("添加设备")
		for i, k := range []string{"add", "manual"} {
			tx := x + 90*i
			c := p.secondary
			if v.modal == k {
				p.box(tx, y+94, 71, 2, 0, p.blue)
				c = p.blue
			}
			p.hit(k, tx, y+56, 84, 40)
			p.t([]string{"附近设备", "手动输入 IP"}[i], tx, y+74, 86, 14, c, v.modal == k)
		}
		if v.modal == "manual" {
			p.t("输入对方电脑的局域网 IPv4 地址", x, y+182, w, 13, p.secondary, false)
			cancel()
			ok("pairManual", "下一步")
		} else {
			p.t(fmt.Sprintf("发现 %d 台可配对设备", len(v.near)), x, y+120, w-80, 13, p.secondary, false)
			p.link("refresh", "刷新", x+w-58, y+120, 58)
			start := pageStart(v.nearOffset, 3, len(v.near))
			for i, d := range v.near[start:] {
				if i >= 3 {
					break
				}
				p.peerRow(d, "pair:"+d.ID, x, y+145+i*78, w, true)
			}
			if len(v.near) == 0 {
				p.empty("正在查找附近设备，也可以手动输入 IP", x, y+149, w, 118)
				p.t("在另一台电脑上打开速传，并允许专用网络访问。", x, y+307, w, 13, p.body, false)
				p.button("manual2", "手动输入 IP", x, y+339, 112, true)
			}
			p.pager(x+w-148, y+398, start, 3, len(v.near), "near")
			p.t("本机地址    "+v.ip, x, y+420, w, 13, p.secondary, false)
		}
	case "verify":
		title("核对配对码")
		a := v.pair
		if a == nil {
			return
		}
		p.t("请确认另一台电脑上的六位数字与这里一致。", x, y+74, w, 13, p.body, false)
		p.box(x, y+105, w, 148, 10, p.soft)
		p.computer(x+23, y+123, 51, laptop(a.Peer.Name), false)
		p.t(a.Peer.Name, x+91, y+135, w-109, 15, p.ink, true)
		p.t(ip(a.Peer.Addr), x+91, y+158, w-109, 13, p.secondary, false)
		p.center(a.Code[:3]+"  "+a.Code[3:], x+15, y+211, w-30, 31, p.blue, true)
		p.t(first("本机已确认，等待对方确认…", "配对后允许双方同步文字、图片和文件。", a.Waiting), x, y+285, w, 13, p.secondary, false)
		cancel()
		if a.Waiting {
			ok("", "已确认")
		} else {
			ok("agree", "数字一致")
		}
	case "my", "peer":
		mine := v.modal == "my"
		title(first("本机信息", "设备详情", mine))
		name, addr := v.name, "Windows  ·  "+v.ip
		tx, rx, online := true, true, true
		if !mine {
			for _, d := range v.peers {
				if d.ID == v.selected {
					name = d.Name
					addr = peerAddress(d)
					tx = d.Send
					rx = d.Receive
					online = d.Online()
					break
				}
			}
		}
		p.box(x, y+59, w, 74, 11, p.soft)
		p.computer(x+15, y+77, 49, laptop(name), !online)
		p.t(name, x+79, y+84, w-148, 14, p.ink, true)
		p.t(addr, x+79, y+107, w-100, 12, p.secondary, false)
		p.right(first("在线", "离线", online), x+w-75, y+96, 60, 12, p.green)
		p.t(first("本机名称", "设备备注", mine), x, y+156, 176, 13, p.body, false)
		if !mine {
			p.group("", x, y+211, w, setting{"tx", "允许发送", "从本机同步到此设备", "out", tx, ""}, setting{"rx", "允许接收", "从此设备同步到本机", "in", rx, ""})
			p.t(first("已配对 · 加密直连", "设备离线，配对关系已保留", online), x, y+381, w-118, 12, p.secondary, false)
			if !online {
				p.link("reconnectPeer", "重新连接", x+w-86, y+381, 86)
			}
			p.button("delete", "移除设备", x, y+h-57, 103, false)
		}
		ok("rename", "完成")
	case "row":
		title("传输详情")
		for _, r := range v.rows {
			if r.Key == v.selected {
				p.box(x, y+61, w, 61, 10, p.soft)
				p.icon(iconFor(r.Label), x+31, y+91, 30, p.body)
				p.t(r.Label, x+61, y+91, 155, 15, p.ink, true)
				p.right(r.Status, x+w-137, y+91, 122, 13, p.blue)
				p.detail("传输方向", first("发往 ", "来自 ", r.Out)+r.Name, x, y+152, w)
				p.detail("内容大小", pretty(r.Size), x, y+184, w)
				p.detail("时间", r.At.Format("15:04:05"), x, y+216, w)
				p.detail("传输方式", "局域网直连 · 已加密", x, y+248, w)
				switch r.Status {
				case "传输中":
					p.t(pretty(r.Done)+" / "+pretty(r.Size), x, y+320, w-118, 13, p.blue, false)
					p.button("cancel-transfer", "取消传输", x+w-105, y+301, 105, false)
				case "空间不足":
					p.message(x, y+273, w, "请清理缓存磁盘，需留出下载空间和 1 GB 余量。")
				case "需升级":
					p.message(x, y+273, w, "此清单较大或路径较长，请先将对方更新至 0.1.3 或更高版本。")
				case "可粘贴", "待准备":
					p.message(x, y+273, w, "保持来源设备在线，在接收端直接粘贴。大文件发往聊天或网页前，可先在传输记录中点「准备文件」。")
				case "已中断":
					p.message(x, y+273, w, "请确认对方仍在线，原文件没有移走或修改，然后重新复制。")
				default:
					ok("dismiss2", "关闭")
				}
				return
			}
		}
		p.t("该活动记录已清除。", x, y+89, w, 14, p.secondary, false)
	case "security":
		title("连接与隐私")
		p.detail("已连接", fmt.Sprintf("%d 台配对设备", v.online()), x, y+82, w)
		p.detail("设备发现", "局域网自动发现", x, y+116, w)
		p.detail("传输加密", "点对点直连  ·  TLS 1.3", x, y+150, w)
		p.detail("设备验证", "核对配对码与设备公钥", x, y+184, w)
		p.message(x, y+215, w, "仅同步到已授权电脑。传输记录不保存剪贴板正文、图片预览或文件路径。")
		ok("page:devices", "管理设备")
	case "notes":
		s := v.version.Candidate.Manifest
		title("版本说明")
		if s.Version == "" {
			s.Version = update.Version
			s.Notes = "通过 GitHub Releases 检查并下载新版，安装前验证发布签名与文件摘要。"
		}
		p.t("速传 "+s.Version, x, y+76, w, 16, p.blue, true)
		p.message(x, y+105, w, s.Notes)
		ok("dismiss2", "关闭")
	case "uphistory":
		title("更新记录")
		j := 0
		for _, row := range v.logs {
			if strings.HasPrefix(row.Message, "软件更新") && j < 8 {
				p.t(row.At.Format("15:04:05"), x, y+79+j*36, 71, 12, p.secondary, false)
				p.t(strings.TrimPrefix(row.Message, "软件更新 · "), x+75, y+79+j*36, w-75, 13, p.body, false)
				j++
			}
		}
		if j == 0 {
			p.empty("本次运行尚无更新记录", x, y+69, w, 118)
		}
		ok("dismiss2", "关闭")
	case "policy", "days", "quota", "theme":
		title(map[string]string{"theme": "应用主题", "policy": "发现新版本后", "quota": "缓存目标容量", "days": "清理期限"}[v.modal])
		options := map[string][]string{"theme": themeNames, "policy": modeNames, "quota": {"256 MB", "1 GB", "2 GB", "4 GB"}, "days": {"1 天后", "3 天后", "7 天后"}}[v.modal]
		for i, s := range options {
			top := y + 62 + 52*i
			id := "choose:" + strconv.Itoa(i)
			if p.hit(id, x, top, w, 48) {
				p.box(x, top, w, 48, 8, p.selected)
			}
			p.t(s, x+14, top+24, w-52, 14, p.body, false)
			p.icon("right", x+w-18, top+24, 14, p.secondary)
		}
	default:
		t := map[string]string{"clearhistory": "清空传输记录", "clearlogs": "清空诊断日志", "delete": "移除设备", "exit": "退出速传", "conflict": "检测到正在运行的试用版", "connecting": "正在请求配对"}[v.modal]
		title(t)
		message := map[string]string{
			"clearhistory": "清除本次运行的历史状态。正在传输的任务和已粘贴的文件会保留。",
			"clearlogs":    "清除本次运行的诊断日志，不影响配对关系。",
			"delete":       "撤销这台设备的访问权限，停止传输。再次使用时需要重新配对。",
			"exit":         "退出后将停止同步，当前传输会中断。已经配对的设备会保留。",
			"connecting":   "正在建立加密连接，请在双方电脑上核对配对码。",
			"conflict":     "请先退出旧的 clipboard-agent，再恢复同步。避免两套程序相互回传。",
		}[v.modal]
		p.message(x, y+64, w, message)
		if v.modal == "connecting" || v.modal == "conflict" {
			ok("dismiss2", "知道了")
		} else {
			cancel()
			ok("confirm", "确认")
		}
	}
	if r, ok := v.editBounds(p.W, p.H); ok {
		p.panel(r.X-2, r.Y-2, r.W+4, r.H+4, 7, p.field, p.line)
	}
}
