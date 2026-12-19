//go:build windows && amd64

package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"suchuan/internal/clip"
	"suchuan/internal/core"
	"suchuan/internal/lan"
	"suchuan/internal/update"
)

const (
	wmDestroy   = 2
	wmSize      = 5
	wmActivate  = 6
	wmPaint     = 15
	wmClose     = 16
	wmErase     = 20
	wmKeyDown   = 0x100
	wmTimer     = 0x113
	wmMoveMouse = 0x200
	wmPress     = 0x201
	wmRelease   = 0x202
	wmTray      = 0x8001
	wmPair      = 0x8002
	wmShowApp   = 0x8003
	className   = "Suchuan.Native.App.v1"
	runKey      = `Software\Microsoft\Windows\CurrentVersion\Run`
)

var (
	moveMem      = kernel.NewProc("RtlMoveMemory")
	createWindow = user.NewProc("CreateWindowExW")
	defproc      = user.NewProc("DefWindowProcW")
	destroy      = user.NewProc("DestroyWindow")
	show         = user.NewProc("ShowWindow")
	post         = user.NewProc("PostMessageW")
	foreground   = user.NewProc("SetForegroundWindow")
	setpos       = user.NewProc("SetWindowPos")
	inval        = user.NewProc("InvalidateRect")
	begin        = user.NewProc("BeginPaint")
	end          = user.NewProc("EndPaint")
	getrect      = user.NewProc("GetClientRect")
	send         = user.NewProc("SendMessageW")
	cursor       = user.NewProc("LoadCursorW")
	notify       = windows.NewLazySystemDLL("shell32.dll").NewProc("Shell_NotifyIconW")
	winDPI       = user.NewProc("GetDpiForWindow")
	setAttr      = windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")
	activeApp    *app
)

type windowClass struct {
	Size, Style                   uint32
	Proc                          uintptr
	Extra, ExtraWin               int32
	Instance, Icon, Cursor, Brush uintptr
	Menu, Name                    *uint16
	Small                         uintptr
}
type painterInfo struct {
	DC              uintptr
	Erase           int32
	Area            winRect
	Restore, Update int32
	Reserved        [32]byte
}
type point struct{ X, Y int32 }
type notifyData struct {
	Size               uint32
	Window             uintptr
	ID, Flags, Message uint32
	Icon               uintptr
	Tip                [128]uint16
	State, StateMask   uint32
	Info               [256]uint16
	Timeout            uint32
	Title              [64]uint16
	InfoFlags          uint32
	Guid               windows.GUID
	Balloon            uintptr
}
type window struct {
	h                     uintptr
	scale                 float64
	areas                 []hit
	hover, focus, pressed string
}
type app struct {
	engine *core.Engine
	screen
	main, pop                      window
	instance, icon, edit, editFont uintptr
	taskMsg                        uint32
	editID                         string
	lastMark                       string
	toastEnd                       time.Time
	updateAt                       time.Time
	manualInstall, delayed         bool
	trayVisible                    bool
	initial                        bool
	tick                           int
	previousDone                   map[string]bool
}

