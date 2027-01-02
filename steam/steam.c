//go:build !nosteam

#include "steam.h"
#include <stdio.h>
#include <string.h>

#ifdef _WIN32
#include <windows.h>
#else
#include <dlfcn.h>
#endif

#define CALLBACK_CONNECTION_CHANGED 1221
#define CALLBACK_LOBBY_JOIN_REQUESTED 333
#define CALLBACK_LOBBY_ENTERED 504
#define CALLBACK_LOBBY_LIST 510
#define CALLBACK_LOBBY_KICKED 512
#define CALLBACK_LOBBY_CREATED 513
#define CALLBACK_CALL_COMPLETED 703
#define COMPARE_EQUAL 0
#define DISTANCE_WORLDWIDE 3
#define ENTER_SUCCESS 1
#define IDENTITY_STEAM_ID 16
#define CONFIG_INT32 1
#define CONFIG_SEND_BUFFER_SIZE 9
#define SEND_BUFFER_SIZE (4 * 1024 * 1024)
#define SEND_NO_NAGLE 1
#define SEND_RELIABLE 8
#define RESULT_OK 1

#pragma pack(push, 1)
typedef struct {
	int32_t type;
	int32_t size;
	union {
		uint64_t steam_id;
		uint8_t raw[128];
	};
} identity;

typedef struct {
	uint8_t ip[16];
	uint16_t port;
} ip_address;
#pragma pack(pop)

typedef struct {
	int32_t option;
	int32_t type;
	union {
		int32_t int32;
		int64_t int64;
		void *pointer;
	};
} config_value;

#if defined(__linux__) || defined(__APPLE__) || defined(__FreeBSD__)
#pragma pack(push, 4)
#else
#pragma pack(push, 8)
#endif
typedef struct {
	int32_t user;
	int32_t id;
	uint8_t *data;
	int32_t size;
} callback_message;

typedef struct {
	identity remote;
	int64_t user_data;
	uint32_t listener;
	ip_address address;
	uint16_t pad;
	uint32_t remote_pop;
	uint32_t relay_pop;
	int32_t state;
	int32_t reason;
	char debug[128];
	char description[128];
	int32_t flags;
	uint32_t reserved[63];
} connection_info;

typedef struct {
	uint8_t data[512];
} ping_location;

typedef struct {
	uint32_t connection;
	connection_info info;
	int32_t old_state;
} connection_changed;

typedef struct {
	uint64_t call;
	int32_t id;
	uint32_t size;
} call_completed;

typedef struct {
	int32_t result;
	uint64_t lobby;
} lobby_created;

typedef struct {
	uint64_t lobby;
	uint32_t permissions;
	bool locked;
	uint32_t response;
} lobby_entered;

typedef struct {
	uint32_t count;
} lobby_list;

typedef struct {
	int32_t state;
	int32_t ping;
	float quality_local;
	float quality_remote;
	float out_packets;
	float out_bytes;
	float in_packets;
	float in_bytes;
	int32_t send_rate;
	int32_t pending_unreliable;
	int32_t pending_reliable;
	int32_t unacked_reliable;
	int64_t queue_time;
	uint32_t reserved[16];
} connection_status;

typedef struct {
	void *data;
	int32_t size;
	uint32_t connection;
	identity peer;
	int64_t connection_user_data;
	int64_t received;
	int64_t number;
	void *free_data;
	void *release;
	int32_t channel;
	int32_t flags;
} network_message;
#pragma pack(pop)

