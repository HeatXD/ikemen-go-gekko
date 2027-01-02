//go:build !nosteam

package steam

/*
#include <stdlib.h>
#include "steam.h"
*/
import "C"

import (
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/exp/slices"
)

const (
	gameKey       = "game"
	nameKey       = "name"
	pingKey       = "ping"
	quickKey      = "quick"
	roomKey       = "room"
	readyKey      = "ready"
	watchKey      = "watch"
	matchesKey    = "matches"
	spectatorsKey = "spectators"
	resultKey     = "result"

	enterNotFound = 2
	enterDenied   = 3
	enterFull     = 4

	maxFoundRooms = 50
	maxNameLength = 64
	pingTextSize  = 1024
	manageTime    = 200 * time.Millisecond
)

type lobbyState struct {
	id         C.uint64_t
	call       C.uint64_t
	target     C.uint64_t
	hosting    bool
	game       string
	quick      bool
	spectators int
	err        error
	invite     uint64
	search     C.uint64_t
	found      []FoundRoom
	keeper     roomKeeper
	managed    time.Time
	announced  string
}

var lobby lobbyState

func CreateRoom(kind RoomType, spectators int, game string, quick bool) error {
	return lobby.start(true, func() C.uint64_t {
		lobby.game, lobby.quick, lobby.spectators = game, quick, spectators
		return C.steam_create_lobby(C.int(kind), C.int(roomSize(1, spectators)))
	})
}

func JoinRoom(id uint64, game string, quick bool) error {
	return lobby.start(false, func() C.uint64_t {
		lobby.game, lobby.quick, lobby.target = game, quick, C.uint64_t(id)
		return C.steam_join_lobby(lobby.target)
	})
}

func LeaveRoom() {
	call(func() { lobby.leave() })
}

func CurrentRoom() (current Room, err error) {
	if !call(func() {
		err = lobby.err
		if err == nil && lobby.id != 0 {
			current = lobby.current()
		}
	}) {
		err = ErrNotRunning
	}
	return current, err
}

func SetReady(ready bool) {
	call(func() {
		if lobby.id == 0 {
			return
		}
		value := ""
		if ready {
			state := decodeRoom(lobbyData(lobby.id, roomKey))
			match := state.matchOf(uint64(C.steam_id()))
			if match == nil {
				return
			}
			value = strconv.Itoa(match.Number)
		}
		setMemberData(lobby.id, readyKey, value)
	})
}

func SetWatching(watching, force bool) (accepted bool) {
	call(func() {
		if lobby.id == 0 || watching && !force && lobby.otherWatchers() >= spectators(lobby.id) {
			return
		}
		accepted = true
		value := ""
		if watching {
			value = "1"
			setMemberData(lobby.id, readyKey, "")
		}
		setMemberData(lobby.id, watchKey, value)
	})
	return accepted
}

func SetMaxMatches(count int) {
	call(func() {
		if lobby.id != 0 && C.steam_lobby_owner(lobby.id) == C.steam_id() {
			setLobbyData(lobby.id, matchesKey, strconv.Itoa(count))
		}
	})
}

func CalledFrom(match int) (called bool) {
	call(func() {
		if match == 0 || lobby.id == 0 || isWatching(lobby.id, C.steam_id()) {
			return
		}
		state := decodeRoom(lobbyData(lobby.id, roomKey))
		if state.matchOf(uint64(C.steam_id())) != nil {
			called = slices.IndexFunc(state.matches[:], func(m Match) bool { return m.Number == match && m.Playing }) >= 0
		}
	})
	return called
}

func ReportResult(result Result) {
	call(func() {
		if lobby.id != 0 {
			setMemberData(lobby.id, resultKey, result.encode())
		}
	})
}

