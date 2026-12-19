package core

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"suchuan/internal/lan"
)

func TestPeersCannotRequestUpdates(t *testing.T) {
	a, b, _, _ := paired(t)
	if a.Updates == nil || b.Updates == nil {
		t.Fatal("missing update manager")
	}
	for _, op := range []string{"update-info", "update-get"} {
		c, err := a.Node.Open(context.Background(), b.Node.ID, lan.Frame{Op: op})
		if err != nil {
			t.Fatal(err)
		}
		reply, err := lan.Read(c, 512)
		c.Close()
		if err == nil {
			t.Fatal(reply, err)
		}
	}
}

func TestLegacyUpdatePreferences(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"Check":false,"Share":true,"AutoMode":2,"Paused":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	e, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Stop()
	prefs := e.Settings()
	if prefs.Check || prefs.AutoMode != 2 || !prefs.Paused {
		t.Fatal("legacy update and clipboard preferences were lost")
	}
}
