package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"os"

	"github.com/ikemen-engine/Ikemen-GO/gekko"
	"github.com/ikemen-engine/Ikemen-GO/netlink"
)

const maxReplayPayload = 1 << 28

func writeReplaySegment(w io.Writer, seg *netSegment) error {
	out := append([]byte(replaySyncMagic), byte(Btoi(seg.match)))
	out = binary.LittleEndian.AppendUint32(out, uint32(seg.seed))
	out = binary.LittleEndian.AppendUint32(out, uint32(seg.preMatchTime))
	out = binary.LittleEndian.AppendUint32(out, uint32(len(seg.recording)))
	_, err := w.Write(append(out, seg.recording...))
	return err
}

func readReplaySegment(r io.Reader) (*netSegment, error) {
	head := make([]byte, len(replaySyncMagic)+13)
	if _, err := io.ReadFull(r, head); err != nil {
		return nil, err
	}
	if string(head[:len(replaySyncMagic)]) != replaySyncMagic {
		return nil, fmt.Errorf("invalid replay segment")
	}
	fields := head[len(replaySyncMagic):]
	size := binary.LittleEndian.Uint32(fields[9:])
	if size > maxReplayPayload {
		return nil, fmt.Errorf("invalid replay segment size: %d", size)
	}
	seg := &netSegment{
		match:        fields[0] == 1,
		seed:         int32(binary.LittleEndian.Uint32(fields[1:])),
		preMatchTime: int32(binary.LittleEndian.Uint32(fields[5:])),
		recording:    make([]byte, size),
		done:         true,
	}
	if _, err := io.ReadFull(r, seg.recording); err != nil {
		return nil, err
	}
	if !seg.match && size > 0 {
		if err := seg.decodeRecording(); err != nil {
			return nil, err
		}
	}
	return seg, nil
}

func (s *netSegment) decodeRecording() error {
	session, err := gekko.NewReplaySession(s.recording)
	if err != nil {
		return err
	}
	defer session.Close()
	handler := menuHandler{s.record}
	for {
		before := len(s.frames)
		session.Update(handler)
		if len(s.frames) == before {
			return nil
		}
	}
}

type ReplayFile struct {
	room               bool
	segments           []*netSegment
	watch              *spectator
	index              int
	current            *netSegment
	position           int
	inputs             netFrame
	preMatchTime       int32
	strictSettings     []SyncSetting
	hostSettings       []SyncSetting
	contentFingerprint string
	closed             bool
	watching           bool
}

func (rf *ReplayFile) useHeader(header *ReplayHeader) error {
	if header.SyncVersion != syncConfigVersion {
		return fmt.Errorf("sync config version mismatch: replay=%d engine=%d", header.SyncVersion, syncConfigVersion)
	}
	rf.strictSettings = cloneSyncSettings(header.Strict)
	rf.hostSettings = cloneSyncSettings(header.Host)
	rf.contentFingerprint = header.ContentFingerprint
	rf.room = header.Room
	return nil
}

func OpenReplayFile(filename string) *ReplayFile {
	f, err := os.Open(filename)
	if err != nil {
		log.Printf("Failed to open replay file %s: %v", filename, err)
		return nil
	}
	defer f.Close()
	header, err := readReplayHeader(f)
	if err != nil {
		log.Printf("Failed to read replay header %s: %v", filename, err)
		return nil
	}
	rf := &ReplayFile{index: -1}
	if err := rf.useHeader(header); err != nil {
		log.Printf("Failed to use replay %s: %v", filename, err)
		return nil
	}
	for {
		seg, err := readReplaySegment(f)
		if err != nil {
			if err != io.EOF {
				log.Printf("Replay %s ends early: %v", filename, err)
			}
			break
		}
		rf.segments = append(rf.segments, seg)
	}
	log.Printf("Replay file opened: %s (%d segments)", filename, len(rf.segments))
	return rf
}

func (rf *ReplayFile) Close() {
	rf.closed = true
	if rf.watch != nil {
		rf.watch.close()
	}
}

func (rf *ReplayFile) finish() {
	sys.esc = true
	rf.Close()
}

func (rf *ReplayFile) AnyButton() bool {
	return rf.inputs.anyButton()
}

func (rf *ReplayFile) catchingUp() bool {
	return !rf.closed && rf.watch != nil && rf.watch.buffered(rf.position) > catchUpFrames
}

