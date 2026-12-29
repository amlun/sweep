package ui

import (
	"time"

	"github.com/amlun/sweep/internal/brand"
	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/scan"
	native "github.com/egoist/mygo/ui"
)

type palette struct {
	bg, side, card, text, muted, border, accent, tint, soft native.Color
	canvas, cardBottom, rim, shadow, control                native.Color
	sidebarDivider                                          native.Color
	blue, violet, amber, rose, green                        native.Color
}

var lightPalette = palette{
	bg: native.Hex("#F2F2F7"), side: native.Hex("#EBEBF0"), card: native.Hex("#FFFFFF"),
	text: native.Hex("#27272b"), muted: native.Hex("#52525A"), border: native.Hex("#e1e7eb"),
	sidebarDivider: native.Hex("#C8C8D0"),
	accent:         native.Hex("#188438"), tint: native.Hex("#E5F7E9"), soft: native.Hex("#EDEDF2"),
	canvas: native.Hex("#F2F2F7"), cardBottom: native.Hex("#FFFFFF"), rim: native.Hex("#e1e7eb"),
	shadow: native.Transparent, control: native.Hex("#EAEAEF"),
	blue: native.Hex("#4267a8"), violet: native.Hex("#735a9f"), amber: native.Hex("#a66a22"), rose: native.Hex("#b95763"), green: native.Hex("#3d8b68"),
}
var darkPalette = palette{
	bg: native.Hex("#1C1C1E"), side: native.Hex("#18181A"), card: native.Hex("#242426"),
	text: native.Hex("#eeeef0"), muted: native.Hex("#C4C4CC"), border: native.Hex("#383f47"),
	sidebarDivider: native.Hex("#4A4A52"),
	accent:         native.Hex("#30D158"), tint: native.Hex("#203A28"), soft: native.Hex("#2A2A2D"),
	canvas: native.Hex("#1C1C1E"), cardBottom: native.Hex("#242426"), rim: native.Hex("#383f47"),
	shadow: native.Transparent, control: native.Hex("#2C2C2E"),
	blue: native.Hex("#8eb7f0"), violet: native.Hex("#c1a7ec"), amber: native.Hex("#e6b36b"), rose: native.Hex("#f09aa4"), green: native.Hex("#8dd9ad"),
}

var colorTransition = native.ElementTransition{Colors: true, Duration: 180 * time.Millisecond}

// A small amount of pigment separates surfaces without adding another frame.
func (p palette) wash(color native.Color) native.Color {
	return p.canvas.Mix(color, .085)
}

var interactionAnimation = native.Animation{Duration: 160 * time.Millisecond, Ease: native.EaseOut}
var numberAnimation = native.Animation{Duration: 220 * time.Millisecond, Ease: native.EaseOut}

func numericTransition(c *native.Context, e native.Element) native.Element {
	if !c.Preferences().ReduceMotion {
		e.ContentTransition(native.ContentTransition{Numeric: true, Animation: &numberAnimation})
	}
	return e
}

func (a *app) pressFeedback(c *native.Context, e native.Element) native.Element {
	if c.Preferences().ReduceMotion {
		return e
	}
	scale := float32(1)
	if e.Pressed() {
		scale = .975
	}
	scale = e.AnimateTo("press-scale", scale, interactionAnimation)
	return e.Scale(scale, scale).Transition(colorTransition)
}

// hoverLift raises an icon badge a few points with a slight spring while
// its card is hovered, and settles back at rest.
func hoverLift(c *native.Context, e native.Element, hovered bool) native.Element {
	if c.Preferences().ReduceMotion {
		return e
	}
	y, scale := float32(0), float32(1)
	if hovered {
		y, scale = -3, 1.06
	}
	y = e.AnimateTo("lift-y", y, native.Animation{Duration: 240 * time.Millisecond, Ease: easeOutBack})
	scale = e.AnimateTo("lift-scale", scale, native.Animation{Duration: 240 * time.Millisecond, Ease: easeOutBack})
	return e.Translate(0, y).Scale(scale, scale)
}

