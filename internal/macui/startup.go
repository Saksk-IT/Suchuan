package macui

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"suchuan/internal/update"
)

// Keep just the current launch. Only the UI thread writes fixed stage names,
// never settings, device identifiers, exception details or clipboard data.
type startupLog struct {
	file *os.File
}

func newStartupLog(home string) *startupLog {
	l := &startupLog{}
	dir := filepath.Join(home, "Library", "Logs", "Suchuan")
	if os.MkdirAll(dir, 0700) == nil {
		l.file, _ = os.OpenFile(filepath.Join(dir, "startup.log"), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	}
	l.mark("速传 " + update.Version)
	return l
}

func (l *startupLog) mark(stage string) {
	if l != nil && l.file != nil {
		// Write each stage immediately so a native crash leaves a useful trace.
		fmt.Fprintln(l.file, time.Now().Format("15:04:05.000"), stage)
	}
}

func (l *startupLog) close() {
	if l != nil && l.file != nil {
		l.file.Close()
		l.file = nil
	}
}
