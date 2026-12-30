# Netplay in Lua

The menus already use all of this. You only need it for your own screens or modes. Every function is
described where it is registered in `src/script.go`.

## Netplay

| Function | Use |
| --- | --- |
| `enterNetPlay(host)` | Host with `''`, or join an address. Returns `false` when it cannot start. |
| `enterSpectate(host)` | Watch a host. |
| `connected()` | `true` once the other side is there. Call it every frame while waiting. |
| `synchronize()` | Call once after connecting, before entering a mode. |
| `getSessionWarning()` | The reason when something failed. |
| `exitNetPlay()` | Leave. |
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
| `enterReplay(path)` | Open a replay. Leave with `exitReplay()`. |
| `replayPause(true)` | Pause, or resume with `false`. |
| `replaySpeed(speed)` | `0.5` is half speed, negative plays backwards. |
| `replaySeek(frame)` | Jump to a frame. |
| `replayPosition()` | Returns the current frame, the last frame and the speed. |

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
| `getSteamRoom()` | The current room with its `members`, and an error text. |
| `steamRoomReady(true)` | Ready for the next match. |
| `steamRoomResult(match, winner)` | Both players report who won: `1`, `2`, or `0` for nobody. |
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

`external/script/rooms.lua` is the complete room screen.
