//go:build !nosteam

package steam

/*
#include <stdlib.h>
#include "steam.h"
*/
import "C"

import "unsafe"

func lobbyMembers(id C.uint64_t) (members []C.uint64_t) {
	for i := 0; i < int(C.steam_lobby_size(id)); i++ {
		members = append(members, C.steam_lobby_member(id, C.int(i)))
	}
	return members
}

func lobbyData(id C.uint64_t, key string) string {
	name := C.CString(key)
	defer C.free(unsafe.Pointer(name))
	return C.GoString(C.steam_lobby_data(id, name))
}

func setLobbyData(id C.uint64_t, key, value string) {
	name, text := C.CString(key), C.CString(value)
	defer C.free(unsafe.Pointer(name))
	defer C.free(unsafe.Pointer(text))
	C.steam_set_lobby_data(id, name, text)
}

func memberData(id, member C.uint64_t, key string) string {
	name := C.CString(key)
	defer C.free(unsafe.Pointer(name))
	return C.GoString(C.steam_member_data(id, member, name))
}

func setMemberData(id C.uint64_t, key, value string) {
	name, text := C.CString(key), C.CString(value)
	defer C.free(unsafe.Pointer(name))
	defer C.free(unsafe.Pointer(text))
	C.steam_set_member_data(id, name, text)
}
