package gekko

/*
#cgo CPPFLAGS: -DGEKKONET_STATIC -DGEKKONET_NO_ASIO
#cgo CPPFLAGS: -I${SRCDIR}/../thirdparty/GekkoNet/GekkoLib/include
#cgo CPPFLAGS: -I${SRCDIR}/../thirdparty/GekkoNet/GekkoLib/include/private
#cgo CPPFLAGS: -I${SRCDIR}/../thirdparty/GekkoNet/GekkoLib/thirdparty
#cgo CXXFLAGS: -std=c++20 -O2 -w
#include "bridge.h"
*/
import "C"

import (
	"errors"
	"unsafe"
)

type EventType int

const (
	EventAdvance EventType = C.GekkoAdvanceEvent
	EventSave    EventType = C.GekkoSaveEvent
	EventLoad    EventType = C.GekkoLoadEvent
)

type SessionEventType int

const (
	PlayerSyncing      SessionEventType = C.GekkoPlayerSyncing
	PlayerConnected    SessionEventType = C.GekkoPlayerConnected
	PlayerDisconnected SessionEventType = C.GekkoPlayerDisconnected
	SessionStarted     SessionEventType = C.GekkoSessionStarted
	DesyncDetected     SessionEventType = C.GekkoDesyncDetected
)

type Config struct {
	Players          int
	InputSize        int
	PredictionWindow int
	DesyncDetection  bool
	CheckDistance    int
}

type SessionEvent struct {
	Type           SessionEventType
	Handle         int
	Frame          int
	LocalChecksum  uint32
	RemoteChecksum uint32
}

type Handler interface {
	Advance(frame int, inputs []byte, rollingBack bool)
	Save(frame int) uint32
	Load(frame int)
}

type NetworkStats struct {
	Ping, AvgPing, Jitter float32
	KBSent, KBReceived    float32
}

type RollbackStats struct {
	Count, LastFrames, MaxFrames, Stalls int
	AvgFrames                            float32
}

type Session struct {
	bridge *C.GekkoBridge
	send   func([]byte)
}

func NewGameSession(cfg Config, send func([]byte)) (*Session, error) {
	return newSession(C.GekkoGameSession, cfg, send)
}

func NewStressSession(cfg Config) (*Session, error) {
	return newSession(C.GekkoStressSession, cfg, nil)
}

func newSession(kind C.GekkoSessionType, cfg Config, send func([]byte)) (*Session, error) {
	c := C.GekkoConfig{
		num_players:                 C.uchar(cfg.Players),
		input_size:                  C.uint(cfg.InputSize),
		max_input_prediction_window: C.uchar(cfg.PredictionWindow),
		desync_detection:            C.bool(cfg.DesyncDetection),
		check_distance:              C.uint(cfg.CheckDistance),
	}
	bridge := C.bridge_create(kind, &c)
	if bridge == nil {
		return nil, errors.New("cannot create a GekkoNet session")
	}
	return &Session{bridge: bridge, send: send}, nil
}

func (s *Session) Close() {
	if s.bridge != nil {
		C.bridge_destroy(s.bridge)
		s.bridge = nil
	}
}

func (s *Session) handle() *C.GekkoSession {
	return C.bridge_session(s.bridge)
}

func (s *Session) AddLocalPlayer() int {
	return int(C.gekko_add_actor(s.handle(), C.GekkoLocalPlayer, nil))
}

func (s *Session) AddRemotePlayer() int {
	return int(C.bridge_add_remote(s.bridge))
}

func (s *Session) SetLocalDelay(player, frames int) {
	C.gekko_set_local_delay(s.handle(), C.int(player), C.uchar(frames))
}

func (s *Session) SetDisconnectTimeout(ms int) {
	C.gekko_set_disconnect_timeout(s.handle(), C.uint(ms))
}

func (s *Session) AddLocalInput(player int, input []byte) {
	C.gekko_add_local_input(s.handle(), C.int(player), unsafe.Pointer(&input[0]))
}

func (s *Session) Receive(packet []byte) {
	if len(packet) > 0 {
		C.bridge_receive(s.bridge, unsafe.Pointer(&packet[0]), C.int(len(packet)))
	}
}

func (s *Session) Poll() {
	C.bridge_poll(s.bridge)
	s.flush()
}

func (s *Session) Update(h Handler) {
	var count C.int
	events := C.bridge_update(s.bridge, &count)
	s.flush()

	for i := C.int(0); i < count; i++ {
		event := C.bridge_game_event(events, i)
		switch EventType(event._type) {
		case EventAdvance:
			inputs := C.GoBytes(unsafe.Pointer(event.inputs), event.input_len)
			h.Advance(int(event.frame), inputs, bool(event.rolling_back))
		case EventSave:
			C.bridge_set_checksum(events, i, C.uint(h.Save(int(event.frame))))
		case EventLoad:
			h.Load(int(event.frame))
		}
	}
}

func (s *Session) flush() {
	count := C.bridge_outgoing(s.bridge)
	if count == 0 {
		return
	}
	for i := C.int(0); i < count; i++ {
		packet := C.bridge_outgoing_packet(s.bridge, i)
		s.send(C.GoBytes(unsafe.Pointer(packet.data), packet.length))
	}
	C.bridge_clear_outgoing(s.bridge)
}

func (s *Session) Events() []SessionEvent {
	var count C.int
	events := C.gekko_session_events(s.handle(), &count)
	result := make([]SessionEvent, 0, int(count))
	for i := C.int(0); i < count; i++ {
		event := C.bridge_session_event(events, i)
		result = append(result, SessionEvent{
			Type:           SessionEventType(event._type),
			Handle:         int(event.handle),
			Frame:          int(event.frame),
			LocalChecksum:  uint32(event.local_checksum),
			RemoteChecksum: uint32(event.remote_checksum),
		})
	}
	return result
}

func (s *Session) FramesAhead() float32 {
	return float32(C.gekko_frames_ahead(s.handle()))
}

func (s *Session) NetworkStats(player int) NetworkStats {
	var stats C.GekkoNetworkStats
	C.gekko_network_stats(s.handle(), C.int(player), &stats)
	return NetworkStats{
		Ping:       float32(stats.last_ping),
		AvgPing:    float32(stats.avg_ping),
		Jitter:     float32(stats.jitter),
		KBSent:     float32(stats.kb_sent),
		KBReceived: float32(stats.kb_received),
	}
}

func (s *Session) RollbackStats() RollbackStats {
	var stats C.GekkoRollbackStats
	C.gekko_rollback_stats(s.handle(), &stats)
	return RollbackStats{
		Count:      int(stats.total_count),
		LastFrames: int(stats.last_frames),
		MaxFrames:  int(stats.max_frames),
		Stalls:     int(stats.total_stalls),
		AvgFrames:  float32(stats.avg_frames),
	}
}
