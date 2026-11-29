package ui

import (
	"math"
	"time"

	native "github.com/egoist/mygo/ui"
)

const sceneWidth float32 = 280
const sceneHeight float32 = 192

// sceneColors keeps the illustration on the brand's graphite tile in both
// appearances; the canvas around it, the floating cards and their hues
// follow the page palette.
type sceneColors struct {
	tileTop, tileBottom, raised, quiet, rim native.Color
	green, mint, deepGreen                  native.Color
	blue, violet, amber, rose               native.Color
	chip, chipLine, shadow                  native.Color
	chipBlue, chipViolet, chipAmber         native.Color
	chipRose, chipGreen                     native.Color
	canvas, outline                         native.Color
	glow                                    float32
	highContrast                            bool
}

func illustrationColors(p palette, preferences native.Preferences) sceneColors {
	colors := sceneColors{
		tileTop: native.Hex("#3A3F45"), tileBottom: native.Hex("#18191C"), raised: native.Hex("#4B5159"),
		rim:   native.Hex("#FFFFFF").Alpha(.10),
		green: darkPalette.accent, mint: native.Hex("#B9F6D0"), deepGreen: native.Hex("#17A848"),
		blue: darkPalette.blue, violet: darkPalette.violet, amber: darkPalette.amber, rose: darkPalette.rose,
		chip: native.Hex("#FFFFFF"), chipLine: native.Hex("#E3E6EA"), shadow: native.Hex("#000000").Alpha(.20),
		chipBlue: p.blue, chipViolet: p.violet, chipAmber: p.amber, chipRose: p.rose, chipGreen: p.accent,
		canvas: p.canvas, outline: p.canvas.Mix(native.Hex("#1C1C1E"), .17), glow: .16,
	}
	if p.text == darkPalette.text {
		colors.tileTop, colors.tileBottom, colors.raised = native.Hex("#454A51"), native.Hex("#26282C"), native.Hex("#5A6069")
		colors.rim = native.Hex("#FFFFFF").Alpha(.09)
		colors.chip, colors.chipLine, colors.shadow = native.Hex("#303135"), native.Hex("#46484E"), native.Hex("#000000").Alpha(.50)
		colors.glow = .13
	}
	colors.quiet = colors.tileBottom.Mix(colors.green, .30)
	if preferences.HighContrast {
		c := p.canvas
		c.A = 255
		colors.tileTop, colors.tileBottom, colors.raised, colors.quiet, colors.chip = c, c, c, c, c
		colors.rim, colors.shadow = native.Transparent, native.Transparent
		colors.green, colors.mint, colors.deepGreen, colors.outline, colors.chipLine = p.text, p.text, p.text, p.text, p.text
		colors.blue, colors.violet, colors.amber, colors.rose = p.text, p.text, p.text, p.text
		colors.chipBlue, colors.chipViolet, colors.chipAmber, colors.chipRose, colors.chipGreen = p.text, p.text, p.text, p.text, p.text
		colors.glow = 0
		colors.highContrast = true
	}
	return colors
}

// Hover settles with a small overshoot so the layers feel springy; entry
// draws the strokes in once. Both are finite and skipped for reduced motion.
var sceneHover = native.Animation{Duration: 520 * time.Millisecond, Ease: easeOutBack}
var sceneDraw = native.Animation{Duration: 820 * time.Millisecond, Ease: native.EaseOut}

func easeOutBack(t float32) float32 {
	const c1 = 1.35
	u := t - 1
	return 1 + (c1+1)*u*u*u + c1*u*u
}

// sceneIllustration owns finite UI animation only; drawing has no state, file
// access, goroutine or timer. Changing the scene key cannot reuse another page's
// hover state.
func (a *app) sceneIllustration(c *native.Context, symbol string, width, height float32) {
	a.sceneBox(c, symbol, native.Box(c.Key("scene-"+symbol)).Size(width, height).Shrink(0))
}

func (a *app) sceneBox(c *native.Context, symbol string, scene native.Element) {
	preferences := c.Preferences()
	colors := illustrationColors(a.palette, preferences)
	scene.Label("整理主题插画")
	depth, draw := float32(0), float32(1)
	if !preferences.ReduceMotion {
		if scene.Hovered() {
			depth = 1
		}
		depth = scene.AnimateTo("scene-depth", depth, sceneHover)
		entered := native.Local(scene, "scene-entered", func() bool { return false })
		if !*entered {
			scene.Jump("scene-draw", 0)
			*entered = true
		}
		draw = scene.AnimateTo("scene-draw", 1, sceneDraw)
		scene.Transition(native.ElementTransition{Enter: &native.Motion{Opacity: 0, Scale: .94, Y: 8}, Duration: 420 * time.Millisecond})
	}
	scene.Draw(func(g *native.Painter, bounds native.Rect) {
		drawSceneIllustration(g, bounds, symbol, colors, depth, draw)
	})
}

