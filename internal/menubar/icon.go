package menubar

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
)

// The menu bar icon is the robot from Code Factory.app's icon (packaging/AppIcon.svg), simplified to read at 18
// points: a head with two eyes and a mouth cut out of it, small ears, and an antenna. It carries two signals apart: the
// amber dot, bottom right, while something needs you, and the remote access indicator, radio waves off the antenna,
// while remote access is on (ADR 0003). Every icon is 36 pixels square (18 points @2x), drawn here in pixel units
// with each pixel sampled 4×4 for smooth edges.
const iconSize = 36

// A shape is a signed distance: negative inside, positive outside, in pixels. Growing a shape by d is subtracting d.
type shape func(x, y float64) float64

// roundRect is the rectangle from (x0,y0) to (x1,y1) with corners of radius r.
func roundRect(x0, y0, x1, y1, r float64) shape {
	cx, cy, hx, hy := (x0+x1)/2, (y0+y1)/2, (x1-x0)/2-r, (y1-y0)/2-r
	return func(x, y float64) float64 {
		dx, dy := math.Abs(x-cx)-hx, math.Abs(y-cy)-hy
		return math.Hypot(math.Max(dx, 0), math.Max(dy, 0)) + math.Min(math.Max(dx, dy), 0) - r
	}
}

// circle is the circle around (cx,cy) of radius r.
func circle(cx, cy, r float64) shape {
	return func(x, y float64) float64 { return math.Hypot(x-cx, y-cy) - r }
}

// ring is the band of width w around the circle about (cx,cy) of radius r: a circle less a smaller one.
func ring(cx, cy, r, w float64) shape {
	return func(x, y float64) float64 { return math.Abs(math.Hypot(x-cx, y-cy)-r) - w/2 }
}

// sector is s cut to the two wedges, left and right of (cx,cy), within angle a of level.
func sector(cx, cy, a float64, s shape) shape {
	return func(x, y float64) float64 {
		u, v := math.Abs(x-cx), math.Abs(y-cy)
		return math.Max(s(x, y), v*math.Cos(a)-u*math.Sin(a))
	}
}

// union is every point inside any of shapes.
func union(shapes ...shape) shape {
	return func(x, y float64) float64 {
		d := math.Inf(1)
		for _, s := range shapes {
			d = math.Min(d, s(x, y))
		}
		return d
	}
}

// drop moves the robot down from the top, to leave room above it for the remote indicator's waves.
const drop = 1.5

var (
	// The antenna's ball, which the remote indicator's waves come off.
	antennaBall       = [2]float64{18, 4.5 + drop}
	antennaBallRadius = 3.0
	// robot is the robot's outline: head, ears, and the antenna's stalk and ball.
	robot = union(
		roundRect(6, 11+drop, 30, 33+drop, 6),  // the head
		roundRect(3, 18+drop, 7, 27+drop, 1.5), // the ears, left and right
		roundRect(29, 18+drop, 33, 27+drop, 1.5),
		roundRect(16.75, 5+drop, 19.25, 12+drop, 0),               // the antenna's stalk
		circle(antennaBall[0], antennaBall[1], antennaBallRadius), // and its ball
	)
	// face is what is cut out of the head: two eyes and a mouth.
	face = union(
		roundRect(10.5, 16+drop, 15.5, 23+drop, 2.25),
		roundRect(20.5, 16+drop, 25.5, 23+drop, 2.25),
		roundRect(13, 26.5+drop, 23, 29+drop, 1.25),
	)
	// The needs-you dot, in the amber of the tab icon's badge (web/src/favicon.ts): about a third of the
	// icon wide, ringed in dark then white.
	dotCenter = [2]float64{29, 29}
	dot       = circle(dotCenter[0], dotCenter[1], 5)
	dotDark   = circle(dotCenter[0], dotCenter[1], 6)
	dotLight  = circle(dotCenter[0], dotCenter[1], 7)
	// The remote access indicator: the antenna broadcasting, two arcs on each side of the ball, robot-colored rather
	// than amber, so it never reads as "needs you". In the colored icon they are ringed in white, as the robot is
	// outlined. The arcs are rings around the ball cut to the sectors left and right of it, waveAngle either side of
	// level: wide enough to read as waves, narrow enough that the outer arc's white ring clears the canvas's top (by
	// most of a pixel) and the arcs clear the head below.
	waveRadii = [2]float64{7, 11}
	waveWidth = 2.0
	waveAngle = 17 * math.Pi / 180
	waves     = sector(antennaBall[0], antennaBall[1], waveAngle,
		union(ring(antennaBall[0], antennaBall[1], waveRadii[0], waveWidth),
			ring(antennaBall[0], antennaBall[1], waveRadii[1], waveWidth)))
	// wavesRing is the arcs grown by a pixel all round, their ends too.
	wavesRing shape = func(x, y float64) float64 { return waves(x, y) - 1 }
)

