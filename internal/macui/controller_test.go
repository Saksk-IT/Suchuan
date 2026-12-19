package macui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"suchuan/internal/core"
)

func TestMacController(t *testing.T) {
	start := func(name string) *controller {
		e, err := core.New(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(e.Stop)
		if err = e.Node.Listen("127.0.0.1:0"); err != nil {
			t.Fatal(err)
		}
		c := newController(e, true)
		c.run(`{"Op":"name","Value":"` + name + `"}`)
		if c.first || c.engine.Node.Name() != name {
			t.Fatal("name")
		}
		return c
	}
	a, b := start("苹果笔记本"), start("书房电脑")
	a.run(`{"Op":"pause"}`)
	a.run(`{"Op":"switch","ID":"Files"}`)
	a.run(`{"Op":"theme","Value":"2"}`)
	a.run(`{"Op":"days","Value":"9999"}`)
	if p := a.state().Settings; !p.Paused || p.Files || p.Theme != 2 || p.Days != 1 {
		t.Fatal(p)
	}
	a.run(`{"Op":"manual","Value":"8.8.8.8"}`)
	if a.connecting {
		t.Fatal("public IP accepted")
	}
	a.run(`{"Op":"manual","Value":"` + b.engine.Node.Address + `"}`)
	wait := func(ok func() bool) {
		t.Helper()
		for range 300 {
			a.drain()
			if ok() {
				return
			}
			time.Sleep(time.Millisecond * 10)
		}
		t.Fatal("timeout")
	}
	wait(func() bool { return a.engine.Node.Question() != nil && b.engine.Node.Question() != nil })
	qa, qb := a.state().Pair, b.state().Pair
	if qa.Code != qb.Code || len(qa.Code) != 6 || qa.Incoming || !qb.Incoming {
		t.Fatal("SAS")
	}
	a.run(`{"Op":"agree","ID":"wrong","Value":"` + qa.Code + `"}`)
	if a.engine.Node.Question().Waiting {
		t.Fatal("confirmed a different peer")
	}
	for _, c := range []*controller{a, b} {
		q := c.state().Pair
		cmd, _ := json.Marshal(command{"agree", q.Peer.ID, q.Code})
		c.run(string(cmd))
	}
	wait(func() bool { return !a.connecting && len(a.state().Peers) == 1 && len(b.state().Peers) == 1 })
	id := b.engine.Node.ID
	a.run(`{"Op":"receive","ID":"` + id + `"}`)
	a.run(`{"Op":"rename","ID":"` + id + `","Value":"家里"}`)
	if p := a.state().Peers[0]; p.Receive || !p.Send || p.Name != "家里" {
		t.Fatal(p)
	}
	a.run(`{"Op":"remove","ID":"` + id + `"}`)
	if len(a.state().Peers) > 0 {
		t.Fatal("revocation")
	}
}

func TestLocalDocument(t *testing.T) {
	page := document()
	for _, key := range []string{"{{css}}", "{{day}}", "{{logo}}", "{{js}}", "{{night}}", "http://", "https://"} {
		if strings.Contains(page, key) {
			t.Fatal("external or unresolved resource", key)
		}
	}
	if strings.Count(page, "data:image/png;base64,") != 3 || !strings.Contains(page, "window.render=") {
		t.Fatal("missing resources")
	}
	if dir := os.Getenv("SUCHUAN_MAC_PREVIEW"); dir != "" {
		if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(page), 0600); err != nil {
			t.Fatal(err)
		}
	}
}
