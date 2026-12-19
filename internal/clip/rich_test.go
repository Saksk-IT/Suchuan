package clip

import (
	"bytes"
	"strings"
	"testing"
)

func TestTableHTMLRoundTrip(t *testing.T) {
	fragment := []byte("<table><tr><th>城市</th><th>📊</th></tr><tr><td><b>上海</b></td><td>12 &amp; 34</td></tr></table>")
	data := append(htmlClipboard(fragment), 0, 0)
	if got := htmlFragment(data); !bytes.Equal(got, fragment) {
		t.Fatal("CF_HTML offsets", string(got))
	}
	d := textItem(nil, data)
	if d.Label() != "表格" || string(d.Bytes) != "城市\t📊\n上海\t12 & 34" || !bytes.Equal(d.HTML, fragment) {
		t.Fatal(string(d.Bytes), string(d.HTML))
	}
	if got := CleanHTML(d.HTML); !bytes.Equal(got, d.HTML) {
		t.Fatal("HTML changed on receive")
	}
	plain := []byte("原始文本")
	if got := textItem(plain, []byte("Version:1.0\r\nStartHTML:999999999\r\n")); len(got.HTML) > 0 || !bytes.Equal(got.Bytes, plain) {
		t.Fatal("malformed HTML fallback")
	}
}
func TestRichFormattingLimits(t *testing.T) {
	in := []byte("<html><head><style>private</style></head><body><script>secret</script><p onclick='click' style='font-weight: bold; color:#123456; background-image:url(x)'><b>你好</b> <i>world</i><img src='file:///tmp/x'> <a href='javascript:void(0)'>link</a></p></body></html>")
	got := string(CleanHTML(in))
	for _, bad := range []string{"script", "private", "secret", "click", "file:", "javascript", "url(", "<img"} {
		if strings.Contains(got, bad) {
			t.Fatal("unexpected data", got)
		}
	}
	if !strings.Contains(got, "font-weight:bold;color:#123456;") || !strings.Contains(got, "<b>你好</b> <i>world</i>") {
		t.Fatal(got)
	}
	if len(CleanHTML([]byte(strings.Repeat("<b>", 129)+"text"))) != 0 || len(CleanHTML(make([]byte, MaxHTML+1))) != 0 {
		t.Fatal("rich data limit")
	}
}