func (p palette) semantic(id page) native.Color {
	switch id {
	case page(scan.Smart):
		return p.green
	case page(scan.Deep), page(scan.Large):
		return p.amber
	case page(scan.AI), page(scan.Duplicates):
		return p.violet
	case page(scan.Applications), page(scan.Space):
		return p.blue
	case page(scan.Old), page(scan.Trash):
		return p.rose
	case page(scan.Startup):
		return p.amber
	case statusPage:
		return p.green
	default:
		return p.muted
	}
}

func (p palette) categoryColor(category string) native.Color {
	switch category {
	case "CPU":
		return p.blue
	case "内存":
		return p.violet
	case "磁盘吞吐":
		return p.blue.Mix(p.violet, .4)
	case "网络":
		return p.green.Mix(p.blue, .35)
	case "电池":
		return p.green
	case "应用缓存", "应用程序":
		return p.blue
	case "开发缓存", "构建产物":
		return p.violet
	case "日志文件", "运行日志":
		return p.rose
	case "安装包", "本地模型":
		return p.amber
	case "会话历史", "个人数据":
		return p.green
	default:
		return p.muted
	}
}

// Glass uses the OS window material once. Cards only add translucent fills;
// no per-row backdrop filters or shader plugins are used.
func surfacePalette(dark, vibrant bool, preferences native.Preferences) palette {
	p := lightPalette
	if dark {
		p = darkPalette
	}
	if vibrant && !preferences.ReduceTransparency && !preferences.HighContrast {
		// Reveal the OS window material through existing surfaces; text and
		// controls remain opaque, with no per-card or per-row blur passes.
		p.canvas = p.canvas.Alpha(.78)
		p.side = p.side.Alpha(.58)
		p.card = p.card.Alpha(.84)
		p.cardBottom = p.cardBottom.Alpha(.80)
		p.soft = p.soft.Alpha(.74)
		p.border = p.border.Alpha(.90)
		p.sidebarDivider = p.sidebarDivider.Alpha(.90)
	}
	if preferences.ReduceTransparency || preferences.HighContrast {
		p.cardBottom = p.card
		p.rim = p.border
		p.shadow = native.Transparent
	}
	if preferences.HighContrast {
		p.muted = p.text
		p.border = p.text
		p.sidebarDivider = p.text
		p.rim = p.text
		p.blue, p.violet, p.amber, p.rose, p.green = p.text, p.text, p.text, p.text, p.text
	}
	return p
}

func (a *app) applyTheme(c *native.Context) {
	dark := c.Theme().Dark
	if a.config.Appearance == "dark" {
		dark = true
	} else if a.config.Appearance == "light" {
		dark = false
	}
	preferences := c.Preferences()
	vibrant := c.Vibrancy() && !preferences.ReduceTransparency && !preferences.HighContrast
	if a.theme != nil && a.themeDark == dark && a.themePreferences == preferences && a.themeVibrant == vibrant {
		c.SetTheme(a.theme)
		return
	}
	p := surfacePalette(dark, vibrant, preferences)
	t := native.LightTheme()
	if dark {
		t = native.DarkTheme()
	}
	a.palette = p
	t.Background = p.bg
	t.Surface = p.control
	t.SurfaceHover = p.control.Mix(p.accent, 0.075)
	t.SurfacePressed = p.control.Mix(p.accent, 0.14)
	t.Text = p.text
	t.TextMuted = p.muted
	t.Border = p.border
	t.Accent = p.accent
	t.AccentHover = p.accent
	t.AccentPressed = p.accent.Mix(p.text, 0.12)
	t.AccentText = native.Hex("#ffffff")
	if dark {
		t.AccentText = p.bg
	}
	t.Radius = 7
	t.FontSize = 13
	// Keep the brand accent while following accessibility preferences.
	preferences.Accent = native.Transparent
	a.theme = t.WithPreferences(preferences)
	a.themeDark = dark
	a.themeVibrant = vibrant
	a.themePreferences = c.Preferences()
	c.SetTheme(a.theme)
}

