package fakeplayers

import (
	"math"
	"math/rand/v2"
	"time"

	"corelight/block"
	"corelight/item"
	"corelight/protocol"
	"corelight/server"
	"corelight/world"
)

const (
	swordSlot = iota
	pickaxeSlot
	shovelSlot
	axeSlot
	blockSlot
	foodSlot
)

type bot struct {
	*client
	m    *manager
	name string
	role string
	p    *server.Player
	body
	land

	home    server.Vec3
	settled bool
	do      func() (steer, bool)
	doing   string
	until   int64
	heading float64
	rival   *server.Player
	slot    int
	packets []protocol.Packet
	blocks  []*protocol.PlayerBlockAction
	dead    int64
	last    time.Time
	lost    int
}

func (b *bot) tick() {
	p := b.p
	if !p.Online() || b.away.Load() {
		return
	}
	if now := time.Now(); now.Sub(b.last) < 15*time.Millisecond {
		return
	} else {
		b.last = now
	}
	at := p.Location()
	if at.World != b.w {
		b.w, b.home = at.World, at.Pos
		b.stop()
		b.put(at)
	}
	if !p.Alive() {
		b.die()
		return
	}
	b.dead = 0
	moved, push := b.news()
	if moved {
		b.put(at)
		b.stop()
		if b.role != "explorer" && flat(at.Pos, b.home) > b.m.conf.Radius {
			b.home = at.Pos
		}
	}
	if push != nil {
		b.vel = *push
	}
	if !b.w.Loaded(blockOf(b.pos)) {
		return
	}
	if server.Distance(at.Pos, b.pos) > 4 {
		if b.lost++; b.lost > 40 {
			b.put(at)
			b.stop()
		}
	} else {
		b.lost = 0
	}
	if !b.settled {
		b.settle()
	}
	if p.Hunger() < 10 && b.m.conf.Feed {
		p.SetHunger(20)
	}

	var s steer
	if b.do == nil {
		b.choose()
	}
	if b.do != nil {
		var done bool
		if s, done = b.do(); done || b.ticks > b.until {
			b.stop()
		}
	}
	input := b.body.tick(b.land, s)
	if len(b.blocks) > 0 {
		list := b.blocks
		input.BlockActions = &list
		input.InputFlags.Set(protocol.PlayerAuthInputFlags_PERFORM_BLOCK_ACTIONS, true)
	}
	b.send(append([]protocol.Packet{input}, b.packets...)...)
	b.packets, b.blocks = nil, nil
}

func (b *bot) stop() {
	b.do, b.doing, b.rival = nil, "", nil
	b.closeWindow()
}

func (b *bot) closeWindow() {
	if w := b.takeWindow(); w != nil {
		b.packets = append(b.packets, protocol.ContainerClosePacket_Create(w[0], w[1], false))
	}
}

func (b *bot) start(doing string, seconds float64, do func() (steer, bool)) {
	b.do, b.doing, b.until = do, doing, b.ticks+int64(seconds*server.TicksPerSecond)
}

func (b *bot) die() {
	b.stop()
	b.packets, b.blocks = nil, nil
	switch now := time.Now().UnixMilli(); {
	case b.dead == 0:
		b.dead = now + 1000 + rand.Int64N(2500)
	case now > b.dead:
		b.dead = now + 3000
		b.settled = false
		b.action(protocol.PlayerAction_RESPAWN)
	}
}

func (b *bot) settle() {
	b.settled = true
	p := b.p
	if g, ok := server.ParseGameMode(b.m.conf.GameMode); ok {
		p.SetGameMode(g)
	}
	stay := server.Location{World: b.w, Pos: b.home}
	p.SetSpawn(&stay)
	material := []string{"iron", "stone", "diamond", "wooden"}[rand.IntN(4)]
	inv := p.Inventory()
	give := func(slot int, name string, n int) {
		if s, ok := item.New(name, n); ok {
			inv.SetItem(slot, s)
		}
	}
	give(swordSlot, material+"_sword", 1)
	give(pickaxeSlot, material+"_pickaxe", 1)
	give(shovelSlot, material+"_shovel", 1)
	give(axeSlot, material+"_axe", 1)
	give(blockSlot, []string{"cobblestone", "oak_planks", "bricks", "stone_bricks"}[rand.IntN(4)], 64)
	give(foodSlot, "bread", 16)
}