func (rf *ReplayFile) Synchronize(match bool) error {
	rf.inputs = netFrame{}
	if rf.closed || sys.esc {
		rf.finish()
		return nil
	}
	rf.index++
	rf.position = 0
	if rf.watch != nil {
		seg, err := rf.watch.open(rf.index)
		if err != nil {
			if sys.sessionWarning == "" && !sys.esc {
				sys.sessionWarning = err.Error()
			}
			rf.finish()
			return err
		}
		rf.current = seg
	} else if rf.index < len(rf.segments) {
		rf.current = rf.segments[rf.index]
	} else {
		rf.finish()
		return nil
	}
	if rf.current.match != match {
		log.Printf("Replay segment %d does not fit the game (match=%t)", rf.index, match)
		rf.finish()
		return nil
	}
	Srand(rf.current.seed)
	rf.preMatchTime = rf.current.preMatchTime
	sys.preMatchTime = rf.preMatchTime
	log.Printf("Replay synchronized: segment=%d match=%t seed=%d pmTime=%d", rf.index, match, rf.current.seed, rf.preMatchTime)
	if !match {
		rf.Update()
	}
	return nil
}

func (rf *ReplayFile) startWatching() bool {
	if rf.closed || !rf.watch.ready() {
		return false
	}
	if !rf.watching {
		rf.watching = true
		err := rf.useHeader(rf.watch.header)
		if err == nil && rf.contentFingerprint != contentID {
			err = Error("The host has different game files")
		}
		if err == nil {
			err = sys.beginReplaySession(rf)
		}
		if err != nil {
			if sys.sessionWarning == "" {
				sys.sessionWarning = err.Error()
			}
			rf.Close()
			return false
		}
		resetMenuInputs()
	}
	return true
}

func (rf *ReplayFile) next() (frame netFrame, ok bool) {
	if rf.watch != nil {
		rf.watch.service()
	}
	if rf.position < len(rf.current.frames) {
		frame = rf.current.frames[rf.position]
		rf.position++
		return frame, true
	}
	return frame, false
}

func (rf *ReplayFile) ended() bool {
	return rf.current.done && rf.position >= len(rf.current.frames)
}

func (rf *ReplayFile) Update() bool {
	if sys.esc || rf.closed {
		rf.finish()
		return !sys.gameEnd
	}
	if rf.current == nil {
		return !sys.gameEnd
	}
	for {
		frame, ok := rf.next()
		if ok {
			rf.inputs = frame
			break
		}
		rf.inputs = netFrame{}
		if rf.watch != nil && rf.watch.left() {
			rf.watch.warn()
			rf.finish()
			break
		}
		if rf.ended() {
			if rf.watch == nil && rf.index == len(rf.segments)-1 {
				rf.finish()
			}
			break
		}
		if !sys.await(60) {
			break
		}
		if sys.esc {
			rf.finish()
			break
		}
	}
	return !sys.gameEnd
}

type spectator struct {
	link    *netlink.Link
	header  *ReplayHeader
	index   int
	segment *netSegment
	session *netSession
	asked   bool
	early   map[int]netFrame
	ends    map[int]int
}

func newSpectator(host string, port int) (*spectator, error) {
	currentContent()
	link, err := dialHost(host, port, netlink.Spectator)
	if err != nil {
		return nil, err
	}
	sp := &spectator{link: link, index: -1, ends: make(map[int]int)}
	return sp, nil
}

func (sp *spectator) ready() bool {
	if sp.header != nil {
		return true
	}
	if sp.link.Connected() && !sp.asked {
		sp.asked = true
		sendNetMessage(sp.link, netlink.HostID, netMessage{Kind: msgWatch})
	}
	sp.receive()
	return sp.header != nil
}

func (sp *spectator) close() {
	if sp.session != nil {
		sp.session.Close()
		sp.session = nil
	}
	sp.link.Close()
}

func (sp *spectator) left() bool {
	return !sp.link.Connected()
}

func (sp *spectator) warn() {
	if sys.sessionWarning == "" {
		sys.sessionWarning = "The host closed the session"
	}
}

func (sp *spectator) buffered(position int) int {
	if sp.segment == nil {
		return 0
	}
	return len(sp.segment.frames) - position
}