func (a *app) panel(e native.Element) native.Element {
	p := a.palette
	return e.Background(p.card).Border(1, p.border).Radius(12).Transition(colorTransition)
}

// Dialogs sit over lists, so they use an opaque card fill instead of the
// translucent glass used by page surfaces.
func modalSurface(p palette) native.Color {
	return native.RGB(p.card.R, p.card.G, p.card.B)
}

func (a *app) icon(c *native.Context, name string, size float32, color native.Color) native.Element {
	if name == "sweep" {
		return native.Image(c, icons[name]).Size(size, size).Shrink(0)
	}
	return native.Icon(c, icons[name]).Size(size, size).TextColor(color).Shrink(0)
}

// iconBadge is the small tinted tile used before card and section titles,
// matching the overview's shortcut badges at a quieter scale.
func (a *app) iconBadge(c *native.Context, name string, size float32, color native.Color) native.Element {
	return native.Box(c).Size(size, size).Shrink(0).Radius(size * .3).Background(color.Alpha(.13)).Center().Transition(colorTransition).Children(func() {
		a.icon(c, name, size*.6, color)
	})
}

func (a *app) primary(c *native.Context, label string) native.Element {
	e := native.PrimaryButton(c, i18n.Text(label)).Height(36).PaddingX(16).Radius(7).Transition(colorTransition)
	return a.pressFeedback(c, e)
}

// iconGlyph is one duotone symbol on a 24px grid: a crisp 1.6px outline,
// an optional soft tint (22 percent of the icon color) that gives the
// symbol volume, and optional solid accents such as sparkles or knobs.
// Icons are drawn as masks, so all three layers follow TextColor and the
// high-contrast palette.
type iconGlyph struct{ stroke, tint, solid string }

