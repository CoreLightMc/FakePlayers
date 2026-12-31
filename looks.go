package fakeplayers

import (
	"fmt"
	"math/rand/v2"

	"corelight/server"
)

var (
	firstWords = []string{"Pixel", "Shadow", "Crafty", "Lucky", "Silent", "Frosty", "Turbo", "Mighty", "Sunny", "Rusty", "Sneaky", "Cosmic", "Happy", "Night", "Stone",
		"Iron", "Swift", "Tiny", "Wild", "Epic"}
	lastWords = []string{"Fox", "Wolf", "Miner", "Panda", "Tiger", "Ninja", "Knight", "Bear", "Hawk", "Otter", "Rider", "Hunter", "Koala", "Raven", "Gamer", "Shark",
		"Lynx", "Moose"}
)

func newName() string {
	n := firstWords[rand.IntN(len(firstWords))] + lastWords[rand.IntN(len(lastWords))]
	if rand.IntN(5) > 0 {
		n += fmt.Sprint(rand.IntN(999))
	}
	return n
}

func newSkin() (*server.Skin, error) {
	const size = 64
	pixels := make([]byte, size*size*4)
	type colour [3]int
	paint := func(x0, y0, x1, y1 int, c colour) {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				shade := rand.IntN(13) - 6
				for i, v := range c {
					pixels[(y*size+x)*4+i] = byte(max(0, min(255, v+shade)))
				}
				pixels[(y*size+x)*4+3] = 255
			}
		}
	}
	skins := []colour{{241, 194, 160}, {224, 172, 130}, {198, 134, 86}, {141, 85, 48}, {92, 58, 36}}
	hairs := []colour{{40, 28, 20}, {92, 60, 30}, {190, 150, 70}, {150, 60, 30}, {110, 110, 115}}
	random := func() colour { return colour{40 + rand.IntN(180), 40 + rand.IntN(180), 40 + rand.IntN(180)} }
	skin, hair, shirt, trousers := skins[rand.IntN(len(skins))], hairs[rand.IntN(len(hairs))], random(), random()
	paint(0, 0, 32, 16, skin)
	paint(8, 0, 16, 8, hair)
	paint(0, 8, 32, 11, hair)
	paint(24, 8, 32, 14, hair)
	paint(9, 12, 11, 13, colour{250, 250, 250})
	paint(13, 12, 15, 13, colour{250, 250, 250})
	paint(10, 12, 11, 13, colour{40, 60, 140})
	paint(13, 12, 14, 13, colour{40, 60, 140})
	paint(11, 14, 13, 15, colour{150, 80, 70})
	paint(16, 16, 40, 32, shirt)
	for _, arm := range [][2]int{{40, 16}, {32, 48}} {
		paint(arm[0], arm[1], arm[0]+16, arm[1]+16, skin)
		paint(arm[0], arm[1]+4, arm[0]+16, arm[1]+9, shirt)
	}
	for _, leg := range [][2]int{{0, 16}, {16, 48}} {
		paint(leg[0], leg[1], leg[0]+16, leg[1]+16, trousers)
		paint(leg[0], leg[1]+13, leg[0]+16, leg[1]+16, colour{50, 50, 55})
	}
	return server.NewSkin(fmt.Sprintf("fake%d", rand.Uint64()), size, size, pixels, "", "")
}