#define FUNCTIONS(X) \
	X(int, SteamAPI_InitFlat, (char *)) \
	X(void, SteamAPI_Shutdown, (void)) \
	X(int32_t, SteamAPI_GetHSteamPipe, (void)) \
	X(void, SteamAPI_ManualDispatch_Init, (void)) \
	X(void, SteamAPI_ManualDispatch_RunFrame, (int32_t)) \
	X(bool, SteamAPI_ManualDispatch_GetNextCallback, (int32_t, callback_message *)) \
	X(void, SteamAPI_ManualDispatch_FreeLastCallback, (int32_t)) \
	X(bool, SteamAPI_ManualDispatch_GetAPICallResult, (int32_t, uint64_t, void *, int, int, bool *)) \
	X(void *, SteamAPI_SteamUser_v023, (void)) \
	X(uint64_t, SteamAPI_ISteamUser_GetSteamID, (void *)) \
	X(void *, SteamAPI_SteamNetworkingUtils_SteamAPI_v004, (void)) \
	X(void, SteamAPI_ISteamNetworkingUtils_InitRelayNetworkAccess, (void *)) \
	X(float, SteamAPI_ISteamNetworkingUtils_GetLocalPingLocation, (void *, ping_location *)) \
	X(int, SteamAPI_ISteamNetworkingUtils_EstimatePingTimeFromLocalHost, (void *, const ping_location *)) \
	X(void, SteamAPI_ISteamNetworkingUtils_ConvertPingLocationToString, (void *, const ping_location *, char *, int)) \
	X(bool, SteamAPI_ISteamNetworkingUtils_ParsePingLocationString, (void *, const char *, ping_location *)) \
	X(void *, SteamAPI_SteamNetworkingSockets_SteamAPI_v013, (void)) \
	X(uint32_t, SteamAPI_ISteamNetworkingSockets_CreateListenSocketP2P, (void *, int, int, const config_value *)) \
	X(uint32_t, SteamAPI_ISteamNetworkingSockets_ConnectP2P, (void *, const identity *, int, int, const config_value *)) \
	X(int, SteamAPI_ISteamNetworkingSockets_AcceptConnection, (void *, uint32_t)) \
	X(bool, SteamAPI_ISteamNetworkingSockets_CloseConnection, (void *, uint32_t, int, const char *, bool)) \
	X(bool, SteamAPI_ISteamNetworkingSockets_CloseListenSocket, (void *, uint32_t)) \
	X(int, SteamAPI_ISteamNetworkingSockets_SendMessageToConnection, (void *, uint32_t, const void *, uint32_t, int, int64_t *)) \
	X(int, SteamAPI_ISteamNetworkingSockets_ReceiveMessagesOnConnection, (void *, uint32_t, network_message **, int)) \
	X(int, SteamAPI_ISteamNetworkingSockets_GetConnectionRealTimeStatus, (void *, uint32_t, connection_status *, int, void *)) \
	X(void, SteamAPI_SteamNetworkingMessage_t_Release, (network_message *)) \
	X(void *, SteamAPI_SteamMatchmaking_v009, (void)) \
	X(uint64_t, SteamAPI_ISteamMatchmaking_CreateLobby, (void *, int, int)) \
	X(uint64_t, SteamAPI_ISteamMatchmaking_JoinLobby, (void *, uint64_t)) \
	X(void, SteamAPI_ISteamMatchmaking_LeaveLobby, (void *, uint64_t)) \
	X(bool, SteamAPI_ISteamMatchmaking_SetLobbyData, (void *, uint64_t, const char *, const char *)) \
	X(const char *, SteamAPI_ISteamMatchmaking_GetLobbyData, (void *, uint64_t, const char *)) \
	X(int, SteamAPI_ISteamMatchmaking_GetNumLobbyMembers, (void *, uint64_t)) \
	X(uint64_t, SteamAPI_ISteamMatchmaking_GetLobbyMemberByIndex, (void *, uint64_t, int)) \
	X(int, SteamAPI_ISteamMatchmaking_GetLobbyMemberLimit, (void *, uint64_t)) \
	X(bool, SteamAPI_ISteamMatchmaking_SetLobbyMemberLimit, (void *, uint64_t, int)) \
	X(uint64_t, SteamAPI_ISteamMatchmaking_GetLobbyOwner, (void *, uint64_t)) \
	X(void, SteamAPI_ISteamMatchmaking_SetLobbyMemberData, (void *, uint64_t, const char *, const char *)) \
	X(const char *, SteamAPI_ISteamMatchmaking_GetLobbyMemberData, (void *, uint64_t, uint64_t, const char *)) \
	X(void, SteamAPI_ISteamMatchmaking_AddRequestLobbyListStringFilter, (void *, const char *, const char *, int)) \
	X(void, SteamAPI_ISteamMatchmaking_AddRequestLobbyListDistanceFilter, (void *, int)) \
	X(void, SteamAPI_ISteamMatchmaking_AddRequestLobbyListResultCountFilter, (void *, int)) \
	X(uint64_t, SteamAPI_ISteamMatchmaking_RequestLobbyList, (void *)) \
	X(uint64_t, SteamAPI_ISteamMatchmaking_GetLobbyByIndex, (void *, int)) \
	X(void *, SteamAPI_SteamFriends_v018, (void)) \
	X(const char *, SteamAPI_ISteamFriends_GetFriendPersonaName, (void *, uint64_t)) \
	X(void, SteamAPI_ISteamFriends_ActivateGameOverlayInviteDialog, (void *, uint64_t)) \
	X(void *, SteamAPI_SteamUtils_v011, (void)) \
	X(bool, SteamAPI_ISteamUtils_IsOverlayEnabled, (void *))

