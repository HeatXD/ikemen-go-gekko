package steam

/*
#cgo CFLAGS: -O2
#cgo linux LDFLAGS: -ldl
#include <stdlib.h>
#include "steam.h"
*/
import "C"

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"unsafe"
)

var (
	ErrNotInstalled = errors.New("the Steam library is not next to the game")
	ErrNotRunning   = errors.New("Steam is not available")

	mu          sync.Mutex
	running     bool
	listeners   = make(map[C.uint32_t]*transport)
	connections = make(map[C.uint32_t]*transport)
)

func Start() error {
	mu.Lock()
	defer mu.Unlock()
	if running {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	path := findLibrary(filepath.Dir(exe))
	if path == "" {
		return ErrNotInstalled
	}
	name := C.CString(path)
	defer C.free(unsafe.Pointer(name))
	var message [1024]C.char
	if !C.steam_start(name, &message[0]) {
		return errors.New(C.GoString(&message[0]))
	}
	running = true
	return nil
}

func findLibrary(folder string) string {
	folders := []string{folder}
	if contents := filepath.Dir(folder); runtime.GOOS == "darwin" && filepath.Base(contents) == "Contents" {
		folders = append(folders, filepath.Join(contents, "Frameworks"), filepath.Join(contents, "..", ".."))
	}
	for _, folder := range folders {
		path := filepath.Join(folder, libraryName())
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return ""
}

func libraryName() string {
	switch runtime.GOOS {
	case "windows":
		if runtime.GOARCH == "386" {
			return "steam_api.dll"
		}
		return "steam_api64.dll"
	case "darwin":
		return "libsteam_api.dylib"
	}
	return "libsteam_api.so"
}

func Stop() {
	mu.Lock()
	defer mu.Unlock()
	if running {
		running = false
		C.steam_stop()
	}
}

func Update() {
	call(func() {
		C.steam_update()
		var event C.steam_event
		for C.steam_next_event(&event) {
			if event.kind != C.EVENT_CONNECTION {
				lobby.handle(&event)
				continue
			}
			t := connections[event.connection]
			if t == nil {
				t = listeners[event.listener]
			}
			if t != nil {
				t.events = append(t.events, event)
			}
		}
		lobby.manage()
	})
}

func ID() (id uint64) {
	call(func() { id = uint64(C.steam_id()) })
	return id
}

func call(f func()) bool {
	mu.Lock()
	defer mu.Unlock()
	if running {
		f()
	}
	return running
}
