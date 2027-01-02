//go:build nosteam

package steam

import "github.com/ikemen-engine/Ikemen-GO/netlink"

func Start() error { return ErrNotInstalled }

func Stop() {}

func Update() {}

func ID() uint64 { return 0 }

func CreateRoom(kind RoomType, spectators int, game string, quick bool) error { return ErrNotRunning }

func JoinRoom(id uint64, game string, quick bool) error { return ErrNotRunning }

func LeaveRoom() {}

func CurrentRoom() (Room, error) { return Room{}, ErrNotRunning }

func SetReady(ready bool) {}

func SetWatching(watching, force bool) bool { return false }

func SetMaxMatches(count int) {}

func CalledFrom(match int) bool { return false }

func ReportResult(result Result) {}

func SearchRooms(game string) error { return ErrNotRunning }

func FoundRooms() (rooms []FoundRoom, searching bool) { return nil, false }

func InviteToRoom() bool { return false }

func SetInvite(id uint64) {}

func HasInvite() bool { return false }

func TakeInvite() uint64 { return 0 }

func Listen(maxSpectators int) (*netlink.Link, error) { return nil, ErrNotRunning }

func ListenRoom() (link *netlink.Link, maxSpectators int, err error) { return nil, 0, ErrNotRunning }

func Dial(id string, role netlink.Role) (*netlink.Link, error) { return nil, ErrNotRunning }