var (
	transparent = color.NRGBA{}
	black       = color.NRGBA{A: 255}
	white       = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	amber       = color.NRGBA{R: 0xf5, G: 0xa6, B: 0x23, A: 255}
	dotRing     = color.NRGBA{R: 0x1a, G: 0x1a, B: 0x1a, A: 255}
)

// iconKind is which icon shows: dotted while something needs you, remote while remote access is on.
type iconKind struct {
	dotted, remote bool
}

// plainIcon is the robot as a template image: black on transparent, which macOS tints for a light or dark menu bar.
func plainIcon() []byte { return iconFor(iconKind{}) }

// dottedIcon is the robot with the amber dot, shown while something needs you.
func dottedIcon() []byte { return iconFor(iconKind{dotted: true}) }

// iconFor draws k. Without the amber dot it is a template image: black on transparent, which macOS tints for a light
// or dark menu bar, the remote indicator's waves black like the robot. A template image can't hold color, so the dotted
// one is drawn as it is shown: a black robot with white eyes and mouth inside a white outline, which reads on a light
// menu bar and a dark one alike, whatever the appearance changes to while it shows; its waves are black ringed in
// white.
func iconFor(k iconKind) []byte {
	if !k.dotted {
		return render(func(x, y float64) color.NRGBA {
			if (robot(x, y) < 0 && face(x, y) >= 0) || (k.remote && waves(x, y) < 0) {
				return black
			}
			return transparent
		})
	}
	return render(func(x, y float64) color.NRGBA {
		switch {
		case dot(x, y) < 0:
			return amber
		case dotDark(x, y) < 0:
			return dotRing
		case dotLight(x, y) < 0:
			return white
		case k.remote && waves(x, y) < 0:
			return black
		case k.remote && wavesRing(x, y) < 0:
			return white
		case face(x, y) < 0 && robot(x, y) < 0:
			return white
		case robot(x, y) < 0:
			return black
		case robot(x, y) < 1.5:
			return white
		}
		return transparent
	})
}

// render draws paint, the color at each point, as a PNG: each pixel is the average of 4×4 samples.
func render(paint func(x, y float64) color.NRGBA) []byte {
	const samples = 4 // per pixel, across and down
	img := image.NewNRGBA(image.Rect(0, 0, iconSize, iconSize))
	for py := range iconSize {
		for px := range iconSize {
			var r, g, b, a int
			for sy := range samples {
				for sx := range samples {
					c := paint(float64(px)+(float64(sx)+0.5)/samples, float64(py)+(float64(sy)+0.5)/samples)
					r, g, b, a = r+int(c.R)*int(c.A), g+int(c.G)*int(c.A), b+int(c.B)*int(c.A), a+int(c.A)
				}
			}
			if a == 0 {
				continue
			}
			img.SetNRGBA(px, py, color.NRGBA{uint8(r / a), uint8(g / a), uint8(b / a), uint8(a / (samples * samples))})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

// iconSwitch picks the icon for the number of jobs waiting and whether remote access is on: the amber dot with any
// waiting, the remote indicator while remote is on. next says which, and whether to change it: only the first time
// and when the answer changes, not on every tick.
type iconSwitch struct {
	set  bool
	kind iconKind
}

func (s *iconSwitch) next(waiting int, remote bool) (k iconKind, change bool) {
	k = iconKind{dotted: waiting > 0, remote: remote}
	change = !s.set || k != s.kind
	s.set, s.kind = true, k
	return k, change
}
