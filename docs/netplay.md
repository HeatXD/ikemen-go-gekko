# Netplay

Online matches use rollback. The game does not wait for the other player. When their inputs arrive
late, it goes back a few frames and plays them again.

## Playing

- **Host**: Network > Host game
- **Join**: Network > Join game
- **Watch**: join a session that is full

For quick tests, the command line starts one match with fixed characters. Everyone passes the same
`-p1` and `-p2`. When hosting, `-ip` cannot be the last option:

```
Ikemen_GO -ip -p1 kfm -p2 kfm -loadmotif
Ikemen_GO -ip <address> -p1 kfm -p2 kfm -loadmotif
Ikemen_GO -watch <address> -p1 kfm -p2 kfm -loadmotif
```

The host forwards UDP port 7500 (`ListenPort`). With [Steam](steam.md) nobody has to.

Spectators can join at any time. They catch up from the start of the session. Add
`menu.itemname.menunetwork.serverwatch = WATCH GAME` to a screenpack to give watching its own menu item.

**All players need the same build and the same characters, stages and scripts.** The game
refuses a connection when important settings in `save/config.ini` differ, such as `System` and everything
under `[Common]`.

It also compares hashes of the characters, stages, `data` files, scripts and mods, and shows what differs.
Images, sounds and fonts are not compared.

## Settings

These are under `[Netplay]` in `save/config.ini`. The defaults are a good start.

| Setting | Default | Change it when |
| --- | --- | --- |
| `Rollback.FrameDelay` | 2 | Raise it if matches jump around, lower it for faster controls. |
| `Rollback.PredictionWindow` | 8 | Lower it if slow computers cannot keep up. The host decides. |
| `Rollback.Runahead` | 0 | Set 1 or 2 to hide input lag of characters. Costs performance. |
| `Spectators` | 4 | Number of people who can watch, up to 16. |
| `ShowStats` | 0 | Set 1 to show ping and rollbacks during a match. |

## Making content that works online

Characters, stages and ZSS or CNS code normally need no changes. Lua that runs during a match needs
some care:

- `loop()` and its hooks run again for frames that are played again, so the same frame can run more
  than once.
- Lua variables do not go back with the game. Keep values that affect the match in character maps
  (`mapSet` and `map`), which do.
- Never let the match depend on the clock, files, or anything else that differs between players.

```lua
hook.add("loop", "example", function()
  if player(1) and roundTime() == 0 then
    mapSet("rounds_seen", 1, "add")
  end
end)
```

## Finding desyncs

Test alone first. This plays every frame of an offline match several times and stops when the results
differ:

```ini
Rollback.DesyncTest       = 1
Rollback.DesyncTestFrames = 8
```

Let two computer players fight, so the test covers a lot of moves. Add `Rollback.StateLogsEnabled = 1`
to write the last game states to `save/logs`. Set them all back to 0 afterwards.

## Replays

Online matches from the menu are saved in `save/replays`. During playback:

| Key | Action |
| --- | --- |
| Space | Pause |
| Left, Right | Skip back or ahead |
| Up, Down | Change speed, also backwards |
| Comma, Period | One frame back or ahead |
