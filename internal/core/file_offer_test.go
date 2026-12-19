package core

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"suchuan/internal/clip"
)

type prepareBoard struct{ *memoryBoard }

func (b prepareBoard) Write(x clip.Item, seq uint32) error {
	b.memoryBoard.Write(x, seq)
	return clip.ErrPrepare
}

func TestManualFileOfferAndReverseCopy(t *testing.T) {
	a, b, ma, mb := paired(t)
	b.Board = prepareBoard{mb}
	for _, tc := range []struct {
		from, to *Engine
		board    *memoryBoard
		size     int
		status   string
	}{
		{a, b, mb, 22_544_384, "待准备"},
		{b, a, ma, 1126, "可粘贴"},
	} {
		src := filepath.Join(t.TempDir(), "文件 #1.txt")
		original := bytes.Repeat([]byte("x"), tc.size)
		if err := os.WriteFile(src, original, 0600); err != nil {
			t.Fatal(err)
		}
		d, err := clip.Collect([]string{src})
		if err != nil {
			t.Fatal(err)
		}
		tc.from.Changed()
		tc.from.Copied(d, 0, nil)
		wait(t, func() bool {
			out, _ := tc.from.Snapshot()
			in, _ := tc.to.Snapshot()
			return len(out) > 0 && len(in) > 0 && out[0].Status == tc.status && in[0].Status == tc.status
		})
		if n := tc.to.Clean(false); n != 0 {
			t.Fatalf("unexpected prefetch %d", n)
		}
		received, _ := tc.board.get()
		if received.Kind != clip.Files || !received.Allowed() || received.Pull == nil || len(received.Local) != 0 {
			t.Fatal("file list missing or source paths disclosed")
		}
		path, err := received.Pull(0)
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(original, data) {
			t.Fatal("payload mismatch")
		}
		wait(t, func() bool {
			out, _ := tc.from.Snapshot()
			in, _ := tc.to.Snapshot()
			return out[0].Status == "已传完" && in[0].Status == "已传完"
		})
		tc.to.Changed()
		if _, err := received.Pull(0); err == nil {
			t.Fatal("replaced offer was still available")
		}
	}
}

func TestFileCaptureErrorPrivacy(t *testing.T) {
	e, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer e.Stop()
	e.Copied(clip.Item{Kind: clip.Files}, 0, &os.PathError{Op: "open", Path: "private-filename.txt", Err: os.ErrPermission})
	rows, logs := e.Snapshot()
	if len(rows) != 1 || rows[0].Status != "读取失败" || len(logs) != 1 || strings.Contains(logs[0].Message, "private-filename") {
		t.Fatal("file failure was missing or disclosed a filename")
	}
}
