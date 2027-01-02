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
	last    int
	matches [MaxMatches]Match
	line    []uint64
}

type turn struct {
	match Match
	ready [2]bool
}

type roomKeeper struct {
	turns [MaxMatches]turn
	since [MaxMatches]time.Time
}

func (r room) encode() string {
	parts := []string{strconv.Itoa(r.last)}
	for _, m := range r.matches {
		playing := "0"
		if m.Playing {
			playing = "1"
		}
		parts = append(parts, strconv.Itoa(m.Number)+","+playing+","+encodeIDs(m.Players[:]))
	}
	return strings.Join(append(parts, encodeIDs(r.line)), "|")
}

func encodeIDs(ids []uint64) string {
	texts := make([]string, len(ids))
	for i, id := range ids {
		texts[i] = strconv.FormatUint(id, 10)
	}
	return strings.Join(texts, ",")
}

func decodeRoom(text string) (r room) {
	parts := strings.Split(text, "|")
	if len(parts) != MaxMatches+2 {
		return r
	}
	r.last, _ = strconv.Atoi(parts[0])
	for i := range r.matches {
		r.matches[i] = decodeMatch(parts[i+1])
	}
	for _, field := range strings.Split(parts[MaxMatches+1], ",") {
		if id, err := strconv.ParseUint(field, 10, 64); err == nil && id != 0 {
			r.line = append(r.line, id)
		}
	}
	return r
}

func decodeMatch(text string) (m Match) {
	fields := strings.Split(text, ",")
	if len(fields) != 4 {
		return m
	}
	m.Number, _ = strconv.Atoi(fields[0])
	m.Players[0], _ = strconv.ParseUint(fields[2], 10, 64)
	m.Players[1], _ = strconv.ParseUint(fields[3], 10, 64)
	m.Playing = fields[1] == "1" && m.full()
	return m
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

func (m Match) empty() bool {
	return m.Players[0] == 0 && m.Players[1] == 0
}

func (m Match) full() bool {
	return m.Players[0] != 0 && m.Players[1] != 0
}

func (m Match) result(players [2]*seat) (loser int, over bool) {
	if players[0] == nil || players[1] == nil {
		return -1, true
	}
	first, second := players[0].result, players[1].result
	reported := [2]bool{first.Match == m.Number, second.Match == m.Number}
	conceded := [2]bool{reported[0] && first.Winner == 2, reported[1] && second.Winner == 1}
	if conceded[0] != conceded[1] {
		return slices.Index(conceded[:], true), true
	}
	undecided := reported[0] && first.Winner == 0 || reported[1] && second.Winner == 0
	return -1, undecided || reported[0] && reported[1]
}

func findSeat(members []seat, id uint64) *seat {
	for i := range members {
		if members[i].id == id {
			return &members[i]
		}
	}
	return nil
}

func (r *room) matchOf(id uint64) *Match {
	for i := range r.matches {
		if id != 0 && slices.Contains(r.matches[i].Players[:], id) {
			return &r.matches[i]
		}
	}
	return nil
}

func (r *room) used() (count int) {
	for _, m := range r.matches {
		if !m.empty() {
			count++
		}
	}
	return count
}

func (r *room) players() int {
	count := len(r.line)
	for _, m := range r.matches {
		for _, id := range m.Players {
			if id != 0 {
				count++
			}
		}
	}
	return count
}

func (r *room) tidy(members []seat) {
	stays := func(id uint64) bool {
		s := findSeat(members, id)
		return s != nil && !s.watching
	}
	for i := range r.matches {
		m := &r.matches[i]
		for j, id := range m.Players {
			if !m.Playing && !stays(id) {
				m.Players[j] = 0
			}
		}
	}
	var line []uint64
	for _, id := range r.line {
		if stays(id) && r.matchOf(id) == nil && !slices.Contains(line, id) {
			line = append(line, id)
		}
	}
	for _, s := range members {
		if !s.watching && r.matchOf(s.id) == nil && !slices.Contains(line, s.id) {
			line = append(line, s.id)
		}
	}
	r.line = line
}

func (r *room) finish(members []seat) {
	for i := range r.matches {
		m := &r.matches[i]
		if !m.Playing {
			continue
		}
		loser, over := m.result([2]*seat{findSeat(members, m.Players[0]), findSeat(members, m.Players[1])})
		if !over {
			continue
		}
		m.Playing = false
		m.Number = r.nextNumber()
		if loser >= 0 {
			r.replace(m, loser)
		}
	}
}

func (r *room) nextNumber() int {
	r.last++
	return r.last
}

func (r *room) replace(m *Match, index int) {
	if len(r.line) > 0 {
		r.line = append(r.line, m.Players[index])
		m.Players[index], r.line = r.line[0], r.line[1:]
	}
}

func (r *room) fill() {
	for i := range r.matches {
		m := &r.matches[i]
		if m.Playing || m.empty() {
			continue
		}
		if m.Players[0] == 0 {
			m.Players[0], m.Players[1] = m.Players[1], 0
		}
		if m.Players[1] == 0 && len(r.line) > 0 {
			m.Players[1], r.line = r.line[0], r.line[1:]
		}
	}
}

func (r *room) dissolve(m *Match) {
	var players []uint64
	for _, id := range m.Players {
		if id != 0 {
			players = append(players, id)
		}
	}
	r.line = append(players, r.line...)
	*m = Match{}
}

func (r *room) arrange(maxMatches int) {
	r.fill()
	for i := len(r.matches) - 1; i >= 0; i-- {
		m := &r.matches[i]
		if !m.Playing && !m.empty() && (r.used() > maxMatches || !m.full() && r.used() > 1) {
			r.dissolve(m)
		}
	}
	r.fill()
	for i := range r.matches {
		waiting := len(r.line)
		if r.matches[i].empty() && r.used() < maxMatches && (waiting >= 2 || waiting == 1 && r.used() == 0) {
			r.matches[i] = Match{Number: r.nextNumber(), Players: [2]uint64{r.line[0]}}
			r.line = r.line[1:]
			r.fill()
		}
	}
}

func (k *roomKeeper) update(r room, members []seat, maxMatches int, now time.Time) room {
	r.tidy(members)
	r.finish(members)
	r.tidy(members)
	r.arrange(maxMatches)
	for i := range r.matches {
		m := &r.matches[i]
		if m.Playing || !m.full() {
			k.turns[i] = turn{}
			continue
		}
		next := turn{match: *m}
		for j, id := range m.Players {
			next.ready[j] = findSeat(members, id).ready == m.Number
		}
		if next.ready[0] && next.ready[1] {
			m.Playing = true
			k.turns[i] = turn{}
			continue
		}
		if next != k.turns[i] {
			k.turns[i], k.since[i] = next, now
		}
		if len(r.line) > 0 && now.Sub(k.since[i]) >= seatTimeout {
			index := 0
			if next.ready[0] {
				index = 1
			}
			r.replace(m, index)
			k.turns[i] = turn{}
		}
	}
	return r
}
