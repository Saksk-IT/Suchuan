package core

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOldestInactiveBatchesExpire(t *testing.T) {
	a, e := New(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer a.Stop()
	prefs := a.Settings()
	prefs.CacheMB = 1
	if e = a.Set(prefs); e != nil {
		t.Fatal(e)
	}
	batch := func(age time.Duration) string {
		path := filepath.Join(a.Cache, "sc-batch-"+token())
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(path, "download.cache")
		if err := os.WriteFile(file, make([]byte, 512<<10), 0600); err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{file, path} {
			then := time.Now().Add(-age)
			if err := os.Chtimes(p, then, then); err != nil {
				t.Fatal(err)
			}
		}
		return path
	}
	expired := batch(25 * time.Hour)
	oldest := batch(30 * time.Minute)
	current := batch(4 * time.Hour)
	recent := batch(time.Minute)
	a.current, a.activeBatch = "new", current
	if a.Clean(false) != 1<<20 || a.CacheUsed() != 1<<20 {
		t.Fatal("target not reached")
	}
	for _, p := range []string{expired, oldest} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatal("stale cache retained")
		}
	}
	for _, p := range []string{current, recent} {
		if _, err := os.Stat(p); err != nil {
			t.Fatal(err)
		}
	}
	release := a.hold(recent)
	if a.Clean(true) != 1<<20 {
		t.Fatal("removed a protected batch")
	}
	release()
	if a.Clean(true) != 512<<10 {
		t.Fatal("inactive batch still present")
	}
	a.Changed()
	if a.Clean(false) != 512<<10 {
		t.Fatal("recently replaced clipboard lost its grace period")
	}
	if a.Clean(true) != 0 {
		t.Fatal("old batch retained after manual cleanup")
	}
}