func (b *bot) hold(slot int) {
	if b.slot != slot {
		b.slot = slot
		empty := protocol.ItemStackWrapper_Legacy(protocol.ItemStack_Null())
		b.packets = append(b.packets, protocol.MobEquipmentPacket_Create(b.p.ID(), empty, int64(slot), int64(slot), protocol.ContainerIds_INVENTORY))
	}
}

func (b *bot) swing() {
	b.packets = append(b.packets, protocol.AnimatePacket_Create(b.p.ID(), protocol.AnimatePacket_ACTION_SWING_ARM, 0, nil, protocol.HandSlot_MAINHAND))
}

func (b *bot) onBlock(action int64, at world.BlockPos, face int64) {
	b.blocks = append(b.blocks, &protocol.PlayerBlockAction{ActionType: action, BlockPosition: protocol.NewBlockPosition(int64(at.X), int64(at.Y), int64(at.Z)), Face: face})
}

func between(low, high float64) float64 { return low + rand.Float64()*(high-low) }

func centre(p world.BlockPos) server.Vec3 {
	return server.Vec3{X: float64(p.X) + 0.5, Y: float64(p.Y) + 0.5, Z: float64(p.Z) + 0.5}
}

var roles = map[string]map[string]int{
	"walker":   {"stroll": 6, "rest": 2, "visit": 1},
	"explorer": {"explore": 12, "rest": 1},
	"miner":    {"dig": 8, "stroll": 2, "rest": 1},
	"builder":  {"build": 8, "stroll": 2, "rest": 1},
	"fighter":  {"fight": 8, "stroll": 2, "rest": 1},
	"social":   {"visit": 5, "stroll": 2, "talk": 3, "rest": 3},
	"afk":      {"rest": 1},
	"player":   {"stroll": 5, "rest": 3, "dig": 3, "build": 3, "fight": 2, "visit": 2, "talk": 1, "explore": 1},
}

func (b *bot) choose() {
	likes := roles[b.role]
	total := 0
	for _, n := range likes {
		total += n
	}
	pick := rand.IntN(total)
	for what, n := range likes {
		if pick -= n; pick >= 0 {
			continue
		}
		switch what {
		case "stroll":
			b.stroll(b.m.conf.Radius, 5, 18)
		case "explore":
			b.explore()
		case "dig":
			b.dig()
		case "build":
			b.build()
		case "fight":
			b.fight(nil)
		case "visit":
			b.visit()
		case "talk":
			b.talk()
		}
		if b.do == nil {
			if what != "rest" && rand.IntN(3) > 0 && b.role != "afk" {
				b.stroll(b.m.conf.Radius, 4, 12)
			}
			if b.do == nil {
				b.rest(between(2, 12))
			}
		}
		return
	}
}

func (b *bot) goTo(doing string, to world.BlockPos, near float64, sprint bool, then func()) bool {
	from, ok := b.ground(blockOf(b.pos), 1, 3)
	if !ok {
		from = blockOf(b.pos)
	}
	w := &walk{way: b.way(from, to, near), sprint: sprint, hops: rand.IntN(4) == 0, off: between(-0.15, 0.15)}
	if len(w.way) == 0 && far(from, to) > near+1 {
		return false
	}
	b.start(doing, 30, func() (steer, bool) {
		s, done := w.next(&b.body, b.land)
		if done && then != nil {
			b.stop()
			then()
			return s, b.do == nil
		}
		return s, done
	})
	return true
}

func (b *bot) stroll(radius, least, most float64) {
	for range 4 {
		a, d := rand.Float64()*2*math.Pi, between(least, most)
		to := server.Vec3{X: b.pos.X + math.Cos(a)*d, Y: b.pos.Y, Z: b.pos.Z + math.Sin(a)*d}
		if flat(to, b.home) > radius {
			if flat(b.pos, b.home) < radius {
				continue
			}
			to = server.Vec3{X: b.pos.X + (b.home.X-b.pos.X)/3, Y: b.pos.Y, Z: b.pos.Z + (b.home.Z-b.pos.Z)/3}
		}
		if at, ok := b.ground(blockOf(to), 6, 8); ok && b.goTo("walking", at, 1, rand.IntN(3) == 0, nil) {
			return
		}
	}
}