#define DECLARE(result, name, arguments) static result(*name) arguments;
FUNCTIONS(DECLARE)

static void *sockets;
static int32_t pipe_handle;

static void *open_library(const char *path) {
#ifdef _WIN32
	wchar_t wide[32768];
	if (!MultiByteToWideChar(CP_UTF8, 0, path, -1, wide, 32768)) {
		return NULL;
	}
	return (void *)LoadLibraryW(wide);
#else
	return dlopen(path, RTLD_NOW | RTLD_LOCAL);
#endif
}

static void *find_symbol(void *library, const char *name) {
#ifdef _WIN32
	return (void *)GetProcAddress((HMODULE)library, name);
#else
	return dlsym(library, name);
#endif
}

bool steam_start(const char *path, char *error) {
	void *library = open_library(path);
	if (!library) {
		snprintf(error, 1024, "cannot load %s", path);
		return false;
	}
#define LOAD(result, name, arguments) \
	*(void **)&name = find_symbol(library, #name); \
	if (!name) { \
		snprintf(error, 1024, "this Steamworks SDK version has no %s", #name); \
		return false; \
	}
	FUNCTIONS(LOAD)
	if (SteamAPI_InitFlat(error) != 0) {
		return false;
	}
	SteamAPI_ManualDispatch_Init();
	pipe_handle = SteamAPI_GetHSteamPipe();
	sockets = SteamAPI_SteamNetworkingSockets_SteamAPI_v013();
	if (!sockets) {
		snprintf(error, 1024, "Steam networking is not available");
		SteamAPI_Shutdown();
		return false;
	}
	SteamAPI_ISteamNetworkingUtils_InitRelayNetworkAccess(SteamAPI_SteamNetworkingUtils_SteamAPI_v004());
	return true;
}

void steam_stop(void) {
	SteamAPI_Shutdown();
}

uint64_t steam_id(void) {
	return SteamAPI_ISteamUser_GetSteamID(SteamAPI_SteamUser_v023());
}

void steam_update(void) {
	SteamAPI_ManualDispatch_RunFrame(pipe_handle);
}

static bool read_connection(const callback_message *message, steam_event *event) {
	connection_changed changed;
	if (message->size < (int32_t)sizeof(changed)) {
		return false;
	}
	memcpy(&changed, message->data, sizeof(changed));
	event->kind = EVENT_CONNECTION;
	event->connection = changed.connection;
	event->listener = changed.info.listener;
	event->remote = changed.info.remote.type == IDENTITY_STEAM_ID ? changed.info.remote.steam_id : 0;
	event->state = changed.info.state;
	event->reason = changed.info.reason;
	return true;
}

static bool read_call(const callback_message *message, steam_event *event) {
	call_completed completed;
	if (message->size < (int32_t)sizeof(completed)) {
		return false;
	}
	memcpy(&completed, message->data, sizeof(completed));
	bool failed = false;
	bool success = false;
	event->call = completed.call;
	event->reason = 0;
	if (completed.id == CALLBACK_LOBBY_CREATED) {
		lobby_created created = {0};
		if (SteamAPI_ManualDispatch_GetAPICallResult(pipe_handle, completed.call, &created, sizeof(created), completed.id, &failed) && !failed) {
			success = created.result == RESULT_OK;
			event->lobby = created.lobby;
		}
	} else if (completed.id == CALLBACK_LOBBY_ENTERED) {
		lobby_entered entered = {0};
		if (SteamAPI_ManualDispatch_GetAPICallResult(pipe_handle, completed.call, &entered, sizeof(entered), completed.id, &failed) && !failed) {
			success = entered.response == ENTER_SUCCESS;
			event->lobby = entered.lobby;
			event->reason = (int32_t)entered.response;
		}
	} else if (completed.id == CALLBACK_LOBBY_LIST) {
		lobby_list list = {0};
		SteamAPI_ManualDispatch_GetAPICallResult(pipe_handle, completed.call, &list, sizeof(list), completed.id, &failed);
		event->kind = EVENT_LOBBY_LIST;
		event->state = failed ? 0 : (int32_t)list.count;
		return true;
	} else {
		return false;
	}
	event->kind = success ? EVENT_LOBBY_ENTERED : EVENT_LOBBY_FAILED;
	return true;
}

static bool read_lobby(const callback_message *message, int32_t kind, steam_event *event) {
	if (message->size < (int32_t)sizeof(event->lobby)) {
		return false;
	}
	memcpy(&event->lobby, message->data, sizeof(event->lobby));
	event->kind = kind;
	return true;
}

static bool read_event(const callback_message *message, steam_event *event) {
	switch (message->id) {
	case CALLBACK_CONNECTION_CHANGED:
		return read_connection(message, event);
	case CALLBACK_CALL_COMPLETED:
		return read_call(message, event);
	case CALLBACK_LOBBY_KICKED:
		return read_lobby(message, EVENT_LOBBY_CLOSED, event);
	case CALLBACK_LOBBY_JOIN_REQUESTED:
		return read_lobby(message, EVENT_INVITE, event);
	}
	return false;
}

bool steam_next_event(steam_event *event) {
	callback_message message;
	while (SteamAPI_ManualDispatch_GetNextCallback(pipe_handle, &message)) {
		bool found = read_event(&message, event);
		SteamAPI_ManualDispatch_FreeLastCallback(pipe_handle);
		if (found) {
			return true;
		}
	}
	return false;
}

static config_value send_buffer(void) {
	config_value value = {CONFIG_SEND_BUFFER_SIZE, CONFIG_INT32};
	value.int32 = SEND_BUFFER_SIZE;
	return value;
}

uint32_t steam_listen(int port) {
	config_value option = send_buffer();
	return SteamAPI_ISteamNetworkingSockets_CreateListenSocketP2P(sockets, port, 1, &option);
}

uint32_t steam_connect(uint64_t id, int port) {
	config_value option = send_buffer();
	identity remote = {IDENTITY_STEAM_ID, sizeof(uint64_t)};
	remote.steam_id = id;
	return SteamAPI_ISteamNetworkingSockets_ConnectP2P(sockets, &remote, port, 1, &option);
}

bool steam_accept(uint32_t connection) {
	return SteamAPI_ISteamNetworkingSockets_AcceptConnection(sockets, connection) == RESULT_OK;
}

void steam_close(uint32_t connection, int reason) {
	SteamAPI_ISteamNetworkingSockets_CloseConnection(sockets, connection, reason, NULL, true);
}

void steam_close_listener(uint32_t listener) {
	SteamAPI_ISteamNetworkingSockets_CloseListenSocket(sockets, listener);
}

bool steam_send(uint32_t connection, const void *data, uint32_t size, bool reliable) {
	int flags = SEND_NO_NAGLE | (reliable ? SEND_RELIABLE : 0);
	return SteamAPI_ISteamNetworkingSockets_SendMessageToConnection(sockets, connection, data, size, flags, NULL) == RESULT_OK;
}

bool steam_receive(uint32_t connection, steam_message *message) {
	network_message *received;
	if (SteamAPI_ISteamNetworkingSockets_ReceiveMessagesOnConnection(sockets, connection, &received, 1) != 1) {
		return false;
	}
	message->data = received->data;
	message->size = received->size;
	message->reliable = (received->flags & SEND_RELIABLE) != 0;
	message->handle = received;
	return true;
}

void steam_release(steam_message *message) {
	SteamAPI_SteamNetworkingMessage_t_Release(message->handle);
}

int steam_ping(uint32_t connection) {
	connection_status status;
	if (SteamAPI_ISteamNetworkingSockets_GetConnectionRealTimeStatus(sockets, connection, &status, 0, NULL) != RESULT_OK || status.ping < 0) {
		return 0;
	}
	return status.ping;
}

uint64_t steam_create_lobby(int type, int size) {
	return SteamAPI_ISteamMatchmaking_CreateLobby(SteamAPI_SteamMatchmaking_v009(), type, size);
}

uint64_t steam_join_lobby(uint64_t lobby) {
	return SteamAPI_ISteamMatchmaking_JoinLobby(SteamAPI_SteamMatchmaking_v009(), lobby);
}

void steam_leave_lobby(uint64_t lobby) {
	SteamAPI_ISteamMatchmaking_LeaveLobby(SteamAPI_SteamMatchmaking_v009(), lobby);
}

void steam_set_lobby_data(uint64_t lobby, const char *key, const char *value) {
	SteamAPI_ISteamMatchmaking_SetLobbyData(SteamAPI_SteamMatchmaking_v009(), lobby, key, value);
}

const char *steam_lobby_data(uint64_t lobby, const char *key) {
	return SteamAPI_ISteamMatchmaking_GetLobbyData(SteamAPI_SteamMatchmaking_v009(), lobby, key);
}

int steam_lobby_size(uint64_t lobby) {
	return SteamAPI_ISteamMatchmaking_GetNumLobbyMembers(SteamAPI_SteamMatchmaking_v009(), lobby);
}

uint64_t steam_lobby_member(uint64_t lobby, int index) {
	return SteamAPI_ISteamMatchmaking_GetLobbyMemberByIndex(SteamAPI_SteamMatchmaking_v009(), lobby, index);
}

int steam_lobby_limit(uint64_t lobby) {
	return SteamAPI_ISteamMatchmaking_GetLobbyMemberLimit(SteamAPI_SteamMatchmaking_v009(), lobby);
}

void steam_set_lobby_limit(uint64_t lobby, int limit) {
	SteamAPI_ISteamMatchmaking_SetLobbyMemberLimit(SteamAPI_SteamMatchmaking_v009(), lobby, limit);
}

uint64_t steam_lobby_owner(uint64_t lobby) {
	return SteamAPI_ISteamMatchmaking_GetLobbyOwner(SteamAPI_SteamMatchmaking_v009(), lobby);
}

void steam_set_member_data(uint64_t lobby, const char *key, const char *value) {
	SteamAPI_ISteamMatchmaking_SetLobbyMemberData(SteamAPI_SteamMatchmaking_v009(), lobby, key, value);
}

const char *steam_member_data(uint64_t lobby, uint64_t member, const char *key) {
	const char *value = SteamAPI_ISteamMatchmaking_GetLobbyMemberData(SteamAPI_SteamMatchmaking_v009(), lobby, member, key);
	return value ? value : "";
}

void steam_filter_lobbies(const char *key, const char *value) {
	SteamAPI_ISteamMatchmaking_AddRequestLobbyListStringFilter(SteamAPI_SteamMatchmaking_v009(), key, value, COMPARE_EQUAL);
}

uint64_t steam_find_lobbies(int limit) {
	SteamAPI_ISteamMatchmaking_AddRequestLobbyListDistanceFilter(SteamAPI_SteamMatchmaking_v009(), DISTANCE_WORLDWIDE);
	SteamAPI_ISteamMatchmaking_AddRequestLobbyListResultCountFilter(SteamAPI_SteamMatchmaking_v009(), limit);
	return SteamAPI_ISteamMatchmaking_RequestLobbyList(SteamAPI_SteamMatchmaking_v009());
}

uint64_t steam_found_lobby(int index) {
	return SteamAPI_ISteamMatchmaking_GetLobbyByIndex(SteamAPI_SteamMatchmaking_v009(), index);
}

bool steam_ping_location(char *text, int size) {
	ping_location location;
	if (SteamAPI_ISteamNetworkingUtils_GetLocalPingLocation(SteamAPI_SteamNetworkingUtils_SteamAPI_v004(), &location) < 0) {
		return false;
	}
	SteamAPI_ISteamNetworkingUtils_ConvertPingLocationToString(SteamAPI_SteamNetworkingUtils_SteamAPI_v004(), &location, text, size);
	return true;
}

int steam_estimate_ping(const char *text) {
	ping_location location;
	if (!SteamAPI_ISteamNetworkingUtils_ParsePingLocationString(SteamAPI_SteamNetworkingUtils_SteamAPI_v004(), text, &location)) {
		return -1;
	}
	return SteamAPI_ISteamNetworkingUtils_EstimatePingTimeFromLocalHost(SteamAPI_SteamNetworkingUtils_SteamAPI_v004(), &location);
}

const char *steam_name(uint64_t id) {
	return SteamAPI_ISteamFriends_GetFriendPersonaName(SteamAPI_SteamFriends_v018(), id);
}

bool steam_invite(uint64_t lobby) {
	if (!SteamAPI_ISteamUtils_IsOverlayEnabled(SteamAPI_SteamUtils_v011())) {
		return false;
	}
	SteamAPI_ISteamFriends_ActivateGameOverlayInviteDialog(SteamAPI_SteamFriends_v018(), lobby);
	return true;
}
