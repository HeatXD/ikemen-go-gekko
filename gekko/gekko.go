package gekko

/*
#cgo CPPFLAGS: -DGEKKONET_STATIC -DGEKKONET_NO_ASIO
#cgo CPPFLAGS: -I${SRCDIR}/../thirdparty/GekkoNet/GekkoLib/include
#cgo CPPFLAGS: -I${SRCDIR}/../thirdparty/GekkoNet/GekkoLib/include/private
#cgo CPPFLAGS: -I${SRCDIR}/../thirdparty/GekkoNet/GekkoLib/thirdparty
#cgo CXXFLAGS: -std=c++20 -O2 -w
#cgo windows LDFLAGS: -static-libstdc++ -static-libgcc -l:libstdc++.a -l:libwinpthread.a
#cgo android LDFLAGS: -static-libstdc++
#include <stdlib.h>
#include "bridge.h"
*/
import "C"

import (
	"encoding/binary"
	"errors"
	"math/rand"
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
	SpectatorPaused    SessionEventType = C.GekkoSpectatorPaused
	SpectatorUnpaused  SessionEventType = C.GekkoSpectatorUnpaused
	DesyncDetected     SessionEventType = C.GekkoDesyncDetected
	ReplayFinished     SessionEventType = C.GekkoReplayFinished
	ReplayDesync       SessionEventType = C.GekkoReplayDesync
)

const tokenSize = 8

type Config struct {
	Players          int
	Spectators       int
	SpectatorDelay   int
	LimitedSaving    bool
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
	Advance(frame int, inputs []byte, rollingBack, runningAhead bool)
	Save(frame int) (checksum uint32)
	Load(frame int)
	LoadRemote(frame int)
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
	send   func(peer byte, packet []byte)
	owner  uint32
}

func NewGameSession(cfg Config, send func(peer byte, packet []byte)) (*Session, error) {
	return newSession(C.GekkoGameSession, &cfg, send)
}

func NewSpectatorSession(cfg Config, send func(peer byte, packet []byte)) (*Session, error) {
	return newSession(C.GekkoSpectateSession, &cfg, send)
}

func NewReplaySession(replay []byte) (*Session, error) {
	if len(replay) == 0 {
		return nil, errors.New("empty GekkoNet replay")
	}
	s, err := newSession(C.GekkoReplaySession, nil, nil)
	if err != nil {
		return nil, err
	}
	if !C.gekko_load_replay(s.handle(), (*C.uchar)(&replay[0]), C.uint(len(replay))) {
		s.Close()
		return nil, errors.New("cannot load the GekkoNet replay")
	}
	return s, nil
}

func NewStressSession(cfg Config) (*Session, error) {
	return newSession(C.GekkoStressSession, &cfg, nil)
}

func newSession(kind C.GekkoSessionType, cfg *Config, send func(peer byte, packet []byte)) (*Session, error) {
	var config *C.GekkoConfig
	if cfg != nil {
		config = &C.GekkoConfig{
			num_players:                 C.uchar(cfg.Players),
			max_spectators:              C.uchar(cfg.Spectators),
			spectator_delay:             C.uint(cfg.SpectatorDelay),
			state_size:                  tokenSize,
			limited_saving:              C.bool(cfg.LimitedSaving),
			input_size:                  C.uint(cfg.InputSize),
			max_input_prediction_window: C.uchar(cfg.PredictionWindow),
			desync_detection:            C.bool(cfg.DesyncDetection),
			check_distance:              C.uint(cfg.CheckDistance),
		}
	}
	bridge := C.bridge_create(kind, config)
	if bridge == nil {
		return nil, errors.New("cannot create a GekkoNet session")
	}
	return &Session{bridge: bridge, send: send, owner: rand.Uint32()}, nil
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
	return int(C.bridge_add_actor(s.bridge, C.GekkoLocalPlayer, 0))
}

func (s *Session) AddRemotePlayer(peer byte) int {
	return int(C.bridge_add_actor(s.bridge, C.GekkoRemotePlayer, C.uchar(peer)))
}

