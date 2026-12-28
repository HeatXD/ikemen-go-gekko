package steam

/*
#include <stdlib.h>
#include "steam.h"
*/
import "C"

import (
	"errors"
	"strconv"
	"unsafe"
)

const (
	hostKey = "host"

	enterNotFound = 2
	enterDenied   = 3
	enterFull     = 4

	maxLobbySize = 250
)

type Member struct {
	ID   uint64
	Name string
}

type Lobby struct {
	ID      uint64
	Host    uint64
	Members []Member
}

type lobbyState struct {
	id      C.uint64_t
	call    C.uint64_t
	hosting bool
	err     error
	invite  uint64
}

var lobby lobbyState

func CreateLobby(size int) error {
	if size > maxLobbySize {
		size = maxLobbySize
	}
	return lobby.start(true, func() C.uint64_t { return C.steam_create_lobby(C.int(size)) })
}

func JoinLobby(id uint64) error {
	return lobby.start(false, func() C.uint64_t { return C.steam_join_lobby(C.uint64_t(id)) })
}

func LeaveLobby() {
	call(func() { lobby.leave() })
}

func CurrentLobby() (current Lobby, err error) {
	if !call(func() {
		err = lobby.err
		if err != nil || lobby.id == 0 {
			return
		}
		current.ID = uint64(lobby.id)
		current.Host, _ = strconv.ParseUint(lobby.data(hostKey), 10, 64)
		present := false
		for i := 0; i < int(C.steam_lobby_size(lobby.id)); i++ {
			id := C.steam_lobby_member(lobby.id, C.int(i))
			current.Members = append(current.Members, Member{uint64(id), C.GoString(C.steam_name(id))})
			present = present || uint64(id) == current.Host
		}
		if current.Host != 0 && !present {
			err = errors.New("the host left the lobby")
		}
	}) {
		err = ErrNotRunning
	}
	return current, err
}

func InviteToLobby() (opened bool) {
	call(func() { opened = lobby.id != 0 && bool(C.steam_invite(lobby.id)) })
	return opened
}

func SetInvite(id uint64) {
	mu.Lock()
	defer mu.Unlock()
	lobby.invite = id
}

func HasInvite() bool {
	mu.Lock()
	defer mu.Unlock()
	return running && lobby.invite != 0
}

func TakeInvite() (id uint64) {
	call(func() { id, lobby.invite = lobby.invite, 0 })
	return id
}

func (s *lobbyState) start(hosting bool, request func() C.uint64_t) error {
	var err error
	if !call(func() {
		s.leave()
		s.hosting = hosting
		if s.call = request(); s.call == 0 {
			err = errors.New("Steam did not accept the lobby request")
		}
	}) {
		return ErrNotRunning
	}
	return err
}

func (s *lobbyState) leave() {
	if s.id != 0 {
		C.steam_leave_lobby(s.id)
	}
	s.id, s.call, s.err = 0, 0, nil
}

func (s *lobbyState) handle(event *C.steam_event) {
	switch event.kind {
	case C.EVENT_INVITE:
		s.invite = uint64(event.lobby)
	case C.EVENT_LOBBY_CLOSED:
		if s.id != 0 && s.id == event.lobby {
			s.id = 0
			s.err = errors.New("the connection to the lobby was lost")
		}
	case C.EVENT_LOBBY_ENTERED:
		if s.call == 0 || s.call != event.call {
			C.steam_leave_lobby(event.lobby)
			return
		}
		s.id, s.call = event.lobby, 0
		if s.hosting {
			s.setData(hostKey, strconv.FormatUint(uint64(C.steam_id()), 10))
		}
	case C.EVENT_LOBBY_FAILED:
		if s.call != 0 && s.call == event.call {
			s.call = 0
			s.err = lobbyError(s.hosting, int(event.reason))
		}
	}
}

func lobbyError(hosting bool, reason int) error {
	switch {
	case hosting:
		return errors.New("cannot create a lobby")
	case reason == enterNotFound:
		return errors.New("the lobby no longer exists")
	case reason == enterDenied:
		return errors.New("the lobby is not open to you")
	case reason == enterFull:
		return errors.New("the lobby is full")
	}
	return errors.New("cannot join the lobby")
}

func (s *lobbyState) data(key string) string {
	name := C.CString(key)
	defer C.free(unsafe.Pointer(name))
	return C.GoString(C.steam_lobby_data(s.id, name))
}

func (s *lobbyState) setData(key, value string) {
	name, text := C.CString(key), C.CString(value)
	defer C.free(unsafe.Pointer(name))
	defer C.free(unsafe.Pointer(text))
	C.steam_set_lobby_data(s.id, name, text)
}
