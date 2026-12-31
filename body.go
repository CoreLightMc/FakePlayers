package fakeplayers

import (
	"math"
	"math/rand/v2"

	"corelight/protocol"
	"corelight/server"
	"corelight/world"
)

type body struct {
	pos, vel           server.Vec3
	yaw, pitch         float64
	lookYaw, lookPitch float64
	turning            float64
	onGround, inWater  bool
	blocked            bool
	sprinting          bool
	sneaking           bool
	device             protocol.InputMode
	ticks              int64
}

type steer struct {
	x, z          float64
	sprint, sneak bool
	jump          bool
}

func newBody() body {
	devices := []protocol.InputMode{protocol.InputMode_MOUSE_KEYBOARD, protocol.InputMode_TOUCHSCREEN, protocol.InputMode_TOUCHSCREEN, protocol.InputMode_GAME_PAD}
	return body{turning: 0.2 + 0.2*rand.Float64(), device: devices[rand.IntN(len(devices))]}
}

func (b *body) put(l server.Location) {
	b.pos, b.vel = l.Pos, server.Vec3{}
	b.yaw, b.pitch, b.lookYaw, b.lookPitch = l.Yaw, l.Pitch, l.Yaw, l.Pitch
	b.onGround = false
}

func (b *body) eye() server.Vec3 { return server.Vec3{X: b.pos.X, Y: b.pos.Y + eyes, Z: b.pos.Z} }

func (b *body) lookAt(v server.Vec3) {
	e := b.eye()
	dx, dy, dz := v.X-e.X, v.Y-e.Y, v.Z-e.Z
	flat := math.Hypot(dx, dz)
	if flat > 0.05 {
		b.lookYaw = math.Atan2(-dx, dz) * 180 / math.Pi
	}
	b.lookPitch = -math.Atan2(dy, flat) * 180 / math.Pi
}

func (b *body) aims() bool {
	return math.Abs(angle(b.lookYaw-b.yaw)) < 6 && math.Abs(b.lookPitch-b.pitch) < 6
}

func angle(a float64) float64 { return math.Mod(math.Mod(a, 360)+540, 360) - 180 }

func (b *body) turn() {
	most := 40.0
	move := func(d float64) float64 { return math.Max(-most, math.Min(most, d*b.turning)) }
	if d := angle(b.lookYaw - b.yaw); math.Abs(d) > 0.5 {
		b.yaw = angle(b.yaw + move(d) + (rand.Float64()-0.5)*0.6)
	}
	if d := b.lookPitch - b.pitch; math.Abs(d) > 0.5 {
		b.pitch = math.Max(-90, math.Min(90, b.pitch+move(d)+(rand.Float64()-0.5)*0.4))
	}
}

