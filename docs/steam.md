# Steam

Steam support is optional. Without the Steam library next to the game, nothing changes.

## Setup

1. Download the [Steamworks SDK](https://partner.steamgames.com/downloads/list) (1.65 is tested).
2. Copy the library for your platform from `sdk/redistributable_bin` next to the game:
   `win64/steam_api64.dll`, `linux64/libsteam_api.so` or `osx/libsteam_api.dylib`.
3. While developing, put your app ID in a `steam_appid.txt` next to the game. Do not ship that file.
   A game started from Steam does not need it.

## Lobbies

When Steam is available, the network menu gets a "Host on Steam" item. It opens a lobby that friends
can join from an invite or from the Steam friends list. The first friend plays, the next ones watch.
Accepting an invite works from the menus, during offline matches, and when the game is not running yet.

Screenpacks can place and name the item with `menu.itemname.<menu>.steamhost`, and change the texts with
`connecting.steamhost.text`, `connecting.steaminvite.text` and `connecting.steamjoin.text` in `[Title Info]`.

Scripts can use `steamLobbyCreate`, `steamLobbyJoin`, `steamLobbyInvite`, `steamLobbyLeave`,
`getSteamLobby` and `takeSteamInvite`.

## Direct connections

Players connect through Steam, so nobody has to forward a port.

| | Command line | Lua |
| --- | --- | --- |
| Host | `-ip steam` | `enterNetPlay('steam')` |
| Join | `-ip steam:<Steam ID>` | `enterNetPlay('steam:<Steam ID>')` |
| Watch | `-watch steam:<Steam ID>` | `enterSpectate('steam:<Steam ID>')` |

`getSteamID()` returns the ID that others need to join, or an empty string when Steam is not available.