func (b *bot) explore() {
	if b.heading == 0 {
		b.heading = rand.Float64() * 2 * math.Pi
	}
	for range 6 {
		to := server.Vec3{X: b.pos.X + math.Cos(b.heading)*20, Y: b.pos.Y, Z: b.pos.Z + math.Sin(b.heading)*20}
		if at, ok := b.ground(blockOf(to), 10, 14); ok && b.goTo("exploring", at, 2, true, nil) {
			b.heading += between(-0.15, 0.15)
			return
		}
		b.heading += between(0.5, 1.5)
	}
}

func (b *bot) rest(seconds float64) {
	glance, crouch, inventory := int64(0), int64(0), int64(0)
	b.start("resting", seconds, func() (s steer, done bool) {
		if inventory > 0 {
			if inventory--; inventory == 0 {
				b.closeWindow()
			}
			return s, false
		}
		if glance--; glance <= 0 {
			glance = int64(between(15, 90))
			b.lookYaw, b.lookPitch = angle(b.yaw+between(-100, 100)), between(-20, 35)
			switch rand.IntN(14) {
			case 0:
				crouch = int64(between(10, 40))
			case 1:
				b.swing()
			case 2:
				b.hold(rand.IntN(6))
			case 3:
				s.jump = b.onGround
			case 4:
				inventory = int64(between(40, 120))
				b.packets = append(b.packets, openInventory(b.p.ID()))
			}
		}
		crouch--
		s.sneak = crouch > 0
		return s, false
	})
}

func openInventory(id int64) protocol.Packet {
	pk := protocol.NewInteractPacket()
	pk.Action, pk.TargetActorRuntimeId = protocol.InteractPacket_ACTION_OPEN_INVENTORY, id
	return pk
}

func (b *bot) nearest(within float64, real, bots bool) (best *server.Player) {
	for _, o := range b.w.Players() {
		if o == b.p || !o.Alive() || o.GameMode() == server.Spectator || !(o.Simulated() && bots || !o.Simulated() && real) {
			continue
		}
		if d := server.Distance(o.Location().Pos, b.pos); d < within && (best == nil || rand.IntN(2) == 0) {
			best = o
		}
	}
	return best
}

func (b *bot) here(o *server.Player) bool {
	return o.Online() && o.World() == b.w && o.Location().World == b.w
}

func (b *bot) visit() {
	o := b.nearest(40, true, true)
	if o == nil {
		return
	}
	b.goTo("visiting", blockOf(o.Location().Pos), 2.5, rand.IntN(2) == 0, func() {
		if !b.here(o) {
			return
		}
		if rand.IntN(3) == 0 {
			b.m.say(b, o.Name())
		}
		nod := rand.IntN(2) == 0
		b.start("visiting", between(2, 8), func() (s steer, done bool) {
			if !b.here(o) {
				return s, true
			}
			at := o.Location().Pos
			b.lookAt(server.Vec3{X: at.X, Y: at.Y + eyes, Z: at.Z})
			s.sneak = nod && b.ticks/5%2 == 0 && b.until-b.ticks < 40
			return s, false
		})
	})
}

func (b *bot) talk() {
	b.m.say(b, "")
	b.rest(between(1, 5))
}

var sides = [6][3]int32{{0, -1, 0}, {0, 1, 0}, {0, 0, -1}, {0, 0, 1}, {-1, 0, 0}, {1, 0, 0}}

func (b *bot) plain(at world.BlockPos) bool {
	if !b.at(at).natural || b.w.Tile(at) != nil || b.w.Block(at.Add(0, 1, 0)) != block.Air() {
		return false
	}
	for _, s := range sides {
		q := at.Add(s[0], s[1], s[2])
		if !b.w.Loaded(q) || b.w.Block(q) != block.Air() && !b.at(q).full {
			return false
		}
	}
	return true
}

