#pragma once

#include "gekkonet.h"

#ifdef __cplusplus
extern "C" {
#endif

typedef struct GekkoBridge GekkoBridge;

typedef struct BridgePacket {
    unsigned char peer;
    const char* data;
    int length;
} BridgePacket;

typedef struct BridgeGameEvent {
    GekkoGameEventType type;
    int frame;
    bool rolling_back;
    bool running_ahead;
    const unsigned char* state;
    int state_len;
    const unsigned char* inputs;
    int input_len;
} BridgeGameEvent;

typedef struct BridgeSessionEvent {
    GekkoSessionEventType type;
    int handle;
    int frame;
    unsigned int local_checksum;
    unsigned int remote_checksum;
} BridgeSessionEvent;

GekkoBridge* bridge_create(GekkoSessionType type, GekkoConfig* config);
void bridge_destroy(GekkoBridge* bridge);

GekkoSession* bridge_session(GekkoBridge* bridge);
int bridge_add_actor(GekkoBridge* bridge, GekkoPlayerType type, unsigned char peer);

bool bridge_disconnect(GekkoBridge* bridge, int actor);

void bridge_receive(GekkoBridge* bridge, unsigned char peer, const void* data, int length);
void bridge_poll(GekkoBridge* bridge);
GekkoGameEvent** bridge_update(GekkoBridge* bridge, int* count);

int bridge_outgoing(GekkoBridge* bridge);
BridgePacket bridge_outgoing_packet(GekkoBridge* bridge, int index);
void bridge_clear_outgoing(GekkoBridge* bridge);

BridgeGameEvent bridge_game_event(GekkoGameEvent** events, int index);
void bridge_store_state(GekkoGameEvent** events, int index, const void* state, int length, unsigned int checksum);
BridgeSessionEvent bridge_session_event(GekkoSessionEvent** events, int index);

#ifdef __cplusplus
}
#endif
