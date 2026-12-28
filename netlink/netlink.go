package netlink

/*
#cgo CFLAGS: -I${SRCDIR}/../thirdparty/enet/include -O2 -w
#cgo windows LDFLAGS: -lws2_32 -lwinmm
#include "enet.h"
*/
import "C"

import (
	"errors"
	"net"
	"sync"
	"time"
	"unsafe"
)

type Role byte

const (
	Player Role = iota
	Spectator
)

const (
	HostID  byte = 0
	GuestID byte = 1

	firstSpectatorID byte = 2

	channelMessages = 0
	channelGame     = 1
	channelCount    = 2

	protocol       = 0x474b0100
	reasonLeft     = 0
	reasonFull     = 1
	reasonProtocol = 2

	sparePeers     = 4
	maxGameQueue   = 1024
	waitMs         = 10
	connectTimeout = 2 * time.Second
	closeTimeout   = 250 * time.Millisecond
	timeoutLimit   = 32
	timeoutMinimum = 10000
	timeoutMaximum = 15000
)

var (
	ErrFull     = errors.New("the host has no free slot")
	ErrProtocol = errors.New("the host runs another version of the game")

	errClosed = errors.New("the connection is closed")

	initOnce sync.Once
	initErr  error
)

type GamePacket struct {
	Peer byte
	Data []byte
}

type gamePacket struct {
	GamePacket
	epoch byte
}

type peer struct {
	id       byte
	role     Role
	enet     *C.ENetPeer
	ready    bool
	messages [][]byte
}

type Link struct {
	mu            sync.Mutex
	host          *C.ENetHost
	hosting       bool
	seated        bool
	role          Role
	maxSpectators int
	remote        C.ENetAddress
	attempt       *C.ENetPeer
	attempted     time.Time
	peers         map[byte]*peer
	games         []gamePacket
	err           error
	closed        chan struct{}
	stopped       chan struct{}
	closeOnce     sync.Once
}

func Listen(port, maxSpectators int) (*Link, error) {
	address := C.ENetAddress{port: C.enet_uint16(port)}
	l, err := newLink(&address, 1+maxSpectators+sparePeers)
	if err != nil {
		return nil, err
	}
	l.hosting = true
	l.maxSpectators = maxSpectators
	go l.run()
	return l, nil
}

func Dial(host string, port int, role Role) (*Link, error) {
	l, err := newLink(nil, 1)
	if err != nil {
		return nil, err
	}
	name := C.CString(host)
	defer C.free(unsafe.Pointer(name))
	if C.enet_address_set_host_new(&l.remote, name) != 0 {
		C.enet_host_destroy(l.host)
		return nil, &net.DNSError{Err: "unknown host", Name: host}
	}
	l.remote.port = C.enet_uint16(port)
	l.role = role
	go l.run()
	return l, nil
}

func newLink(address *C.ENetAddress, peers int) (*Link, error) {
	initOnce.Do(func() {
		if C.enet_initialize() != 0 {
			initErr = errors.New("cannot start ENet")
		}
	})
	if initErr != nil {
		return nil, initErr
	}
	host := C.enet_host_create(address, C.size_t(peers), channelCount, 0, 0)
	if host == nil {
		return nil, errors.New("cannot open the UDP port")
	}
	return &Link{
		host:    host,
		peers:   make(map[byte]*peer),
		closed:  make(chan struct{}),
		stopped: make(chan struct{}),
	}, nil
}

func (l *Link) run() {
	defer close(l.stopped)
	for {
		select {
		case <-l.closed:
			return
		default:
		}
		condition := C.enet_uint32(C.ENET_SOCKET_WAIT_RECEIVE)
		C.enet_socket_wait(l.host.socket, &condition, waitMs)
		l.mu.Lock()
		l.connect()
		l.service()
		l.mu.Unlock()
	}
}

func (l *Link) connect() {
	if l.hosting || l.err != nil || l.peers[HostID] != nil {
		return
	}
	if l.attempt != nil {
		if time.Since(l.attempted) < connectTimeout {
			return
		}
		C.enet_peer_reset(l.attempt)
	}
	l.attempted = time.Now()
	l.attempt = C.enet_host_connect(l.host, &l.remote, channelCount, C.enet_uint32(protocol|uint32(l.role)))
}

func (l *Link) service() {
	var event C.ENetEvent
	for C.enet_host_service(l.host, &event, 0) > 0 {
		switch event._type {
		case C.ENET_EVENT_TYPE_CONNECT:
			l.handleConnect(event.peer, uint32(event.data))
		case C.ENET_EVENT_TYPE_RECEIVE:
			data := C.GoBytes(unsafe.Pointer(event.packet.data), C.int(event.packet.dataLength))
			l.handlePacket(event.peer, int(event.channelID), data)
			C.enet_packet_destroy(event.packet)
		case C.ENET_EVENT_TYPE_DISCONNECT, C.ENET_EVENT_TYPE_DISCONNECT_TIMEOUT:
			l.handleDisconnect(event.peer, uint32(event.data))
		}
	}
}

func (l *Link) handleConnect(from *C.ENetPeer, data uint32) {
	C.enet_peer_timeout(from, timeoutLimit, timeoutMinimum, timeoutMaximum)
	C.enet_peer_throttle_configure(from, C.ENET_PEER_PACKET_THROTTLE_INTERVAL, C.ENET_PEER_PACKET_THROTTLE_SCALE, 0)
	if !l.hosting {
		l.attempt = nil
		l.peers[HostID] = &peer{id: HostID, role: Player, enet: from}
		return
	}
	if data&^0xff != protocol {
		C.enet_peer_disconnect(from, reasonProtocol)
		return
	}
	role := Role(data & 0xff)
	id, ok := l.freeID(role)
	if !ok {
		C.enet_peer_disconnect(from, reasonFull)
		return
	}
	l.peers[id] = &peer{id: id, role: role, enet: from, ready: true}
	l.write(from, channelMessages, nil, C.ENET_PACKET_FLAG_RELIABLE)
}

