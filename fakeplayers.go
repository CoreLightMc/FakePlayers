package fakeplayers

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"corelight/block"
	"corelight/protocol"
	"corelight/server"
	"corelight/world"
)

type config struct {
	Behaviour     string   `yaml:"behaviour"`
	JoinPerSecond float64  `yaml:"join-per-second"`
	Most          int      `yaml:"most"`
	FreeSlots     int      `yaml:"free-slots"`
	Radius        float64  `yaml:"radius"`
	GameMode      string   `yaml:"gamemode"`
	Feed          bool     `yaml:"feed"`
	Blocks        bool     `yaml:"blocks"`
	Restore       int      `yaml:"restore-seconds"`
	AttackPlayers bool     `yaml:"attack-players"`
	ViewDistance  int      `yaml:"view-distance"`
	Ping          [2]int   `yaml:"ping"`
	OldVersions   int      `yaml:"old-versions"`
	Online        [2]int   `yaml:"online-minutes"`
	Away          [2]int   `yaml:"away-seconds"`
	ChatSeconds   float64  `yaml:"chat-seconds"`
	Messages      []string `yaml:"messages"`
	Names         []string `yaml:"names"`
}

const defaults = `# What the fake players do if the command doesn't say it: player (a bit of everything), walker, explorer (makes the server
# load new land all the time), miner, builder, fighter, social or afk.
behaviour: player
# How many join each second.
join-per-second: 4
# There are never more fake players than this, and so many places stay free for real players.
most: 200
free-slots: 5
# How far they go from where they were put, in blocks. Explorers go on and on.
radius: 40
# survival, creative, adventure, or empty for the one of the server.
gamemode: survival
# Food and building blocks never run out.
feed: true
# Whether they may dig and build. Every block is put back after some seconds, and when the server stops.
blocks: true
restore-seconds: 60
# Whether they may attack real players. They always fight among themselves, if pvp is on.
attack-players: false
# How many chunks they want to see. The server's own limit counts as well.
view-distance: 8
# The time in milliseconds after which the server gets what they do, from and to.
ping: [20, 120]
# How many of a hundred use an older version of the game. Each version means extra work for the server.
old-versions: 20
# They leave after this many minutes and come back after this many seconds. 0 and 0 minutes: they stay.
online-minutes: [10, 40]
away-seconds: [10, 60]
# At most one of them says something in this time. 0 turns the chat off.
chat-seconds: 8
messages: ["hi", "hello everyone", "hey {name}", "anyone wants to build with me?", "where is everybody?", "lol", "brb", "nice", "gg", "how do I get iron?", "this place is cool",
  "who wants to fight?", "wait for me", "ok", "I'm lost", "look at this {name}"]
# Your own names for them, at most 16 letters each. If they aren't enough, others are made up.
names: []
`

func init() {
	server.Register(server.Plugin{Name: "FakePlayers", Version: "1.1.0", Enable: enable, Disable: disable})
}

type seat struct {
	name    string
	role    string
	skin    *server.Skin
	version int64
	ping    time.Duration
	world   *server.World
	near    *server.Vec3
	bot     *bot
	in      bool
	since   time.Time
	joinAt  time.Time
	leaveAt time.Time
}

type manager struct {
	ctx     *server.Context
	conf    config
	kinds   *kinds
	changes *changes

	mu     sync.Mutex
	seats  map[string]*seat
	order  []*seat
	tokens float64
	spoke  time.Time
	up     uint64
	down   uint64
}

var running atomic.Pointer[manager]

func disable(*server.Context) {
	if m := running.Swap(nil); m != nil {
		m.changes.restore(nil, true)
	}
}

