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

type Member struct {
	ID       uint64
	Name     string
	Ready    bool
	Watching bool
}

type Room struct {
	ID      uint64
	Owner   uint64
	Match   int
	Playing bool
	Members []Member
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