type scenePen struct {
	g         *native.Painter
	s, ox, oy float32
	c         sceneColors
	// sin and cos turn points around (rx, ry) in scene units, for parts
	// drawn at an angle without a painter transform.
	sin, cos, rx, ry float32
}

func (p scenePen) rotated(degrees, x, y float32) scenePen {
	sin, cos := math.Sincos(float64(degrees) * math.Pi / 180)
	p.sin, p.cos, p.rx, p.ry = float32(sin), float32(cos), x, y
	return p
}

func (p scenePen) rect(x, y, w, h float32) native.Rect {
	return native.Rect{X: p.ox + x*p.s, Y: p.oy + y*p.s, W: w * p.s, H: h * p.s}
}

func (p scenePen) pt(x, y float32) (float32, float32) {
	if p.sin != 0 {
		dx, dy := x-p.rx, y-p.ry
		x, y = p.rx+dx*p.cos-dy*p.sin, p.ry+dx*p.sin+dy*p.cos
	}
	return p.ox + x*p.s, p.oy + y*p.s
}

func (p scenePen) fill(x, y, w, h, r float32, color native.Color) {
	p.g.Fill(p.rect(x, y, w, h), color, r*p.s)
}

func (p scenePen) outline(x, y, w, h, r float32) {
	if p.c.highContrast {
		p.g.Stroke(p.rect(x, y, w, h), p.c.outline, r*p.s, 2*p.s)
	}
}

func (p scenePen) gradient(x, y, w, h, r float32, from, to native.Color, angle float32) {
	if p.c.highContrast {
		p.g.Fill(p.rect(x, y, w, h), from, r*p.s)
		return
	}
	p.g.FillGradient(p.rect(x, y, w, h), native.LinearGradient{From: from, To: to, Angle: angle, Oklab: true}, r*p.s)
}

func (p scenePen) greenFill(x, y, w, h, r float32) {
	p.gradient(x, y, w, h, r, p.c.mint, p.c.deepGreen, 200)
	p.outline(x, y, w, h, r)
}

func (p scenePen) hueFill(x, y, w, h, r float32, hue native.Color) {
	p.gradient(x, y, w, h, r, hue, hue.Mix(p.c.tileBottom, .38), 180)
	p.outline(x, y, w, h, r)
}

func (p scenePen) dot(x, y, r float32, color native.Color) {
	if r <= 0 {
		return
	}
	cx, cy := p.pt(x, y)
	p.g.Fill(native.Rect{X: cx - r*p.s, Y: cy - r*p.s, W: r * 2 * p.s, H: r * 2 * p.s}, color, r*p.s)
}

func (p scenePen) path(points ...float32) *native.Path {
	var path native.Path
	for i := 0; i+1 < len(points); i += 2 {
		x, y := p.pt(points[i], points[i+1])
		if i == 0 {
			path.MoveTo(x, y)
		} else {
			path.LineTo(x, y)
		}
	}
	return &path
}

func (p scenePen) line(x1, y1, x2, y2, weight float32, color native.Color) {
	p.g.StrokePath(p.path(x1, y1, x2, y2), weight*p.s, color)
}

func (p scenePen) strokeGreen(path *native.Path, weight float32) {
	if p.c.highContrast {
		p.g.StrokePath(path, weight*p.s, p.c.green)
		return
	}
	p.g.StrokePathGradient(path, weight*p.s, native.LinearGradient{From: p.c.deepGreen, To: p.c.mint, Angle: 50, Oklab: true})
}

func (p scenePen) fillPath(path *native.Path, from, to native.Color, angle float32) {
	if p.c.highContrast {
		p.g.FillPath(path, p.c.canvas)
		p.g.StrokePath(path, 2*p.s, p.c.outline)
		return
	}
	p.g.FillPathGradient(path, native.LinearGradient{From: from, To: to, Angle: angle, Oklab: true})
}

// curve strokes a quadratic sweep, trimmed to draw for the entry motion.
func (p scenePen) curve(x1, y1, cx, cy, x2, y2, weight, draw float32) {
	if draw <= 0 {
		return
	}
	var path native.Path
	path.MoveTo(p.pt(x1, y1))
	c1x, c1y := p.pt(x1+(cx-x1)*2/3, y1+(cy-y1)*2/3)
	c2x, c2y := p.pt(x2+(cx-x2)*2/3, y2+(cy-y2)*2/3)
	ex, ey := p.pt(x2, y2)
	path.CubeTo(c1x, c1y, c2x, c2y, ex, ey)
	if draw < 1 {
		path.Trim(0, draw)
	}
	p.strokeGreen(&path, weight)
}

