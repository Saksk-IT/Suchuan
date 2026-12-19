//go:build windows && amd64

package ui

import (
	"runtime"
	"testing"
	"unsafe"

	"suchuan/internal/core"
)

// Drive the native message handlers without opening LAN ports, showing a
// window or running a clipboard monitor on the developer's desktop.
func TestNativeWindow(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	e, err := core.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer e.Stop()
	if err = e.Node.Rename("甲的电脑"); err != nil {
		t.Fatal(err)
	}
	a := &app{engine: e, screen: screen{page: "home", tab: "general", modal: "welcome"}}
	activeApp = a
	defer func() { activeApp = nil }()
	if err = a.createWindows(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		activeApp = nil
		a.noEdit()
		destroy.Call(a.pop.h)
		destroy.Call(a.main.h)
		name := str(className)
		ucall("UnregisterClassW", uintptr(unsafe.Pointer(name)), a.instance)
	}()
	a.initial = true
	h := a.main.h
	a.refreshData()
	draw := func() {
		inval.Call(h, 0, 0)
		send.Call(h, wmPaint, 0, 0)
		if len(a.main.areas) == 0 {
			t.Fatal("no interactive controls")
		}
	}
	click := func(id string) {
		t.Helper()
		for _, r := range a.main.areas {
			if id != r.id {
				continue
			}
			lp := uintptr(int(float64(r.X+r.W/2)*a.main.scale)) | uintptr(int(float64(r.Y+r.H/2)*a.main.scale))<<16
			send.Call(h, wmPress, 1, lp)
			send.Call(h, wmRelease, 0, lp)
			draw()
			return
		}
		t.Fatalf("missing control %s (%s / %s / %s)", id, a.page, a.tab, a.modal)
	}
	draw()
	if a.edit == 0 || a.input() != "甲的电脑" {
		t.Fatalf("native EDIT did not load the device name: %s", a.input())
	}
	click("welcomeSave")
	click("manual")
	if a.input() != "" {
		t.Fatal("stale edit")
	}
	click("dismiss")
	click("page:devices")
	click("my2")
	s := str("我的笔记本")
	send.Call(a.edit, 0xc, 0, uintptr(unsafe.Pointer(s)))
	click("rename")
	if a.name != "我的笔记本" {
		t.Fatal("rename")
	}
	click("page:history")
	click("page:logs")
	click("page:settings")
	click("tab:sync")
	click("images")
	if e.Settings().Images {
		t.Fatal("image switch")
	}
	click("tab:updates")
	click("policy")
	click("choose:2")
	if e.Settings().AutoMode != 2 {
		t.Fatal("update policy")
	}
	click("tab:about")
	click("page:home")
	click("security")
	click("dismiss")
	if ucall("IsWindowVisible", h) != 0 {
		t.Fatal("unexpected visible window")
	}
}
