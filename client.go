package fakeplayers

import (
	"math"
	"sync"
	"sync/atomic"
	"time"

	"corelight/server"

	"corelight/protocol"
)

type client struct {
	*server.SimulatedClient
	view int64

	mu     sync.Mutex
	id     int64
	moved  bool
	push   *server.Vec3
	window *[2]int64
	reason string
	began  bool
	away   atomic.Bool
	failed atomic.Uint64
}

func newClient(name string, skin *server.Skin, version int64, ping time.Duration, view int) *client {
	c := &client{view: int64(view)}
	c.SimulatedClient = &server.SimulatedClient{Name: name, Skin: skin, Protocol: version, Ping: ping, Receive: c.receive}
	return c
}

func (c *client) send(packets ...protocol.Packet) {
	if c.Send(packets...) != nil {
		c.failed.Add(1)
	}
}

func (c *client) receive(pk protocol.Packet) {
	switch pk := pk.(type) {
	case *protocol.ResourcePacksInfoPacket:
		c.send(protocol.ResourcePackClientResponsePacket_Create(protocol.ResourcePackClientResponseStatus_HAVE_ALL_PACKS, nil))
	case *protocol.ResourcePackStackPacket:
		c.send(protocol.ResourcePackClientResponsePacket_Create(protocol.ResourcePackClientResponseStatus_COMPLETED, nil))
	case *protocol.StartGamePacket:
		c.mu.Lock()
		c.id = pk.ActorRuntimeId
		c.mu.Unlock()
		c.send(protocol.RequestChunkRadiusPacket_Create(c.view, c.view))
	case *protocol.PlayStatusPacket:
		c.mu.Lock()
		first, id := pk.Status == protocol.PlayStatusPacket_PLAYER_SPAWN && !c.began, c.id
		c.began = c.began || first
		c.mu.Unlock()
		if first {
			c.send(protocol.SetLocalPlayerAsInitializedPacket_Create(id))
		}
	case *protocol.ChangeDimensionPacket:
		c.away.Store(true)
	case *protocol.PlayerActionPacket:
		if pk.Action == protocol.PlayerAction_DIMENSION_CHANGE_ACK {
			c.action(protocol.PlayerAction_DIMENSION_CHANGE_ACK)
		}
	case *protocol.MovePlayerPacket:
		c.mu.Lock()
		defer c.mu.Unlock()
		if pk.ActorRuntimeId == c.id {
			c.moved, c.push = true, nil
			if pk.Mode == protocol.MovePlayerPacket_MODE_TELEPORT {
				c.away.Store(false)
			}
		}
	case *protocol.SetActorMotionPacket:
		c.mu.Lock()
		defer c.mu.Unlock()
		if v := pk.Motion; pk.ActorRuntimeId == c.id && !math.IsNaN(v.X+v.Y+v.Z) {
			c.push = &v
		}
	case *protocol.NetworkStackLatencyPacket:
		if pk.NeedResponse {
			c.send(protocol.NetworkStackLatencyPacket_Response(pk.Timestamp))
		}
	case *protocol.ContainerOpenPacket:
		c.mu.Lock()
		c.window = &[2]int64{pk.WindowId, pk.WindowType}
		c.mu.Unlock()
	case *protocol.DisconnectPacket:
		c.mu.Lock()
		if c.reason = "disconnected"; pk.Message != nil && *pk.Message != "" {
			c.reason = *pk.Message
		}
		c.mu.Unlock()
		c.Leave()
	}
}

func (c *client) action(kind int64) {
	c.mu.Lock()
	id := c.id
	c.mu.Unlock()
	c.send(protocol.PlayerActionPacket_Create(id, kind, protocol.NewBlockPosition(0, 0, 0), protocol.NewBlockPosition(0, 0, 0), 0))
}

func (c *client) news() (moved bool, push *server.Vec3) {
	c.mu.Lock()
	defer c.mu.Unlock()
	moved, push = c.moved, c.push
	c.moved, c.push = false, nil
	return moved, push
}

func (c *client) takeWindow() *[2]int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	w := c.window
	c.window = nil
	return w
}

func (c *client) why() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.reason
}
