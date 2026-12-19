package core

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCleanupFinderFiles(t *testing.T) {
	e, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer e.Stop()
	for _, name := range []string{"sc-paste-32421", "sc-paste-keep"} {
		dir := filepath.Join(e.Cache, name, "目录")
		if err = os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, "file"), []byte("received"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	e.current = "pending"
	if n := e.Clean(true); n != 8 {
		t.Fatal("active tree not preserved", n)
	}
	e.Changed()
	if n := e.Clean(true); n != 0 {
		t.Fatal("inactive tree not cleaned", n)
	}
	list, err := os.ReadDir(e.Cache)
	if err != nil || len(list) != 1 || list[0].Name() != "sc-paste-keep" {
		t.Fatal(list, err)
	}
}
