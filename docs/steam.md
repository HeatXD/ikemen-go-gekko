# Steam

Steam support is optional. Without the Steam library next to the game, nothing changes.

## Setup

1. Download the [Steamworks SDK](https://partner.steamgames.com/downloads/list) (1.65 is tested).
2. Copy the library for your platform from `sdk/redistributable_bin` next to the game:
   `win64/steam_api64.dll`, `linux64/libsteam_api.so` or `osx/libsteam_api.dylib`.
3. While developing, put your app ID in a `steam_appid.txt` next to the game. Do not ship that file.
   A game started from Steam does not need it.

## Playing

Players connect through Steam, so nobody has to forward a port.

| | Command line | Lua |
| --- | --- | --- |
| Host | `-ip steam` | `enterNetPlay('steam')` |
| Join | `-ip steam:<Steam ID>` | `enterNetPlay('steam:<Steam ID>')` |
| Watch | `-watch steam:<Steam ID>` | `enterSpectate('steam:<Steam ID>')` |

`getSteamID()` returns the ID that others need to join, or an empty string when Steam is not available.
