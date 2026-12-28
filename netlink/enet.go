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

const (
	channelMessages = 0
	channelGame     = 1
	channelCount    = 2

	sparePeers     = 4
	connectTimeout = 2 * time.Second
	timeoutLimit   = 32
	timeoutMinimum = 10000
	timeoutMaximum = 15000
)

var (
	initOnce sync.Once
	initErr  error
)

type enetTransport struct {
	host      *C.ENetHost
	remote    C.ENetAddress
	attempt   *C.ENetPeer
	attempted time.Time
}

func Listen(port, maxSpectators int) (*Link, error) {
	address := C.ENetAddress{port: C.enet_uint16(port)}
	t, err := newENet(&address, 1+maxSpectators+sparePeers)
	if err != nil {
		return nil, err
	}
	return NewHost(t, maxSpectators), nil
}

func Dial(host string, port int, role Role) (*Link, error) {
	t, err := newENet(nil, 1)
	if err != nil {
		return nil, err
	}
	name := C.CString(host)
	defer C.free(unsafe.Pointer(name))
	if C.enet_address_set_host_new(&t.remote, name) != 0 {
		t.Close()
		return nil, &net.DNSError{Err: "unknown host", Name: host}
	}
	t.remote.port = C.enet_uint16(port)
	return NewClient(t, role), nil
}

func newENet(address *C.ENetAddress, peers int) (*enetTransport, error) {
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
	return &enetTransport{host: host}, nil
}

func (t *enetTransport) Wait() {
	condition := C.enet_uint32(C.ENET_SOCKET_WAIT_RECEIVE)
	C.enet_socket_wait(t.host.socket, &condition, waitMs)
}

func (t *enetTransport) Dial(hello uint32) {
	if t.attempt != nil {
		if time.Since(t.attempted) < connectTimeout {
			return
		}
		C.enet_peer_reset(t.attempt)
	}
	t.attempted = time.Now()
	t.attempt = C.enet_host_connect(t.host, &t.remote, channelCount, C.enet_uint32(hello))
}

func (t *enetTransport) Poll(l *Link) {
	var event C.ENetEvent
	for C.enet_host_service(t.host, &event, 0) > 0 {
		switch event._type {
		case C.ENET_EVENT_TYPE_CONNECT:
			C.enet_peer_timeout(event.peer, timeoutLimit, timeoutMinimum, timeoutMaximum)
			C.enet_peer_throttle_configure(event.peer, C.ENET_PEER_PACKET_THROTTLE_INTERVAL, C.ENET_PEER_PACKET_THROTTLE_SCALE, 0)
			t.attempt = nil
			l.HandleConnect(event.peer, uint32(event.data))
		case C.ENET_EVENT_TYPE_RECEIVE:
			data := C.GoBytes(unsafe.Pointer(event.packet.data), C.int(event.packet.dataLength))
			l.HandlePacket(event.peer, event.channelID == channelGame, data)
			C.enet_packet_destroy(event.packet)
		case C.ENET_EVENT_TYPE_DISCONNECT, C.ENET_EVENT_TYPE_DISCONNECT_TIMEOUT:
			if event.peer == t.attempt {
				t.attempt = nil
			}
			l.HandleDisconnect(event.peer, uint32(event.data))
		}
	}
}

func (t *enetTransport) Send(to Peer, game bool, data []byte) error {
	channel, flags := C.enet_uint8(channelMessages), C.enet_uint32(C.ENET_PACKET_FLAG_RELIABLE)
	if game {
		channel, flags = channelGame, C.ENET_PACKET_FLAG_UNSEQUENCED|C.ENET_PACKET_FLAG_UNRELIABLE_FRAGMENT
	}
	var start unsafe.Pointer
	if len(data) > 0 {
		start = unsafe.Pointer(&data[0])
	}
	packet := C.enet_packet_create(start, C.size_t(len(data)), flags)
	if packet == nil {
		return errors.New("cannot create a packet")
	}
	if C.enet_peer_send(to.(*C.ENetPeer), channel, packet) != 0 {
		C.enet_packet_destroy(packet)
		return errors.New("cannot send a packet")
	}
	C.enet_host_flush(t.host)
	return nil
}

func (t *enetTransport) Refuse(to Peer, reason uint32) {
	C.enet_peer_disconnect(to.(*C.ENetPeer), C.enet_uint32(reason))
}

func (t *enetTransport) Leave(to Peer) {
	C.enet_peer_disconnect_later(to.(*C.ENetPeer), ReasonLeft)
}

func (t *enetTransport) RTT(to Peer) time.Duration {
	return time.Duration(to.(*C.ENetPeer).roundTripTime) * time.Millisecond
}

func (t *enetTransport) Close() {
	C.enet_host_destroy(t.host)
	t.host = nil
}
