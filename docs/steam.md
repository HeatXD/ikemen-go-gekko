# Steam

Steam support is optional. Without the Steam library next to the game, nothing changes.

Releases come in two versions: `steam`, and `nosteam` without any Steam code. To build the second one
yourself, run the build script with `BUILD_STEAM=no`.

## Setup

1. Download the [Steamworks SDK](https://partner.steamgames.com/downloads/list) (1.65 is tested).
2. Copy the library for your platform from `sdk/redistributable_bin` next to the game:
   `win64/steam_api64.dll`, `linux64/libsteam_api.so` or `osx/libsteam_api.dylib`. On a Mac, "next to
   the game" is the folder that holds the app, or `Contents/Frameworks` inside it.
3. While developing, put your app ID (480 if you dont have an ID yet) in a `steam_appid.txt` next to the game. Do not ship that file.
   A game started from Steam does not need it.

## Rooms

When Steam is available, the network menu gets three more items:

- **Quick match** joins the nearest player who is waiting for an opponent, or waits for one.
- **Find room** lists the public rooms of the same game and version, with their size and estimated ping.
- **Host on Steam** opens a room for everyone, for friends only, or for invited players only.

The first two players in a room play when both are ready. The others watch, and can join during a match.
The winner stays and the next in line replaces the loser. Quitting a match counts as losing it. When
others are waiting, a player who is not ready within 30 seconds moves to the back of the line. With
nobody in line and another match in the room, they spectate instead.

The owner of the room can set **Matches at once** to 1, 2 or 3. The next two in line then get a match of
their own, and everyone else chooses which match to watch. Whoever is watching when their turn comes goes
back to the room.

**Spectate only** takes a player out of the line, so they watch every match until they pick **Join the line**.

Friends can join from an invite or from the Steam friends list. Accepting an invite works from the
menus, during offline matches, and when the game is not running yet. A room has two places
for each match at once, plus `Spectators` in the `save/config.ini` of the player who opened it.

Games are told apart by their engine version and a hash of their game files. Rooms of other games or older
copies are not listed, and an invite to one shows an error.

Screenpacks can place and name the items with `menu.itemname.<menu>.steamquick`, `steamfind` and
`steamhost`. The texts of the room screens are in `[Title Info]`, and `connecting.font` sets their font:

```ini
connecting.roomtitle.text = Lobby
connecting.roomgetready.text = Fight!
```

All of them are in `src/resources/defaultMotif.ini`, starting with `connecting.room`. For your own room
screen, see [scripting.md](scripting.md#steam-rooms).

## Direct connections

Players connect through Steam, so nobody has to forward a port.

The command line also needs `-p1` and `-p2`, see [netplay.md](netplay.md#playing).

| | Command line | Lua |
| --- | --- | --- |
| Host | `-ip steam` | `enterNetPlay('steam')` |
| Join | `-ip steam:<Steam ID>` | `enterNetPlay('steam:<Steam ID>')` |
| Watch | `-watch steam:<Steam ID>` | `enterSpectate('steam:<Steam ID>')` |

`getSteamID()` returns the ID that others need to join, or an empty string when Steam is not available.

## Before you release

- Ship the Steam library, but not `steam_appid.txt`.
- Tell players to update. Old and new copies of your game cannot play each other when the game files differ.
- Test with two Steam accounts on two computers: host, invite, quick match and watch.
