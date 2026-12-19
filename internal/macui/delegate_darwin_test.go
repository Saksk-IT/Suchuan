package macui

import (
	"fmt"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"
	"suchuan/internal/cocoa"
)

// Register the real callbacks with Foundation alone. This must work before
// any AppKit or WebKit protocols become visible to the Objective-C runtime.
func TestWindowDelegateRegistration(t *testing.T) {
	if _, err := cocoa.Framework("Foundation"); err != nil {
		t.Fatal(err)
	}
	defer cocoa.Pool()()
	a := &app{next: time.Now()}
	delegate, err := cocoa.NewDelegate(fmt.Sprintf("SuchuanTestDelegate%d", time.Now().UnixNano()), a.delegateMethods())
	if err != nil {
		t.Fatal(err)
	}
	defer delegate.Send(sel("release"))
	for _, name := range []string{
		"applicationDidFinishLaunching:",
		"applicationShouldHandleReopen:hasVisibleWindows:",
		"userContentController:didReceiveScriptMessage:",
		"webView:decidePolicyForNavigationAction:decisionHandler:",
		"refresh:",
	} {
		if !objc.Send[bool](delegate, sel("respondsToSelector:"), sel(name)) {
			t.Errorf("missing callback %s", name)
		}
	}
	// The window and application receivers are nil, so no UI is displayed.
	delegate.Send(sel("applicationDidFinishLaunching:"), objc.ID(0))
	if !a.next.IsZero() {
		t.Fatal("launch callback did not trigger a window refresh")
	}
}