func (l *Link) handlePacket(from *C.ENetPeer, channel int, data []byte) {
	p := l.find(from)
	if p == nil {
		return
	}
	switch {
	case channel == channelGame:
		if len(data) > 1 {
			if len(l.games) >= maxGameQueue {
				l.games = l.games[1:]
			}
			l.games = append(l.games, gamePacket{GamePacket{p.id, data[1:]}, data[0]})
		}
	case !p.ready:
		p.ready = true
	default:
		p.messages = append(p.messages, data)
	}
}

func (l *Link) handleDisconnect(from *C.ENetPeer, reason uint32) {
	if from == l.attempt {
		l.attempt = nil
	}
	p := l.find(from)
	if p == nil {
		return
	}
	if !l.hosting && !p.ready {
		delete(l.peers, p.id)
		switch reason {
		case reasonFull:
			l.err = ErrFull
		case reasonProtocol:
			l.err = ErrProtocol
		}
		return
	}
	if l.hosting && p.role == Player && !l.seated {
		delete(l.peers, p.id)
		return
	}
	p.enet = nil
}

func (l *Link) freeID(role Role) (byte, bool) {
	switch role {
	case Player:
		return GuestID, l.peers[GuestID] == nil
	case Spectator:
		for i := 0; i < l.maxSpectators; i++ {
			id := firstSpectatorID + byte(i)
			if p := l.peers[id]; p == nil || p.enet == nil {
				return id, true
			}
		}
	}
	return 0, false
}

func (l *Link) find(from *C.ENetPeer) *peer {
	for _, p := range l.peers {
		if p.enet == from {
			return p
		}
	}
	return nil
}

func (l *Link) write(to *C.ENetPeer, channel C.enet_uint8, data []byte, flags C.enet_uint32) error {
	var start unsafe.Pointer
	if len(data) > 0 {
		start = unsafe.Pointer(&data[0])
	}
	packet := C.enet_packet_create(start, C.size_t(len(data)), flags)
	if packet == nil {
		return errors.New("cannot create a packet")
	}
	if C.enet_peer_send(to, channel, packet) != 0 {
		C.enet_packet_destroy(packet)
		return errClosed
	}
	C.enet_host_flush(l.host)
	return nil
}

func (l *Link) Close() {
	l.closeOnce.Do(func() {
		close(l.closed)
		<-l.stopped
		l.mu.Lock()
		defer l.mu.Unlock()
		for _, p := range l.peers {
			if p.enet != nil {
				C.enet_peer_disconnect_later(p.enet, reasonLeft)
			}
		}
		for deadline := time.Now().Add(closeTimeout); l.connections() > 0 && time.Now().Before(deadline); {
			condition := C.enet_uint32(C.ENET_SOCKET_WAIT_RECEIVE)
			C.enet_socket_wait(l.host.socket, &condition, waitMs)
			l.service()
		}
		C.enet_host_destroy(l.host)
		l.host = nil
	})
}

func (l *Link) connections() (count int) {
	for _, p := range l.peers {
		if p.enet != nil {
			count++
		}
	}
	return
}

func (l *Link) poll() {
	if l.host != nil {
		l.service()
	}
}

func (l *Link) connectedPeer(id byte) *peer {
	if p := l.peers[id]; l.host != nil && p != nil && p.ready && p.enet != nil {
		return p
	}
	return nil
}

func (l *Link) Err() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.err
}

func (l *Link) Port() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return int(l.host.address.port)
}

func (l *Link) Connected() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	id := HostID
	if l.hosting {
		id = GuestID
	}
	connected := l.connectedPeer(id) != nil
	l.seated = l.seated || connected
	return connected
}

func (l *Link) Peers(role Role) []byte {
	l.mu.Lock()
	defer l.mu.Unlock()
	var ids []byte
	for id := 0; id < 256; id++ {
		if p := l.connectedPeer(byte(id)); p != nil && p.role == role {
			ids = append(ids, byte(id))
		}
	}
	return ids
}

func (l *Link) RTT(id byte) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if p := l.connectedPeer(id); p != nil {
		return time.Duration(p.enet.roundTripTime) * time.Millisecond
	}
	return 0
}

func (l *Link) Send(id byte, message []byte) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	p := l.connectedPeer(id)
	if p == nil {
		return errClosed
	}
	return l.write(p.enet, channelMessages, message, C.ENET_PACKET_FLAG_RELIABLE)
}

func (l *Link) Receive(id byte) ([]byte, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.poll()
	p := l.peers[id]
	if p == nil || len(p.messages) == 0 {
		return nil, false
	}
	message := p.messages[0]
	p.messages = p.messages[1:]
	return message, true
}

func (l *Link) SendGame(id, epoch byte, data []byte) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if p := l.connectedPeer(id); p != nil {
		l.write(p.enet, channelGame, append([]byte{epoch}, data...),
			C.ENET_PACKET_FLAG_UNSEQUENCED|C.ENET_PACKET_FLAG_UNRELIABLE_FRAGMENT)
	}
}

func (l *Link) ReceiveGame(epoch byte) []GamePacket {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.poll()
	var result []GamePacket
	kept := l.games[:0]
	for _, packet := range l.games {
		if packet.epoch == epoch {
			result = append(result, packet.GamePacket)
		} else if int8(packet.epoch-epoch) > 0 {
			kept = append(kept, packet)
		}
	}
	l.games = kept
	return result
}
