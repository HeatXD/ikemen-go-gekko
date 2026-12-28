#pragma once
#include <stdbool.h>
#include <stdint.h>

typedef struct {
	uint32_t connection;
	uint32_t listener;
	int32_t state;
	int32_t reason;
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
