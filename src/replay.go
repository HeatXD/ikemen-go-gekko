package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"os"

	"github.com/ikemen-engine/Ikemen-GO/gekko"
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