func SearchRooms(game string) error {
	var err error
	if !call(func() {
		if lobby.search != 0 {
			return
		}
		key, value := C.CString(gameKey), C.CString(game)
		defer C.free(unsafe.Pointer(key))
		defer C.free(unsafe.Pointer(value))
		C.steam_filter_lobbies(key, value)
		if lobby.search = C.steam_find_lobbies(maxFoundRooms); lobby.search == 0 {
			err = errors.New("Steam did not accept the search")
		}
	}) {
		return ErrNotRunning
	}
	return err
}

func FoundRooms() (rooms []FoundRoom, searching bool) {
	call(func() { rooms, searching = slices.Clone(lobby.found), lobby.search != 0 })
	return rooms, searching
}

func InviteToRoom() (opened bool) {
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
			err = errors.New("Steam did not accept the room request")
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
	s.id, s.call, s.target, s.err = 0, 0, 0, nil
	s.keeper = roomKeeper{}
	s.announced = ""
}

func (s *lobbyState) handle(event *C.steam_event) {
	switch event.kind {
	case C.EVENT_INVITE:
		s.invite = uint64(event.lobby)
	case C.EVENT_LOBBY_LIST:
		if s.search != 0 && s.search == event.call {
			s.search = 0
			s.found = findRooms(int(event.state))
		}
	case C.EVENT_LOBBY_CLOSED:
		if s.id != 0 && s.id == event.lobby {
			s.id = 0
			s.err = errors.New("the connection to the room was lost")
		}
	case C.EVENT_LOBBY_ENTERED:
		if s.id != 0 && s.id == event.lobby {
			return
		}
		if s.call == 0 || s.call != event.call && s.target != event.lobby {
			C.steam_leave_lobby(event.lobby)
			return
		}
		s.id, s.call = event.lobby, 0
		if s.hosting {
			setLobbyData(s.id, gameKey, s.game)
			setLobbyData(s.id, spectatorsKey, strconv.Itoa(s.spectators))
			s.managed = time.Time{}
			s.manage()
		} else if lobbyData(s.id, gameKey) != s.game {
			s.leave()
			s.err = errors.New("the room is for another version of the game")
		}
	case C.EVENT_LOBBY_FAILED:
		if s.call != 0 && s.call == event.call {
			s.call = 0
			s.err = lobbyError(s.hosting, int(event.reason))
		}
	}
}

func (s *lobbyState) manage() {
	if s.id == 0 || time.Since(s.managed) < manageTime {
		return
	}
	s.managed = time.Now()
	me := C.steam_id()
	if C.steam_lobby_owner(s.id) != me {
		s.keeper = roomKeeper{}
		s.announced = ""
		return
	}
	if s.announced == "" {
		var text [pingTextSize]C.char
		if C.steam_ping_location(&text[0], pingTextSize) {
			s.announced = C.GoString(&text[0])
			setLobbyData(s.id, pingKey, s.announced)
		}
		if name := C.GoString(C.steam_name(me)); lobbyData(s.id, nameKey) != name {
			setLobbyData(s.id, nameKey, name)
		}
	}
	quick := ""
	if s.quick {
		quick = "1"
	}
	if lobbyData(s.id, quickKey) != quick {
		setLobbyData(s.id, quickKey, quick)
	}
	s.resize()
	var members []seat
	for _, id := range lobbyMembers(s.id) {
		ready, _ := strconv.Atoi(memberData(s.id, id, readyKey))
		members = append(members, seat{uint64(id), isWatching(s.id, id), ready, decodeResult(memberData(s.id, id, resultKey))})
	}
	before := lobbyData(s.id, roomKey)
	if after := s.keeper.update(decodeRoom(before), members, maxMatches(s.id), time.Now()).encode(); after != before {
		setLobbyData(s.id, roomKey, after)
	}
}

func (s *lobbyState) resize() {
	size := roomSize(maxMatches(s.id), spectators(s.id))
	if members := int(C.steam_lobby_size(s.id)); size < members {
		size = members
	}
	if int(C.steam_lobby_limit(s.id)) != size {
		C.steam_set_lobby_limit(s.id, C.int(size))
	}
}

