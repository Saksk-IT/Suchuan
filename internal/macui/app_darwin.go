package macui

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"structs"
	"syscall"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"suchuan/internal/clip"
	"suchuan/internal/cocoa"
	"suchuan/internal/core"
)

type point struct {
	_    structs.HostLayout
	X, Y float64
}
type size struct {
	_    structs.HostLayout
	W, H float64
}
type rect struct {
	_      structs.HostLayout
	Origin point
	Size   size
}

var sel = cocoa.Sel
var str = cocoa.Str
var class = cocoa.Class

type app struct {
	*controller
	ns, delegate, window, web, status, pauseItem, prepareItem objc.ID
	board                                                     *clip.Board
	html                                                      string
	ready                                                     bool
	last                                                      []byte
	next                                                      time.Time
	lastPair                                                  string
	startup                                                   *startupLog
	startupConfirmed, installing, modal                       bool
	lock                                                      *os.File
	lastUpdateStage                                           string
}

func Run() (err error) {
	if _, err = cocoa.Framework("Cocoa"); err != nil {
		return err
	}
	defer cocoa.Pool()()
	ns := class("NSApplication").Send(sel("sharedApplication"))
	ns.Send(sel("setActivationPolicy:"), 0)
	defer func() {
		if err == nil {
			return
		}
		alert := class("NSAlert").Send(sel("new"))
		alert.Send(sel("setMessageText:"), str("速传无法启动"))
		alert.Send(sel("setInformativeText:"), str(err.Error()))
		ns.Send(sel("activateIgnoringOtherApps:"), true)
		alert.Send(sel("runModal"))
		alert.Send(sel("release"))
	}()
	if _, e := cocoa.Framework("WebKit"); e != nil {
		return errors.New("无法载入 macOS WebKit")
	}
	home, e := os.UserHomeDir()
	if e != nil {
		return e
	}
	dir := filepath.Join(home, "Library", "Application Support", "Suchuan")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return errors.New("无法创建速传数据目录")
	}
	lock, e := os.OpenFile(filepath.Join(dir, "running.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return errors.New("无法打开速传数据目录")
	}
	defer lock.Close()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return errors.New("速传已在运行，请从菜单栏打开窗口")
	}
	startup := newStartupLog(home)
	defer startup.close()
	startup.mark("正在读取本机设置和设备身份")
	_, e = os.Stat(filepath.Join(dir, "devices.json"))
	first := os.IsNotExist(e)
	engine, e := core.New(dir)
	if e != nil {
		return fmt.Errorf("请检查登录钥匙串和本机设置。%w", e)
	}
	a := &app{controller: newController(engine, first), ns: ns, html: document(), startup: startup, lock: lock}
	a.importUpdate = a.selectUpdate
	if s := engine.Updates.State(); s.Stage == "ready" && (engine.Settings().AutoMode != 0 || engine.Updates.NextStart()) {
		a.installRequested = true
	} else if s.Message != "" {
		a.flash(s.Message)
		engine.Log("软件更新 · " + s.Message)
	}
	startup.mark("正在注册窗口回调")
	if a.delegate, err = cocoa.NewDelegate("SuchuanAppDelegate", a.delegateMethods()); err != nil {
		return fmt.Errorf("无法注册速传窗口回调。%w", err)
	}
	startup.mark("正在创建主窗口")
	if err = a.createWindow(); err != nil {
		return err
	}
	startup.mark("正在启动剪贴板和局域网服务")
	if err = engine.Start(); err != nil {
		return fmt.Errorf("请检查剪贴板及 TCP 47861 端口是否可用。%w", err)
	}
	a.board = engine.Board.(*clip.Board)
	a.board.Message = func(msg string) { a.flash(msg); engine.Log(msg) }
	a.canPrepare = a.board.CanPrepare
	a.prepare = a.board.Prepare
	a.openFolder = func(path string) bool {
		if info, err := os.Stat(path); err != nil || !info.IsDir() {
			return false
		}
		url := class("NSURL").Send(sel("fileURLWithPath:"), str(path))
		return objc.Send[bool](class("NSWorkspace").Send(sel("sharedWorkspace")), sel("openURL:"), url)
	}
	a.chooseFiles = func() error {
		a.modal = true
		defer func() { a.modal = false }()
		return a.board.ChooseFiles()
	}
	startup.mark("正在创建菜单和载入界面")
	a.menus()
	a.load()
	class("NSTimer").Send(sel("scheduledTimerWithTimeInterval:target:selector:userInfo:repeats:"), 0.16, a.delegate, sel("refresh:"), objc.ID(0), true)
	// Show the window even if AppKit has already delivered its launch notification.
	startup.mark("正在显示主窗口")
	a.show()
	startup.mark("正在进入应用事件循环")
	ns.Send(sel("run"))
	return nil
}