func (p scenePen) shadow(x, y, w, h, r, lift float32) {
	if p.c.shadow.A == 0 {
		return
	}
	p.g.Shadow(p.rect(x, y, w, h), r*p.s, 0, (7+lift)*p.s, (20+lift*2)*p.s, -3*p.s, p.c.shadow)
}

// floorShadow is a soft contact ellipse for shapes that are not boxes.
func (p scenePen) floorShadow(cx, cy, w, spread float32) {
	if p.c.shadow.A == 0 {
		return
	}
	x, y := p.pt(cx, cy)
	p.g.Transform(native.Scaling(1, .22), x, y, func() {
		p.g.FillRadialGradient(p.rect(cx-w/2-spread, cy-w/2-spread, w+spread*2, w+spread*2), native.RadialGradient{
			Stops: []native.GradientStop{{Color: p.c.shadow.Alpha(.8), At: 0}, {Color: p.c.shadow.Alpha(.3), At: .5}, {Color: p.c.shadow.Alpha(0), At: 1}},
		}, (w/2+spread)*p.s)
	})
}

func (p scenePen) glow(cx, cy, radius, strength float32) {
	if p.c.glow == 0 {
		return
	}
	a := p.c.glow * strength
	p.g.FillRadialGradient(p.rect(cx-radius, cy-radius, radius*2, radius*2), native.RadialGradient{
		Stops: []native.GradientStop{{Color: p.c.green.Alpha(a), At: 0}, {Color: p.c.green.Alpha(a * .62), At: .25}, {Color: p.c.green.Alpha(a * .28), At: .5}, {Color: p.c.green.Alpha(a * .08), At: .75}, {Color: p.c.green.Alpha(a * .015), At: .92}, {Color: p.c.green.Alpha(0), At: 1}},
	}, radius*p.s)
}

// tile is the brand's graphite squircle with a quiet rim highlight.
func (p scenePen) tile(x, y, w, h, r, lift float32) {
	p.shadow(x, y, w, h, r, lift)
	p.gradient(x, y, w, h, r, p.c.tileTop, p.c.tileBottom, 180)
	if p.c.rim.A > 0 {
		p.g.Stroke(p.rect(x, y, w, h), p.c.rim, r*p.s, 1*p.s)
	}
	p.outline(x, y, w, h, r)
}

// chip is a small floating card: a hue badge and two text lines.
func (p scenePen) chip(x, y, w, h float32, hue native.Color) {
	r := h * .32
	if p.c.shadow.A > 0 {
		p.g.Shadow(p.rect(x, y, w, h), r*p.s, 0, 4*p.s, 12*p.s, -2*p.s, p.c.shadow.Alpha(.7))
	}
	p.fill(x, y, w, h, r, p.c.chip)
	p.outline(x, y, w, h, r)
	b := h - 12
	if p.c.highContrast {
		p.g.Stroke(p.rect(x+6, y+6, b, b), hue, b*.32*p.s, 2*p.s)
	} else {
		p.fill(x+6, y+6, b, b, b*.32, p.c.chip.Mix(hue, .20))
	}
	p.dot(x+6+b/2, y+6+b/2, b*.2, hue)
	lw := w - b - 22
	p.fill(x+b+13, y+h*.30, lw, 4, 2, p.c.chipLine)
	p.fill(x+b+13, y+h*.58, lw*.62, 4, 2, p.c.chipLine)
}

// star draws a four-point sparkle rotated by angle degrees.
func (p scenePen) star(cx, cy, size, angle float32, color native.Color) {
	if size <= 0 {
		return
	}
	sin, cos := math.Sincos(float64(angle) * math.Pi / 180)
	at := func(dx, dy float32) (float32, float32) {
		return p.pt(cx+dx*float32(cos)-dy*float32(sin), cy+dx*float32(sin)+dy*float32(cos))
	}
	tips := [5][2]float32{{0, -1}, {1, 0}, {0, 1}, {-1, 0}, {0, -1}}
	var path native.Path
	path.MoveTo(at(0, -size))
	for i := 0; i < 4; i++ {
		a, b := tips[i], tips[i+1]
		c1x, c1y := at((a[0]*.26+b[0]*.09)*size, (a[1]*.26+b[1]*.09)*size)
		c2x, c2y := at((a[0]*.09+b[0]*.26)*size, (a[1]*.09+b[1]*.26)*size)
		ex, ey := at(b[0]*size, b[1]*size)
		path.CubeTo(c1x, c1y, c2x, c2y, ex, ey)
	}
	path.Close()
	p.g.FillPath(&path, color)
}

