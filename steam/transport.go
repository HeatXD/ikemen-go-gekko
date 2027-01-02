//go:build !nosteam

package steam

// #include "steam.h"
import "C"

import (
	"encoding/binary"
	"errors"
	"strconv"
	"time"
	"unsafe"

	"github.com/ikemen-engine/Ikemen-GO/netlink"
	"golang.org/x/exp/slices"
)

const (
	virtualPort = 0

	stateConnecting     = 1
	stateConnected      = 3
	stateClosedByPeer   = 4
	stateProblemLocally = 5

	reasonBase = 1000
	reasonMax  = 1999

	kindHello   = 0
	kindMessage = 1
	kindLeave   = 2
	kindPart    = 3

	partSize   = 256 * 1024
	maxMessage = 32 * 1024 * 1024

	spareConnections = 4
	waitTime         = 5 * time.Millisecond
	retryTime        = 2 * time.Second
	greetTimeout     = 10 * time.Second
)

type connection struct {
	handle  C.uint32_t
	remote  uint64
	opened  time.Time
	greeted bool
	queue   [][]byte
	partial []byte
}

type transport struct {
	listener  C.uint32_t
	limit     int
	room      C.uint64_t
	opponent  uint64
	remote    uint64
	hello     uint32
	attempted time.Time
	conns     map[C.uint32_t]*connection
	events    []C.steam_event
}

func Listen(maxSpectators int) (*netlink.Link, error) {
	return newTransport().listen(maxSpectators)
}

func ListenRoom() (link *netlink.Link, maxSpectators int, err error) {
	t := newTransport()
	if !call(func() {
		if lobby.id == 0 {
			return
		}
		state := decodeRoom(lobbyData(lobby.id, roomKey))
		me := uint64(C.steam_id())
		if match := state.matchOf(me); match != nil && match.Playing && match.Players[0] == me {
			t.room, t.opponent = lobby.id, match.Players[1]
			maxSpectators = int(C.steam_lobby_limit(t.room)) - 2
		}
	}) {
		return nil, 0, ErrNotRunning
	}
	if t.room == 0 {
		return nil, 0, errors.New("the room has no match to play")
	}
	if maxSpectators < 0 {
		maxSpectators = 0
	}
	link, err = t.listen(maxSpectators)
	return link, maxSpectators, err
}

func (t *transport) listen(maxSpectators int) (*netlink.Link, error) {
	t.limit = 1 + maxSpectators + spareConnections
	if !call(func() {
		if t.listener = C.steam_listen(virtualPort); t.listener != 0 {
			listeners[t.listener] = t
		}
	}) {
		return nil, ErrNotRunning
	}
	if t.listener == 0 {
		return nil, errors.New("cannot host through Steam")
	}
	return netlink.NewHost(t, maxSpectators), nil
}

func Dial(id string, role netlink.Role) (*netlink.Link, error) {
	remote, err := strconv.ParseUint(id, 10, 64)
	if err != nil || remote == 0 {
		return nil, errors.New("invalid Steam ID: " + id)
	}
	switch ID() {
	case 0:
		return nil, ErrNotRunning
	case remote:
		return nil, errors.New("cannot join your own Steam account")
	}
	t := newTransport()
	t.remote = remote
	return netlink.NewClient(t, role), nil
}

func newTransport() *transport {
	return &transport{conns: make(map[C.uint32_t]*connection)}
}

func (t *transport) Wait() {
	time.Sleep(waitTime)
}

func (t *transport) Dial(hello uint32) {
	if len(t.conns) > 0 || time.Since(t.attempted) < retryTime {
		return
	}
	t.hello = hello
	t.attempted = time.Now()
	call(func() {
		if handle := C.steam_connect(C.uint64_t(t.remote), virtualPort); handle != 0 {
			t.add(handle, t.remote)
		}
	})
}

func (t *transport) allows(remote uint64) bool {
	return t.room == 0 || slices.Contains(lobbyMembers(t.room), C.uint64_t(remote))
}

func (t *transport) greet(l *netlink.Link, c *connection, hello uint32) {
	c.greeted = true
	if t.room != 0 && netlink.Role(hello&0xff) == netlink.Player && c.remote != t.opponent {
		t.Refuse(c, netlink.ReasonFull)
		return
	}
	l.HandleConnect(c, hello)
}

func (t *transport) add(handle C.uint32_t, remote uint64) {
	connections[handle] = t
	t.conns[handle] = &connection{handle: handle, remote: remote, opened: time.Now()}
}

func (t *transport) Poll(l *netlink.Link) {
	Update()
	var events []C.steam_event
	if !call(func() { events, t.events = t.events, nil }) {
		for _, c := range t.conns {
			t.close(c, netlink.ReasonLeft)
			l.HandleDisconnect(c, netlink.ReasonLeft)
		}
		return
	}
	for i := range events {
		t.handle(l, &events[i])
	}
	for _, c := range t.conns {
		t.receive(l, c)
		t.flush(c)
		if t.listener != 0 && !c.greeted && time.Since(c.opened) > greetTimeout {
			t.close(c, netlink.ReasonLeft)
		}
	}
}

