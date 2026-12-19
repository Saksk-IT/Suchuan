// Package cocoa provides the Foundation types used by the macOS adapters.
// Objects returned by Str and Data belong to the current autorelease pool.
package cocoa

import (
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

func Framework(name string) (uintptr, error) {
	return purego.Dlopen("/System/Library/Frameworks/"+name+".framework/"+name, purego.RTLD_NOW|purego.RTLD_GLOBAL)
}

// NewDelegate exposes the callbacks by selector. Dynamically loaded frameworks
// may not publish all protocol objects. Passing a missing one to the Objective-C
// runtime during class registration can crash the app before its window opens.
func NewDelegate(name string, methods []objc.MethodDef) (objc.ID, error) {
	base := objc.GetClass("NSObject")
	if base == 0 {
		return 0, fmt.Errorf("无法加载 NSObject，不能创建 %s", name)
	}
	cls, err := objc.RegisterClass(name, base, nil, nil, methods)
	if err != nil {
		return 0, err
	}
	obj := objc.ID(cls).Send(Sel("new"))
	if obj == 0 {
		return 0, fmt.Errorf("无法创建 %s", name)
	}
	for i, method := range methods {
		if !objc.Send[bool](obj, Sel("respondsToSelector:"), method.Cmd) {
			obj.Send(Sel("release"))
			return 0, fmt.Errorf("%s 的第 %d 个回调未注册", name, i+1)
		}
	}
	return obj, nil
}

var selectors sync.Map

func Sel(name string) objc.SEL {
	if v, ok := selectors.Load(name); ok {
		return v.(objc.SEL)
	}
	s := objc.RegisterName(name)
	selectors.Store(name, s)
	return s
}
func Class(name string) objc.ID { return objc.ID(objc.GetClass(name)) }
func Str(s string) objc.ID      { return Class("NSString").Send(Sel("stringWithUTF8String:"), s) }
func String(v objc.ID) string {
	if v == 0 {
		return ""
	}
	return objc.Send[string](v, Sel("UTF8String"))
}
func Data(b []byte) objc.ID {
	v := Class("NSData").Send(Sel("dataWithBytes:length:"), unsafe.SliceData(b), uintptr(len(b)))
	runtime.KeepAlive(b)
	return v
}
func Bytes(v objc.ID, max int) []byte {
	if v == 0 {
		return nil
	}
	n := int(v.Send(Sel("length")))
	if n <= 0 || n > max {
		return nil
	}
	b := make([]byte, n)
	v.Send(Sel("getBytes:length:"), &b[0], uintptr(n))
	runtime.KeepAlive(b)
	return b
}

func Pool() func() {
	runtime.LockOSThread()
	pool := Class("NSAutoreleasePool").Send(Sel("new"))
	return func() { pool.Send(Sel("drain")); runtime.UnlockOSThread() }
}
