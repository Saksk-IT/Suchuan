package clip

import (
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ebitengine/purego/objc"
	"suchuan/internal/cocoa"
)

// Finder asks for one file URL per root. One download is shared by every
// request, including repeated pastes and explicit preparation from the UI.
type fileOffer struct {
	item      Item
	indices   map[objc.ID]int
	start     sync.Once
	done      chan struct{}
	republish atomic.Bool
	manual    bool
	paths     []string
	err       error
}

func (b *Board) promise(d Item, seq uint32) error {
	roots := 0
	for _, f := range d.Files {
		if !strings.Contains(f.Path, "\\") {
			roots++
		}
	}
	if roots == 0 || d.Pull == nil {
		return Invalid
	}
	o := &fileOffer{item: d, done: make(chan struct{})}
	// A multi-selection needs a separate URL per pasteboard item. If AppKit
	// refuses an item provider, the owner can instead supply the whole list.
	if roots > 1 && roots <= 512 {
		items := cocoa.Class("NSMutableArray").Send(cocoa.Sel("array"))
		types := cocoa.Class("NSArray").Send(cocoa.Sel("arrayWithObject:"), cocoa.Str(fileType))
		o.indices = make(map[objc.ID]int, roots)
		for i := range roots {
			item := cocoa.Class("NSPasteboardItem").Send(cocoa.Sel("new"))
			items.Send(cocoa.Sel("addObject:"), item)
			item.Send(cocoa.Sel("release"))
			if !objc.Send[bool](item, cocoa.Sel("setDataProvider:forTypes:"), b.provider, types) {
				break
			}
			o.indices[item] = i
		}
		if len(o.indices) == roots && setString(items.Send(cocoa.Sel("firstObject")), markType, "1") {
			if !d.Allowed() || b.sequence() != seq {
				return Invalid
			}
			b.offer.Store(nil)
			b.pb.Send(cocoa.Sel("clearContents"))
			seq = b.sequence()
			b.offer.Store(o)
			if objc.Send[bool](b.pb, cocoa.Sel("writeObjects:"), items) {
				changeCount.Store(b.sequence())
				return nil
			}
			b.offer.Store(nil)
			changeCount.Store(seq)
		}
		o.indices = nil
	}
	if !d.Allowed() || b.sequence() != seq {
		return Invalid
	}
	types := cocoa.Class("NSMutableArray").Send(cocoa.Sel("array"))
	if roots == 1 {
		types.Send(cocoa.Sel("addObject:"), cocoa.Str(fileType))
	}
	types.Send(cocoa.Sel("addObject:"), cocoa.Str(filenamesType))
	types.Send(cocoa.Sel("addObject:"), cocoa.Str(markType))
	b.offer.Store(nil)
	declared := uint32(b.pb.Send(cocoa.Sel("declareTypes:owner:"), types, b.provider))
	if b.sequence() != declared || !d.Allowed() {
		return Invalid
	}
	b.offer.Store(o)
	changeCount.Store(declared)
	if !setString(b.pb, markType, "1") || b.sequence() != declared {
		if b.sequence() != declared {
			b.offer.Store(nil)
			return Invalid
		}
		return ErrPrepare
	}
	return nil
}

func (b *Board) begin(o *fileOffer) {
	o.start.Do(func() {
		b.busy.Add(1)
		go func() {
			defer b.busy.Add(-1)
			o.paths, o.err = StageFiles(o.item)
			if o.err == nil && o.item.Prepared != nil {
				o.item.Prepared(o.paths[0])
			}
			close(o.done)
		}()
	})
}
func (b *Board) CanPrepare() bool {
	o := b.offer.Load()
	if o == nil || !o.item.Allowed() {
		return false
	}
	select {
	case <-o.done:
		return false
	default:
		return !o.republish.Load()
	}
}
func (b *Board) Prepare() {
	o := b.offer.Load()
	if o == nil || !o.item.Allowed() {
		return
	}
	o.republish.Store(true)
	b.begin(o)
}

func (b *Board) await(o *fileOffer) bool {
	if !o.item.Allowed() || o.republish.Load() {
		return false
	}
	b.begin(o)
	select {
	case <-o.done:
		return o.err == nil && o.item.Allowed() && b.offer.Load() == o
	case <-time.After(1200 * time.Millisecond):
		// A synchronous provider must not hold up Finder for a large
		// transfer. Publish the verified URLs when the batch finishes.
		o.republish.Store(true)
		return false
	}
}

func (b *Board) provide(_ objc.ID, _ objc.SEL, _ objc.ID, item, t objc.ID) {
	o := b.offer.Load()
	if o == nil || cocoa.String(t) != fileType {
		return
	}
	i, ok := o.indices[item]
	if ok && b.await(o) && (i >= len(o.paths) || !setURL(item, o.paths[i])) {
		o.republish.Store(true)
	}
}

func (b *Board) provideSelection(_ objc.ID, _ objc.SEL, pb, t objc.ID) {
	o := b.offer.Load()
	kind := cocoa.String(t)
	if o == nil || o.manual || o.indices != nil || (kind != fileType && kind != filenamesType) || !b.await(o) {
		return
	}
	ok := false
	if kind == fileType && len(o.paths) == 1 {
		ok = setURL(pb, o.paths[0])
	} else if kind == filenamesType {
		names := cocoa.Class("NSMutableArray").Send(cocoa.Sel("array"))
		for _, path := range o.paths {
			names.Send(cocoa.Sel("addObject:"), cocoa.Str(path))
		}
		ok = objc.Send[bool](pb, cocoa.Sel("setPropertyList:forType:"), names, t)
	}
	if !ok {
		o.republish.Store(true)
	}
}

func (b *Board) finishOffer() {
	o := b.offer.Load()
	if o == nil {
		return
	}
	select {
	case <-o.done:
	default:
		return
	}
	if o.err != nil {
		b.offer.Store(nil)
		if o.item.Allowed() && b.Message != nil {
			if o.err == ErrSpace {
				b.Message(ErrSpace.Error())
			} else {
				b.Message("文件未能准备完毕，请在来源设备重新复制")
			}
		}
	} else if o.republish.Load() && o.item.Allowed() {
		err := b.install(o.item, Seq(), o.paths)
		if err != nil {
			b.offer.CompareAndSwap(o, nil)
			if b.Message != nil {
				b.Message("剪贴板已变化或写入失败，请在来源设备重新复制文件")
			}
		} else if b.Message != nil {
			b.Message("文件已准备好，可按 ⌘V 粘贴或打开文件夹拖入上传区")
		}
	}
}
