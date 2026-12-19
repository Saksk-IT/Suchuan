package clip

import (
	"bytes"
	"testing"
)

func TestPreparedFileDropAnd64BitSize(t *testing.T) {
	paths := []string{"C:\\safe\\资料.txt", "C:\\safe\\目录"}
	got := fileList(paths)
	want := append(append(wide(paths[0]), wide(paths[1])...), 0, 0)
	if le.Uint32(got) != 20 || le.Uint32(got[16:]) != 1 || !bytes.Equal(got[20:], want) {
		t.Fatal("invalid CF_HDROP")
	}
	data := descriptors([]Entry{{Path: "large", Size: 1<<32 + 15}})
	if le.Uint32(data[4+64:]) != 1 || le.Uint32(data[4+68:]) != 15 {
		t.Fatal("size truncated")
	}
}
