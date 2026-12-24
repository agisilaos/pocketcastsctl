package browsercontrol

import (
	"context"
	"encoding/binary"
	"fmt"
	"sync"
	"time"

	"github.com/ebitengine/purego"
)

// The distribution builds with CGO_ENABLED=0. Resolve the public Apple Event
// Manager functions lazily so other commands don't load the AE framework.
// AEDesc is an opaque four-byte type plus a pointer, packed by the SDK.
// Reserve two aligned machine words and only pass descriptors by address.
type descriptor [2]uint64

type eventAPI struct {
	build   func(uint32, uint32, uint32, string, int, int16, int32, *descriptor, uintptr, string) int32
	send    func(*descriptor, *descriptor, int32, int64) int32
	dispose func(*descriptor) int16
	get     func(*descriptor, uint32, uint32, *descriptor) int16
	put     func(*descriptor, uint32, uint32, []byte, int) int16
	size    func(*descriptor) int
	data    func(*descriptor, []byte, int) int16
	count   func(*descriptor, *int) int16
	nth     func(*descriptor, int, uint32, *uint32, *descriptor) int16
}

var loadEvents = sync.OnceValue(func() *eventAPI {
	h, err := purego.Dlopen("/System/Library/Frameworks/CoreServices.framework/Frameworks/AE.framework/AE", purego.RTLD_LAZY)
	if err != nil {
		return nil
	}
	api := new(eventAPI)
	for name, dst := range map[string]any{
		"AEBuildAppleEvent": &api.build, "AESendMessage": &api.send, "AEDisposeDesc": &api.dispose,
		"AEGetParamDesc": &api.get, "AEPutParamPtr": &api.put, "AEGetDescDataSize": &api.size,
		"AEGetDescData": &api.data, "AECountItems": &api.count, "AEGetNthDesc": &api.nth,
	} {
		addr, err := purego.Dlsym(h, name)
		if err != nil {
			_ = purego.Dlclose(h)
			return nil
		}
		purego.RegisterFunc(dst, addr)
	}
	return api
})

func fourCC(s string) uint32 { return binary.BigEndian.Uint32([]byte(s)) }

func (a *eventAPI) text(d *descriptor, key string) (string, bool) {
	var value descriptor
	if a.get(d, fourCC(key), fourCC("utf8"), &value) != 0 {
		return "", false
	}
	defer a.dispose(&value)
	n := a.size(&value)
	if n <= 0 {
		return "", n == 0
	}
	b := make([]byte, n)
	if a.data(&value, b, n) != 0 {
		return "", false
	}
	return string(b), true
}

func (a *eventAPI) each(list *descriptor, visit func(int, *descriptor) bool) bool {
	var n int
	if a.count(list, &n) != 0 {
		return false
	}
	for i := 1; i <= n; i++ {
		var item descriptor
		var key uint32
		if a.nth(list, i, fourCC("****"), &key, &item) != 0 {
			return false
		}
		ok := visit(i, &item)
		a.dispose(&item)
		if !ok {
			return false
		}
	}
	return true
}

type eventParam struct {
	key, kind string
	data      []byte
}

// Only fixed object specifiers and numeric tab/window indices go into
// AEBuild's format string. Pass JavaScript and URLs as separate UTF-8 data.
func (a *eventAPI) exchange(ctx context.Context, class, id, target string, param eventParam, reply *descriptor) error {
	const bundle = "com.google.Chrome"
	var event descriptor
	status := a.build(fourCC(class), fourCC(id), fourCC("bund"), bundle, len(bundle), -1, 0, &event, 0, "'----':"+target)
	if status != 0 {
		return fmt.Errorf("build Chrome Apple event: %d", status)
	}
	defer a.dispose(&event)
	if param.key != "" {
		if rc := a.put(&event, fourCC(param.key), fourCC(param.kind), param.data, len(param.data)); rc != 0 {
			return fmt.Errorf("prepare Chrome Apple event: %d", rc)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// AEMach.h uses a signed long for timeOutInTicks on Darwin.
	ticks := int64(-1)
	if deadline, ok := ctx.Deadline(); ok {
		ticks = int64(max(1, time.Until(deadline)/(time.Second/60)))
	}
	// kAEWaitReply | kAECanInteract, the system's normal permission checks.
	if rc := a.send(&event, reply, 0x23, ticks); rc != 0 {
		return fmt.Errorf("Chrome Apple event failed (%d)", rc)
	}
	if msg, ok := a.text(reply, "errs"); ok && msg != "" {
		return fmt.Errorf("Google Chrome: %s", msg)
	}
	if n, ok := a.text(reply, "errn"); ok && n != "0" {
		return fmt.Errorf("Chrome Apple event failed (%s)", n)
	}
	return nil
}