func (b *bot) mayChange() bool {
	g := b.p.GameMode()
	return b.m.conf.Blocks && !b.w.ReadOnly() && g != server.Adventure && g != server.Spectator
}

func (b *bot) dig() {
	if !b.mayChange() {
		return
	}
	feet := blockOf(b.pos)
	for range 40 {
		at := feet.Add(rand.Int32N(7)-3, rand.Int32N(4)-1, rand.Int32N(7)-3)
		if at.X == feet.X && at.Z == feet.Z || !b.plain(at) {
			continue
		}
		hit, ok := b.w.RayBlock(b.eye(), centre(at))
		if !ok || hit.Pos != at || server.Distance(b.eye(), hit.At) > 4.5 {
			continue
		}
		b.digAt(at, int64(hit.Face), hit.At)
		return
	}
}

func (b *bot) digAt(at world.BlockPos, face int64, point server.Vec3) {
	id := b.w.Block(at)
	slot := shovelSlot
	for _, n := range []int{pickaxeSlot, axeSlot} {
		if s := b.p.Inventory(); s.Item(n).BreakTime(id) < s.Item(slot).BreakTime(id) {
			slot = n
		}
	}
	begun, ends := int64(0), int64(0)
	b.start("digging", 40, func() (s steer, done bool) {
		b.lookAt(point)
		switch {
		case begun == 0:
			b.hold(slot)
			if !b.aims() || !b.onGround && !b.inWater {
				return s, false
			}
			if b.w.Block(at) != id {
				return s, true
			}
			b.m.changes.note(b.w, at, id, block.Air())
			begun = b.ticks
			ends = begun + int64(math.Ceil(b.p.Inventory().Item(slot).BreakTime(id)*server.TicksPerSecond))
			b.onBlock(protocol.PlayerAction_START_BREAK, at, face)
			b.swing()
		case b.ticks < ends:
			if (b.ticks-begun)%5 == 0 {
				b.swing()
			}
			if (b.ticks-begun)%4 == 0 {
				b.onBlock(protocol.PlayerAction_CRACK_BREAK, at, face)
			}
		case b.ticks == ends:
			b.onBlock(protocol.PlayerAction_PREDICT_DESTROY_BLOCK, at, face)
		case b.ticks > ends+int64(b.p.Ping().Seconds()*server.TicksPerSecond)+8:
			b.stop()
			if rand.IntN(4) > 0 {
				b.dig()
			}
			return s, b.do == nil
		}
		return s, false
	})
}

func (b *bot) build() {
	if !b.mayChange() {
		return
	}
	feet := blockOf(b.pos)
	d := sides[2+rand.IntN(4)]
	var list []world.BlockPos
	for y := range int32(1 + rand.IntN(3)) {
		for n := int32(-1); n <= 1; n++ {
			at := feet.Add(d[0]*2+n*d[2], y, d[2]*2+n*d[0])
			if b.w.Loaded(at) && b.w.Block(at) == block.Air() && (y > 0 || b.at(at.Add(0, -1, 0)).full) {
				list = append(list, at)
			}
		}
	}
	if len(list) == 0 {
		return
	}
	wait := int64(0)
	b.start("building", 30, func() (s steer, done bool) {
		if len(list) == 0 {
			return s, true
		}
		at := list[0]
		under := at.Add(0, -1, 0)
		point := server.Vec3{X: float64(at.X) + 0.5, Y: float64(at.Y), Z: float64(at.Z) + 0.5}
		b.hold(blockSlot)
		b.lookAt(point)
		if wait--; wait > 0 || !b.aims() {
			return s, false
		}
		list, wait = list[1:], int64(between(6, 14))
		if b.w.Block(at) != block.Air() || !b.at(under).full {
			return s, false
		}
		held := b.p.Inventory().Item(blockSlot)
		id, ok := held.Places()
		if !ok {
			return s, true
		}
		if held.Count < 8 && b.m.conf.Feed {
			b.p.Inventory().SetItem(blockSlot, held.WithCount(64))
		}
		b.m.changes.note(b.w, at, block.Air(), id)
		t := protocol.NewUseItemTransactionData()
		t.ActionType, t.TriggerType = protocol.UseItemTransactionData_ACTION_CLICK_BLOCK, protocol.TriggerType_PLAYER_INPUT
		t.BlockPosition, t.Face = protocol.NewBlockPosition(int64(under.X), int64(under.Y), int64(under.Z)), int64(block.Up)
		t.HotbarSlot, t.ItemInHand = blockSlot, protocol.ItemStackWrapper_Legacy(protocol.ItemStack_Null())
		t.PlayerPosition, t.ClickPosition = b.eye(), server.Vec3{X: 0.5, Y: 1, Z: 0.5}
		t.ClientInteractPrediction = protocol.PredictedResult_SUCCESS
		b.packets = append(b.packets, protocol.InventoryTransactionPacket_Create(0, nil, t))
		b.swing()
		return s, false
	})
}

