package macui

import "github.com/ebitengine/purego/objc"

func (a *app) menus() {
	menu := func(title string) objc.ID {
		return class("NSMenu").Send(sel("alloc")).Send(sel("initWithTitle:"), str(title))
	}
	item := func(parent objc.ID, title, action, key string, target objc.ID) objc.ID {
		var selector objc.SEL
		if action != "" {
			selector = sel(action)
		}
		v := parent.Send(sel("addItemWithTitle:action:keyEquivalent:"), str(title), selector, str(key))
		if target != 0 {
			v.Send(sel("setTarget:"), target)
		}
		return v
	}
	sep := func(parent objc.ID) { parent.Send(sel("addItem:"), class("NSMenuItem").Send(sel("separatorItem"))) }
	bar := menu("")
	group := func(name string) objc.ID {
		m := menu(name)
		item(bar, name, "", "", 0).Send(sel("setSubmenu:"), m)
		return m
	}
	main := group("速传")
	item(main, "设置…", "showPreferences:", ",", a.delegate)
	sep(main)
	item(main, "隐藏速传", "hide:", "h", a.ns)
	item(main, "退出速传", "terminate:", "q", a.ns)
	edit := group("编辑")
	item(edit, "撤销", "undo:", "z", 0)
	sep(edit)
	item(edit, "剪切", "cut:", "x", 0)
	item(edit, "复制", "copy:", "c", 0)
	item(edit, "粘贴", "paste:", "v", 0)
	item(edit, "全选", "selectAll:", "a", 0)
	window := group("窗口")
	item(window, "最小化", "performMiniaturize:", "m", 0)
	item(window, "关闭窗口", "performClose:", "w", 0)
	item(window, "显示速传", "showWindow:", "", a.delegate)
	a.ns.Send(sel("setMainMenu:"), bar)
	a.status = class("NSStatusBar").Send(sel("systemStatusBar")).Send(sel("statusItemWithLength:"), float64(-1)).Send(sel("retain"))
	b := a.status.Send(sel("button"))
	icon := class("NSImage").Send(sel("imageWithSystemSymbolName:accessibilityDescription:"), str("arrow.left.arrow.right.circle.fill"), str("速传"))
	if icon != 0 {
		b.Send(sel("setImage:"), icon)
	} else {
		b.Send(sel("setTitle:"), str("速传"))
	}
	b.Send(sel("setToolTip:"), str("速传"))
	status := menu("速传")
	item(status, "打开速传", "showWindow:", "", a.delegate)
	a.pauseItem = item(status, "暂停同步", "togglePause:", "", a.delegate)
	item(status, "选择文件发送…", "chooseFiles:", "", a.delegate)
	a.prepareItem = item(status, "准备文件供粘贴", "prepareFiles:", "", a.delegate)
	a.prepareItem.Send(sel("setHidden:"), true)
	sep(status)
	item(status, "设置…", "showPreferences:", "", a.delegate)
	item(status, "检查更新…", "checkUpdates:", "", a.delegate)
	item(status, "退出速传", "terminate:", "", a.ns)
	a.status.Send(sel("setMenu:"), status)
}