//go:uintptrescapes
func ucall(n string, args ...uintptr) uintptr { r, _, _ := user.NewProc(n).Call(args...); return r }
func msgBox(message string) {
	s, title := str(message), str("速传")
	ucall("MessageBoxW", 0, uintptr(unsafe.Pointer(s)), uintptr(unsafe.Pointer(title)), 0x10)
	runtime.KeepAlive(s)
	runtime.KeepAlive(title)
}
func Error(s string) { msgBox(s) }
func OldAgent() bool {
	h, e := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if e != nil {
		return false
	}
	defer windows.CloseHandle(h)
	p := windows.ProcessEntry32{}
	p.Size = uint32(unsafe.Sizeof(p))
	for e = windows.Process32First(h, &p); e == nil; e = windows.Process32Next(h, &p) {
		s := strings.ToLower(windows.UTF16ToString(p.ExeFile[:]))
		if s == "clipboard-agent.exe" || s == "速传-加入局域网.exe" {
			return true
		}
	}
	return false
}
func isDark() bool {
	k, e := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if e != nil {
		return false
	}
	defer k.Close()
	v, _, e := k.GetIntegerValue("AppsUseLightTheme")
	return e == nil && v == 0
}
func autoStart() bool {
	k, e := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if e != nil {
		return false
	}
	defer k.Close()
	_, _, e = k.GetStringValue("Suchuan")
	return e == nil
}
func setAuto(on bool) error {
	k, _, e := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if e != nil {
		return e
	}
	defer k.Close()
	if !on {
		return k.DeleteValue("Suchuan")
	}
	path, e := os.Executable()
	if e != nil {
		return e
	}
	return k.SetStringValue("Suchuan", `"`+path+`" --tray`)
}
func WorkArea() winRect {
	var r winRect
	if ucall("SystemParametersInfoW", 48, 0, uintptr(unsafe.Pointer(&r)), 0) == 0 {
		return winRect{0, 0, 1280, 800}
	}
	return r
}
func dpiscale(h uintptr) float64 {
	dpi := uintptr(96)
	if winDPI.Find() == nil && h != 0 {
		dpi, _, _ = winDPI.Call(h)
	} else if f := user.NewProc("GetDpiForSystem"); f.Find() == nil {
		dpi, _, _ = f.Call()
	}
	return max(.9, float64(dpi)/96)
}
func create(a *app, tray bool) (uintptr, error) {
	title, cl := str("速传"), str(className)
	area := WorkArea()
	sw, sh := int(area.Right-area.Left), int(area.Bottom-area.Top)
	sc := dpiscale(0)
	w, h := min(sw, int(1024*sc)), min(sh, int(718*sc))
	ex, style := uintptr(0x40000), uintptr(0x82cf0000)
	// Custom non-client area with normal Windows taskbar, sizing and snapping.
	if tray {
		ex = 0x88
		style = 0x80000000
		title = str("速传托盘")
		w = int(354 * sc)
		h = int(622 * sc)
	}
	r, _, e := createWindow.Call(ex, uintptr(unsafe.Pointer(cl)), uintptr(unsafe.Pointer(title)), style, uintptr(int(area.Left)+(sw-w)/2), uintptr(int(area.Top)+(sh-h)/2), uintptr(w), uintptr(h), 0, 0, a.instance, 0)
	runtime.KeepAlive(title)
	runtime.KeepAlive(cl)
	if r == 0 {
		return 0, e
	}
	corner := uint32(2)
	setAttr.Call(r, 33, uintptr(unsafe.Pointer(&corner)), 4)
	return r, nil
}
func (a *app) trayIcon(action uintptr, balloon string) bool {
	n := notifyData{Window: a.main.h, ID: 1, Flags: 7, Message: wmTray, Icon: a.icon}
	n.Size = uint32(unsafe.Sizeof(n))
	text := "速传 · " + fmt.Sprintf("%d 台设备在线", a.online())
	if a.cfg.Paused {
		text = "速传 · 同步已暂停"
	}
	s, _ := windows.UTF16FromString(text)
	copy(n.Tip[:], s)
	if balloon != "" {
		n.Flags |= 0x10
		n.InfoFlags = 1
		t, _ := windows.UTF16FromString("速传")
		copy(n.Title[:], t)
		info, _ := windows.UTF16FromString(balloon)
		copy(n.Info[:], info)
	}
	r, _, _ := notify.Call(action, uintptr(unsafe.Pointer(&n)))
	return r != 0
}
func (a *app) refreshData() {
	a.cfg = a.engine.Settings()
	a.cache = a.engine.CacheUsed()
	a.canPrepare = a.engine.CanPrepare()
	a.prepared = a.engine.PreparedDir() != ""
	a.preparing = a.engine.Preparing()
	a.name = a.engine.Node.Name()
	a.peers = a.engine.Node.List(false)
	a.near = a.engine.Node.List(true)
	a.pair = a.engine.Node.Question()
	a.rows, a.logs = a.engine.Snapshot()
	a.version = a.engine.Updates.State()
	if a.pair != nil && a.modal != "verify" {
		a.modal = "verify"
		a.bring()
	} else if a.pair == nil && a.modal == "verify" {
		a.modal = ""
		a.flash("请在「我的设备」中查看配对状态")
	}
}
func (a *app) invalidate() {
	if a.main.h != 0 {
		inval.Call(a.main.h, 0, 0)
	}
	if a.trayVisible {
		inval.Call(a.pop.h, 0, 0)
	}
}
func (a *app) flash(s string) {
	a.toast = s
	a.toastEnd = time.Now().Add(2700 * time.Millisecond)
	a.invalidate()
}
func (a *app) bring() {
	a.hideTray()
	show.Call(a.main.h, 9)
	foreground.Call(a.main.h)
}
func (a *app) hideTray() {
	if a.trayVisible {
		a.trayVisible = false
		show.Call(a.pop.h, 0)
	}
}
func (a *app) toggleTray() {
	if a.trayVisible {
		a.hideTray()
		return
	}
	a.placeTray()
}
func (a *app) placeTray() {
	area := WorkArea()
	height := float64(a.trayHeight())
	s := min(dpiscale(a.main.h), float64(area.Bottom-area.Top-22)/height)
	w, h := int(354*s), int(height*s)
	x, y := int(area.Right)-w-12, int(area.Bottom)-h-12
	a.trayVisible = true
	a.pop.hover = ""
	a.pop.scale = s
	setpos.Call(a.pop.h, ^uintptr(0), uintptr(x), uintptr(y), uintptr(w), uintptr(h), 0x40)
	foreground.Call(a.pop.h)
	a.invalidate()
}
func (a *app) timer() {
	if !a.initial {
		return
	}
	a.tick++
	if a.tick%80 == 0 {
		a.ip = lan.LocalIP()
	}
	if time.Now().After(a.toastEnd) {
		a.toast = ""
	}
	count, pause, stage := a.online(), a.cfg.Paused, a.version.Stage
	previousHeight := a.trayHeight()
	a.refreshData()
	if a.trayVisible && a.trayHeight() != previousHeight {
		a.placeTray()
	}
	if count != a.online() || pause != a.cfg.Paused {
		a.trayIcon(1, "")
	}
	if stage != a.version.Stage && a.hasUpdate() {
		a.trayIcon(1, "发现可用更新，请在应用设置中查看。")
	}
	for _, r := range a.rows {
		if r.Status == "已传完" && !a.previousDone[r.Key] {
			a.previousDone[r.Key] = true
			if a.cfg.Notify && time.Since(r.At) < 24*time.Hour {
				a.trayIcon(1, "文件已传完，校验通过。")
			}
		}
	}
	if a.modal == "" && a.version.Stage == "ready" && !a.delayed && (a.manualInstall || a.cfg.AutoMode == 2) {
		a.waiting = a.engine.Busy()
		if !a.waiting && (a.manualInstall || a.engine.Idle()) {
			a.install()
			return
		}
	}
	stamp := fmt.Sprint(a.cfg, a.name, a.peers, a.near, a.version, a.modal, a.toast, a.oldAgent, a.offset, a.page, a.tab, len(a.logs), len(a.rows), a.waiting, a.pair, time.Now().Minute())
	if len(a.logs) > 0 {
		stamp += a.logs[0].At.String()
	}
	for _, r := range a.rows {
		if r.Status == "传输中" {
			stamp += fmt.Sprint(r.Done)
		} else {
			stamp += r.Status
		}
	}
	if stamp != a.lastMark {
		a.lastMark = stamp
		a.invalidate()
	}
}
func (a *app) install() {
	if !a.engine.LockForUpdate() {
		a.waiting = true
		a.manualInstall = true
		return
	}
	if e := a.engine.Updates.Prepare(ucall("IsWindowVisible", a.main.h) == 0); e != nil {
		a.engine.Unlock()
		a.delayed = true
		a.waiting = false
		a.manualInstall = false
		a.flash("无法启动更新，请检查程序目录写入权限")
		return
	}
	destroy.Call(a.main.h)
}
func (a *app) draw(h uintptr) {
	var ps painterInfo
	dc, _, _ := begin.Call(h, uintptr(unsafe.Pointer(&ps)))
	defer end.Call(h, uintptr(unsafe.Pointer(&ps)))
	var r winRect
	getrect.Call(h, uintptr(unsafe.Pointer(&r)))
	if r.Right <= 0 || r.Bottom <= 0 || !a.initial {
		return
	}
	w := &a.main
	tray := h == a.pop.h
	if tray {
		w = &a.pop
	} else {
		w.scale = min(dpiscale(h), float64(r.Right)/835, float64(r.Bottom)/704)
		a.maximized = ucall("IsZoomed", h) != 0
	}
	colors := light
	if a.cfg.Theme == 2 || a.cfg.Theme == 0 && isDark() {
		colors = dark
	}
	p := newPaint(int(r.Right), int(r.Bottom), w.scale, colors)
	p.hover = w.hover
	p.focus = w.focus
	a.screen.paint(p, tray)
	w.areas = p.hits
	p.render(dc)
	if !tray {
		a.syncEdit(p)
	}
}
func (a *app) noEdit() {
	if a.edit != 0 {
		destroy.Call(a.edit)
		a.edit = 0
		deleteObject.Call(a.editFont)
		a.editFont = 0
		a.editID = ""
	}
}
func (a *app) syncEdit(p *paint) {
	r, yes := a.editBounds(p.W, p.H)
	if !yes {
		a.noEdit()
		return
	}
	if a.editID != a.modal {
		a.noEdit()
		s := a.name
		if a.modal == "manual" {
			s = ""
		} else if a.modal == "peer" {
			if d, ok := a.engine.Node.Peer(a.selected); ok {
				s = d.Name
			}
		}
		class, value := str("EDIT"), str(s)
		a.edit, _, _ = createWindow.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(value)), 0x50010080, 0, 0, 0, 0, a.main.h, 100, a.instance, 0)
		runtime.KeepAlive(class)
		runtime.KeepAlive(value)
		a.editFont = font(p.px(14), false)
		send.Call(a.edit, 0x30, a.editFont, 1)
		send.Call(a.edit, 0xc5, 24, 0)
		send.Call(a.edit, 0xb1, 0, ^uintptr(0))
		ucall("SetFocus", a.edit)
		a.editID = a.modal
	}
	setpos.Call(a.edit, 0, uintptr(p.px(r.X+7)), uintptr(p.px(r.Y+6)), uintptr(p.px(r.W-14)), uintptr(p.px(24)), 0x14)
}
func (a *app) input() string {
	if a.edit == 0 {
		return ""
	}
	var buf [128]uint16
	ucall("GetWindowTextW", a.edit, uintptr(unsafe.Pointer(&buf[0])), 128)
	return strings.TrimSpace(windows.UTF16ToString(buf[:]))
}
func (w *window) find(l uintptr) string {
	if w.scale <= 0 {
		return ""
	}
	x, y := int(float64(int16(l))/w.scale), int(float64(int16(l>>16))/w.scale)
	for i := len(w.areas) - 1; i >= 0; i-- {
		h := w.areas[i]
		if h.in(x, y) {
			return h.id
		}
	}
	return ""
}
func (a *app) key(v uintptr) bool {
	w := &a.main
	if a.trayVisible {
		w = &a.pop
	}
	switch v {
	case 27:
		if a.trayVisible {
			a.hideTray()
		} else if a.modal != "" {
			a.action("dismiss")
		} else {
			show.Call(a.main.h, 0)
		}
		return true
	case 9:
		if len(w.areas) == 0 {
			return true
		}
		i := -1
		for j, r := range w.areas {
			if r.id == w.focus {
				i = j
				break
			}
		}
		step := 1
		if int16(ucall("GetKeyState", 16)) < 0 {
			step = -1
		}
		w.focus = w.areas[(i+step+len(w.areas))%len(w.areas)].id
		ucall("SetFocus", w.h)
		a.invalidate()
		return true
	case 13, 32:
		if a.edit != 0 && ucall("GetFocus") == a.edit {
			if v == 32 {
				return false
			}
			a.action(map[string]string{"manual": "pairManual", "welcome": "welcomeSave", "my": "rename", "peer": "rename"}[a.modal])
			return true
		}
		if w.focus != "" {
			a.action(w.focus)
			return true
		}
	}
	return false
}
func windowProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	a := activeApp
	if a != nil {
		t := &a.main
		tray := h == a.pop.h
		if tray {
			t = &a.pop
		}
		switch msg {
		case 0x83:
			return 0 // WM_NCCALCSIZE
		case 0x24:
			if !tray && l != 0 {
				var m [5]point
				area := WorkArea()
				m[1] = point{area.Right - area.Left, area.Bottom - area.Top}
				m[2] = point{area.Left, area.Top}
				m[3] = point{min(835, m[1].X), min(704, m[1].Y)}
				// Only update ptMaxSize, ptMaxPosition and ptMinTrackSize.
				moveMem.Call(l+unsafe.Sizeof(point{}), uintptr(unsafe.Pointer(&m[1])), 3*unsafe.Sizeof(point{}))
				return 0
			}
		case 0x84:
			if tray || !a.initial {
				return 1
			}
			var r winRect
			ucall("GetWindowRect", h, uintptr(unsafe.Pointer(&r)))
			x, y := int32(int16(l))-r.Left, int32(int16(l>>16))-r.Top
			ww, hh := r.Right-r.Left, r.Bottom-r.Top
			if !a.maximized {
				if y < 6 {
					if x < 7 {
						return 13
					}
					if x > ww-7 {
						return 14
					}
					return 12
				}
				if y > hh-6 {
					if x < 7 {
						return 16
					}
					if x > ww-7 {
						return 17
					}
					return 15
				}
				if x < 5 {
					return 10
				}
				if x > ww-5 {
					return 11
				}
			}
			if a.modal == "" && float64(y) < 54*t.scale && float64(x) < float64(ww)-240*t.scale {
				return 2
			}
			return 1
		case wmPaint:
			a.draw(h)
			return 0
		case wmErase:
			return 1
		case wmTimer:
			a.timer()
			return 0
		case wmMoveMouse:
			id := t.find(l)
			if t.hover != id {
				t.hover = id
				inval.Call(h, 0, 0)
			}
			if id != "" {
				cur, _, _ := cursor.Call(0, 32649)
				ucall("SetCursor", cur)
			}
			return 0
		case wmPress:
			t.pressed = t.find(l)
			t.focus = ""
			return 0
		case wmRelease:
			id := t.find(l)
			if id != "" && id == t.pressed {
				a.action(id)
			}
			t.pressed = ""
			return 0
		case wmSize:
			inval.Call(h, 0, 0)
			return 0
		case wmActivate:
			if tray && uint16(w) == 0 {
				a.hideTray()
			}
			return 0
		case wmTray:
			if l == 0x202 || l == 0x205 {
				a.toggleTray()
			} else if l == 0x203 || l == 0x405 {
				a.bring()
			}
			return 0
		case wmPairDone:
			if a.modal == "connecting" {
				a.modal = ""
				a.flash("无法建立配对连接，请检查地址和专用网络防火墙")
			}
			a.refreshData()
			a.invalidate()
			return 0
		case wmShowApp, wmPair:
			a.refreshData()
			a.bring()
			a.invalidate()
			return 0
		case wmClose:
			if tray {
				a.hideTray()
			} else {
				a.action("close")
			}
			return 0
		case wmDestroy:
			if !tray && h == a.main.h {
				a.trayIcon(2, "")
				ucall("PostQuitMessage", 0)
			}
			return 0
		case 0x2e0:
			if l != 0 && !tray {
				var r winRect
				moveMem.Call(uintptr(unsafe.Pointer(&r)), l, unsafe.Sizeof(r))
				setpos.Call(h, 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), 0x14)
			}
			return 0
		}
		if msg == a.taskMsg && msg != 0 && a.initial {
			a.trayIcon(0, "")
			return 0
		}
	}
	r, _, _ := defproc.Call(h, uintptr(msg), w, l)
	return r
}
func BringExisting() {
	cl := str(className)
	tt := str("速传")
	h := ucall("FindWindowW", uintptr(unsafe.Pointer(cl)), uintptr(unsafe.Pointer(tt)))
	if h != 0 {
		post.Call(h, wmShowApp, 0, 0)
	}
	runtime.KeepAlive(cl)
	runtime.KeepAlive(tt)
}
func (a *app) createWindows() error {
	if f := user.NewProc("SetProcessDpiAwarenessContext"); f.Find() == nil {
		f.Call(^uintptr(3))
	}
	a.instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	a.icon = ucall("LoadImageW", a.instance, 2, 1, 0, 0, 0x8040)
	if a.icon == 0 {
		a.icon = ucall("LoadIconW", 0, 32512)
	}
	name := str(className)
	wc := windowClass{Proc: syscall.NewCallback(windowProc), Name: name, Instance: a.instance, Icon: a.icon, Small: a.icon, Cursor: ucall("LoadCursorW", 0, 32512), Style: 3}
	wc.Size = uint32(unsafe.Sizeof(wc))
	if v, _, err := user.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc))); v == 0 {
		return err
	}
	runtime.KeepAlive(name)
	var err error
	a.main.h, err = create(a, false)
	if err != nil {
		return err
	}
	a.pop.h, err = create(a, true)
	if err != nil {
		return err
	}
	task := str("TaskbarCreated")
	a.taskMsg = uint32(ucall("RegisterWindowMessageW", uintptr(unsafe.Pointer(task))))
	runtime.KeepAlive(task)
	return nil
}
func Run(e *core.Engine, hidden, first bool, health string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	a := &app{engine: e, previousDone: map[string]bool{}}
	activeApp = a
	defer func() { activeApp = nil }()
	a.page = "home"
	a.tab = "general"
	// A pending package at this point could not be installed on startup.
	a.delayed = e.Updates.State().Stage == "ready"
	a.auto = autoStart()
	a.ip = lan.LocalIP()
	a.oldAgent = OldAgent()
	if first {
		a.modal = "welcome"
		hidden = false
	}
	if a.oldAgent {
		cfg := e.Settings()
		cfg.Paused = true
		if err := e.Set(cfg); err != nil {
			return err
		}
		a.modal = "conflict"
	}
	if err := a.createWindows(); err != nil {
		return err
	}
	var err error
	e.Node.OnPair = func() { post.Call(a.main.h, wmPair, 0, 0) }
	if err = e.Start(); err != nil {
		return fmt.Errorf("无法启动剪贴板或局域网服务。请检查端口 %d 是否被占用。%w", lan.Port, err)
	}
	defer e.Stop()
	a.refreshData()
	a.cache = e.CacheUsed()
	if !a.trayIcon(0, "") {
		return fmt.Errorf("无法创建速传托盘图标")
	}
	a.initial = true
	if health != "" {
		if err = e.Updates.Promote(); err != nil {
			return err
		}
		if _, err = update.HealthEvent(health, true); err != nil {
			return err
		}
		e.Log("软件更新 · 已通过启动检查")
	}
	if !hidden {
		show.Call(a.main.h, 5)
		ucall("UpdateWindow", a.main.h)
	}
	ucall("SetTimer", a.main.h, 1, 350, 0)
	var m clip.WinMessage
	for {
		r := ucall("GetMessageW", uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		if m.ID == wmKeyDown && a.key(m.W) {
			continue
		}
		ucall("TranslateMessage", uintptr(unsafe.Pointer(&m)))
		ucall("DispatchMessageW", uintptr(unsafe.Pointer(&m)))
	}
	return nil
}

type openFile struct {
	Size                           uint32
	Owner, Instance                uintptr
	Filter, Custom                 *uint16
	MaxCustom, Index               uint32
	File                           *uint16
	MaxFile                        uint32
	TitleBuffer                    *uint16
	MaxTitle                       uint32
	Initial, Title                 *uint16
	Flags                          uint32
	Offset, Ext                    uint16
	Def                            *uint16
	Data, Hook, Template, Reserved uintptr
	Reserved2, FlagsEx             uint32
}

func selectPackage(owner uintptr) string {
	filter := append(syscall.StringToUTF16("速传更新包 (*.scup)"), syscall.StringToUTF16("*.scup")...)
	filter = append(filter, 0)
	var buf [1024]uint16
	o := openFile{Owner: owner, Filter: &filter[0], Index: 1, File: &buf[0], MaxFile: 1024, Flags: 0x81008, Title: str("选择已签名的速传更新包")}
	o.Size = uint32(unsafe.Sizeof(o))
	r, _, _ := windows.NewLazySystemDLL("comdlg32.dll").NewProc("GetOpenFileNameW").Call(uintptr(unsafe.Pointer(&o)))
	runtime.KeepAlive(o)
	if r == 0 {
		return ""
	}
	path := windows.UTF16ToString(buf[:])
	if !strings.EqualFold(filepath.Ext(path), ".scup") {
		return ""
	}
	return path
}
