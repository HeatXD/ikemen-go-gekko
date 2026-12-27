#include "bridge.h"

#include <cstdlib>
#include <cstring>
#include <string>
#include <vector>

struct Packet {
    unsigned char peer;
    std::string data;
};

struct GekkoBridge {
    GekkoSession* session = nullptr;
    GekkoNetAdapter adapter = {};
    std::vector<Packet> incoming;
    std::vector<Packet> outgoing;
    std::vector<GekkoNetResult*> results;
};

static thread_local GekkoBridge* active = nullptr;

struct ActiveScope {
    ActiveScope(GekkoBridge* bridge) { active = bridge; }
    ~ActiveScope() { active = nullptr; }
};

static void* Duplicate(const void* data, size_t length)
{
    void* copy = std::malloc(length ? length : 1);
    std::memcpy(copy, data, length);
    return copy;
}

static void SendData(GekkoNetAddress* addr, const char* data, int length)
{
    if (active) {
        active->outgoing.push_back({ *(unsigned char*)addr->data, std::string(data, length) });
    }
}

static GekkoNetResult** ReceiveData(int* length)
{
    *length = 0;
    if (!active) {
        return nullptr;
    }

    active->results.clear();
    for (auto& packet : active->incoming) {
        auto result = (GekkoNetResult*)std::malloc(sizeof(GekkoNetResult));
        result->addr.data = Duplicate(&packet.peer, 1);
        result->addr.size = 1;
        result->data = Duplicate(packet.data.data(), packet.data.size());
        result->data_len = (unsigned int)packet.data.size();
        active->results.push_back(result);
    }
    active->incoming.clear();

    *length = (int)active->results.size();
    return active->results.data();
}

GekkoBridge* bridge_create(GekkoSessionType type, GekkoConfig* config)
{
    auto bridge = new GekkoBridge();
    if (!gekko_create(&bridge->session, type)) {
        delete bridge;
        return nullptr;
    }

    if (config) {
        gekko_start(bridge->session, config);
    }

    if (type == GekkoGameSession || type == GekkoSpectateSession) {
        bridge->adapter.send_data = SendData;
        bridge->adapter.receive_data = ReceiveData;
        bridge->adapter.free_data = std::free;
        gekko_net_adapter_set(bridge->session, &bridge->adapter);
    }
    return bridge;
}

void bridge_destroy(GekkoBridge* bridge)
{
    ActiveScope scope(bridge);
    gekko_destroy(&bridge->session);
    delete bridge;
}

GekkoSession* bridge_session(GekkoBridge* bridge)
{
    return bridge->session;
}

int bridge_add_actor(GekkoBridge* bridge, GekkoPlayerType type, unsigned char peer)
{
    GekkoNetAddress address = { &peer, 1 };
    return gekko_add_actor(bridge->session, type, type == GekkoLocalPlayer ? nullptr : &address);
}

bool bridge_disconnect(GekkoBridge* bridge, int actor)
{
    ActiveScope scope(bridge);
    return gekko_disconnect_actor(bridge->session, actor);
}

void bridge_receive(GekkoBridge* bridge, unsigned char peer, const void* data, int length)
{
    bridge->incoming.push_back({ peer, std::string((const char*)data, length) });
}

void bridge_poll(GekkoBridge* bridge)
{
    ActiveScope scope(bridge);
    gekko_network_poll(bridge->session);
}

GekkoGameEvent** bridge_update(GekkoBridge* bridge, int* count)
{
    ActiveScope scope(bridge);
    return gekko_update_session(bridge->session, count);
}

int bridge_outgoing(GekkoBridge* bridge)
{
    return (int)bridge->outgoing.size();
}

BridgePacket bridge_outgoing_packet(GekkoBridge* bridge, int index)
{
    auto& packet = bridge->outgoing[index];
    return { packet.peer, packet.data.data(), (int)packet.data.size() };
}

void bridge_clear_outgoing(GekkoBridge* bridge)
{
    bridge->outgoing.clear();
}

BridgeGameEvent bridge_game_event(GekkoGameEvent** events, int index)
{
    auto event = events[index];
    BridgeGameEvent result = {};
    result.type = event->type;
    switch (event->type) {
    case GekkoAdvanceEvent:
        result.frame = event->data.adv.frame;
        result.rolling_back = event->data.adv.rolling_back;
        result.running_ahead = event->data.adv.running_ahead;
        result.inputs = event->data.adv.inputs;
        result.input_len = (int)event->data.adv.input_len;
        break;
    case GekkoSaveEvent:
        result.frame = event->data.save.frame;
        break;
    case GekkoLoadEvent:
        result.frame = event->data.load.frame;
        result.state = event->data.load.state;
        result.state_len = (int)event->data.load.state_len;
        break;
    default:
        break;
    }
    return result;
}

void bridge_store_state(GekkoGameEvent** events, int index, const void* state, int length, unsigned int checksum)
{
    auto& save = events[index]->data.save;
    std::memcpy(save.state, state, length);
    *save.state_len = (unsigned int)length;
    if (save.checksum) {
        *save.checksum = checksum;
    }
}

BridgeSessionEvent bridge_session_event(GekkoSessionEvent** events, int index)
{
    auto event = events[index];
    BridgeSessionEvent result = {};
    result.type = event->type;
    switch (event->type) {
    case GekkoPlayerSyncing:
        result.handle = event->data.syncing.handle;
        break;
    case GekkoPlayerConnected:
        result.handle = event->data.connected.handle;
        break;
    case GekkoPlayerDisconnected:
        result.handle = event->data.disconnected.handle;
        break;
    case GekkoDesyncDetected:
        result.handle = event->data.desynced.remote_handle;
        result.frame = event->data.desynced.frame;
        result.local_checksum = event->data.desynced.local_checksum;
        result.remote_checksum = event->data.desynced.remote_checksum;
        break;
    case GekkoReplayDesync:
        result.frame = event->data.replay_desynced.frame;
        result.local_checksum = event->data.replay_desynced.checksum;
        result.remote_checksum = event->data.replay_desynced.recorded_checksum;
        break;
    default:
        break;
    }
    return result;
}