func (t *transport) handle(l *netlink.Link, event *C.steam_event) {
	c := t.conns[event.connection]
	switch event.state {
	case stateConnecting:
		if t.listener == 0 || c != nil {
			return
		}
		call(func() {
			if len(t.conns) >= t.limit || !t.allows(uint64(event.remote)) || !bool(C.steam_accept(event.connection)) {
				C.steam_close(event.connection, reasonBase+netlink.ReasonLeft)
				return
			}
			t.add(event.connection, uint64(event.remote))
		})
	case stateConnected:
		if t.listener == 0 && c != nil && !c.greeted {
			c.greeted = true
			t.write(c, true, binary.LittleEndian.AppendUint32([]byte{kindHello}, t.hello))
			l.HandleConnect(c, t.hello)
		}
	case stateClosedByPeer, stateProblemLocally:
		if c == nil {
			call(func() { C.steam_close(event.connection, 0) })
			return
		}
		t.receive(l, c)
		reason := uint32(netlink.ReasonLeft)
		if event.reason >= reasonBase && event.reason <= reasonMax {
			reason = uint32(event.reason - reasonBase)
		}
		t.close(c, netlink.ReasonLeft)
		l.HandleDisconnect(c, reason)
	}
}

func (t *transport) receive(l *netlink.Link, c *connection) {
	for t.conns[c.handle] == c {
		var data []byte
		var received, reliable bool
		call(func() {
			var message C.steam_message
			if received = bool(C.steam_receive(c.handle, &message)); received {
				data = C.GoBytes(message.data, C.int(message.size))
				reliable = bool(message.reliable)
				C.steam_release(&message)
			}
		})
		if !received {
			return
		}
		switch {
		case c.greeted && !reliable:
			l.HandlePacket(c, true, data)
		case c.greeted && len(data) > 0 && data[0] == kindMessage:
			message := append(c.partial, data[1:]...)
			c.partial = nil
			l.HandlePacket(c, false, message)
		case c.greeted && len(data) > 0 && data[0] == kindPart:
			c.partial = append(c.partial, data[1:]...)
			if len(c.partial) > maxMessage {
				t.close(c, netlink.ReasonLeft)
				l.HandleDisconnect(c, netlink.ReasonLeft)
			}
		case c.greeted && len(data) == 5 && data[0] == kindLeave:
			t.close(c, netlink.ReasonLeft)
			l.HandleDisconnect(c, binary.LittleEndian.Uint32(data[1:]))
		case !c.greeted && reliable && len(data) == 5 && data[0] == kindHello:
			t.greet(l, c, binary.LittleEndian.Uint32(data[1:]))
		case !c.greeted:
			t.close(c, netlink.ReasonLeft)
		}
	}
}

func (t *transport) close(c *connection, reason uint32) {
	if t.conns[c.handle] != c {
		return
	}
	delete(t.conns, c.handle)
	mu.Lock()
	defer mu.Unlock()
	delete(connections, c.handle)
	if running {
		C.steam_close(c.handle, C.int(reasonBase+reason))
	}
}

func (t *transport) write(c *connection, reliable bool, data []byte) error {
	sent := false
	if len(data) > 0 {
		call(func() {
			sent = bool(C.steam_send(c.handle, unsafe.Pointer(&data[0]), C.uint32_t(len(data)), C.bool(reliable)))
		})
	}
	if !sent {
		return errors.New("cannot send a packet through Steam")
	}
	return nil
}

func (t *transport) flush(c *connection) {
	for len(c.queue) > 0 && t.write(c, true, c.queue[0]) == nil {
		c.queue = c.queue[1:]
	}
}

func (t *transport) Send(to netlink.Peer, game bool, data []byte) error {
	c := to.(*connection)
	if game {
		return t.write(c, false, data)
	}
	for len(data) > partSize {
		c.queue = append(c.queue, append([]byte{kindPart}, data[:partSize]...))
		data = data[partSize:]
	}
	c.queue = append(c.queue, append([]byte{kindMessage}, data...))
	t.flush(c)
	return nil
}

func (t *transport) Refuse(to netlink.Peer, reason uint32) {
	c := to.(*connection)
	t.write(c, true, binary.LittleEndian.AppendUint32([]byte{kindLeave}, reason))
	t.close(c, reason)
}

func (t *transport) Leave(to netlink.Peer) {
	t.Refuse(to, netlink.ReasonLeft)
}

func (t *transport) RTT(to netlink.Peer) time.Duration {
	c := to.(*connection)
	ping := 0
	call(func() { ping = int(C.steam_ping(c.handle)) })
	return time.Duration(ping) * time.Millisecond
}

func (t *transport) Close() {
	for _, c := range t.conns {
		t.close(c, netlink.ReasonLeft)
	}
	mu.Lock()
	defer mu.Unlock()
	if t.listener != 0 {
		delete(listeners, t.listener)
		if running {
			C.steam_close_listener(t.listener)
		}
	}
}