func (sp *spectator) open(index int) (*netSegment, error) {
	if sp.session != nil {
		sp.session.Close()
		sp.session = nil
	}
	sp.index = index
	sp.segment = nil
	sp.early = make(map[int]netFrame)
	sp.want(0, -1)
	for sp.segment == nil {
		sp.receive()
		if sp.segment != nil {
			break
		}
		if sp.left() {
			return nil, Error("The host closed the session")
		}
		if !sys.await(60) || sys.esc {
			sys.esc = true
			return nil, Error("Netplay session cancelled")
		}
	}
	return sp.segment, nil
}

func (sp *spectator) want(from, to int) {
	sendNetMessage(sp.link, netlink.HostID, netMessage{Kind: msgWant, Segment: sp.index, From: from, To: to})
}

func (sp *spectator) receive() {
	for {
		message, ok, err := receiveNetMessage(sp.link, netlink.HostID)
		if !ok {
			return
		}
		if err != nil {
			log.Printf("Invalid spectator message: %v", err)
			continue
		}
		switch message.Kind {
		case msgHeader:
			sp.header = message.Header
		case msgSegmentEnd:
			sp.ends[message.Segment] = message.Total
			sp.closeLive()
		case msgSegment:
			if message.Segment == sp.index {
				sp.useSegment(message)
			}
		case msgFrames:
			if message.Segment == sp.index && sp.segment != nil {
				sp.addFrames(message)
			}
		}
	}
}

func (sp *spectator) addFrames(message netMessage) {
	frames, err := unpackFrames(message.Frames)
	if err != nil {
		log.Printf("Invalid spectator frames: %v", err)
		return
	}
	for i, frame := range frames {
		sp.add(message.From+i, frame)
	}
}

func (sp *spectator) useSegment(message netMessage) {
	if sp.segment == nil {
		sp.segment = &netSegment{seed: message.Seed, preMatchTime: message.PreMatchTime, match: message.Match}
	}
	if !message.Live {
		sp.addFrames(message)
		sp.segment.done = true
		return
	}
	sp.join(byte(message.Total))
}

func (sp *spectator) join(epoch byte) {
	if sp.session != nil {
		sp.session.Close()
		sp.session = nil
	}
	session, err := newNetSession(sp.link, epoch, gekko.NewSpectatorSession, gameSessionConfig(sys.cfg.Netplay.Rollback.PredictionWindow, false, false))
	if err != nil {
		log.Printf("Cannot spectate: %v", err)
		return
	}
	session.AddRemotePlayer(netlink.HostID)
	session.SetDisconnectTimeout(sys.cfg.Netplay.Rollback.DisconnectTimeout)
	sp.session = session
}

func (sp *spectator) closeLive() {
	total, ended := sp.ends[sp.index]
	if !ended || sp.segment == nil || sp.segment.done {
		return
	}
	if sp.session != nil {
		sp.session.Close()
		sp.session = nil
	}
	if len(sp.segment.frames) >= total {
		sp.segment.done = true
	} else {
		sp.want(len(sp.segment.frames), -1)
	}
}

func (sp *spectator) service() {
	sp.receive()
	if sp.session == nil || sp.segment == nil || sp.segment.done {
		return
	}
	for {
		before := len(sp.segment.frames) + len(sp.early)
		for _, event := range sp.session.update(sp) {
			if event.Type == gekko.PlayerDisconnected {
				sp.session.Close()
				sp.session = nil
				sp.want(len(sp.segment.frames), -1)
				return
			}
		}
		if len(sp.segment.frames)+len(sp.early) == before {
			return
		}
	}
}

func (sp *spectator) Advance(frame int, inputs []byte, rollingBack, runningAhead bool) {
	sp.add(frame, decodeNetFrame(inputs))
}

func (sp *spectator) add(frame int, inputs netFrame) {
	if frame < len(sp.segment.frames) || frame >= maxSegmentFrames {
		return
	}
	sp.early[frame] = inputs
	for {
		next := len(sp.segment.frames)
		inputs, ok := sp.early[next]
		if !ok {
			return
		}
		delete(sp.early, next)
		sp.segment.frames = append(sp.segment.frames, inputs)
	}
}

func (sp *spectator) Save(int) uint32 { return 0 }
func (sp *spectator) Load(int)        {}

func (sp *spectator) LoadRemote(frame int) {
	if len(sp.segment.frames) <= frame {
		sp.want(len(sp.segment.frames), frame)
	}
}
