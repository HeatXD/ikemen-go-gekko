package main

import (
	"runtime"
	"sync"
	"unsafe"

	"github.com/veandco/go-sdl2/sdl"
	"golang.org/x/sys/windows"
)

const (
	windowHasOwnThread = true
	windowPumpInterval = 10
	qsAllInput         = 0x04FF
	mwmoInputAvailable = 0x0004
)

var (
	user32                = windows.NewLazySystemDLL("user32.dll")
	procPostThreadMessage = user32.NewProc("PostThreadMessageW")
	procPeekMessage       = user32.NewProc("PeekMessageW")
	procMsgWait           = user32.NewProc("MsgWaitForMultipleObjectsEx")
)

type windowCall struct {
	run  func()
	done chan any
}

type windowThread struct {
	start   sync.Once
	id      uint32
	calls   chan windowCall
	stopped bool
	events  [64]sdl.Event
	pending []sdl.Event
}

var windowOwner windowThread

func (t *windowThread) loop(ready chan struct{}) {
	runtime.LockOSThread()
	t.id = windows.GetCurrentThreadId()
	var message [64]byte
	procPeekMessage.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0, 0)
	close(ready)
	t.run(<-t.calls)
	for !t.stopped {
		sdl.PumpEvents()
		procMsgWait.Call(0, 0, windowPumpInterval, qsAllInput, mwmoInputAvailable)
		for waiting := true; waiting && !t.stopped; {
			select {
			case call := <-t.calls:
				t.run(call)
			default:
				waiting = false
			}
		}
	}
}

func (t *windowThread) run(call windowCall) {
	defer func() { call.done <- recover() }()
	call.run()
}

func onWindowThread(f func()) {
	t := &windowOwner
	t.start.Do(func() {
		t.calls = make(chan windowCall, 1)
		ready := make(chan struct{})
		go t.loop(ready)
		<-ready
	})
	call := windowCall{f, make(chan any, 1)}
	t.calls <- call
	procPostThreadMessage.Call(uintptr(t.id), 0, 0, 0)
	if failure := <-call.done; failure != nil {
		panic(failure)
	}
}

func stopWindowThread() {
	windowOwner.stopped = true
}

func nextWindowEvent() sdl.Event {
	t := &windowOwner
	if len(t.pending) == 0 {
		n, _ := sdl.PeepEvents(t.events[:], sdl.GETEVENT, sdl.FIRSTEVENT, sdl.LASTEVENT)
		if n <= 0 {
			return nil
		}
		t.pending = t.events[:n]
	}
	event := t.pending[0]
	t.pending = t.pending[1:]
	return event
}

func updateControllers() {
	sdl.GameControllerUpdate()
}
