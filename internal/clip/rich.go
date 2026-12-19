package clip

import (
	"bytes"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
)

// CF_HTML offsets are byte offsets, including for Chinese and emoji.
func htmlClipboard(b []byte) []byte {
	const header = "Version:1.0\r\nStartHTML:%010d\r\nEndHTML:%010d\r\nStartFragment:%010d\r\nEndFragment:%010d\r\n"
	const start = "<html><head><meta charset=\"utf-8\"></head><body><!--StartFragment-->"
	const end = "<!--EndFragment--></body></html>"
	n := len(fmt.Sprintf(header, 0, 0, 0, 0))
	a := n + len(start)
	z := a + len(b)
	return []byte(fmt.Sprintf(header, n, z+len(end), a, z) + start + string(b) + end)
}
func htmlFragment(b []byte) []byte {
	b = bytes.TrimRight(b, "\x00")
	if !bytes.HasPrefix(b, []byte("Version:")) {
		return b
	}
	offset := func(name string) int {
		_, tail, ok := bytes.Cut(b[:min(2048, len(b))], []byte(name+":"))
		if !ok {
			return -1
		}
		line, _, _ := bytes.Cut(tail, []byte("\n"))
		n, err := strconv.Atoi(strings.TrimSpace(string(line)))
		if err != nil {
			return -1
		}
		return n
	}
	for _, part := range []string{"Fragment", "HTML"} {
		a, z := offset("Start"+part), offset("End"+part)
		if a >= 0 && a < z && z <= len(b) {
			return b[a:z]
		}
	}
	return nil
}

func safeStyle(s string) string {
	var b strings.Builder
	for _, rule := range strings.Split(s, ";") {
		k, v, ok := strings.Cut(rule, ":")
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		if !ok || len(v) == 0 || len(v) > 120 || strings.Trim(v, "-#%,. 0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" {
			continue
		}
		switch k {
		case "color", "background-color", "font-weight", "font-size", "font-style", "font-family", "text-decoration", "text-align", "vertical-align", "white-space", "border", "border-collapse", "padding":
			b.WriteString(k + ":" + v + ";")
		}
	}
	return b.String()
}

// Reconstruct an inert, bounded fragment on both sides of the connection.
// Never forward clipboard headers, hidden workbook metadata, file links,
// embedded objects, event handlers, images or resource-loading CSS.
func CleanHTML(b []byte) []byte {
	if len(b) == 0 || len(b) > MaxHTML || !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
		return nil
	}
	t := html.NewTokenizer(bytes.NewReader(b))
	var out bytes.Buffer
	var stack []string
	var skip string
	content := false
	for count := 0; count < 400000; count++ {
		if out.Len() > MaxHTML {
			return nil
		}
		kind := t.Next()
		if kind == html.ErrorToken {
			if t.Err() != io.EOF || !content {
				return nil
			}
			for i := len(stack) - 1; i >= 0; i-- {
				out.WriteString("</" + stack[i] + ">")
			}
			if out.Len() > MaxHTML {
				return nil
			}
			return out.Bytes()
		}
		if kind == html.TextToken {
			if skip == "" {
				s := string(t.Text())
				if strings.TrimSpace(s) != "" {
					content = true
				}
				out.WriteString(html.EscapeString(s))
			}
			continue
		}
		if kind != html.StartTagToken && kind != html.SelfClosingTagToken && kind != html.EndTagToken {
			continue
		}
		name, more := t.TagName()
		tag := string(name)
		if skip != "" {
			if kind == html.EndTagToken && tag == skip {
				skip = ""
			}
			continue
		}
		if kind == html.EndTagToken {
			for i := len(stack) - 1; i >= 0; i-- {
				if stack[i] == tag {
					for j := len(stack) - 1; j >= i; j-- {
						out.WriteString("</" + stack[j] + ">")
					}
					stack = stack[:i]
					break
				}
			}
			continue
		}
		switch tag {
		case "head", "script", "style", "iframe", "object", "svg", "math", "template", "noscript", "title":
			if kind == html.StartTagToken {
				skip = tag
			}
			continue
		case "p", "div", "b", "i", "strong", "em", "u", "s", "sub", "sup", "br", "blockquote", "pre", "code", "span", "ol", "ul", "li", "h1", "h2", "h3", "h4", "h5", "h6", "a", "table", "thead", "tbody", "tfoot", "tr", "td", "th", "caption":
		default:
			continue
		}
		if len(stack) >= 128 {
			return nil
		}
		out.WriteString("<" + tag)
		for more {
			k, v, next := t.TagAttr()
			more = next
			if len(v) > 2048 {
				continue
			}
			key, value := string(k), string(v)
			switch key {
			case "style":
				value = safeStyle(value)
				if value == "" {
					continue
				}
			case "rowspan", "colspan", "border":
				n, e := strconv.Atoi(value)
				if e != nil || n < 1 || n > 1000 {
					continue
				}
			case "href":
				u, e := url.Parse(value)
				if e != nil || tag != "a" || u.Host == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
					continue
				}
			default:
				continue
			}
			out.WriteString(" " + key + "=\"" + html.EscapeString(value) + "\"")
		}
		out.WriteByte('>')
		if tag != "br" {
			if kind == html.SelfClosingTagToken {
				out.WriteString("</" + tag + ">")
			} else {
				stack = append(stack, tag)
			}
		}
	}
	return nil
}

func plainHTML(data []byte) []byte {
	t := html.NewTokenizer(bytes.NewReader(data))
	var out bytes.Buffer
	cell := false
	for out.Len() <= MaxText {
		switch t.Next() {
		case html.ErrorToken:
			return bytes.TrimRight(out.Bytes(), "\n")
		case html.TextToken:
			out.Write(t.Text())
		case html.StartTagToken, html.EndTagToken:
			raw := t.Raw()
			end := len(raw) > 1 && raw[1] == '/'
			name, _ := t.TagName()
			switch string(name) {
			case "td", "th":
				if !end {
					if cell {
						out.WriteByte('\t')
					}
					cell = true
				}
			case "tr", "p", "div", "li":
				if end {
					out.WriteByte('\n')
					cell = false
				}
			case "br":
				out.WriteByte('\n')
			}
		}
	}
	return nil
}

func textItem(plain, markup []byte) Item {
	clean := CleanHTML(htmlFragment(markup))
	if len(plain) == 0 && len(clean) > 0 {
		plain = plainHTML(clean)
	}
	if len(plain) == 0 || len(plain) > MaxText || !utf8.Valid(plain) || bytes.IndexByte(plain, 0) >= 0 {
		return Item{}
	}
	return Item{Kind: Text, Bytes: plain, HTML: clean}
}
