package main

import (
	"os"
	"suchuan/internal/ui"
)

func main() {
	if err := os.WriteFile("cmd/suchuan/suchuan.ico", ui.IconBytes(), 0644); err != nil {
		panic(err)
	}
}