func (b *bot) fight(o *server.Player) {
	if o == nil {
		if o = b.nearest(24, b.m.conf.AttackPlayers, true); o == nil {
			return
		}
	}
	b.stop()
	b.rival = o
	side, turn, next := 1.0, int64(0), int64(0)
	var w *walk
	b.start("fighting", between(8, 25), func() (s steer, done bool) {
		if !b.here(o) || !o.Alive() {
			return s, true
		}
		at := o.Location().Pos
		d := server.Distance(at, b.pos)
		if d > 30 {
			return s, true
		}
		b.hold(swordSlot)
		if d > 5 {
			if w == nil || len(w.way) == 0 || b.ticks%30 == 0 {
				if w = (&walk{way: b.way(blockOf(b.pos), blockOf(at), 2), sprint: true}); len(w.way) == 0 {
					return s, true
				}
			}
			s, _ = w.next(&b.body, b.land)
			return s, false
		}
		w = nil
		b.lookAt(server.Vec3{X: at.X, Y: at.Y + 1.3, Z: at.Z})
		x, z := at.X-b.pos.X, at.Z-b.pos.Z
		if turn--; turn <= 0 {
			turn, side = int64(between(10, 35)), -side
		}
		switch {
		case d > 2.6:
			s.x, s.z, s.sprint = x, z, true
		case d < 1.4:
			s.x, s.z = -x, -z
		default:
			s.x, s.z = -z*side+x*0.2, x*side+z*0.2
		}
		n := math.Max(0.01, math.Hypot(s.x, s.z))
		if _, ok := b.ground(blockOf(server.Vec3{X: b.pos.X + s.x/n, Y: b.pos.Y, Z: b.pos.Z + s.z/n}), 1, 3); !ok && b.onGround {
			s.x, s.z = 0, 0
		}
		s.jump = b.onGround && (b.blocked || rand.IntN(25) == 0)
		if b.ticks >= next && d < 3 && math.Abs(angle(b.lookYaw-b.yaw)) < 25 {
			next = b.ticks + int64(between(8, 14))
			t := protocol.NewUseItemOnEntityTransactionData()
			t.ActorRuntimeId, t.ActionType = o.ID(), protocol.UseItemOnEntityTransactionData_ACTION_ATTACK
			t.HotbarSlot, t.ItemInHand = swordSlot, protocol.ItemStackWrapper_Legacy(protocol.ItemStack_Null())
			t.PlayerPosition = b.eye()
			b.packets = append(b.packets, protocol.InventoryTransactionPacket_Create(0, nil, t))
			b.swing()
		}
		return s, false
	})
}

func (b *bot) hurt(by *server.Player) {
	if b.rival == by || by == b.p || b.role == "afk" || !b.settled {
		return
	}
	if !by.Simulated() && !b.m.conf.AttackPlayers || b.role != "fighter" && rand.IntN(3) == 0 {
		b.flee(by.Location().Pos)
		return
	}
	b.fight(by)
}

func (b *bot) flee(from server.Vec3) {
	x, z := b.pos.X-from.X, b.pos.Z-from.Z
	n := math.Max(0.01, math.Hypot(x, z))
	to := server.Vec3{X: b.pos.X + x/n*14, Y: b.pos.Y, Z: b.pos.Z + z/n*14}
	if at, ok := b.ground(blockOf(to), 6, 8); ok {
		b.stop()
		b.goTo("running away", at, 2, true, nil)
	}
}
