package steam

import "errors"

var (
	ErrNotInstalled = errors.New("the Steam library is not next to the game")
	ErrNotRunning   = errors.New("Steam is not available")
)

type RoomType int

const (
	Private RoomType = iota
	FriendsOnly
	Public
)

const (
	MaxMatches   = 3
	matchPlayers = 2
)

type Member struct {
	ID       uint64
	Name     string
	Ready    bool
	Watching bool
	Match    int
	Seat     int
}

type Match struct {
	Number  int
	Playing bool
	Players [2]uint64
}

type Room struct {
	ID         uint64
	Owner      uint64
	Limit      int
	MaxMatches int
	Matches    [MaxMatches]Match
	Members    []Member
}

type FoundRoom struct {
	ID      uint64
	Name    string
	Members int
	Players int
	Limit   int
	Ping    int
	Playing bool
	Quick   bool
}

type Result struct {
	Match  int
	Winner int
}
