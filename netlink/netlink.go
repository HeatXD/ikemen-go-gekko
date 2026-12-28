package netlink

import (
	"errors"
	"sync"
	"time"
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

	protocol       = 0x474b0100
	ReasonLeft     = 0
	reasonFull     = 1
	reasonProtocol = 2

	maxGameQueue = 1024
	waitMs       = 10
	closeTimeout = 250 * time.Millisecond
)

var (
	ErrFull     = errors.New("the host has no free slot")
	ErrProtocol = errors.New("the host runs another version of the game")

	errClosed = errors.New("the connection is closed")
)

type Peer any

type Transport interface {
	Wait()
	Dial(hello uint32)
	Poll(l *Link)
	Send(to Peer, game bool, data []byte) error
	Refuse(to Peer, reason uint32)
	Leave(to Peer)
	RTT(to Peer) time.Duration
	Close()
}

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
	conn     Peer
	ready    bool
	messages [][]byte
}

type Link struct {
	mu            sync.Mutex
	transport     Transport
	hosting       bool
	seated        bool
	role          Role
	maxSpectators int
	peers         map[byte]*peer
	games         []gamePacket
	err           error
	closed        chan struct{}
	stopped       chan struct{}
	closeOnce     sync.Once
}

func NewHost(t Transport, maxSpectators int) *Link {
	l := newLink(t)
	l.hosting = true
	l.maxSpectators = maxSpectators
	go l.run()
	return l
}

func NewClient(t Transport, role Role) *Link {
	l := newLink(t)
	l.role = role
	go l.run()
	return l
}

func newLink(t Transport) *Link {
	return &Link{
		transport: t,
		peers:     make(map[byte]*peer),
		closed:    make(chan struct{}),
		stopped:   make(chan struct{}),
	}
}

func (l *Link) run() {
	defer close(l.stopped)
	for {
		select {
		case <-l.closed:
			return
		default:
		}
		l.transport.Wait()
		l.mu.Lock()
		if !l.hosting && l.err == nil && l.peers[HostID] == nil {
			l.transport.Dial(protocol | uint32(l.role))
		}
		l.transport.Poll(l)
		l.mu.Unlock()
	}
}

func (l *Link) HandleConnect(from Peer, hello uint32) {
	if !l.hosting {
		l.peers[HostID] = &peer{id: HostID, role: Player, conn: from}
		return
	}
	if hello&^0xff != protocol {
		l.transport.Refuse(from, reasonProtocol)
		return
	}
	role := Role(hello & 0xff)
	id, ok := l.freeID(role)
	if !ok {
		l.transport.Refuse(from, reasonFull)
		return
	}
	l.peers[id] = &peer{id: id, role: role, conn: from, ready: true}
	l.transport.Send(from, false, []byte{0})
}

func (l *Link) HandlePacket(from Peer, game bool, data []byte) {
	p := l.find(from)
	if p == nil {
		return
	}
	switch {
	case game:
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

func (l *Link) HandleDisconnect(from Peer, reason uint32) {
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
	p.conn = nil
}

func (l *Link) freeID(role Role) (byte, bool) {
	switch role {
	case Player:
		return GuestID, l.peers[GuestID] == nil
	case Spectator:
		for i := 0; i < l.maxSpectators; i++ {
			id := firstSpectatorID + byte(i)
			if p := l.peers[id]; p == nil || p.conn == nil {
				return id, true
			}
		}
	}
	return 0, false
}

func (l *Link) find(from Peer) *peer {
	for _, p := range l.peers {
		if p.conn == from {
			return p
		}
	}
	return nil
}

func (l *Link) Close() {
	l.closeOnce.Do(func() {
		close(l.closed)
		<-l.stopped
		l.mu.Lock()
		defer l.mu.Unlock()
		for _, p := range l.peers {
			if p.conn != nil {
				l.transport.Leave(p.conn)
			}
		}
		for deadline := time.Now().Add(closeTimeout); l.connections() > 0 && time.Now().Before(deadline); {
			l.transport.Wait()
			l.transport.Poll(l)
		}
		l.transport.Close()
		l.transport = nil
	})
}

func (l *Link) connections() (count int) {
	for _, p := range l.peers {
		if p.conn != nil {
			count++
		}
	}
	return
}

func (l *Link) poll() {
	if l.transport != nil {
		l.transport.Poll(l)
	}
}

func (l *Link) connectedPeer(id byte) *peer {
	if p := l.peers[id]; l.transport != nil && p != nil && p.ready && p.conn != nil {
		return p
	}
	return nil
}

func (l *Link) Err() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.err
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
		return l.transport.RTT(p.conn)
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
	return l.transport.Send(p.conn, false, message)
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
		l.transport.Send(p.conn, true, append([]byte{epoch}, data...))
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