var iconGlyphs = map[string]iconGlyph{
	"overview": {
		stroke: "M4 15.5a8 8 0 0 1 16 0M12 15.5l3.6-4.4M3.5 19.5h17M6.2 11.4l1 .7M12 7.5v1.2M17.8 11.4l-1 .7",
		tint:   "M4 15.5a8 8 0 0 1 16 0Z",
		solid:  "M13.6 15.5a1.6 1.6 0 1 1-3.2 0 1.6 1.6 0 0 1 3.2 0Z",
	},
	"smart-clean": {
		stroke: "M15.2 3.2 11.6 9.6M8.1 9.4l6.4 3.5-1.7 7.1c-3.5.4-6.6-1.3-8.6-4.3ZM6.9 16.9l2.6-3.1M10.3 19.1l1.7-3.5",
		tint:   "M8.1 9.4l6.4 3.5-1.7 7.1c-3.5.4-6.6-1.3-8.6-4.3Z",
		solid:  "M19 2.6l.62 1.68 1.68.62-1.68.62L19 7.2l-.62-1.68-1.68-.62 1.68-.62Z",
	},
	"deep-clean": {
		stroke: "M12 3.5 20.5 8 12 12.5 3.5 8ZM3.5 12 12 16.5 20.5 12M3.5 16 12 20.5 20.5 16",
		tint:   "M12 3.5 20.5 8 12 12.5 3.5 8Z",
	},
	"apps": {
		stroke: "M5.5 3.5h3a2 2 0 0 1 2 2v3a2 2 0 0 1-2 2h-3a2 2 0 0 1-2-2v-3a2 2 0 0 1 2-2ZM5.5 13.5h3a2 2 0 0 1 2 2v3a2 2 0 0 1-2 2h-3a2 2 0 0 1-2-2v-3a2 2 0 0 1 2-2ZM15.5 13.5h3a2 2 0 0 1 2 2v3a2 2 0 0 1-2 2h-3a2 2 0 0 1-2-2v-3a2 2 0 0 1 2-2ZM20.5 7a3.5 3.5 0 1 1-7 0 3.5 3.5 0 0 1 7 0Z",
		tint:   "M20.5 7a3.5 3.5 0 1 1-7 0 3.5 3.5 0 0 1 7 0ZM15.5 13.5h3a2 2 0 0 1 2 2v3a2 2 0 0 1-2 2h-3a2 2 0 0 1-2-2v-3a2 2 0 0 1 2-2Z",
	},
	"large": {
		stroke: "M13.5 3H6.5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h11a2 2 0 0 0 2-2V9ZM13.5 3v4a2 2 0 0 0 2 2h4M8.5 17.5v-2M12 17.5v-4.5M15.5 17.5v-6",
		tint:   "M13.5 3H6.5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h11a2 2 0 0 0 2-2V9h-4a2 2 0 0 1-2-2Z",
	},
	"file": {
		stroke: "M13.5 3H6.5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h11a2 2 0 0 0 2-2V9ZM13.5 3v4a2 2 0 0 0 2 2h4M8.5 13h7M8.5 16.5h4.5",
		tint:   "M13.5 3v4a2 2 0 0 0 2 2h4Z",
	},
	"code": {
		stroke: "M8 8.5 4.5 12 8 15.5M16 8.5l3.5 3.5-3.5 3.5M13.4 6.5l-2.8 11",
		solid:  "M19.5 1.6l.55 1.45 1.45.55-1.45.55-.55 1.45-.55-1.45-1.45-.55 1.45-.55Z",
	},
	"package": {
		stroke: "M12 3 20 7.5v9L12 21l-8-4.5v-9ZM4 7.5 12 12l8-4.5M12 12v9M8 5.2l8 4.5v3.3",
		tint:   "M12 3 20 7.5 12 12 4 7.5Z",
	},
	"clock": {
		stroke: "M20.5 12a8.5 8.5 0 1 1-17 0 8.5 8.5 0 0 1 17 0ZM12 7.5V12l3 2",
		tint:   "M20.5 12a8.5 8.5 0 1 1-17 0 8.5 8.5 0 0 1 17 0Z",
	},
	"copy": {
		stroke: "M10 8h8.5a2 2 0 0 1 2 2v8.5a2 2 0 0 1-2 2H10a2 2 0 0 1-2-2V10a2 2 0 0 1 2-2ZM16 4.5a1.5 1.5 0 0 0-1.5-1.5H5.5a2 2 0 0 0-2 2v9a1.5 1.5 0 0 0 1.5 1.5",
		tint:   "M10 8h8.5a2 2 0 0 1 2 2v8.5a2 2 0 0 1-2 2H10a2 2 0 0 1-2-2V10a2 2 0 0 1 2-2Z",
	},
	"disk": {
		stroke: "M6.2 4.5h11.6a2 2 0 0 1 1.9 1.4L21 13.5v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4l1.3-7.6a2 2 0 0 1 1.9-1.4ZM3 13.5h18M7 16.5h4",
		tint:   "M3 13.5h18v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2Z",
		solid:  "M18.2 16.5a1.1 1.1 0 1 1-2.2 0 1.1 1.1 0 0 1 2.2 0Z",
	},
	"space": {
		stroke: "M5.5 3.5h13a2 2 0 0 1 2 2v13a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2v-13a2 2 0 0 1 2-2ZM11 3.5v17M11 10.5h9.5M15.5 10.5v10",
		tint:   "M5.5 3.5H11v17H5.5a2 2 0 0 1-2-2v-13a2 2 0 0 1 2-2Z",
	},
	"activity": {
		stroke: "M3 12.5h3.6l2.6-6.5 4.2 12 2.8-7.5 1.1 2H21",
		tint:   "M3 12.5h3.6l2.6-6.5 4.2 12 2.8-7.5 1.1 2H21V20H3Z",
	},
	"trash": {
		stroke: "M3.5 6.5h17M9 6.5V4.5a1 1 0 0 1 1-1h4a1 1 0 0 1 1 1v2M5.5 6.5l.9 12.2a2 2 0 0 0 2 1.8h7.2a2 2 0 0 0 2-1.8l.9-12.2M10 10.5v6M14 10.5v6",
		tint:   "M5.5 6.5h13l-.9 12.2a2 2 0 0 1-2 1.8H8.4a2 2 0 0 1-2-1.8Z",
	},
	"launch": {
		stroke: "M14.5 4.2c1.9-.9 3.9-1.2 6-1.2 0 2.1-.3 4.1-1.2 6L13 15.3 8.7 11ZM8.7 11H5.3L3 13.8l3.9.8M13 15.3v3.4L10.2 21l-.8-3.9M6.2 17.8 3.5 20.5",
		tint:   "M14.5 4.2c1.9-.9 3.9-1.2 6-1.2 0 2.1-.3 4.1-1.2 6L13 15.3 8.7 11Z",
		solid:  "M17.4 8.1a1.5 1.5 0 1 1-3 0 1.5 1.5 0 0 1 3 0Z",
	},
	"settings": {
		stroke: "M3.5 7h8.5M17.5 7h3M3.5 17h3M12 17h8.5M17 7a2.2 2.2 0 1 1-4.4 0 2.2 2.2 0 0 1 4.4 0ZM11.4 17a2.2 2.2 0 1 1-4.4 0 2.2 2.2 0 0 1 4.4 0Z",
		tint:   "M17 7a2.2 2.2 0 1 1-4.4 0 2.2 2.2 0 0 1 4.4 0ZM11.4 17a2.2 2.2 0 1 1-4.4 0 2.2 2.2 0 0 1 4.4 0Z",
	},
	"folder": {
		stroke: "M3.5 8V6a2 2 0 0 1 2-2h3.6a2 2 0 0 1 1.4.6L12 6h6.5a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2ZM3.5 9.5h17",
		tint:   "M3.5 9.5h17V18a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2Z",
	},
	"reveal": {
		stroke: "M3.5 8.5V6.5a2 2 0 0 1 2-2h3.2a2 2 0 0 1 1.4.6L11.4 6.5H16a2 2 0 0 1 2 2v2M3.5 10h9.2M3.5 8.5v9a2 2 0 0 0 2 2h7.2M14.2 16.2h6.3M17.6 13.3l3 2.9-3 2.9",
		tint:   "M3.5 10h9.2v9.5H5.5a2 2 0 0 1-2-2Z",
	},
	"arrow": {stroke: "m9.5 5.5 6.5 6.5-6.5 6.5"},
	"sparkle": {
		stroke: "M11 3.5c.6 4.5 1.9 5.8 6.5 6.5-4.6.7-5.9 2-6.5 6.5-.6-4.5-1.9-5.8-6.5-6.5 4.6-.7 5.9-2 6.5-6.5Z",
		tint:   "M11 3.5c.6 4.5 1.9 5.8 6.5 6.5-4.6.7-5.9 2-6.5 6.5-.6-4.5-1.9-5.8-6.5-6.5 4.6-.7 5.9-2 6.5-6.5Z",
		solid:  "M18.5 15.5l.5 1.5 1.5.5-1.5.5-.5 1.5-.5-1.5-1.5-.5 1.5-.5Z",
	},
	"check": {stroke: "m5 12.5 4.2 4.2L19 7"},
	"cpu": {
		stroke: "M8 6.5h8a1.5 1.5 0 0 1 1.5 1.5v8a1.5 1.5 0 0 1-1.5 1.5H8A1.5 1.5 0 0 1 6.5 16V8A1.5 1.5 0 0 1 8 6.5ZM10 3.5v3M14 3.5v3M10 17.5v3M14 17.5v3M3.5 10h3M3.5 14h3M17.5 10h3M17.5 14h3",
		tint:   "M8 6.5h8a1.5 1.5 0 0 1 1.5 1.5v8a1.5 1.5 0 0 1-1.5 1.5H8A1.5 1.5 0 0 1 6.5 16V8A1.5 1.5 0 0 1 8 6.5Z",
		solid:  "M10.3 10.3h3.4v3.4h-3.4Z",
	},
	"memory": {
		stroke: "M4.5 6.5h15A1.5 1.5 0 0 1 21 8v7.5H3V8a1.5 1.5 0 0 1 1.5-1.5ZM3 15.5h18M6 18.5v-3M10 18.5v-3M14 18.5v-3M18 18.5v-3",
		tint:   "M4.5 6.5h15A1.5 1.5 0 0 1 21 8v7.5H3V8a1.5 1.5 0 0 1 1.5-1.5Z",
		solid:  "M6.5 9.5h2.5v3H6.5ZM10.75 9.5h2.5v3h-2.5ZM15 9.5h2.5v3H15Z",
	},
	"network": {
		stroke: "M8 19.5v-15M4.5 8 8 4.5 11.5 8M16 4.5v15M12.5 16l3.5 3.5 3.5-3.5",
	},
	"battery": {
		stroke: "M5 7.5h12a2 2 0 0 1 2 2v5a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-5a2 2 0 0 1 2-2ZM21.5 10.5v3",
		tint:   "M5 7.5h12a2 2 0 0 1 2 2v5a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-5a2 2 0 0 1 2-2Z",
		solid:  "M5.8 10.2h6.4v3.6H5.8Z",
	},
	"shield": {
		stroke: "M12 3.5 19 6v5.5c0 4.3-2.9 7.6-7 9-4.1-1.4-7-4.7-7-9V6ZM9 12l2.2 2.2L15.2 10",
		tint:   "M12 3.5 19 6v5.5c0 4.3-2.9 7.6-7 9-4.1-1.4-7-4.7-7-9V6Z",
	},
	"search": {
		stroke: "M16.5 10.5a6 6 0 1 1-12 0 6 6 0 0 1 12 0ZM15 15l5.5 5.5",
		tint:   "M16.5 10.5a6 6 0 1 1-12 0 6 6 0 0 1 12 0Z",
	},
}

