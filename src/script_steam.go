package main

import (
	"strconv"

	"github.com/ikemen-engine/Ikemen-GO/steam"
	lua "github.com/yuin/gopher-lua"
)

func steamScriptInit(l *lua.LState) {
	luaRegister(l, "hasSteamInvite", func(*lua.LState) int {
		/*Check whether the player accepted an invite that `takeSteamInvite` has not returned yet.
		@function hasSteamInvite
		@treturn boolean waiting*/
		l.Push(lua.LBool(steam.HasInvite()))
		return 1
	})
	luaRegister(l, "getSteamID", func(*lua.LState) int {
		/*Get the Steam ID that others need to join through Steam.
		@function getSteamID
		@treturn string id Empty when Steam is not available.*/
		l.Push(steamIDString(steam.ID()))
		return 1
	})
	luaRegister(l, "getSteamRoom", func(*lua.LState) int {
		/*Get the current Steam room.
		@function getSteamRoom
		@treturn table room `id` and `owner` (Steam IDs, empty until known), `match` (number of
		  the last match), `playing`, and `members`, a list of tables with `id`, `name`, `ready`
		  and `watching` in playing order. The first two members who are not watching play, the
		  others wait their turn. Members who only watch are at the end.
		@treturn string error Empty when there is no error.*/
		room, err := steam.CurrentRoom()
		members := l.NewTable()
		for _, member := range room.Members {
			entry := l.NewTable()
			entry.RawSetString("id", steamIDString(member.ID))
			entry.RawSetString("name", lua.LString(member.Name))
			entry.RawSetString("ready", lua.LBool(member.Ready))
			entry.RawSetString("watching", lua.LBool(member.Watching))
			members.Append(entry)
		}
		tbl := l.NewTable()
		tbl.RawSetString("id", steamIDString(room.ID))
		tbl.RawSetString("owner", steamIDString(room.Owner))
		tbl.RawSetString("match", lua.LNumber(room.Match))
		tbl.RawSetString("playing", lua.LBool(room.Playing))
		tbl.RawSetString("members", members)
		l.Push(tbl)
		l.Push(errorString(err))
		return 2
	})
	luaRegister(l, "getSteamRooms", func(*lua.LState) int {
		/*Get the rooms found by the last `steamRoomSearch`, nearest first.
		@function getSteamRooms
		@treturn table rooms List of tables with `id`, `name`, `members`, `players` (members
		  who do not only watch), `limit`, `ping` (estimated milliseconds, `-1` when unknown),
		  `playing` and `quick`.
		@treturn boolean searching `true` while a search is running.*/
		found, searching := steam.FoundRooms()
		rooms := l.NewTable()
		for _, room := range found {
			entry := l.NewTable()
			entry.RawSetString("id", steamIDString(room.ID))
			entry.RawSetString("name", lua.LString(room.Name))
			entry.RawSetString("members", lua.LNumber(room.Members))
			entry.RawSetString("players", lua.LNumber(room.Players))
			entry.RawSetString("limit", lua.LNumber(room.Limit))
			entry.RawSetString("ping", lua.LNumber(room.Ping))
			entry.RawSetString("playing", lua.LBool(room.Playing))
			entry.RawSetString("quick", lua.LBool(room.Quick))
			rooms.Append(entry)
		}
		l.Push(rooms)
		l.Push(lua.LBool(searching))
		return 2
	})
	luaRegister(l, "steamRoomCreate", func(*lua.LState) int {
		/*Create a Steam room with space for both players and all spectators.
		@function steamRoomCreate
		@tparam string type `public`, `friends` or `invite`.
		@tparam[opt=false] boolean quick Marks the room as opened by quick match.
		@treturn string error Empty when the request was sent. Use `getSteamRoom` to follow it.*/
		types := map[string]steam.RoomType{"public": steam.Public, "friends": steam.FriendsOnly, "invite": steam.Private}
		kind, ok := types[strArg(l, 1)]
		if !ok {
			l.RaiseError("\nInvalid room type: %s\n", strArg(l, 1))
		}
		quick := !nilArg(l, 2) && boolArg(l, 2)
		l.Push(errorString(steam.CreateRoom(kind, netPlayers+sys.cfg.Netplay.Spectators, roomGame(), quick)))
		return 1
	})
	luaRegister(l, "steamRoomInvite", func(*lua.LState) int {
		/*Open the Steam window to invite friends to the current room.
		@function steamRoomInvite
		@treturn boolean opened `false` when there is no room or the Steam overlay is off.*/
		l.Push(lua.LBool(steam.InviteToRoom()))
		return 1
	})
	luaRegister(l, "steamRoomJoin", func(*lua.LState) int {
		/*Join a Steam room.
		@function steamRoomJoin
		@tparam string id Room ID.
		@tparam[opt=false] boolean quick The player looks for any opponent.
		@treturn string error Empty when the request was sent. Use `getSteamRoom` to follow it.*/
		id, err := strconv.ParseUint(strArg(l, 1), 10, 64)
		if err == nil {
			err = steam.JoinRoom(id, roomGame(), !nilArg(l, 2) && boolArg(l, 2))
		}
		l.Push(errorString(err))
		return 1
	})
	luaRegister(l, "steamRoomLeave", func(*lua.LState) int {
		/*Leave the current Steam room.
		@function steamRoomLeave*/
		steam.LeaveRoom()
		return 0
	})
	luaRegister(l, "steamRoomReady", func(*lua.LState) int {
		/*Tell the room whether the local player is ready for the next match.
		@function steamRoomReady
		@tparam boolean ready*/
		steam.SetReady(boolArg(l, 1))
		return 0
	})
	luaRegister(l, "steamRoomResult", func(*lua.LState) int {
		/*Report the result of a match to the room. Only the two players report.
		@function steamRoomResult
		@tparam int match Match number.
		@tparam int winner `1` or `2`, or `0` when nobody won.*/
		steam.ReportResult(steam.Result{Match: int(numArg(l, 1)), Winner: Clamp(int(numArg(l, 2)), 0, netPlayers)})
		return 0
	})
	luaRegister(l, "steamRoomSearch", func(*lua.LState) int {
		/*Search public rooms of the same game and version. Use `getSteamRooms` for the results.
		@function steamRoomSearch
		@treturn string error Empty when the search was started.*/
		l.Push(errorString(steam.SearchRooms(roomGame())))
		return 1
	})
	luaRegister(l, "steamRoomWatch", func(*lua.LState) int {
		/*Choose whether the local player only watches the matches in the room or stands in line to play.
		@function steamRoomWatch
		@tparam boolean watching*/
		steam.SetWatching(boolArg(l, 1))
		return 0
	})
	luaRegister(l, "takeSteamInvite", func(*lua.LState) int {
		/*Get the lobby the player accepted an invite to, once.
		@function takeSteamInvite
		@treturn string id Lobby ID, or an empty string.*/
		l.Push(steamIDString(steam.TakeInvite()))
		return 1
	})
}

func roomGame() string {
	return Version + "-" + currentContentID()
}

func steamIDString(id uint64) lua.LString {
	if id == 0 {
		return ""
	}
	return lua.LString(strconv.FormatUint(id, 10))
}

func errorString(err error) lua.LString {
	if err == nil {
		return ""
	}
	return lua.LString(err.Error())
}