func enable(ctx *server.Context) error {
	m := &manager{ctx: ctx, seats: map[string]*seat{}, kinds: &kinds{list: make([]atomic.Pointer[kind], block.Count())}}
	c := &m.conf
	if err := ctx.Config("config.yml", defaults, c); err != nil {
		return err
	}
	role, err := parseRole(c.Behaviour)
	if err != nil {
		return fmt.Errorf("config.yml: %w", err)
	}
	c.Behaviour = role
	if _, ok := server.ParseGameMode(c.GameMode); !ok && c.GameMode != "" {
		return fmt.Errorf("config.yml: there is no game mode %q", c.GameMode)
	}
	for _, r := range [][2]int{c.Ping, c.Online, c.Away} {
		if r[0] < 0 || r[1] < r[0] {
			return fmt.Errorf("config.yml: %v must be a small and a big number", r)
		}
	}
	c.JoinPerSecond, c.Radius = max(0.1, min(50, c.JoinPerSecond)), max(5, c.Radius)
	c.ViewDistance, c.Ping[1] = max(2, min(32, c.ViewDistance)), min(c.Ping[1], 2000)
	c.Ping[0] = min(c.Ping[0], c.Ping[1])
	c.Restore, c.FreeSlots = max(5, c.Restore), max(0, c.FreeSlots)
	m.changes = &changes{after: time.Duration(c.Restore) * time.Second, kinds: m.kinds, list: map[*server.World]map[world.BlockPos]change{}}
	running.Store(m)

	ctx.Every(4, m.work)
	ctx.Every(20, func() { m.changes.restore(nil, false) })
	server.On(ctx, server.Monitor, func(e *server.PlayerJoinEvent) { m.joined(e.Player) })
	server.On(ctx, server.Monitor, func(e *server.PlayerDamageEvent) {
		if e.Attacker != nil && !e.Cancelled() && e.Player.Simulated() {
			if b := m.find(e.Player); b != nil {
				b.hurt(e.Attacker)
			}
		}
	})
	server.On(ctx, server.Lowest, func(e *server.PlayerDeathEvent) {
		if m.find(e.Player) != nil {
			e.Drops, e.XP = nil, 0
		}
	})
	server.On(ctx, server.Monitor, func(e *server.WorldUnloadEvent) {
		if !e.Cancelled() {
			m.changes.restore(e.World, true)
		}
	})

	ctx.Server.AddPermission("fakeplayers.use", server.ForOps)
	behaviours := roleNames()
	word := func(w string) server.Param { return server.Param{Name: "action", Options: []string{w}} }
	ctx.AddCommand(server.Command{
		Name:        "fake",
		Description: "Fake players for tests",
		Usage:       "/fake <add <count> [behaviour] [world] | remove <count|name|all> | do <behaviour> | come | list>",
		Permission:  "fakeplayers.use",
		Params: [][]server.Param{
			{word("add"), {Name: "count", Type: server.Integer}, {Name: "behaviour", Options: behaviours, Optional: true}, {Name: "world", Type: server.Word, Optional: true}},
			{word("remove"), {Name: "who", Type: server.Word}},
			{word("do"), {Name: "behaviour", Options: behaviours}},
			{word("come")},
			{word("list")},
		},
		Run: m.command,
	})
	return nil
}

