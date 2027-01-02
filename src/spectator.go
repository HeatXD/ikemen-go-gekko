package main

import (
	"log"

	"github.com/ikemen-engine/Ikemen-GO/gekko"
	"github.com/ikemen-engine/Ikemen-GO/netlink"
)

type spectator struct {
	roomMatch int
	link      *netlink.Link
	header    *ReplayHeader
	index     int
	segment   *netSegment
	session   *netSession
	asked     bool
	early     map[int]netFrame
	ends      map[int]int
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
