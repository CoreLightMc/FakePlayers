package fakeplayers

import (
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"corelight/block"
	"corelight/server"
	"corelight/world"
)

type kind struct {
	low, high [3]float64
	wall      bool
	bad       bool
	water     bool
	full      bool
	natural   bool
}

type kinds struct{ list []atomic.Pointer[kind] }

var harmful = []string{"fire", "soul_fire", "cactus", "magma", "campfire", "soul_campfire", "sweet_berry_bush", "powder_snow", "web", "portal", "end_portal", "wither_rose"}

var natural = []string{"grass_block", "dirt", "coarse_dirt", "podzol", "stone", "cobblestone", "granite", "diorite", "andesite", "deepslate", "sandstone", "netherrack",
	"coal_ore", "iron_ore", "copper_ore", "clay", "moss_block"}

func (k *kinds) of(id block.ID) *kind {
	if int(id) < len(k.list) {
		if v := k.list[id].Load(); v != nil {
			return v
		}
	}
	v := describe(id)
	if int(id) < len(k.list) {
		k.list[id].Store(v)
	}
	return v
}

func describe(id block.ID) *kind {
	name := id.Vanilla()
	v := &kind{water: id.Water(), bad: id.Lava() || slices.Contains(harmful, name)}
	if !id.Solid() || id.Liquid() {
		return v
	}
	low, high, ok := id.Box()
	switch {
	case strings.HasSuffix(name, "door") && !strings.HasSuffix(name, "trapdoor"):
		if id.Open() {
			return v
		}
		low, high, ok = [3]float64{}, [3]float64{1, 1, 1}, true
	case strings.HasSuffix(name, "fence_gate") && id.Open():
		return v
	case strings.HasSuffix(name, "fence"), strings.HasSuffix(name, "_wall"), strings.HasSuffix(name, "fence_gate"):
		high[1] = 1.5
	}
	if !ok {
		return v
	}
	v.low, v.high, v.wall = low, high, true
	v.full = low == [3]float64{} && high == [3]float64{1, 1, 1}
	v.natural = v.full && id.Breakable() && (slices.Contains(natural, name) || strings.HasSuffix(name, "_log"))
	return v
}

type land struct {
	w *server.World
	k *kinds
}

var nowhere = &kind{wall: true, high: [3]float64{1, 1, 1}, bad: true}

func (l land) at(p world.BlockPos) *kind {
	if !l.w.Loaded(p) {
		return nowhere
	}
	return l.k.of(l.w.Block(p))
}

const (
	halfWidth = 0.3
	tall      = 1.8
	eyes      = 1.62
	step      = 0.6
)

func (l land) touches(v, d server.Vec3, f func(low, high server.Vec3)) {
	x0, x1 := math.Min(v.X, v.X+d.X)-halfWidth, math.Max(v.X, v.X+d.X)+halfWidth
	y0, y1 := math.Min(v.Y, v.Y+d.Y), math.Max(v.Y, v.Y+d.Y)+tall
	z0, z1 := math.Min(v.Z, v.Z+d.Z)-halfWidth, math.Max(v.Z, v.Z+d.Z)+halfWidth
	for x := cell(x0); x <= cell(x1); x++ {
		for z := cell(z0); z <= cell(z1); z++ {
			for y := cell(y0) - 1; y <= cell(y1); y++ {
				k := l.at(world.BlockPos{X: x, Y: y, Z: z})
				if !k.wall {
					continue
				}
				low := server.Vec3{X: float64(x) + k.low[0], Y: float64(y) + k.low[1], Z: float64(z) + k.low[2]}
				high := server.Vec3{X: float64(x) + k.high[0], Y: float64(y) + k.high[1], Z: float64(z) + k.high[2]}
				f(low, high)
			}
		}
	}
}

