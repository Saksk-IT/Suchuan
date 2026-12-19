package lan

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestPairPinRevoke(t *testing.T) {
	dir := t.TempDir()
	a, err := New(dir, "甲")
	if err != nil {
		t.Fatal(err)
	}
	b, err := New(t.TempDir(), "乙")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []*Node{a, b} {
		p.Handle = func(_ Peer, f Frame, c net.Conn) { Write(c, Frame{Op: "reply", Token: f.Token}) }
		if err = p.Listen("127.0.0.1:0"); err != nil {
			t.Fatal(err)
		}
		defer p.Close()
	}
	if _, err = a.Open(context.Background(), b.ID, Frame{}); err == nil {
		t.Fatal("unpaired")
	}
	result := make(chan error, 1)
	go func() { result <- a.Pair(b.Address, b.ID) }()
	for i := 0; i < 300 && (a.Question() == nil || b.Question() == nil); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	x, y := a.Question(), b.Question()
	if x == nil || y == nil || x.Code != y.Code || len(x.Code) != 6 {
		t.Fatal("pairing SAS")
	}
	a.Confirm(x.Code, true)
	time.Sleep(25 * time.Millisecond)
	if len(a.List(false)) > 0 || len(b.List(false)) > 0 {
		t.Fatal("unilateral trust")
	}
	b.Confirm(y.Code, true)
	if err = <-result; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100 && len(b.List(false)) == 0; i++ {
		time.Sleep(time.Millisecond * 5)
	}
	for _, side := range []*Node{a, b} {
		if peers := side.List(false); len(peers) != 1 || peers[0].Platform != runtime.GOOS {
			t.Fatal("missing platform after pairing", peers)
		}
	}
	// A user who upgrades after pairing should not need to pair again.
	a.mu.Lock()
	prior := a.book.Peers[b.ID]
	prior.Platform = ""
	a.book.Peers[b.ID] = prior
	a.mu.Unlock()
	if err = a.Ping(prior); err != nil {
		t.Fatal(err)
	}
	if p, _ := a.Peer(b.ID); p.Platform != runtime.GOOS {
		t.Fatal("ping did not refresh platform")
	}
	for i := 0; i < 30; i++ {
		from, to := a, b
		if i%2 == 1 {
			from, to = b, a
		}
		c, e := from.Open(context.Background(), to.ID, Frame{Op: "echo", Token: "双向剪贴板"})
		if e != nil {
			t.Fatal(e)
		}
		f, e := Read(c, 256)
		c.Close()
		if e != nil || f.Token != "双向剪贴板" {
			t.Fatal(e)
		}
	}
	newA, e := New(dir, "changed")
	if e != nil || newA.ID != a.ID || newA.Name() != "甲" || len(newA.List(false)) != 1 {
		t.Fatal("identity lost", e)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "devices.json"))
	if strings.Contains(string(data), "双向剪贴板") {
		t.Fatal("sensitive data")
	}
	if e = a.Remove(b.ID); e != nil {
		t.Fatal(e)
	}
	p, _ := b.Peer(a.ID)
	if b.Ping(p) == nil {
		t.Fatal("revoked")
	}
	if _, e = b.dial(context.Background(), a.Address, b.ID); e == nil {
		t.Fatal("wrong pin accepted")
	}
}
func TestCompatiblePlatform(t *testing.T) {
	for raw, want := range map[string]string{"darwin": "macOS", "windows": "Windows", "unknown": "", "": ""} {
		if got := (Peer{Name: "MacBook", Platform: platform(raw)}).System(); got != want {
			t.Fatalf("%q label %q, want %q", raw, got, want)
		}
	}
	var buf strings.Builder
	if err := Write(&buf, Frame{Op: "pong", Ver: Protocol, Platform: "darwin"}); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(strings.NewReader(buf.String()), 128); err != nil {
		t.Fatal(err)
	}
}
func TestPrivateOnly(t *testing.T) {
	for _, bad := range []string{"1.1.1.1", "example.com", "192.168.1.0:80", "::1"} {
		if _, e := Endpoint(bad); e == nil {
			t.Fatal(bad)
		}
	}
}
func TestCancelDuringConfirmation(t *testing.T) {
	a, err := New(t.TempDir(), "a")
	if err != nil {
		t.Fatal(err)
	}
	b, err := New(t.TempDir(), "b")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []*Node{a, b} {
		if err = p.Listen("127.0.0.1:0"); err != nil {
			t.Fatal(err)
		}
		defer p.Close()
	}
	result := make(chan error, 1)
	go func() { result <- a.Pair(b.Address, b.ID) }()
	for i := 0; i < 250 && (a.Question() == nil || b.Question() == nil); i++ {
		time.Sleep(time.Millisecond * 10)
	}
	x := a.Question()
	if x == nil || b.Question() == nil {
		t.Fatal("pairing not started")
	}
	a.Confirm(x.Code, true)
	time.Sleep(25 * time.Millisecond)
	a.Confirm(x.Code, false)
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("local cancellation ignored")
		}
	case <-time.After(time.Second):
		t.Fatal("cancellation timed out")
	}
	b.Confirm(x.Code, true)
	for i := 0; i < 250 && b.Question() != nil; i++ {
		time.Sleep(time.Millisecond * 10)
	}
	time.Sleep(30 * time.Millisecond)
	if len(a.List(false)) != 0 || len(b.List(false)) != 0 {
		t.Fatal("peer trusted after cancellation")
	}
}
