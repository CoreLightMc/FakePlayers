package fakeplayers

import (
	"sync"
	"time"

	"corelight/block"
	"corelight/server"
	"corelight/world"
)

type changes struct {
	after time.Duration
	kinds *kinds
	mu    sync.Mutex
	list  map[*server.World]map[world.BlockPos]change
}

type change struct {
	was, now block.ID
	bots     block.ID
	due      time.Time
}

func (c *changes) note(w *server.World, at world.BlockPos, was, now block.ID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.list[w] == nil {
		c.list[w] = map[world.BlockPos]change{}
	}
	bots := was
	if old, ok := c.list[w][at]; ok {
		if !was.Is(old.now) && !was.Is(old.bots) {
			bots = old.was
		}
		was = old.was
	}
	c.list[w][at] = change{was, now, bots, time.Now().Add(c.after)}
}

func (c *changes) restore(only *server.World, all bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for w := range c.list {
		if only == nil || only == w {
			if !w.Do(func() { c.restoreIn(w, all) }) {
				delete(c.list, w)
			}
		}
	}
}

func (c *changes) restoreIn(w *server.World, all bool) {
	due := map[world.BlockPos]change{}
	now := time.Now()
	c.mu.Lock()
	for at, ch := range c.list[w] {
		if all || now.After(ch.due) {
			due[at] = ch
			delete(c.list[w], at)
		}
	}
	if len(c.list[w]) == 0 {
		delete(c.list, w)
	}
	c.mu.Unlock()
	if len(due) == 0 {
		return
	}
	var bodies []server.Vec3
	for _, p := range w.Players() {
		bodies = append(bodies, p.Location().Pos)
	}
	for at, ch := range due {
		is := w.Block(at)
		if is == ch.was || !is.Is(ch.now) && !is.Is(ch.bots) && !(is.Liquid() && ch.now == block.Air()) {
			continue
		}
		if !all && c.kinds.of(ch.was).wall && inside(at, bodies) {
			c.mu.Lock()
			if c.list[w] == nil {
				c.list[w] = map[world.BlockPos]change{}
			}
			c.list[w][at] = change{ch.was, ch.now, ch.bots, now.Add(3 * time.Second)}
			c.mu.Unlock()
			continue
		}
		w.SetBlock(at, ch.was)
		w.Update(at)
	}
}

func (c *changes) count() (n int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, l := range c.list {
		n += len(l)
	}
	return n
}

func inside(at world.BlockPos, bodies []server.Vec3) bool {
	x, y, z := float64(at.X), float64(at.Y), float64(at.Z)
	for _, b := range bodies {
		if b.X+halfWidth > x && b.X-halfWidth < x+1 && b.Z+halfWidth > z && b.Z-halfWidth < z+1 && b.Y+tall > y && b.Y < y+1 {
			return true
		}
	}
	return false
}