func (m *manager) command(by server.CommandSender, args []string) error {
	if len(args) == 0 {
		return server.ErrUsage
	}
	switch rest := args[1:]; strings.ToLower(args[0]) {
	case "add":
		return m.add(by, rest)
	case "remove":
		if len(rest) != 1 {
			return server.ErrUsage
		}
		n := m.remove(rest[0])
		if n == 0 {
			return errors.New("there is no such fake player")
		}
		by.SendMessage(fmt.Sprintf("§a%d fake players leave", n))
	case "do":
		if len(rest) != 1 {
			return server.ErrUsage
		}
		role, err := parseRole(rest[0])
		if err != nil {
			return err
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		for _, s := range m.order {
			s.role = role
			if b := s.bot; b != nil && s.in {
				b.p.Do(func() { b.role = role; b.stop() })
			}
		}
		by.SendMessage(fmt.Sprintf("§a%d fake players do that now: %s", len(m.order), role))
	case "come":
		p, ok := by.(*server.Player)
		if !ok {
			return errors.New("only players can do this")
		}
		at := p.Location()
		m.mu.Lock()
		defer m.mu.Unlock()
		for _, s := range m.order {
			s.world, s.near = at.World, &at.Pos
			if s.in {
				m.place(s)
			}
		}
		by.SendMessage(fmt.Sprintf("§a%d fake players come to you", len(m.order)))
	case "list":
		by.SendMessage(m.list())
	default:
		return server.ErrUsage
	}
	return nil
}

func roleNames() []string { return slices.Sorted(maps.Keys(roles)) }

func parseRole(name string) (string, error) {
	name = strings.ToLower(name)
	if roles[name] == nil {
		return "", fmt.Errorf("there is no behaviour %q; there are %s", name, strings.Join(roleNames(), ", "))
	}
	return name, nil
}

func (m *manager) add(by server.CommandSender, args []string) error {
	if len(args) < 1 || len(args) > 3 {
		return server.ErrUsage
	}
	n, err := strconv.Atoi(args[0])
	if err != nil || n < 1 {
		return errors.New("the count must be a number")
	}
	role := m.conf.Behaviour
	if len(args) > 1 {
		if role, err = parseRole(args[1]); err != nil {
			return err
		}
	}
	w := m.ctx.Server.DefaultWorld()
	var near *server.Vec3
	if p, ok := by.(*server.Player); ok {
		at := p.Location()
		w, near = at.World, &at.Pos
	}
	if len(args) > 2 {
		to := m.ctx.Server.World(args[2])
		if to == nil {
			return errors.New("there is no loaded world with this name")
		}
		if to != w {
			w, near = to, nil
		}
	}
	humans := 0
	for _, p := range m.ctx.Server.Players() {
		if !p.Simulated() {
			humans++
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	room := min(m.conf.Most, m.ctx.Server.Conf.MaxPlayers-m.conf.FreeSlots-humans) - len(m.order)
	if room <= 0 {
		return errors.New("there is no room for more: look at max-players in server.properties, and at most and free-slots in the plugin's config.yml")
	}
	if n > room {
		by.SendMessage(fmt.Sprintf("§eThere is only room for %d more", room))
		n = room
	}
	for range n {
		s, err := m.seat(role, w, near)
		if err != nil {
			return err
		}
		m.order = append(m.order, s)
		m.seats[strings.ToLower(s.name)] = s
	}
	by.SendMessage(fmt.Sprintf("§a%d fake players come to %s. Behaviour: %s", n, w.Name(), role))
	return nil
}

func (m *manager) seat(role string, w *server.World, near *server.Vec3) (*seat, error) {
	skin, err := newSkin()
	if err != nil {
		return nil, err
	}
	s := &seat{role: role, skin: skin, world: w, near: near, ping: time.Duration(m.conf.Ping[0]+rand.IntN(m.conf.Ping[1]-m.conf.Ping[0]+1)) * time.Millisecond}
	taken := func(n string) bool { return m.seats[strings.ToLower(n)] != nil || m.ctx.Server.Player(n) != nil }
	for _, n := range m.conf.Names {
		if !taken(n) {
			s.name = n
			break
		}
	}
	for s.name == "" || len(s.name) > 16 || taken(s.name) {
		s.name = newName()
	}
	if rand.IntN(100) < m.conf.OldVersions {
		known := m.ctx.Server.Conf.Protocols
		if len(known) == 0 {
			known = protocol.ACCEPTED_PROTOCOL
		}
		s.version = known[rand.IntN(len(known))]
	}
	return s, nil
}

func (m *manager) remove(who string) (n int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	most, err := strconv.Atoi(who)
	if named := m.seats[strings.ToLower(who)]; named != nil {
		m.drop(named)
		return 1
	}
	if strings.EqualFold(who, "all") {
		most = len(m.order)
	} else if err != nil {
		return 0
	}
	n = max(0, min(most, len(m.order)))
	keep := len(m.order) - n
	for _, s := range m.order[keep:] {
		delete(m.seats, strings.ToLower(s.name))
		m.leave(s)
	}
	m.order = slices.Delete(m.order, keep, len(m.order))
	return n
}

func (m *manager) drop(s *seat) {
	delete(m.seats, strings.ToLower(s.name))
	m.order = slices.DeleteFunc(m.order, func(o *seat) bool { return o == s })
	m.leave(s)
}

func (m *manager) leave(s *seat) {
	if s.bot != nil {
		down, up := s.bot.Traffic()
		m.down, m.up = m.down+down, m.up+up
		s.bot.Leave()
		s.bot, s.in = nil, false
	}
}

func (m *manager) work() {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	m.tokens = min(max(1, m.conf.JoinPerSecond/5), m.tokens+m.conf.JoinPerSecond/5)
	for _, s := range slices.Clone(m.order) {
		if b := s.bot; b != nil {
			select {
			case <-b.Done():
				why := b.why()
				if why == "" {
					why = "the connection has ended"
				}
				m.ctx.Log.Warn("a fake player is out and won't come back", "player", s.name, "reason", server.Clean(why))
				m.drop(s)
			default:
				if !s.leaveAt.IsZero() && now.After(s.leaveAt) {
					m.leave(s)
					s.joinAt = now.Add(time.Duration(5+m.conf.Away[0]+rand.IntN(m.conf.Away[1]-m.conf.Away[0]+1)) * time.Second)
				}
			}
			continue
		}
		if m.tokens < 1 || now.Before(s.joinAt) {
			continue
		}
		m.tokens--
		b := &bot{client: newClient(s.name, s.skin, s.version, s.ping, m.conf.ViewDistance), m: m, name: s.name, role: s.role, body: newBody(), slot: -1}
		b.k = m.kinds
		if err := m.ctx.Server.Simulate(b.SimulatedClient); err != nil {
			m.ctx.Log.Warn("a fake player can't join", "player", s.name, "err", err)
			m.drop(s)
			continue
		}
		s.bot, s.since, s.leaveAt = b, now, time.Time{}
		if m.conf.Online[1] > 0 {
			minutes := between(float64(m.conf.Online[0]), float64(m.conf.Online[1]))
			s.leaveAt = now.Add(time.Duration(max(0.5, minutes) * float64(time.Minute)))
		}
	}
}

func (m *manager) joined(p *server.Player) {
	if !p.Simulated() {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.seats[strings.ToLower(p.Name())]
	if s == nil || s.bot == nil || s.in {
		return
	}
	s.in, s.bot.p = true, p
	m.ctx.EveryFor(p, 1, s.bot.tick)
	m.place(s)
}

func (m *manager) place(s *seat) {
	b, w, near := s.bot, s.world, s.near
	w.Do(func() {
		at := w.SafeSpawn().Pos
		if near != nil {
			at = *near
		}
		a, d := rand.Float64()*2*math.Pi, 2+rand.Float64()*8
		to := w.SafeAt(server.Vec3{X: at.X + math.Cos(a)*d, Y: at.Y, Z: at.Z + math.Sin(a)*d})
		if math.Abs(to.Pos.Y-at.Y) > 8 {
			to.Pos = at
		}
		to.Yaw = rand.Float64() * 360
		b.p.Do(func() {
			b.home, b.settled = to.Pos, false
			b.p.Teleport(to)
		})
	})
}

func (m *manager) find(p *server.Player) *bot {
	if !p.Simulated() {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.seats[strings.ToLower(p.Name())]; s != nil && s.in && s.bot.p == p {
		return s.bot
	}
	return nil
}

func (m *manager) say(b *bot, to string) {
	if m.conf.ChatSeconds <= 0 || len(m.conf.Messages) == 0 {
		return
	}
	m.mu.Lock()
	quiet := time.Since(m.spoke).Seconds() < m.conf.ChatSeconds
	if !quiet {
		m.spoke = time.Now()
	}
	m.mu.Unlock()
	if quiet {
		return
	}
	text := m.conf.Messages[rand.IntN(len(m.conf.Messages))]
	text = strings.Join(strings.Fields(strings.ReplaceAll(text, "{name}", to)), " ")
	pk := protocol.NewTextPacket()
	pk.Type, pk.SourceName, pk.Message = protocol.TextPacket_TYPE_CHAT, b.name, text
	b.packets = append(b.packets, pk)
}

func (m *manager) list() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	places, doing, in := map[string]int{}, map[string]int{}, 0
	down, up, failed, rate := m.down, m.up, uint64(0), 0.0
	for _, s := range m.order {
		doing[s.role]++
		if s.bot == nil {
			continue
		}
		d, u := s.bot.Traffic()
		down, up, failed = down+d, up+u, failed+s.bot.failed.Load()
		rate += float64(d) / max(1, time.Since(s.since).Seconds())
		if s.in {
			in++
			if w := s.bot.p.World(); w != nil {
				places[w.Name()]++
			}
		}
	}
	count := func(m map[string]int) string {
		var out []string
		for _, k := range slices.Sorted(maps.Keys(m)) {
			out = append(out, fmt.Sprintf("%s %d", k, m[k]))
		}
		return strings.Join(out, ", ")
	}
	text := fmt.Sprintf("§a%d fake players, %d of them in the game", len(m.order), in)
	if in > 0 {
		text += fmt.Sprintf("\n§7Worlds: §f%s\n§7Behaviour: §f%s\n§7The server has sent §f%.1f MB§7, about §f%.0f KB§7 a second for each, and got §f%.1f MB\n§7Blocks to put back: §f%d",
			count(places), count(doing), float64(down)/1e6, rate/float64(in)/1e3, float64(up)/1e6, m.changes.count())
	}
	if failed > 0 {
		text += fmt.Sprintf("\n§cThe server was too slow for them %d times", failed)
	}
	return text
}