func (s *Session) AddSpectator(peer byte) int {
	return int(C.bridge_add_actor(s.bridge, C.GekkoSpectator, C.uchar(peer)))
}

func (s *Session) Disconnect(actor int) bool {
	ok := bool(C.bridge_disconnect(s.bridge, C.int(actor)))
	s.flush()
	return ok
}

func (s *Session) SetRunahead(frames int) {
	C.gekko_set_runahead(s.handle(), C.uchar(frames))
}

func (s *Session) SetPredictionWindow(frames int) {
	C.gekko_set_input_prediction_window(s.handle(), C.uchar(frames))
}

func (s *Session) SpectatorBufferedFrames() int {
	return int(C.gekko_spectator_buffered_frames(s.handle()))
}

func (s *Session) StartRecording(checksumInterval int, userData []byte) bool {
	if !C.gekko_start_recording(s.handle(), false, false) {
		return false
	}
	if checksumInterval > 0 {
		C.gekko_record_checksums(s.handle(), C.uint(checksumInterval))
	}
	if len(userData) > 0 {
		C.gekko_set_replay_user_data(s.handle(), unsafe.Pointer(&userData[0]), C.uint(len(userData)))
	}
	return true
}

func (s *Session) StopRecording() []byte {
	var length C.uint
	data := C.gekko_stop_recording(s.handle(), &length)
	return C.GoBytes(unsafe.Pointer(data), C.int(length))
}

func (s *Session) PeekRecording() []byte {
	var length C.uint
	data := C.gekko_peek_recording(s.handle(), &length)
	return C.GoBytes(unsafe.Pointer(data), C.int(length))
}

func (s *Session) ReplayUserData() []byte {
	var length C.uint
	data := C.gekko_replay_user_data(s.handle(), &length)
	return C.GoBytes(unsafe.Pointer(data), C.int(length))
}

func (s *Session) EnableRewind(maxFrames, interval int) bool {
	return bool(C.gekko_enable_rewind(s.handle(), C.uint(maxFrames), C.uint(interval)))
}

func (s *Session) SetPlaybackSpeed(speed float32) bool {
	return bool(C.gekko_set_playback_speed(s.handle(), C.float(speed)))
}

func (s *Session) Seek(frame int) bool {
	return bool(C.gekko_seek(s.handle(), C.int(frame)))
}

func (s *Session) PlaybackPosition() (frame, first, last int, ok bool) {
	var f, a, b C.int
	ok = bool(C.gekko_playback_position(s.handle(), &f, &a, &b))
	return int(f), int(a), int(b), ok
}

func SetLogFile(path string) bool {
	if path == "" {
		return bool(C.gekko_default_logger_set_file(nil))
	}
	name := C.CString(path)
	defer C.free(unsafe.Pointer(name))
	return bool(C.gekko_default_logger_set_file(name))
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

func (s *Session) Receive(peer byte, packet []byte) {
	if len(packet) > 0 {
		C.bridge_receive(s.bridge, C.uchar(peer), unsafe.Pointer(&packet[0]), C.int(len(packet)))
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
			h.Advance(int(event.frame), inputs, bool(event.rolling_back), bool(event.running_ahead))
		case EventSave:
			checksum := h.Save(int(event.frame))
			var state [tokenSize]byte
			binary.LittleEndian.PutUint32(state[0:], s.owner)
			binary.LittleEndian.PutUint32(state[4:], uint32(event.frame))
			C.bridge_store_state(events, i, unsafe.Pointer(&state[0]), tokenSize, C.uint(checksum))
		case EventLoad:
			var state [tokenSize]byte
			copy(state[:], C.GoBytes(unsafe.Pointer(event.state), event.state_len))
			if binary.LittleEndian.Uint32(state[0:]) == s.owner {
				h.Load(int(event.frame))
			} else {
				h.LoadRemote(int(int32(binary.LittleEndian.Uint32(state[4:]))))
			}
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
		s.send(byte(packet.peer), C.GoBytes(unsafe.Pointer(packet.data), packet.length))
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
