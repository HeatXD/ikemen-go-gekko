//go:build !windows

package main

import "github.com/veandco/go-sdl2/sdl"

const windowHasOwnThread = false

func onWindowThread(f func()) {
	f()
}

func stopWindowThread() {}

func nextWindowEvent() sdl.Event {
	return sdl.PollEvent()
}

func updateControllers() {}
