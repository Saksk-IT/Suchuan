package main

import (
	"fmt"
	"os"
	"runtime"
	"suchuan/internal/macui"
)

func init() { runtime.LockOSThread() }

func main() {
	if err := macui.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
