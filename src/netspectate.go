package main

import (
	"bytes"

	"github.com/ikemen-engine/Ikemen-GO/netlink"
)

type spectatorRequest struct {
	peer    byte
	message netMessage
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
