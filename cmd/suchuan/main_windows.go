package main

import (
	"errors"
	"flag"
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"suchuan/internal/core"
	"suchuan/internal/ui"
	"suchuan/internal/update"
)

func main() {
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "--apply" {
		if err := update.Apply(args[1:]); err != nil {
			os.Exit(1)
		}
		return
	}
	tray := flag.Bool("tray", false, "start minimized")
	health := flag.String("health", "", "startup check")
	recovered := flag.Bool("recovered", false, "start after a failed update")
	flag.Parse()
	name, _ := windows.UTF16PtrFromString(`Local\Suchuan.Desktop.1`)
	mutex, err := windows.CreateMutex(nil, false, name)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		ui.BringExisting()
		return
	}
	if err != nil {
		ui.Error("无法创建速传实例")
		return
	}
	defer windows.CloseHandle(mutex)
	dir := update.DefaultDir()
	_, e := os.Stat(filepath.Join(dir, "devices.json"))
	first := os.IsNotExist(e)
	engine, err := core.New(dir)
	if err != nil {
		if *health == "" {
			ui.Error("无法加载本机身份与设置。请检查当前 Windows 用户的速传数据目录。")
		}
		os.Exit(1)
	}
	if *recovered || engine.Updates.State().Message != "" {
		engine.Log("软件更新 · 上次安装未完成，已保留原版本")
	}
	if !*recovered && *health == "" && engine.Updates.State().Stage == "ready" && (engine.Settings().AutoMode != 0 || engine.Updates.NextStart()) {
		if engine.Updates.Prepare(*tray) == nil {
			return
		}
		engine.Log("软件更新 · 未能安装，保留当前版本")
	}
	if err = ui.Run(engine, *tray, first, *health); err != nil {
		if *health == "" {
			ui.Error(err.Error())
		}
		os.Exit(1)
	}
}