func iconSVG(glyph iconGlyph) string {
	svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">`
	if glyph.tint != "" {
		svg += `<path d="` + glyph.tint + `" fill="currentColor" fill-opacity="0.22"/>`
	}
	svg += `<path d="` + glyph.stroke + `" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"/>`
	if glyph.solid != "" {
		svg += `<path d="` + glyph.solid + `" fill="currentColor"/>`
	}
	return svg + `</svg>`
}

var icons = func() map[string]*native.SVG {
	out := make(map[string]*native.SVG, len(iconGlyphs)+1)
	for name, glyph := range iconGlyphs {
		out[name] = native.MustParseSVG([]byte(iconSVG(glyph)))
	}
	out["sweep"] = native.MustParseSVG([]byte(brand.LogoSVG))
	return out
}()

// localizedSelect shows translated option labels without changing the canonical
// Chinese values stored in application state and compared by filters.
func localizedSelect(c *native.Context, selected *string, options []string) native.Element {
	if i18n.Current() == i18n.Chinese {
		return native.Select(c, selected, options)
	}
	display := i18n.Text(*selected)
	labels := make([]string, len(options))
	back := make(map[string]string, len(options))
	for i, opt := range options {
		labels[i] = i18n.Text(opt)
		if prev, ok := back[labels[i]]; ok && prev != opt {
			return native.Select(c, selected, options)
		}
		back[labels[i]] = opt
	}
	el := native.Select(c, &display, labels)
	if canon, ok := back[display]; ok {
		*selected = canon
	} else if display == i18n.Text(*selected) {
		// Selection unchanged and not one of the listed options.
	} else {
		*selected = display
	}
	return el
}