// trail throws the mark's four particles off towards the upper right.
func (p scenePen) trail(x, y, depth, draw float32) {
	grow := max(0, min(1, (draw-.55)/.45))
	for i, particle := range []struct{ radius, opacity float32 }{{5, 1}, {3.6, .72}, {2.4, .46}, {1.4, .22}} {
		color := p.c.green.Alpha(particle.opacity)
		if p.c.highContrast {
			color = p.c.green
		}
		f := float32(i)
		p.dot(x+f*12+depth*(f+1)*1.6, y-f*8-depth*(f+1)*1.4, particle.radius*grow, color)
	}
}

// sweepMark draws the logo's tapered stroke inside a size by size square,
// wiped in from the lower left as draw grows.
func (p scenePen) sweepMark(x, y, size, depth, draw float32) {
	m := func(v float32) float32 { return v / 1024 * size }
	mk := func(points ...float32) *native.Path {
		var path native.Path
		for i := 0; i+1 < len(points); i += 2 {
			points[i], points[i+1] = x+m(points[i]), y+m(points[i+1])
		}
		path.MoveTo(p.pt(points[0], points[1]))
		for i := 2; i+5 < len(points); i += 6 {
			c1x, c1y := p.pt(points[i], points[i+1])
			c2x, c2y := p.pt(points[i+2], points[i+3])
			ex, ey := p.pt(points[i+4], points[i+5])
			path.CubeTo(c1x, c1y, c2x, c2y, ex, ey)
		}
		path.Close()
		return &path
	}
	quad := func(x0, y0, cx, cy, x1, y1 float32) []float32 {
		return []float32{x0 + (cx-x0)*2/3, y0 + (cy-y0)*2/3, x1 + (cx-x1)*2/3, y1 + (cy-y1)*2/3, x1, y1}
	}
	main := append([]float32{253, 719}, quad(253, 719, 410, 470, 770, 300)...)
	main = append(main, quad(770, 300, 460, 540, 327, 765)...)
	main = append(main, 296, 815, 222, 769, 253, 719)
	bristle := append([]float32{388, 820}, quad(388, 820, 528, 652, 748, 506)...)
	bristle = append(bristle, quad(748, 506, 556, 676, 428, 846)...)
	bristle = append(bristle, 409, 872, 369, 846, 388, 820)
	reveal := func() {
		if p.c.highContrast {
			p.g.FillPath(mk(bristle...), p.c.green)
			p.g.FillPath(mk(main...), p.c.green)
			return
		}
		p.g.FillPathGradient(mk(bristle...), native.LinearGradient{From: p.c.green.Alpha(.7), To: p.c.mint.Alpha(.12), Angle: 50})
		p.g.FillPathGradient(mk(main...), native.LinearGradient{From: p.c.deepGreen, To: p.c.mint, Angle: 50, Oklab: true})
	}
	if draw < 1 {
		p.g.Clip(p.rect(x, y-size*.1, size*draw*1.05, size*1.2), 0, reveal)
	} else {
		reveal()
	}
	grow := max(0, min(1, (draw-.6)/.4))
	p.star(x+m(812)+depth*3, y+m(246)-depth*3, m(78)*(1+depth*.28)*grow, depth*35, p.c.mint)
	for _, particle := range []struct{ x, y, r, opacity float32 }{{882, 362, 17, .92}, {926, 418, 10, .55}, {700, 206, 11, .65}, {642, 164, 6, .32}} {
		color := p.c.tileBottom.Mix(p.c.green, particle.opacity)
		if p.c.highContrast {
			color = p.c.green
		}
		dx, dy := (particle.x-700)/1024*depth*10, (particle.y-300)/1024*depth*10
		p.dot(x+m(particle.x)+dx, y+m(particle.y)+dy, m(particle.r)*grow, color)
	}
}

