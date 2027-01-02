#pragma once
#include <stdbool.h>
#include <stdint.h>

enum {
	EVENT_CONNECTION,
	EVENT_LOBBY_ENTERED,
	EVENT_LOBBY_FAILED,
	EVENT_LOBBY_CLOSED,
	EVENT_LOBBY_LIST,
	EVENT_INVITE,
};

typedef struct {
	int32_t kind;
	uint32_t connection;
	uint32_t listener;
	uint64_t remote;
	int32_t state;
	int32_t reason;
	uint64_t call;
	uint64_t lobby;
} steam_event;

typedef struct {
	const void *data;
	int32_t size;
	bool reliable;
	void *handle;
} steam_message;

bool steam_start(const char *path, char *error);
void steam_stop(void);
uint64_t steam_id(void);
void steam_update(void);
bool steam_next_event(steam_event *event);

uint32_t steam_listen(int port);
uint32_t steam_connect(uint64_t id, int port);
bool steam_accept(uint32_t connection);
void steam_close(uint32_t connection, int reason);
void steam_close_listener(uint32_t listener);
bool steam_send(uint32_t connection, const void *data, uint32_t size, bool reliable);
bool steam_receive(uint32_t connection, steam_message *message);
void steam_release(steam_message *message);
int steam_ping(uint32_t connection);

uint64_t steam_create_lobby(int type, int size);
uint64_t steam_join_lobby(uint64_t lobby);
void steam_leave_lobby(uint64_t lobby);
void steam_set_lobby_data(uint64_t lobby, const char *key, const char *value);
const char *steam_lobby_data(uint64_t lobby, const char *key);
int steam_lobby_size(uint64_t lobby);
int steam_lobby_limit(uint64_t lobby);
void steam_set_lobby_limit(uint64_t lobby, int limit);
uint64_t steam_lobby_member(uint64_t lobby, int index);
uint64_t steam_lobby_owner(uint64_t lobby);
void steam_set_member_data(uint64_t lobby, const char *key, const char *value);
const char *steam_member_data(uint64_t lobby, uint64_t member, const char *key);
void steam_filter_lobbies(const char *key, const char *value);
uint64_t steam_find_lobbies(int limit);
uint64_t steam_found_lobby(int index);
bool steam_ping_location(char *text, int size);
int steam_estimate_ping(const char *location);
const char *steam_name(uint64_t id);
bool steam_invite(uint64_t lobby);
