package ui

import (
	"testing"

	"suchuan/internal/lan"
)

func TestPeerAddress(t *testing.T) {
	for platform, want := range map[string]string{"darwin": "macOS  ·  192.168.1.5", "windows": "Windows  ·  192.168.1.5", "": "192.168.1.5"} {
		if got := peerAddress(lan.Peer{Name: "电脑", Addr: "192.168.1.5:47861", Platform: platform}); got != want {
			t.Fatalf("got %q want %q", got, want)
		}
	}
}
