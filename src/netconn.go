package main

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"strings"
	"time"

	"github.com/ikemen-engine/Ikemen-GO/gekko"
	"github.com/ikemen-engine/Ikemen-GO/netlink"
	"github.com/ikemen-engine/Ikemen-GO/steam"
)

const (
	netPlayers       = 2
	netInputSize     = 2 + 6
	netFrameSize     = netPlayers * netInputSize
	maxMenuDelay     = 15
	networkPolls     = 4
	checksumInterval = 60
	maxSegmentFrames = 4 * 60 * 60 * 60
	catchUpFrames    = 30
	catchUpRedraw    = 33 * time.Millisecond
)

const (
	msgConfig     = "config"
	msgSync       = "sync"
	msgLoaded     = "loaded"
	msgFinished   = "finished"
	msgWatch      = "watch"
	msgHeader     = "header"
	msgWant       = "want"
	msgSegment    = "segment"
	msgFrames     = "frames"
	msgSegmentEnd = "end"
)

type netMessage struct {
	Kind         string         `json:"kind"`
	Handshake    *SyncHandshake `json:"handshake,omitempty"`
	Header       *ReplayHeader  `json:"header,omitempty"`
	Segment      int            `json:"segment"`
	Seed         int32          `json:"seed,omitempty"`
	PreMatchTime int32          `json:"pre_match_time,omitempty"`
	Match        bool           `json:"match,omitempty"`
	From         int            `json:"from,omitempty"`
	To           int            `json:"to,omitempty"`
	Total        int            `json:"total,omitempty"`
	Live         bool           `json:"live,omitempty"`
	Frames       []byte         `json:"frames,omitempty"`
}

type netInput struct {
	bits InputBits
	axes [6]int8
}

type netFrame [netPlayers]netInput

func (in netInput) encode() []byte {
	out := binary.LittleEndian.AppendUint16(make([]byte, 0, netInputSize), uint16(in.bits))
	for _, axis := range in.axes {
		out = append(out, byte(axis))
	}
	return out
}

func decodeNetFrame(data []byte) (frame netFrame) {
	for i := range frame {
		if len(data) < netInputSize {
			break
		}
		frame[i].bits = InputBits(binary.LittleEndian.Uint16(data))
		for j := range frame[i].axes {
			frame[i].axes[j] = int8(data[2+j])
		}
		data = data[netInputSize:]
	}
	return
}

func (f *netFrame) keys(controller int) [14]bool {
	if controller >= 0 && controller < len(sys.inputRemap) {
		if i := sys.inputRemap[controller]; i >= 0 && i < len(f) {
			return f[i].bits.BitsToKeys()
		}
	}
	return [14]bool{}
}

func (f *netFrame) analog(controller int) [6]int8 {
	if controller >= 0 && controller < len(sys.inputRemap) {
		if i := sys.inputRemap[controller]; i >= 0 && i < len(f) {
			return f[i].axes
		}
	}
	return [6]int8{}
}

func (f *netFrame) anyButton() bool {
	for i := range f {
		if f[i].bits&IB_anybutton != 0 {
			return true
		}
	}
	return false
}

func packFrames(frames []netFrame) []byte {
	var out bytes.Buffer
	w, _ := flate.NewWriter(&out, flate.BestSpeed)
	for _, frame := range frames {
		for _, in := range frame {
			w.Write(in.encode())
		}
	}
	w.Close()
	return out.Bytes()
}