func (l land) slide(v, d server.Vec3) (to server.Vec3) {
	const gap = 1e-7
	type box struct{ low, high server.Vec3 }
	var boxes [64]box
	n := 0
	l.touches(v, d, func(low, high server.Vec3) {
		if n < len(boxes) {
			boxes[n] = box{low, high}
			n++
		}
	})
	inX := func(b *box) bool { return v.X+halfWidth > b.low.X+gap && v.X-halfWidth < b.high.X-gap }
	inY := func(b *box) bool { return v.Y+tall > b.low.Y+gap && v.Y < b.high.Y-gap }
	inZ := func(b *box) bool { return v.Z+halfWidth > b.low.Z+gap && v.Z-halfWidth < b.high.Z-gap }
	clip := func(d, low, high, wallLow, wallHigh float64) float64 {
		if d > 0 && high <= wallLow+gap {
			return math.Max(0, math.Min(d, wallLow-high))
		}
		if d < 0 && low >= wallHigh-gap {
			return math.Min(0, math.Max(d, wallHigh-low))
		}
		return d
	}
	for i := range boxes[:n] {
		if b := &boxes[i]; inX(b) && inZ(b) {
			d.Y = clip(d.Y, v.Y, v.Y+tall, b.low.Y, b.high.Y)
		}
	}
	v.Y += d.Y
	for i := range boxes[:n] {
		if b := &boxes[i]; inY(b) && inZ(b) {
			d.X = clip(d.X, v.X-halfWidth, v.X+halfWidth, b.low.X, b.high.X)
		}
	}
	v.X += d.X
	for i := range boxes[:n] {
		if b := &boxes[i]; inY(b) && inX(b) {
			d.Z = clip(d.Z, v.Z-halfWidth, v.Z+halfWidth, b.low.Z, b.high.Z)
		}
	}
	v.Z += d.Z
	return v
}

func cell(v float64) int32 { return int32(math.Floor(v)) }

func blockOf(v server.Vec3) world.BlockPos {
	return world.BlockPos{X: cell(v.X), Y: cell(v.Y + 1e-4), Z: cell(v.Z)}
}

type looker interface{ at(world.BlockPos) *kind }

func free(l looker, p world.BlockPos) bool {
	k := l.at(p)
	return !k.bad && (!k.wall || k.high[1] <= step)
}

func stands(l looker, p world.BlockPos) bool {
	if p.Y <= world.MinY || p.Y >= world.MaxY-2 || !free(l, p) || !free(l, p.Add(0, 1, 0)) {
		return false
	}
	if k := l.at(p); k.wall || k.water {
		return true
	}
	under := l.at(p.Add(0, -1, 0))
	return under.wall && !under.bad && under.high[1] >= 0.5 && under.high[1] <= 1
}

func (l land) stands(p world.BlockPos) bool { return stands(l, p) }

func (s *search) free(p world.BlockPos) bool   { return free(s, p) }
func (s *search) stands(p world.BlockPos) bool { return stands(s, p) }
func (s *search) open(p world.BlockPos) bool   { return free(s, p) && free(s, p.Add(0, 1, 0)) }

func (l land) ground(p world.BlockPos, up, down int32) (world.BlockPos, bool) {
	for d := int32(0); d <= max(up, down); d++ {
		if q := p.Add(0, d, 0); d <= up && l.stands(q) {
			return q, true
		}
		if q := p.Add(0, -d, 0); d <= down && l.stands(q) {
			return q, true
		}
	}
	return p, false
}

const maxSearch = 500

type place struct {
	at         world.BlockPos
	from       int32
	cost, hope float64
	done       bool
}

type known struct {
	at    world.BlockPos
	round uint32
	kind  *kind
}

type search struct {
	land
	places []place
	index  map[world.BlockPos]int32
	heap   []int32
	round  uint32
	known  [4096]known
}

var searches = sync.Pool{New: func() any { return &search{index: map[world.BlockPos]int32{}} }}

func (s *search) at(p world.BlockPos) *kind {
	k := &s.known[uint32(p.X&15|p.Z&15<<4|p.Y&15<<8)]
	if k.round != s.round || k.at != p {
		*k = known{p, s.round, s.land.at(p)}
	}
	return k.kind
}

