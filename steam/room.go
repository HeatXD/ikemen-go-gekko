//go:build !nosteam

package steam

import (
	"strconv"
	"strings"
	"time"

	"golang.org/x/exp/slices"
)

const seatTimeout = 30 * time.Second

type seat struct {
	id       uint64
	watching bool
	ready    int
	result   Result
}

type room struct {
	match   int
	playing bool
	queue   []uint64
}

type turn struct {
	match   int
	playing bool
	first   uint64
	second  uint64
	ready   [2]bool
}

type roomKeeper struct {
	turn  turn
	since time.Time
}

func (r room) encode() string {
	ids := make([]string, len(r.queue))
	for i, id := range r.queue {
		ids[i] = strconv.FormatUint(id, 10)
	}
	playing := "0"
	if r.playing {
		playing = "1"
	}
	return strconv.Itoa(r.match) + "|" + playing + "|" + strings.Join(ids, ",")
}

func decodeRoom(text string) (r room) {
	parts := strings.Split(text, "|")
	if len(parts) != 3 {
		return r
	}
	r.match, _ = strconv.Atoi(parts[0])
	for _, field := range strings.Split(parts[2], ",") {
		if id, err := strconv.ParseUint(field, 10, 64); err == nil {
			r.queue = append(r.queue, id)
		}
	}
	r.playing = parts[1] == "1" && len(r.queue) >= 2
	return r
}

func (r Result) encode() string {
	return strconv.Itoa(r.Match) + "|" + strconv.Itoa(r.Winner)
}

func decodeResult(text string) (r Result) {
	match, winner, ok := strings.Cut(text, "|")
	if ok {
		r.Match, _ = strconv.Atoi(match)
		r.Winner, _ = strconv.Atoi(winner)
	}
	if r.Winner < 0 || r.Winner > 2 {
		r.Winner = 0
	}
	return r
}

func (r room) seats(members []seat) (queue []uint64) {
	for i, id := range r.queue {
		seated := r.playing && i < 2
		if slices.IndexFunc(members, func(s seat) bool { return s.id == id && (seated || !s.watching) }) >= 0 {
			queue = append(queue, id)
		}
	}
	for _, s := range members {
		if !s.watching && !slices.Contains(queue, s.id) {
			queue = append(queue, s.id)
		}
	}
	return queue
}

func (r *room) moveToBack(index int) {
	id := r.queue[index]
	if len(r.queue) > 2 {
		r.queue[index] = r.queue[2]
		r.queue = append(slices.Delete(r.queue, 2, 3), id)
	}
}

func (r *room) finish(players [2]*seat) {
	if players[0] == nil || players[1] == nil {
		r.playing = false
		return
	}
	first, second := players[0].result, players[1].result
	reported := [2]bool{first.Match == r.match, second.Match == r.match}
	conceded := [2]bool{reported[0] && first.Winner == 2, reported[1] && second.Winner == 1}
	if conceded[0] != conceded[1] {
		r.playing = false
		r.moveToBack(slices.Index(conceded[:], true))
		return
	}
	if reported[0] && first.Winner == 0 || reported[1] && second.Winner == 0 {
		r.playing = false
		return
	}
	if reported[0] && reported[1] {
		r.playing = false
	}
}

func (k *roomKeeper) update(r room, members []seat, now time.Time) room {
	find := func(id uint64) *seat {
		for i := range members {
			if members[i].id == id {
				return &members[i]
			}
		}
		return nil
	}
	if r.playing {
		r.finish([2]*seat{find(r.queue[0]), find(r.queue[1])})
	}
	if r.playing {
		r.queue = r.seats(members)
		return r
	}
	r.queue = r.seats(members)
	if len(r.queue) < 2 {
		k.turn = turn{}
		return r
	}
	next := turn{match: r.match, first: r.queue[0], second: r.queue[1]}
	for i := range next.ready {
		next.ready[i] = find(r.queue[i]).ready == r.match+1
	}
	if next.ready[0] && next.ready[1] {
		r.match++
		r.playing = true
		k.turn = turn{}
		return r
	}
	if next != k.turn {
		k.turn, k.since = next, now
	}
	if len(r.queue) > 2 && now.Sub(k.since) >= seatTimeout {
		index := 0
		if next.ready[0] {
			index = 1
		}
		r.moveToBack(index)
		k.turn = turn{}
	}
	return r
}