func (a *app) delegateMethods() []objc.MethodDef {
	return []objc.MethodDef{
		{Cmd: sel("applicationDidFinishLaunching:"), Fn: func(objc.ID, objc.SEL, objc.ID) {
			if !objc.Send[bool](a.window, sel("isVisible")) {
				a.show()
			}
		}},
		{Cmd: sel("applicationShouldHandleReopen:hasVisibleWindows:"), Fn: func(objc.ID, objc.SEL, objc.ID, bool) bool { a.show(); return false }},
		{Cmd: sel("applicationWillTerminate:"), Fn: func(objc.ID, objc.SEL, objc.ID) { a.engine.Stop() }},
		{Cmd: sel("refresh:"), Fn: func(objc.ID, objc.SEL, objc.ID) { a.tick() }},
		{Cmd: sel("showWindow:"), Fn: func(objc.ID, objc.SEL, objc.ID) { a.show() }},
		{Cmd: sel("showPreferences:"), Fn: func(objc.ID, objc.SEL, objc.ID) { a.show(); a.eval("window.openPage('settings')") }},
		{Cmd: sel("chooseFiles:"), Fn: func(objc.ID, objc.SEL, objc.ID) {
			a.show()
			a.eval("window.openPage('history')")
			a.run(`{"Op":"chooseFiles"}`)
		}},
		{Cmd: sel("checkUpdates:"), Fn: func(objc.ID, objc.SEL, objc.ID) {
			a.show()
			a.eval("window.openPage('settings');document.querySelector('main').scrollTop=document.querySelector('main').scrollHeight")
			a.engine.Updates.Check()
		}},
		{Cmd: sel("togglePause:"), Fn: func(objc.ID, objc.SEL, objc.ID) { p := a.engine.Settings(); p.Paused = !p.Paused; a.set(p); a.render() }},
		{Cmd: sel("prepareFiles:"), Fn: func(objc.ID, objc.SEL, objc.ID) { a.board.Prepare(); a.show(); a.eval("window.openPage('history')") }},
		{Cmd: sel("userContentController:didReceiveScriptMessage:"), Fn: a.messageFromPage},
		{Cmd: sel("webView:decidePolicyForNavigationAction:decisionHandler:"), Fn: a.navigation},
		{Cmd: sel("webViewWebContentProcessDidTerminate:"), Fn: func(objc.ID, objc.SEL, objc.ID) { a.load() }},
	}
}

func (a *app) createWindow() error {
	a.ns.Send(sel("setDelegate:"), a.delegate)
	frame := rect{Size: size{W: 970, H: 666}}
	a.window = class("NSWindow").Send(sel("alloc")).Send(sel("initWithContentRect:styleMask:backing:defer:"), frame, uintptr(15), uintptr(2), false)
	a.window.Send(sel("setTitle:"), str("速传"))
	a.window.Send(sel("setReleasedWhenClosed:"), false)
	a.window.Send(sel("setContentMinSize:"), size{W: 810, H: 555})
	a.window.Send(sel("center"))
	a.window.Send(sel("setFrameAutosaveName:"), str("SuchuanMainWindow"))
	cfg := class("WKWebViewConfiguration").Send(sel("new"))
	defer cfg.Send(sel("release"))
	cfg.Send(sel("setWebsiteDataStore:"), class("WKWebsiteDataStore").Send(sel("nonPersistentDataStore")))
	cfg.Send(sel("userContentController")).Send(sel("addScriptMessageHandler:name:"), a.delegate, str("suchuan"))
	a.web = class("WKWebView").Send(sel("alloc")).Send(sel("initWithFrame:configuration:"), frame, cfg)
	if a.web == 0 || a.window == 0 {
		return errors.New("无法创建速传窗口")
	}
	a.web.Send(sel("setNavigationDelegate:"), a.delegate)
	a.web.Send(sel("setAutoresizingMask:"), uintptr(2|16))
	a.window.Send(sel("setContentView:"), a.web)
	return nil
}

// WebKit passes a borrowed Apple block. Invoke the decision handler once,
// synchronously. No external page can navigate into the command bridge.
type decisionBlock struct {
	_               structs.HostLayout
	isa             uintptr
	flags, reserved uint32
	invoke          uintptr
}

func (a *app) navigation(_ objc.ID, _ objc.SEL, web, action objc.ID, block *decisionBlock) {
	var decide func(*decisionBlock, int)
	purego.RegisterFunc(&decide, block.invoke)
	url := action.Send(sel("request")).Send(sel("URL")).Send(sel("absoluteString"))
	policy := 0
	if web == a.web && cocoa.String(url) == "about:blank" {
		policy = 1
	}
	decide(block, policy)
}

