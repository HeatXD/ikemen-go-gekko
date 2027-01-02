# Netplay in Lua

The menus already use all of this. You only need it for your own screens or modes. Every function is
described where it is registered in `src/script.go` or `src/script_steam.go`.

## Netplay

| Function | Use |
| --- | --- |
| `enterNetPlay(host)` | Host with `''`, or join an address. Returns `false` when it cannot start. |
| `enterSpectate(host)` | Watch a host. |
| `connected()` | `true` once the other side is there. Call it every frame while waiting. |
| `getConnectionError()` | Why the host refused. Check it every frame while waiting, and stop when it is not empty. |
| `synchronize()` | Call once after connecting, before entering a mode. |
| `getSessionWarning()` | Why `enterNetPlay`, `enterSpectate` or `synchronize` failed. |
| `exitNetPlay()` | Leave as a player. |
| `exitReplay()` | Leave as a spectator. |
| `getNetStats()` | Ping and rollback numbers during a match, otherwise `nil`. |

`main.f_connect` and the `serverhost` item in `external/script/main.lua` are complete examples.

```lua
hook.add("loop", "ping", function()
  local stats = getNetStats()
  if stats ~= nil and stats.avgPing > 150 then
    -- draw a warning
  end
end)
```

## Replays

| Function | Use |
| --- | --- |
| `enterReplay(path)` | Open a replay. Returns `false` when it cannot. |
| `exitReplay()` | Close it. |
| `replayPause(true)` | Pause, or resume with `false`. |
| `replaySpeed(speed)` | `0.5` is half speed, negative plays backwards. |
| `replaySeek(frame)` | Jump to a frame. |
| `replayPosition()` | Returns the current frame, the last frame and the speed. |

A replay starts in the online menu, like the session did:

```lua
if enterReplay(path) and synchronize() then
  main.replayActive = true
  main.f_enterSyncedMenu()
  main.replayActive = false
end
exitReplay()
```

## Steam rooms

Requests return an error text, which is empty when all is well. The answer comes later, so read
`getSteamRoom()` or `getSteamRooms()` every frame.

| Function | Use |
| --- | --- |
| `getSteamID()` | Empty when Steam is not available. Check this first. |
| `steamRoomCreate(type)` | `'public'`, `'friends'` or `'invite'`. |
| `steamRoomSearch()` | Look for public rooms. |
| `getSteamRooms()` | The rooms found, and whether it is still searching. |
| `steamRoomJoin(id)`, `steamRoomLeave()` | Join or leave. |
| `getSteamRoom()` | The current room with its `matches` and `members`, and an error text. |
| `steamRoomReady(true)` | Ready for the next match. |
| `steamRoomMatches(count)` | The owner sets how many matches run at once, up to `3`. |
| `steamRoomWatch(true)` | Only watch, or stand in line again with `false`. |
| `steamRoomResult(number, winner)` | Both players report who won: `1`, `2`, or `0` for nobody. |
| `steamRoomInvite()` | Open the Steam invite window. |
| `hasSteamInvite()`, `takeSteamInvite()` | Check for an accepted invite, then get its room ID. |

```lua
if getSteamID() ~= '' then
  local err = steamRoomCreate('friends')
  if err ~= '' then
    print(err)
  end
end
```

Each entry in `matches` has a `number`, two `players` and `playing`. When `playing` is set, its players
connect to each other. The second argument of `enterNetPlay` marks it as a room match:

- The first player hosts with `enterNetPlay('steam', true)`.
- The second joins with `enterNetPlay('steam:' .. match.players[1], true)`.
- Others can watch with `enterSpectate('steam:' .. match.players[1], match.number)`.

Then wait for `connected()`, call `synchronize()` and `main.f_enterSyncedMenu()`.
`external/script/rooms.lua` is the complete room screen.