func (b *body) tick(l land, s steer) *protocol.PlayerAuthInputPacket {
	b.ticks++
	b.turn()
	pk := protocol.NewPlayerAuthInputPacket()
	pk.InputFlags = protocol.NewBitSet(protocol.PlayerAuthInputFlags_NUMBER_OF_FLAGS)
	set := func(flags ...int64) {
		for _, f := range flags {
			pk.InputFlags.Set(f, true)
		}
	}
	moving := s.x != 0 || s.z != 0
	if sprint := s.sprint && moving && !s.sneak && !b.blocked; sprint != b.sprinting {
		if b.sprinting = sprint; sprint {
			set(protocol.PlayerAuthInputFlags_START_SPRINTING)
		} else {
			set(protocol.PlayerAuthInputFlags_STOP_SPRINTING)
		}
	}
	if s.sneak != b.sneaking {
		if b.sneaking = s.sneak; s.sneak {
			set(protocol.PlayerAuthInputFlags_START_SNEAKING)
		} else {
			set(protocol.PlayerAuthInputFlags_STOP_SNEAKING)
		}
	}
	if b.sprinting {
		set(protocol.PlayerAuthInputFlags_SPRINTING, protocol.PlayerAuthInputFlags_SPRINT_DOWN)
	}
	if b.sneaking {
		set(protocol.PlayerAuthInputFlags_SNEAKING, protocol.PlayerAuthInputFlags_SNEAK_DOWN)
	}
	if moving {
		n := math.Hypot(s.x, s.z)
		s.x, s.z = s.x/n, s.z/n
		yaw := b.yaw * math.Pi / 180
		ahead, left := -s.x*math.Sin(yaw)+s.z*math.Cos(yaw), s.x*math.Cos(yaw)+s.z*math.Sin(yaw)
		pk.MoveVecX, pk.MoveVecZ = left, ahead
		pk.AnalogMoveVecX, pk.AnalogMoveVecZ = left, ahead
		pk.RawMove = protocol.Vector2{X: left, Y: ahead}
		if ahead > 0.4 {
			set(protocol.PlayerAuthInputFlags_UP)
		} else if ahead < -0.4 {
			set(protocol.PlayerAuthInputFlags_DOWN)
		}
		if left > 0.4 {
			set(protocol.PlayerAuthInputFlags_LEFT)
		} else if left < -0.4 {
			set(protocol.PlayerAuthInputFlags_RIGHT)
		}
	}
	b.inWater = l.at(blockOf(server.Vec3{X: b.pos.X, Y: b.pos.Y + 0.4, Z: b.pos.Z})).water
	push, friction := 0.02, 0.91
	switch {
	case b.inWater:
		friction = 0.8
	case b.onGround:
		push, friction = 0.098, 0.546
		if b.sprinting {
			push = 0.1274
		} else if b.sneaking {
			push = 0.0294
		}
	case b.sprinting:
		push = 0.026
	}
	if s.jump || b.inWater {
		set(protocol.PlayerAuthInputFlags_JUMP_DOWN, protocol.PlayerAuthInputFlags_JUMPING)
	}
	switch {
	case b.inWater:
		b.vel.Y += 0.04
	case s.jump && b.onGround:
		b.vel.Y = 0.42
		set(protocol.PlayerAuthInputFlags_START_JUMPING)
		if b.sprinting {
			b.vel.X += s.x * 0.2
			b.vel.Z += s.z * 0.2
		}
	}
	b.vel.X += s.x * push
	b.vel.Z += s.z * push
	from, want := b.pos, b.vel
	to := l.slide(from, want)
	hit := func(to server.Vec3) bool {
		return math.Abs(to.X-from.X-want.X) > 1e-6 || math.Abs(to.Z-from.Z-want.Z) > 1e-6
	}
	if hit(to) && b.onGround && want.Y <= 0 {
		up := l.slide(from, server.Vec3{Y: step})
		over := l.slide(up, server.Vec3{X: want.X, Z: want.Z})
		down := l.slide(over, server.Vec3{Y: want.Y - (up.Y - from.Y)})
		if flat(down, from) > flat(to, from)+1e-6 {
			to = down
		}
	}
	b.blocked = hit(to)
	fell := to.Y - from.Y
	b.onGround = want.Y < 0 && fell > want.Y+1e-9
	if b.onGround || want.Y > 0 && fell < want.Y-1e-9 {
		b.vel.Y = 0
	}
	if math.Abs(to.X-from.X-want.X) > 1e-6 {
		b.vel.X = 0
	}
	if math.Abs(to.Z-from.Z-want.Z) > 1e-6 {
		b.vel.Z = 0
	}
	b.pos = to
	if b.inWater {
		b.vel.Y = b.vel.Y*0.8 - 0.02
	} else {
		b.vel.Y = (b.vel.Y - 0.08) * 0.98
	}
	b.vel.X *= friction
	b.vel.Z *= friction

	pk.Position = b.eye()
	pk.Yaw, pk.HeadYaw, pk.Pitch = b.yaw, b.yaw, b.pitch
	pk.InputMode, pk.PlayMode, pk.InteractionMode = b.device, protocol.PlayMode_SCREEN, protocol.InteractionMode_CROSSHAIR
	pk.Tick = b.ticks
	pk.Delta = b.vel
	pk.InteractRotation = protocol.Vector2{X: b.pitch, Y: b.yaw}
	return pk
}

func flat(a, b server.Vec3) float64 { return math.Hypot(a.X-b.X, a.Z-b.Z) }

type walk struct {
	way    []world.BlockPos
	sprint bool
	hops   bool
	off    float64
	stuck  int
	best   float64
}

func (w *walk) next(b *body, l land) (s steer, done bool) {
	for len(w.way) > 0 {
		c := w.centre(w.way[0])
		if d := flat(b.pos, c); d < 0.4 && math.Abs(b.pos.Y-c.Y) < 1.2 || len(w.way) > 1 && flat(b.pos, w.centre(w.way[1])) < d && math.Abs(b.pos.Y-c.Y) < 0.6 {
			w.way, w.stuck, w.best = w.way[1:], 0, math.Inf(1)
			continue
		}
		break
	}
	if len(w.way) == 0 {
		return s, true
	}
	c := w.centre(w.way[0])
	d := flat(b.pos, c)
	if w.best == 0 || d < w.best-0.05 {
		w.best, w.stuck = d, 0
	} else if w.stuck++; w.stuck > 40 {
		return s, true
	}
	s.x, s.z = c.X-b.pos.X, c.Z-b.pos.Z
	s.sprint = w.sprint && len(w.way) > 2
	up := float64(w.way[0].Y) > b.pos.Y+step && d < 1.3
	if w.stuck > 10 && b.blocked {
		up = true
	}
	s.jump = b.onGround && (up || w.hops && b.sprinting && len(w.way) > 4 && w.level(4) && rand.IntN(3) == 0)
	at := w.centre(w.way[min(3, len(w.way)-1)])
	b.lookAt(server.Vec3{X: at.X, Y: at.Y + eyes - 0.4, Z: at.Z})
	return s, false
}

func (w *walk) level(n int) bool {
	for _, p := range w.way[:n] {
		if p.Y != w.way[0].Y {
			return false
		}
	}
	return true
}

func (w *walk) centre(p world.BlockPos) server.Vec3 {
	return server.Vec3{X: float64(p.X) + 0.5 + w.off, Y: float64(p.Y), Z: float64(p.Z) + 0.5 - w.off}
}
