package macui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"suchuan/internal/update"
)

func TestStartupLog(t *testing.T) {
	home := t.TempDir()
	first := newStartupLog(home)
	first.mark("previous launch")
	first.close()
	current := newStartupLog(home)
	defer current.close()
	current.mark("正在注册窗口回调")
	read := func() string {
		data, err := os.ReadFile(filepath.Join(home, "Library", "Logs", "Suchuan", "startup.log"))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	log := read()
	if strings.Contains(log, "previous launch") || !strings.Contains(log, "速传 "+update.Version) || !strings.HasSuffix(log, "正在注册窗口回调\n") {
		t.Fatalf("unexpected log before close: %q", log)
	}
	current.close()
	current.mark("later event")
	if read() != log {
		t.Fatal("logging continued after startup")
	}
}

func TestUnavailableStartupLog(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "Library"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	l := newStartupLog(home)
	l.mark("should not prevent startup")
	l.close()
}