func unpackFrames(data []byte) ([]netFrame, error) {
	raw, err := io.ReadAll(io.LimitReader(flate.NewReader(bytes.NewReader(data)), maxSegmentFrames*netFrameSize+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxSegmentFrames*netFrameSize {
		return nil, Error("too many frames")
	}
	frames := make([]netFrame, 0, len(raw)/netFrameSize)
	for ; len(raw) >= netFrameSize; raw = raw[netFrameSize:] {
		frames = append(frames, decodeNetFrame(raw))
	}
	return frames, nil
}

func readLocalInput(reader *InputReader, in int) (out netInput) {
	out.bits.KeysToBits(reader.LocalInput(in))
	out.axes = reader.LocalAnalogInput(in)
	return
}

type netSegment struct {
	seed         int32
	preMatchTime int32
	match        bool
	frames       []netFrame
	recording    []byte
	done         bool
}

func (s *netSegment) record(frame int, inputs netFrame) {
	if frame < 0 {
		return
	}
	for len(s.frames) <= frame {
		s.frames = append(s.frames, netFrame{})
	}
	s.frames[frame] = inputs
}

type netSession struct {
	*gekko.Session
	link  *netlink.Link
	epoch byte
}

func newNetSession(link *netlink.Link, epoch byte, create func(gekko.Config, func(byte, []byte)) (*gekko.Session, error), cfg gekko.Config) (*netSession, error) {
	session, err := create(cfg, func(peer byte, packet []byte) {
		link.SendGame(peer, epoch, packet)
	})
	if err != nil {
		return nil, err
	}
	return &netSession{Session: session, link: link, epoch: epoch}, nil
}

func (s *netSession) pump() {
	for _, packet := range s.link.ReceiveGame(s.epoch) {
		s.Receive(packet.Peer, packet.Data)
	}
}

func (s *netSession) poll() {
	s.pump()
	s.Poll()
}

func (s *netSession) update(h gekko.Handler) []gekko.SessionEvent {
	s.pump()
	s.Update(h)
	return s.Events()
}

func gameSessionConfig(window int, limitedSaving, desyncDetection bool) gekko.Config {
	return gekko.Config{
		Players:          netPlayers,
		Spectators:       sys.cfg.Netplay.Spectators,
		SpectatorDelay:   sys.cfg.Netplay.SpectatorDelay,
		InputSize:        netInputSize,
		PredictionWindow: window,
		LimitedSaving:    limitedSaving,
		DesyncDetection:  desyncDetection,
	}
}

type spectatorRequest struct {
	peer    byte
	message netMessage
}

type NetConnection struct {
	content        map[string]uint64
	link           *netlink.Link
	host           bool
	remote         byte
	reader         *InputReader
	inputs         netFrame
	session        *netSession
	lingering      *netSession
	started        bool
	opened         time.Time
	epoch          byte
	confirmed      int
	segments       []*netSegment
	requests       []spectatorRequest
	header         *ReplayHeader
	recording      *os.File
	headerWritten  bool
	preMatchTime   int32
	loadedSent     bool
	loadingStarted time.Time
	joined         bool
	room           bool
	spectators     int
	finished       bool
	left           bool
	closed         bool
}

func NewNetConnection() *NetConnection {
	return &NetConnection{reader: NewInputReader(), spectators: sys.cfg.Netplay.Spectators, content: currentContent()}
}

func (nc *NetConnection) Accept(port int) (err error) {
	nc.host = true
	nc.remote = netlink.GuestID
	nc.link, err = netlink.Listen(port, nc.spectators)
	return err
}

func (nc *NetConnection) AcceptSteam() (err error) {
	nc.host = true
	nc.remote = netlink.GuestID
	if nc.room {
		nc.link, nc.spectators, err = steam.ListenRoom()
	} else {
		nc.link, err = steam.Listen(nc.spectators)
	}
	return err
}

func (nc *NetConnection) Connect(server string, port int) (err error) {
	nc.host = false
	nc.remote = netlink.HostID
	nc.link, err = dialHost(server, port, netlink.Player)
	return err
}

func dialHost(server string, port int, role netlink.Role) (*netlink.Link, error) {
	if id, ok := strings.CutPrefix(server, "steam:"); ok {
		return steam.Dial(id, role)
	}
	return netlink.Dial(server, port, role)
}

func resetMenuInputs() {
	sys.uiResetTokenGuard()
	for _, cl := range sys.commandLists {
		if cl != nil {
			cl.BufReset()
		}
	}
}

func (nc *NetConnection) IsConnected() bool {
	if nc == nil || nc.closed || nc.link == nil {
		return false
	}
	connected := nc.link.Connected()
	if connected && !nc.joined {
		resetMenuInputs()
	}
	nc.joined = nc.joined || connected
	return connected
}

func (nc *NetConnection) Err() error {
	if nc == nil || nc.link == nil {
		return nil
	}
	return nc.link.Err()
}

func (nc *NetConnection) localPlayer() int {
	return int(Btoi(!nc.host))
}

func (nc *NetConnection) segment() *netSegment {
	if len(nc.segments) == 0 {
		return nil
	}
	return nc.segments[len(nc.segments)-1]
}

func (nc *NetConnection) startRecording(path string) {
	nc.stopRecording()
	file, err := os.Create(path)
	if err != nil {
		log.Printf("Cannot record the replay: %v", err)
		return
	}
	nc.recording = file
	nc.headerWritten = false
}

func (nc *NetConnection) stopRecording() {
	if nc.recording != nil {
		nc.finishSegment()
		nc.recording.Close()
		nc.recording = nil
	}
}

func (nc *NetConnection) openSession(cfg gekko.Config, delay int) error {
	nc.dropLingering()
	nc.epoch++
	cfg.Spectators = nc.spectators
	session, err := newNetSession(nc.link, nc.epoch, gekko.NewGameSession, cfg)
	if err != nil {
		return err
	}
	for player := 0; player < netPlayers; player++ {
		if player == nc.localPlayer() {
			session.AddLocalPlayer()
			session.SetLocalDelay(player, delay)
		} else {
			session.AddRemotePlayer(nc.remote)
		}
	}
	session.SetDisconnectTimeout(sys.cfg.Netplay.Rollback.DisconnectTimeout)
	if nc.recording != nil {
		interval := 0
		if nc.segment().match && !sys.cfg.Netplay.Rollback.DesyncTest {
			interval = checksumInterval
		}
		session.StartRecording(interval, []byte(Version))
	}
	nc.session = session
	nc.started = false
	nc.opened = time.Now()
	nc.confirmed = -1
	return nil
}

func (nc *NetConnection) finishSegment() {
	seg := nc.segment()
	if seg == nil || seg.done {
		return
	}
	seg.done = true
	seg.frames = seg.frames[:Clamp(nc.confirmed+1, 0, len(seg.frames))]
	if nc.session != nil && nc.recording != nil {
		seg.recording = nc.session.StopRecording()
	}
	if nc.recording != nil && nc.headerWritten {
		if err := writeReplaySegment(nc.recording, seg); err != nil {
			log.Printf("Error while writing the replay: %v", err)
			nc.recording.Close()
			nc.recording = nil
		}
	}
	seg.recording = nil
	if nc.host {
		for _, peer := range nc.link.Peers(netlink.Spectator) {
			nc.send(peer, netMessage{Kind: msgSegmentEnd, Segment: len(nc.segments) - 1, Total: len(seg.frames)})
		}
	}
}

func (nc *NetConnection) closeSession() {
	nc.finishSegment()
	if nc.session != nil {
		nc.dropLingering()
		nc.lingering = nc.session
		nc.session = nil
	}
}

func (nc *NetConnection) dropLingering() {
	if nc.lingering != nil {
		nc.lingering.Close()
		nc.lingering = nil
	}
}

func (nc *NetConnection) service() {
	if nc.closed {
		return
	}
	if nc.lingering != nil {
		nc.lingering.poll()
	}
	if nc.host {
		nc.serveSpectators()
	}
}

func (nc *NetConnection) send(peer byte, message netMessage) error {
	return sendNetMessage(nc.link, peer, message)
}

func sendNetMessage(link *netlink.Link, peer byte, message netMessage) error {
	data, err := json.Marshal(message)
	if err != nil {
		return err
	}
	return link.Send(peer, data)
}

func receiveNetMessage(link *netlink.Link, peer byte) (message netMessage, ok bool, err error) {
	data, ok := link.Receive(peer)
	if ok {
		err = json.Unmarshal(data, &message)
	}
	return
}

func (nc *NetConnection) serveSpectators() {
	peers := nc.link.Peers(netlink.Spectator)
	for _, peer := range peers {
		for {
			message, ok, err := receiveNetMessage(nc.link, peer)
			if !ok || err != nil {
				break
			}
			nc.request(peer, message)
		}
	}
	pending := nc.requests[:0]
	for _, request := range nc.requests {
		connected := bytes.IndexByte(peers, request.peer) >= 0
		if connected && !nc.answerSpectator(request.peer, request.message) {
			pending = append(pending, request)
		}
	}
	nc.requests = pending
}

func (nc *NetConnection) request(peer byte, message netMessage) {
	for i := range nc.requests {
		if nc.requests[i].peer == peer {
			nc.requests[i].message = message
			return
		}
	}
	nc.requests = append(nc.requests, spectatorRequest{peer, message})
}

func (nc *NetConnection) answerSpectator(peer byte, message netMessage) bool {
	switch message.Kind {
	case msgWatch:
		if nc.header == nil {
			return false
		}
		nc.send(peer, netMessage{Kind: msgHeader, Header: nc.header})
	case msgWant:
		if message.Segment < 0 || message.From < 0 {
			return true
		}
		if message.Segment >= len(nc.segments) {
			return false
		}
		seg := nc.segments[message.Segment]
		reply := netMessage{
			Kind:         msgSegment,
			Segment:      message.Segment,
			Seed:         seg.seed,
			PreMatchTime: seg.preMatchTime,
			Match:        seg.match,
		}
		switch {
		case seg.done:
			reply.From = Min(message.From, len(seg.frames))
			reply.Total = len(seg.frames)
			reply.Frames = packFrames(seg.frames[reply.From:])
		case message.To >= 0:
			if nc.confirmed < message.To || len(seg.frames) <= message.To || message.From > message.To {
				return false
			}
			reply.Kind = msgFrames
			reply.From = message.From
			reply.Frames = packFrames(seg.frames[message.From : message.To+1])
		default:
			if nc.session == nil || !nc.started || nc.session.AddSpectator(peer) < 0 {
				return false
			}
			reply.Live = true
			reply.Total = int(nc.epoch)
		}
		nc.send(peer, reply)
	}
	return true
}

func (nc *NetConnection) receive(kind string) (netMessage, error) {
	started := time.Now()
	timeout := time.Duration(sys.cfg.Netplay.SyncTimeout) * time.Millisecond
	for {
		nc.service()
		message, ok, err := receiveNetMessage(nc.link, nc.remote)
		if err != nil {
			return message, err
		}
		if ok {
			if message.Kind == kind {
				return message, nil
			}
			if message.Kind == msgLoaded {
				continue
			}
			return message, Error("Synchronization error")
		}
		if !nc.link.Connected() {
			return message, Error("The other player left")
		}
		if time.Since(started) >= timeout {
			return message, Error("Timed out waiting for the other player")
		}
		if time.Since(started) < 100*time.Millisecond {
			time.Sleep(time.Millisecond)
		} else if !sys.await(60) || sys.esc {
			return message, Error("Netplay session cancelled")
		}
	}
}

func (nc *NetConnection) fail(err error) {
	if sys.sessionWarning == "" {
		sys.sessionWarning = err.Error()
	}
	if !nc.closed {
		log.Printf("Netplay session ended: %v", err)
	}
	sys.esc = true
	nc.Close()
}

func (nc *NetConnection) Close() {
	if nc == nil || nc.closed {
		return
	}
	nc.closed = true
	if nc.recording != nil {
		nc.stopRecording()
	} else if nc.link != nil {
		nc.finishSegment()
	}
	nc.dropLingering()
	if nc.session != nil {
		nc.session.Close()
		nc.session = nil
	}
	if nc.link != nil {
		nc.link.Close()
	}
}

func (nc *NetConnection) Stop() {
	if nc.closed {
		return
	}
	if sys.esc {
		nc.Close()
		return
	}
	nc.closeSession()
	nc.inputs = netFrame{}
}

func (nc *NetConnection) Finish() bool {
	if nc == nil || nc.closed {
		return true
	}
	if !nc.finished {
		nc.finished = true
		nc.Stop()
		if nc.closed {
			return true
		}
		nc.send(nc.remote, netMessage{Kind: msgFinished})
	}
	nc.service()
	for !nc.left {
		message, ok, err := receiveNetMessage(nc.link, nc.remote)
		if !ok {
			break
		}
		nc.left = err != nil || message.Kind == msgFinished
	}
	return (nc.left || !nc.link.Connected()) && len(nc.link.Peers(netlink.Spectator)) == 0
}

func (nc *NetConnection) Synchronize(match bool) (err error) {
	if sys.esc || nc.closed {
		nc.Close()
		return Error("Netplay session cancelled")
	}
	defer func() {
		if err != nil && !nc.closed {
			if sys.esc || sys.gameEnd {
				nc.Close()
			} else {
				nc.fail(err)
			}
		}
	}()
	if !nc.link.Connected() {
		return Error("The other player left")
	}
	nc.ResetLoadingPhase()
	nc.Stop()

	if nc.header == nil {
		if nc.header, err = sys.synchronizeNetplayConfig(nc); err != nil {
			return err
		}
		if nc.header != nil {
			nc.header.Room = nc.room
		}
	}
	if nc.recording != nil && !nc.headerWritten {
		if err = writeReplayHeader(nc.recording, nc.header); err != nil {
			return err
		}
		nc.headerWritten = true
	}

	local := netMessage{Kind: msgSync, Segment: len(nc.segments), Match: match}
	if nc.host {
		local.Seed = Random()
		local.PreMatchTime = sys.preMatchTime
	}
	if err = nc.send(nc.remote, local); err != nil {
		return err
	}
	remote, err := nc.receive(msgSync)
	if err != nil {
		return err
	}
	if remote.Segment != local.Segment || remote.Match != local.Match {
		return Error("Synchronization error")
	}
	if !nc.host {
		local = remote
	}
	Srand(local.Seed)
	nc.preMatchTime = local.PreMatchTime
	nc.segments = append(nc.segments, &netSegment{seed: local.Seed, preMatchTime: local.PreMatchTime, match: match})
	nc.confirmed = -1
	log.Printf("Network synchronized: segment=%d match=%t seed=%d pmTime=%d host=%t",
		local.Segment, match, local.Seed, local.PreMatchTime, nc.host)

	if match {
		return nil
	}
	if err = nc.openSession(gameSessionConfig(0, false, false), nc.menuDelay()); err != nil {
		return err
	}
	nc.Update()
	if nc.closed || sys.esc || sys.gameEnd {
		return Error("Netplay session cancelled")
	}
	return nil
}

func (nc *NetConnection) menuDelay() int {
	frames := nc.link.RTT(nc.remote).Seconds() * 60 / 2
	return Clamp(int(math.Ceil(frames))+1, 1, maxMenuDelay)
}

func (nc *NetConnection) ResetLoadingPhase() {
	nc.loadedSent = false
	nc.loadingStarted = time.Time{}
}

func (nc *NetConnection) LoadingReady() (ready bool, err error) {
	defer func() {
		if err != nil {
			nc.fail(err)
		}
	}()
	if sys.esc || sys.gameEnd {
		return false, nil
	}
	if !nc.IsConnected() {
		return false, Error("The other player left")
	}
	if !nc.loadedSent {
		nc.loadedSent = true
		nc.loadingStarted = time.Now()
		nc.Stop()
		if err := nc.send(nc.remote, netMessage{Kind: msgLoaded, Segment: len(nc.segments)}); err != nil {
			return false, err
		}
	}
	nc.service()
	for {
		message, ok, err := receiveNetMessage(nc.link, nc.remote)
		if err != nil {
			return false, err
		}
		if !ok {
			break
		}
		if message.Kind != msgLoaded {
			return false, Error("Synchronization error")
		}
		if message.Segment == len(nc.segments) {
			nc.ResetLoadingPhase()
			return true, nil
		}
	}
	if time.Since(nc.loadingStarted) >= time.Duration(sys.cfg.Netplay.LoadingTimeout)*time.Millisecond {
		return false, Error("Timed out waiting for the other player to finish loading")
	}
	return false, nil
}

type menuHandler struct {
	advance func(frame int, inputs netFrame)
}

func (h menuHandler) Advance(frame int, inputs []byte, rollingBack, runningAhead bool) {
	h.advance(frame, decodeNetFrame(inputs))
}
func (h menuHandler) Save(int) uint32 { return 0 }
func (h menuHandler) Load(int)        {}
func (h menuHandler) LoadRemote(int)  {}

func (nc *NetConnection) Update() bool {
	if sys.esc || nc.closed {
		sys.esc = true
		nc.Close()
		return !sys.gameEnd
	}
	nc.service()
	if nc.session == nil {
		if len(nc.segments) > 0 && !nc.finished && !nc.link.Connected() {
			nc.fail(Error("The other player left"))
		}
		return !sys.gameEnd
	}

	advanced := false
	handler := menuHandler{func(frame int, inputs netFrame) {
		advanced = true
		nc.inputs = inputs
		nc.confirmed = frame
		nc.segment().record(frame, inputs)
	}}
	started := time.Now()
	timeout := time.Duration(sys.cfg.Netplay.SyncTimeout) * time.Millisecond
	input := readLocalInput(nc.reader, 0).encode()
	for !advanced && !sys.gameEnd {
		nc.session.AddLocalInput(nc.localPlayer(), input)
		for _, event := range nc.session.update(handler) {
			switch event.Type {
			case gekko.SessionStarted:
				nc.started = true
			case gekko.PlayerDisconnected:
				if event.Handle < netPlayers {
					nc.fail(nc.disconnectError(event.Handle))
					return true
				}
			}
		}
		nc.service()
		if advanced {
			break
		}
		if !nc.link.Connected() {
			nc.fail(nc.disconnectError(1 - nc.localPlayer()))
			return true
		}
		if time.Since(started) >= timeout {
			nc.fail(Error("Timed out waiting for netplay input"))
			return true
		}
		if time.Since(started) < 30*time.Millisecond {
			time.Sleep(time.Millisecond)
		} else if !sys.await(60) {
			break
		}
		if sys.esc {
			nc.Close()
			return !sys.gameEnd
		}
	}
	return !sys.gameEnd
}

func (nc *NetConnection) disconnectError(player int) error {
	return Error(fmt.Sprintf(sys.motif.WarningInfo.Text.Text["disconnect"], player+1))
}