func (s *search) push(n int32) {
	h := append(s.heap, n)
	for i := len(h) - 1; i > 0; {
		up := (i - 1) / 2
		if s.places[h[i]].hope >= s.places[h[up]].hope {
			break
		}
		h[i], h[up] = h[up], h[i]
		i = up
	}
	s.heap = h
}

func (s *search) pop() int32 {
	h := s.heap
	n := len(h) - 1
	h[0], h[n] = h[n], h[0]
	for i := 0; ; {
		least := 2*i + 1
		if least >= n {
			break
		}
		if r := least + 1; r < n && s.places[h[r]].hope < s.places[h[least]].hope {
			least = r
		}
		if s.places[h[least]].hope >= s.places[h[i]].hope {
			break
		}
		h[i], h[least] = h[least], h[i]
		i = least
	}
	s.heap = h[:n]
	return h[n]
}

func far(a, b world.BlockPos) float64 {
	x, z := float64(a.X-b.X), float64(a.Z-b.Z)
	return math.Sqrt(x*x+z*z) + 0.5*math.Abs(float64(a.Y-b.Y))
}

func (l land) way(from, to world.BlockPos, near float64) []world.BlockPos {
	s := searches.Get().(*search)
	defer func() {
		s.land = land{}
		searches.Put(s)
	}()
	s.land, s.places, s.heap = l, append(s.places[:0], place{at: from, from: -1, hope: far(from, to)}), s.heap[:0]
	if s.round++; s.round == 0 {
		s.known, s.round = [4096]known{}, 1
	}
	clear(s.index)
	s.index[from] = 0
	s.push(0)
	best, nearest := int32(0), far(from, to)
	for n := 0; len(s.heap) > 0 && n < maxSearch; n++ {
		i := s.pop()
		p := s.places[i]
		latest := &s.places[s.index[p.at]]
		if latest.done {
			continue
		}
		latest.done = true
		left := far(p.at, to)
		if left < nearest {
			best, nearest = i, left
		}
		if left <= near {
			break
		}
		high := s.free(p.at.Add(0, 2, 0))
		for dx := int32(-1); dx <= 1; dx++ {
			for dz := int32(-1); dz <= 1; dz++ {
				if dx == 0 && dz == 0 {
					continue
				}
				q, cost, ok := s.stepTo(p.at, dx, dz, high)
				if !ok {
					continue
				}
				if s.at(q).water {
					cost += 4
				}
				cost += p.cost
				if j, ok := s.index[q]; ok && (s.places[j].done || s.places[j].cost <= cost) {
					continue
				}
				j := int32(len(s.places))
				s.places = append(s.places, place{at: q, from: i, cost: cost, hope: cost + far(q, to)})
				s.index[q] = j
				s.push(j)
			}
		}
	}
	var out []world.BlockPos
	for i := best; s.places[i].from >= 0; i = s.places[i].from {
		out = append(out, s.places[i].at)
	}
	slices.Reverse(out)
	return out
}

func (s *search) stepTo(at world.BlockPos, dx, dz int32, high bool) (to world.BlockPos, cost float64, ok bool) {
	to, cost = at.Add(dx, 0, dz), 1
	if dx != 0 && dz != 0 {
		if cost = math.Sqrt2; !s.open(at.Add(dx, 0, 0)) || !s.open(at.Add(0, 0, dz)) {
			return to, cost, false
		}
	}
	if s.stands(to) {
		return to, cost, true
	}
	if up := to.Add(0, 1, 0); high && dx*dz == 0 && s.stands(up) && s.free(up.Add(0, 1, 0)) {
		return up, 1.6, true
	}
	if !s.open(to) {
		return to, cost, false
	}
	for d := int32(1); d <= 3; d++ {
		down := to.Add(0, -d, 0)
		if s.stands(down) {
			return down, cost + 0.4*float64(d), true
		}
		if !s.free(down) {
			break
		}
	}
	return to, cost, false
}
