package clip

import (
	"errors"
	"strings"

	"github.com/ebitengine/purego/objc"
	"suchuan/internal/cocoa"
)

// A Finder selection may contain file reference URLs, not just path strings.
// Only call this for file pasteboard types or the system file picker. Text
// that looks like a file path must never trigger a local file read.
func localURLs(urls objc.ID) ([]string, error) {
	n := int(urls.Send(cocoa.Sel("count")))
	if n < 1 || n > MaxFiles {
		return nil, ErrSelection
	}
	paths := make([]string, 0, n)
	for i := range n {
		u := urls.Send(cocoa.Sel("objectAtIndex:"), i)
		if !objc.Send[bool](u, cocoa.Sel("isFileURL")) {
			return nil, ErrSelection
		}
		path, err := filePath(cocoa.String(u.Send(cocoa.Sel("absoluteString"))))
		if err != nil {
			return nil, ErrSelection
		}
		if objc.Send[bool](u, cocoa.Sel("isFileReferenceURL")) {
			resolved := u.Send(cocoa.Sel("filePathURL"))
			path, err = filePath(cocoa.String(resolved.Send(cocoa.Sel("absoluteString"))))
			if err != nil || strings.HasPrefix(path, "/.file/") {
				return nil, ErrSelection
			}
		}
		paths = append(paths, path)
	}
	return paths, nil
}

func (b *Board) finderSelection(legacy bool) ([]string, error) {
	items := b.pb.Send(cocoa.Sel("pasteboardItems"))
	n := int(items.Send(cocoa.Sel("count")))
	if n > MaxFiles {
		return nil, Invalid
	}
	classes := cocoa.Class("NSArray").Send(cocoa.Sel("arrayWithObject:"), cocoa.Class("NSURL"))
	urls := b.pb.Send(cocoa.Sel("readObjectsForClasses:options:"), classes, objc.ID(0))
	paths, err := localURLs(urls)
	// A legacy pasteboard may have one item containing many filenames.
	if legacy {
		names := b.pb.Send(cocoa.Sel("propertyListForType:"), cocoa.Str(filenamesType))
		if objc.Send[bool](names, cocoa.Sel("isKindOfClass:"), cocoa.Class("NSArray")) {
			count := int(names.Send(cocoa.Sel("count")))
			if count > MaxFiles {
				return nil, Invalid
			}
			if count > len(paths) && count >= n {
				out := make([]string, 0, count)
				for i := range count {
					name := names.Send(cocoa.Sel("objectAtIndex:"), i)
					if !objc.Send[bool](name, cocoa.Sel("isKindOfClass:"), cocoa.Class("NSString")) {
						return nil, ErrSelection
					}
					path, e := finderPath(cocoa.String(name))
					if e != nil {
						return nil, ErrSelection
					}
					out = append(out, path)
				}
				return out, nil
			}
		}
	}
	if err == nil && len(paths) >= n {
		return paths, nil
	}
	if n == 0 {
		return nil, ErrSelection
	}
	// Some applications expose only the per-item public.file-url data.
	paths = make([]string, 0, n)
	for i := range n {
		item := items.Send(cocoa.Sel("objectAtIndex:"), i)
		raw := cocoa.String(item.Send(cocoa.Sel("stringForType:"), cocoa.Str(fileType)))
		path, e := filePath(raw)
		if e != nil || strings.HasPrefix(path, "/.file/") {
			return nil, ErrSelection
		}
		paths = append(paths, path)
	}
	return paths, nil
}

// Give Finder real file URLs after the complete selection has been staged.
// Recording our own changeCount prevents echo without adding an extra item.
func (b *Board) writeURLs(paths []string, seq uint32, allowed func() bool) error {
	if len(paths) == 0 || len(paths) > MaxFiles {
		return Invalid
	}
	urls := cocoa.Class("NSMutableArray").Send(cocoa.Sel("array"))
	for _, path := range paths {
		if _, err := finderPath(path); err != nil {
			return err
		}
		u := cocoa.Class("NSURL").Send(cocoa.Sel("fileURLWithPath:"), cocoa.Str(path))
		if u == 0 {
			return Invalid
		}
		urls.Send(cocoa.Sel("addObject:"), u)
	}
	if !allowed() || b.sequence() != seq {
		return Invalid
	}
	b.pb.Send(cocoa.Sel("clearContents"))
	ok := objc.Send[bool](b.pb, cocoa.Sel("writeObjects:"), urls)
	changeCount.Store(b.sequence())
	if !ok {
		return Invalid
	}
	b.offer.Store(nil)
	return nil
}

// ChooseFiles lets the user explicitly grant access when a file is in a
// protected folder or the source application only copies a private format.
func (b *Board) ChooseFiles() error {
	if !b.formats().Files {
		return errors.New("请开启文件同步，并确认有允许发送的在线设备")
	}
	panel := cocoa.Class("NSOpenPanel").Send(cocoa.Sel("openPanel"))
	panel.Send(cocoa.Sel("setCanChooseFiles:"), true)
	panel.Send(cocoa.Sel("setCanChooseDirectories:"), true)
	panel.Send(cocoa.Sel("setAllowsMultipleSelection:"), true)
	panel.Send(cocoa.Sel("setResolvesAliases:"), false)
	panel.Send(cocoa.Sel("setPrompt:"), cocoa.Str("复制并发送"))
	panel.Send(cocoa.Sel("setMessage:"), cocoa.Str("将选中的文件复制到剪贴板，并同步给所有已允许发送的在线设备。"))
	if panel.Send(cocoa.Sel("runModal")) != 1 {
		return nil
	}
	paths, err := localURLs(panel.Send(cocoa.Sel("URLs")))
	if err != nil {
		return err
	}
	if err = b.writeURLs(paths, b.sequence(), func() bool { return b.formats().Files }); err != nil {
		return errors.New("无法将选中的文件写入剪贴板，请重试")
	}
	b.onChange()
	b.sendCopy(Item{Kind: Files, Local: paths}, "", Seq())
	return nil
}