func roomSize(matches, spectators int) int {
	return matches*matchPlayers + spectators
}

func (s *lobbyState) current() Room {
	state := decodeRoom(lobbyData(s.id, roomKey))
	ids := lobbyMembers(s.id)
	members := make([]seat, len(ids))
	for i, id := range ids {
		members[i].id, members[i].watching = uint64(id), isWatching(s.id, id)
	}
	state.tidy(members)
	current := Room{
		ID:         uint64(s.id),
		Owner:      uint64(C.steam_lobby_owner(s.id)),
		Limit:      int(C.steam_lobby_limit(s.id)),
		MaxMatches: maxMatches(s.id),
		Matches:    state.matches,
	}
	add := func(id uint64, member Member) {
		member.ID, member.Name = id, cleanName(C.GoString(C.steam_name(C.uint64_t(id))))
		current.Members = append(current.Members, member)
	}
	for i, match := range state.matches {
		for j, id := range match.Players {
			if id != 0 {
				ready := memberData(s.id, C.uint64_t(id), readyKey) == strconv.Itoa(match.Number)
				add(id, Member{Ready: ready, Match: i + 1, Seat: j + 1})
			}
		}
	}
	for _, id := range state.line {
		add(id, Member{})
	}
	for _, member := range members {
		if member.watching && state.matchOf(member.id) == nil {
			add(member.id, Member{Watching: true})
		}
	}
	return current
}

func maxMatches(id C.uint64_t) int {
	count, _ := strconv.Atoi(lobbyData(id, matchesKey))
	if count < 1 {
		return 1
	}
	if count > MaxMatches {
		return MaxMatches
	}
	return count
}

func spectators(id C.uint64_t) int {
	count, _ := strconv.Atoi(lobbyData(id, spectatorsKey))
	return count
}

func (s *lobbyState) otherWatchers() (count int) {
	for _, id := range lobbyMembers(s.id) {
		if id != C.steam_id() && isWatching(s.id, id) {
			count++
		}
	}
	return count
}

func isWatching(id, member C.uint64_t) bool {
	return memberData(id, member, watchKey) != ""
}

func findRooms(count int) (rooms []FoundRoom) {
	for i := 0; i < count; i++ {
		id := C.steam_found_lobby(C.int(i))
		if id == 0 {
			continue
		}
		location := C.CString(lobbyData(id, pingKey))
		state := decodeRoom(lobbyData(id, roomKey))
		rooms = append(rooms, FoundRoom{
			ID:      uint64(id),
			Name:    cleanName(lobbyData(id, nameKey)),
			Members: int(C.steam_lobby_size(id)),
			Players: state.players(),
			Limit:   int(C.steam_lobby_limit(id)),
			Ping:    int(C.steam_estimate_ping(location)),
			Playing: slices.IndexFunc(state.matches[:], func(m Match) bool { return m.Playing }) >= 0,
			Quick:   lobbyData(id, quickKey) != "",
		})
		C.free(unsafe.Pointer(location))
	}
	sort.SliceStable(rooms, func(i, j int) bool { return pingOrder(rooms[i].Ping) < pingOrder(rooms[j].Ping) })
	return rooms
}

func cleanName(name string) string {
	letters := []rune(strings.ToValidUTF8(name, ""))
	if len(letters) > maxNameLength {
		letters = letters[:maxNameLength]
	}
	return string(letters)
}

func pingOrder(ping int) int {
	if ping < 0 {
		return 1 << 20
	}
	return ping
}

func lobbyError(hosting bool, reason int) error {
	switch {
	case hosting:
		return errors.New("cannot create a room")
	case reason == enterNotFound:
		return errors.New("the room no longer exists")
	case reason == enterDenied:
		return errors.New("the room is not open to you")
	case reason == enterFull:
		return errors.New("the room is full")
	}
	return errors.New("cannot join the room")
}