func drawSceneIllustration(g *native.Painter, bounds native.Rect, symbol string, colors sceneColors, depth, draw float32) {
	scale := min(bounds.W/sceneWidth, bounds.H/sceneHeight)
	p := scenePen{g: g, s: scale, ox: bounds.X + (bounds.W-sceneWidth*scale)/2, oy: bounds.Y + (bounds.H-sceneHeight*scale)/2, c: colors}
	c := colors
	lift := depth * 6
	spread := depth * 4
	slide := (1 - draw) * 12
	p.glow(140, 94, 112, 1+depth*.45)
	tx, ty := float32(78), 28-lift
	switch symbol {
	case "hero":
		p.chip(26-depth*8-slide, 42-depth*4, 84, 30, c.chipBlue)
		p.chip(14-depth*12-slide*1.4, 84, 98, 30, c.chipAmber)
		p.chip(34-depth*6-slide*1.8, 126+depth*4, 78, 28, c.chipRose)
		p.tile(134, 30-lift, 120, 120, 31, lift)
		p.sweepMark(140, 36-lift, 108, depth, draw)
		p.star(122-depth*4, 30-depth*5, 6*(1+depth*.3), depth*40, c.chipGreen)
		p.star(262+depth*3, 160+depth*2, 4.5, -depth*30, c.chipGreen.Alpha(.7))
		return
	case "deep-clean":
		p.tile(tx, ty, 124, 124, 32, lift)
		for i, layer := range []struct{ y, move float32 }{{116, 6}, {92, 0}, {68, -9}} {
			y := layer.y - lift + depth*layer.move - (1-draw)*float32(i)*10
			diamond := p.path(140, y-22, 186, y, 140, y+22, 94, y)
			diamond.Close()
			switch i {
			case 0:
				p.fillPath(diamond, c.raised, c.raised.Mix(c.tileBottom, .4), 180)
			case 1:
				p.fillPath(diamond, c.quiet.Mix(c.raised, .3), c.quiet, 180)
			default:
				p.fillPath(diamond, c.mint, c.deepGreen, 200)
			}
		}
		p.chip(184+depth*10+slide, 30-depth*6, 66, 28, c.chipAmber)
		p.trail(212, 142-lift, depth, draw)
	case "apps":
		p.tile(tx, ty, 124, 124, 32, lift)
		hues := []native.Color{native.Transparent, c.blue, c.violet, c.amber}
		for i := 0; i < 4; i++ {
			row, col := float32(i/2), float32(i%2)
			stagger := max(0, min(1, draw*1.6-float32(i)*.2))
			x := 96 + col*52 + (col*2-1)*spread
			y := 46 + row*52 - lift + (row*2-1)*spread + (1-stagger)*10
			if i == 0 {
				p.greenFill(x, y, 36, 36, 11)
			} else {
				p.hueFill(x, y, 36, 36, 11, hues[i])
			}
			p.fill(x+9, y+7, 18, 3, 1.5, native.Hex("#FFFFFF").Alpha(.22))
		}
		p.chip(170+depth*10+slide, 128+depth*4, 80, 30, c.chipRose)
		p.trail(214, 60-lift, depth, draw)
	case "space":
		p.tile(tx, ty, 124, 124, 32, lift)
		grow := .4 + .6*draw
		p.greenFill(94-spread*.5, 44-lift, 54, 92*grow, 12)
		p.hueFill(154+spread*.5, 44-lift-spread*.4, 32, 40*grow, 9, c.blue)
		p.hueFill(154+spread*.5, 44+44*grow-lift, 32, 24*grow, 8, c.violet)
		p.hueFill(154+spread*.5, 44+72*grow-lift+spread*.4, 32, 20*grow, 7, c.amber)
		p.chip(24-depth*10-slide, 34-depth*4, 72, 28, c.chipBlue)
		p.trail(212, 66-lift, depth, draw)
	case "code":
		p.tile(tx-6, ty+4, 136, 116, 28, lift)
		for i, hue := range []native.Color{c.rose, c.amber, c.green} {
			p.dot(96+float32(i)*12, 46-lift, 4, hue)
		}
		p.fill(tx-6, 58-lift, 136, 1, 0, c.raised.Alpha(.6))
		for i, row := range []struct{ indent, a, b float32 }{{0, 18, 42}, {12, 26, 30}, {12, 14, 48}, {0, 22, 0}} {
			y := 74 + float32(i)*16 - lift
			x := 94 + row.indent + float32(i%2)*spread*.6
			wa, wb := row.a*draw, row.b*draw
			p.fill(x, y, wa, 6, 3, []native.Color{c.violet, c.blue, c.amber, c.green}[i])
			if wb > 0 {
				p.fill(x+wa+6, y, wb, 6, 3, c.raised)
			}
		}
		p.fill(168+spread, 122-lift, 3, 12, 1.5, c.green)
		p.chip(180+depth*10+slide, 104+depth*4, 74, 30, c.chipViolet)
		p.star(232+depth*4, 38-depth*6, 8*(1+depth*.3), depth*45, c.chipViolet)
		p.star(214, 58-depth*3, 4, -depth*30, c.chipViolet.Alpha(.6))
	case "disk":
		p.tile(tx-8, ty+8, 140, 112, 30, lift)
		cx, cy := float32(140), 90-lift
		arc := func(from, to float32) *native.Path {
			var path native.Path
			const steps = 48
			for i := 0; i <= steps; i++ {
				angle := float64(from+(to-from)*float32(i)/steps) * math.Pi / 180
				x, y := p.pt(cx+34*float32(math.Cos(angle)), cy+34*float32(math.Sin(angle)))
				if i == 0 {
					path.MoveTo(x, y)
				} else {
					path.LineTo(x, y)
				}
			}
			return &path
		}
		p.g.StrokePath(arc(135, 405), 8*p.s, c.raised)
		if fill := (.58 + depth*.14) * draw; fill > 0 {
			p.strokeGreen(arc(135, 135+270*fill), 8)
		}
		p.dot(cx, cy, 9, c.raised)
		p.dot(cx, cy, 4, c.mint)
		p.fill(120, 128-lift, 40, 5, 2.5, c.raised)
		p.chip(26-depth*10-slide, 112+depth*4, 76, 30, c.chipBlue)
		p.trail(214, 70-lift, depth, draw)
	case "large", "file":
		p.shadow(92, 22-lift, 96, 134, 20, lift)
		var body native.Path
		x0, y0 := p.pt(92, 22-lift)
		x1, _ := p.pt(188, 22-lift)
		_, y1 := p.pt(92, 156-lift)
		r := 20 * p.s
		body.MoveTo(x0+r, y0)
		body.LineTo(x1-30*p.s, y0)
		body.LineTo(x1, y0+30*p.s)
		body.LineTo(x1, y1-r)
		body.QuadTo(x1, y1, x1-r, y1)
		body.LineTo(x0+r, y1)
		body.QuadTo(x0, y1, x0, y1-r)
		body.LineTo(x0, y0+r)
		body.QuadTo(x0, y0, x0+r, y0)
		body.Close()
		p.fillPath(&body, c.tileTop, c.tileBottom, 180)
		if c.rim.A > 0 {
			p.g.StrokePath(&body, 1*p.s, c.rim)
		}
		fold := p.path(158, 22-lift, 158, 46-lift, 164, 52-lift, 188, 52-lift)
		fold.Close()
		p.fillPath(fold, c.raised, c.raised.Mix(c.tileTop, .5), 135)
		p.fill(108, 44-lift, 38, 6, 3, c.raised)
		p.fill(108, 58-lift, 26, 5, 2.5, c.raised.Mix(c.tileBottom, .4))
		if symbol == "large" {
			for i, h := range []float32{26, 44, 64} {
				hh := h*draw + depth*float32(i+1)*4
				p.greenFill(110+float32(i)*24, 142-lift-hh, 16, hh, 6)
			}
			p.chip(178+depth*10+slide, 36-depth*6, 72, 28, c.chipAmber)
			p.trail(208, 96-lift, depth, draw)
		} else {
			p.fill(108, 76-lift, 64, 5, 2.5, c.raised)
			p.fill(108, 90-lift, 48, 5, 2.5, c.raised)
			p.curve(108, 140-lift, 128, 112-lift, 172, 96-lift-depth*4, 7, draw)
			p.chip(176+depth*10+slide, 110+depth*4, 74, 28, c.chipViolet)
			p.trail(206, 78-lift, depth, draw)
		}
	case "folder":
		p.shadow(74, 52-lift, 132, 102, 26, lift)
		p.gradient(80, 38-lift, 58, 30, 12, c.raised, c.tileTop, 180)
		p.outline(80, 38-lift, 58, 30, 12)
		paperY := 44 - lift - depth*12 + (1-draw)*16
		p.fill(98, paperY, 84, 60, 10, c.chip.Mix(c.tileTop, .12))
		p.outline(98, paperY, 84, 60, 10)
		p.fill(108, paperY+10, 40, 4, 2, c.chipLine)
		p.fill(108, paperY+20, 56, 4, 2, c.chipLine)
		p.gradient(74, 60-lift, 132, 94, 24, c.tileTop, c.tileBottom, 180)
		if c.rim.A > 0 {
			p.g.Stroke(p.rect(74, 60-lift, 132, 94), c.rim, 24*p.s, 1*p.s)
		}
		p.outline(74, 60-lift, 132, 94, 24)
		p.curve(96, 136-lift, 126, 104-lift, 182, 84-lift-depth*4, 8, draw)
		p.chip(186+depth*10+slide, 118+depth*4, 66, 28, c.chipRose)
		p.trail(212, 66-lift, depth, draw)
	case "package":
		p.floorShadow(140, 150, 96, 6)
		top := 74 - lift - depth*8
		left := p.path(90, 76-lift, 140, 100-lift, 140, 150-lift, 90, 126-lift)
		left.Close()
		right := p.path(140, 100-lift, 190, 76-lift, 190, 126-lift, 140, 150-lift)
		right.Close()
		p.fillPath(left, c.tileTop, c.tileBottom, 180)
		p.fillPath(right, c.tileBottom.Mix(c.tileTop, .35), c.tileBottom, 180)
		lid := p.path(140, top-26, 192, top, 140, top+26, 88, top)
		lid.Close()
		p.fillPath(lid, c.raised, c.tileTop, 180)
		tape := p.path(113, top-13, 165, top+13)
		tape.Cap(native.RoundCap)
		p.strokeGreen(tape, 7)
		if draw > 0 {
			label := p.path(152, 116-lift, 176, 104-lift)
			label.Trim(0, draw)
			p.strokeGreen(label, 5)
		}
		p.chip(24-depth*10-slide, 40-depth*4, 72, 28, c.chipAmber)
		p.trail(212, 52-lift-depth*4, depth, draw)
	case "launch":
		p.tile(tx, ty, 124, 124, 34, lift)
		ry := 88 - lift - depth*6
		func(p scenePen) {
			flame := p.path(132, ry+26, 148, ry+26)
			fx, fy := p.pt(140, ry+48+depth*12)
			flame.QuadTo(fx+2*p.s, fy-8*p.s, fx, fy)
			ax, ay := p.pt(132, ry+26)
			flame.QuadTo(fx-2*p.s, fy-8*p.s, ax, ay)
			flame.Close()
			p.fillPath(flame, c.amber, c.rose, 180)
			for _, side := range []float32{-1, 1} {
				fin := p.path(140+side*10, ry+8, 140+side*22, ry+24, 140+side*20, ry+30, 140+side*8, ry+24)
				fin.Close()
				p.fillPath(fin, c.raised, c.raised.Mix(c.tileBottom, .4), 180)
			}
			var body native.Path
			body.MoveTo(p.pt(140, ry-40))
			c1x, c1y := p.pt(156, ry-28)
			c2x, c2y := p.pt(158, ry+6)
			ex, ey := p.pt(152, ry+26)
			body.CubeTo(c1x, c1y, c2x, c2y, ex, ey)
			body.LineTo(p.pt(128, ry+26))
			c1x, c1y = p.pt(122, ry+6)
			c2x, c2y = p.pt(124, ry-28)
			ex, ey = p.pt(140, ry-40)
			body.CubeTo(c1x, c1y, c2x, c2y, ex, ey)
			body.Close()
			p.fillPath(&body, native.Hex("#F4F6F8"), native.Hex("#C3C9D0"), 90)
			p.dot(140, ry-10, 8, c.tileBottom)
			p.dot(140, ry-10, 5, c.blue)
		}(p.rotated(38, 140, ry))
		for i := 0; i < 3; i++ {
			f := float32(i)
			p.dot(108-f*10-depth*f*3, 124-lift+f*7+depth*f*2, (4-f)*draw, c.raised.Mix(c.tileBottom, f*.25))
		}
		p.chip(180+depth*10+slide, 116+depth*4, 72, 28, c.chipAmber)
		p.star(226+depth*4, 40-depth*6, 7*(1+depth*.3), depth*40, c.chipAmber)
	case "copy":
		p.tile(84-spread*1.5, 30-lift, 86, 104, 22, lift)
		p.fill(98-spread*1.5, 48-lift, 40, 5, 2.5, c.raised)
		p.fill(98-spread*1.5, 60-lift, 28, 5, 2.5, c.raised)
		fx, fy := 116+spread*1.5, 56-lift*.4
		p.tile(fx, fy, 86, 104, 22, lift*.6)
		p.fill(fx+14, fy+20, 44, 5, 2.5, c.raised)
		p.fill(fx+14, fy+32, 30, 5, 2.5, c.raised)
		p.fill(fx+14, fy+44, 52, 5, 2.5, c.raised.Mix(c.tileBottom, .4))
		bx, by := fx+70, fy+86
		p.shadow(bx-15, by-15, 30, 30, 15, 0)
		p.greenFill(bx-15, by-15, 30, 30, 15)
		check := p.path(bx-7, by, bx-2, by+5, bx+7, by-5)
		if draw < 1 {
			check.Trim(0, draw)
		}
		p.g.StrokePath(check, 3.2*p.s, native.Hex("#FFFFFF"))
		if c.highContrast {
			p.g.StrokePath(check, 3.2*p.s, c.green)
		}
		p.trail(214, 48-lift, depth, draw)
	case "clock":
		p.shadow(80, 30-lift, 120, 120, 60, lift)
		p.gradient(80, 30-lift, 120, 120, 60, c.tileTop, c.tileBottom, 180)
		if c.rim.A > 0 {
			p.g.Stroke(p.rect(80, 30-lift, 120, 120), c.rim, 60*p.s, 1*p.s)
		}
		p.outline(80, 30-lift, 120, 120, 60)
		cx, cy := float32(140), 90-lift
		for i := 0; i < 12; i++ {
			angle := float64(i) * math.Pi / 6
			inner, outer := float32(40), float32(46)
			if i%3 == 0 {
				inner = 36
			}
			sx, sy := float32(math.Sin(angle)), -float32(math.Cos(angle))
			p.line(cx+sx*inner, cy+sy*inner, cx+sx*outer, cy+sy*outer, 2.4, c.raised)
		}
		minute := float64(-150+draw*90+depth*45) * math.Pi / 180
		p.line(cx, cy, cx+20*float32(math.Sin(-2.2)), cy-20*float32(math.Cos(-2.2)), 5, c.raised)
		hand := p.path(cx, cy, cx+32*float32(math.Sin(minute+math.Pi)), cy-32*float32(math.Cos(minute+math.Pi)))
		p.strokeGreen(hand, 5)
		p.dot(cx, cy, 6, c.mint)
		p.chip(180+depth*10+slide, 116+depth*4, 72, 28, c.chipRose)
		p.trail(212, 52-lift, depth, draw)
	case "trash":
		p.shadow(96, 62-lift, 88, 92, 20, lift)
		p.gradient(96, 62-lift, 88, 92, 20, c.tileTop, c.tileBottom, 180)
		if c.rim.A > 0 {
			p.g.Stroke(p.rect(96, 62-lift, 88, 92), c.rim, 20*p.s, 1*p.s)
		}
		p.outline(96, 62-lift, 88, 92, 20)
		for _, x := range []float32{122, 140, 158} {
			p.line(x, 80-lift, x, 128-lift, 4, c.raised.Mix(c.tileBottom, .2))
		}
		lx, ly := p.pt(90, 56-lift)
		p.g.Transform(native.Rotation(-depth*12).Then(native.Translation(0, -depth*6*p.s)), lx, ly, func() {
			p.g.Stroke(p.rect(124, 40-lift, 32, 16), c.green, 6*p.s, 4*p.s)
			p.gradient(84, 50-lift, 112, 13, 6.5, c.raised, c.tileTop, 180)
			p.outline(84, 50-lift, 112, 13, 6.5)
		})
		p.curve(108, 146-lift, 134, 116-lift, 174, 96-lift, 6, draw)
		p.chip(24-depth*10-slide, 98+depth*4, 72, 28, c.chipRose)
		p.trail(206, 72-lift-depth*4, depth, draw)
	case "search":
		p.tile(tx, ty, 124, 124, 34, lift)
		for i, w := range []float32{70, 54, 78, 40} {
			p.fill(100, 54+float32(i)*18-lift, w, 6, 3, c.raised.Mix(c.tileBottom, float32(i%2)*.3))
		}
		lx, ly := 132+depth*16-(1-draw)*16, 84-lift-depth*4
		if c.glow > 0 {
			p.g.FillRadialGradient(p.rect(lx-26, ly-26, 52, 52), native.RadialGradient{
				Center: native.Point{X: .35, Y: .3},
				Stops:  []native.GradientStop{{Color: native.Hex("#FFFFFF").Alpha(.22), At: 0}, {Color: c.green.Alpha(.10), At: 1}},
			}, 26*p.s)
		}
		var ring native.Path
		ring.Circle(p.ox+lx*p.s, p.oy+ly*p.s, 26*p.s)
		p.strokeGreen(&ring, 7)
		handle := p.path(lx+20, ly+20, lx+40, ly+40)
		p.strokeGreen(handle, 10)
		shine := p.path(lx-14, ly-4, lx-8, ly-14)
		p.g.StrokePath(shine, 3*p.s, c.mint.Alpha(.7))
		p.chip(24-depth*10-slide, 36-depth*4, 70, 28, c.chipGreen)
	default:
		// The cleaning scene directly recalls the logo's asymmetric sweep.
		p.chip(22-depth*10-slide, 118+depth*4, 72, 30, c.chipAmber)
		p.chip(36-depth*8-slide*1.4, 40-depth*6, 56, 26, c.chipBlue)
		p.tile(tx, ty, 124, 124, 32, lift)
		p.sweepMark(tx+6, ty+6, 112, depth, draw)
		p.star(226+depth*5, 132+depth*3, 6*(1+depth*.3), depth*40, c.chipGreen)
	}
}
