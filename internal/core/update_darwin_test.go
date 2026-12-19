package core

import (
	"context"
	"testing"

	"suchuan/internal/lan"
)

func TestMacRejectsWindowsUpdates(t *testing.T) {
	a, b, _, _ := paired(t)
	if a.Updates == nil || b.Updates == nil {
		t.Fatal("missing Mac update manager")
	}
	for _, op := range []string{"update-info", "update-get"} {
		c, err := a.Node.Open(context.Background(), b.Node.ID, lan.Frame{Op: op})
		if err != nil {
			t.Fatal(err)
		}
		reply, err := lan.Read(c, 512)
		c.Close()
		if err != nil || reply.Op != "none" {
			t.Fatal(reply, err)
		}
	}
}