func (a *app) load() {
	a.ready = false
	a.last = nil
	a.web.Send(sel("loadHTMLString:baseURL:"), str(a.html), objc.ID(0))
}
func (a *app) messageFromPage(_ objc.ID, _ objc.SEL, _ objc.ID, m objc.ID) {
	if m.Send(sel("webView")) != a.web || !objc.Send[bool](m.Send(sel("frameInfo")), sel("isMainFrame")) {
		return
	}
	body := m.Send(sel("body"))
	if !objc.Send[bool](body, sel("isKindOfClass:"), class("NSString")) || body.Send(sel("length")) > 2048 {
		return
	}
	raw := cocoa.String(body)
	if raw == "ready" {
		a.ready = true
		a.last = nil
		if !a.startupConfirmed {
			if err := a.engine.Updates.ConfirmMacStartup(); err != nil {
				a.startup.mark("新版启动确认失败")
				os.Exit(1)
			}
			a.startupConfirmed = true
		}
		a.startup.mark("已收到界面就绪通知")
		a.startup.close()
	} else if a.ready {
		a.run(raw)
	}
	a.render()
}
func (a *app) eval(code string) {
	if a.ready {
		a.web.Send(sel("evaluateJavaScript:completionHandler:"), str(code), objc.ID(0))
	}
}
func (a *app) show() {
	a.window.Send(sel("makeKeyAndOrderFront:"), objc.ID(0))
	a.ns.Send(sel("activateIgnoringOtherApps:"), true)
	a.next = time.Time{}
}
func (a *app) tick() {
	defer cocoa.Pool()()
	if a.installing {
		return
	}
	a.board.Poll()
	a.drain()
	if q := a.engine.Node.Question(); q != nil {
		if a.lastPair != q.Peer.ID+q.Code {
			a.lastPair = q.Peer.ID + q.Code
			a.show()
		}
	} else {
		a.lastPair = ""
		if !a.modal && a.ready && !a.connecting {
			a.checkInstall()
		}
	}
	if time.Now().After(a.next) {
		a.render()
	}
}

func (a *app) selectUpdate() {
	a.modal = true
	defer func() { a.modal = false }()
	panel := class("NSOpenPanel").Send(sel("openPanel"))
	panel.Send(sel("setCanChooseFiles:"), true)
	panel.Send(sel("setCanChooseDirectories:"), false)
	panel.Send(sel("setAllowsMultipleSelection:"), false)
	panel.Send(sel("setMessage:"), str("选择通用或 Mac 版 .scup 签名更新包"))
	panel.Send(sel("setPrompt:"), str("导入更新包"))
	if panel.Send(sel("runModal")) != 1 {
		return
	}
	path := cocoa.String(panel.Send(sel("URL")).Send(sel("path")))
	if !filepath.IsAbs(path) || filepath.Ext(path) != ".scup" {
		a.flash("请选择 .scup 更新包")
		return
	}
	a.engine.Updates.Import(path)
}

func (a *app) checkInstall() {
	s := a.engine.Updates.State()
	if s.Stage != a.lastUpdateStage {
		a.lastUpdateStage = s.Stage
		if s.Stage == "available" || s.Stage == "ready" {
			a.flash("速传 " + s.Candidate.Manifest.Version + " 可在应用设置中更新")
		}
	}
	if s.Stage != "ready" || a.deferUpgrade {
		return
	}
	if !a.installRequested && (a.engine.Settings().AutoMode != 2 || !a.engine.Idle() || objc.Send[bool](a.window, sel("isVisible"))) {
		return
	}
	if !a.engine.LockForUpdate() {
		return
	}
	a.installing = true
	stopped, err := a.engine.Updates.InstallMac(func() {
		a.window.Send(sel("orderOut:"), objc.ID(0))
		a.engine.Stop()
		a.lock.Close()
	})
	if stopped {
		os.Exit(0)
	}
	a.engine.Unlock()
	a.installing = false
	a.deferUpgrade = true
	a.installRequested = false
	if err != nil {
		msg := "未能安装更新，已保留原版。请检查应用目录写入权限和更新包，或手动替换应用。"
		a.flash(msg)
		a.engine.Log(msg)
	}
}
func (a *app) render() {
	a.next = time.Now().Add(450 * time.Millisecond)
	title := "暂停同步"
	if a.engine.Settings().Paused {
		title = "恢复同步"
	}
	a.pauseItem.Send(sel("setTitle:"), str(title))
	a.prepareItem.Send(sel("setHidden:"), !a.board.CanPrepare())
	if !a.ready || !objc.Send[bool](a.window, sel("isVisible")) {
		return
	}
	data, e := json.Marshal(a.state())
	if e == nil && !bytes.Equal(data, a.last) {
		a.last = data
		a.eval("window.render(" + string(data) + ")")
	}
}
