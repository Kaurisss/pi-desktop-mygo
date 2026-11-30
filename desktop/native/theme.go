package main

import (
	"embed"
	"io/fs"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"
)

//go:embed assets
var assets embed.FS

var appLogo = loadAppLogo()
var icons = loadIcons()

func loadAppLogo() *ui.SVG {
	src := string(mustAsset("assets/logo.svg"))
	src = strings.ReplaceAll(src, `fill="black"`, `fill="currentColor"`)
	src = strings.ReplaceAll(src, `viewBox="0 0 1024 1024"`, `viewBox="162 162 700 700"`)
	return ui.MustParseSVG([]byte(src))
}

func mustAsset(path string) []byte {
	data, err := assets.ReadFile(path)
	if err != nil {
		panic(err)
	}
	return data
}
func loadIcons() map[string]*ui.SVG {
	result := map[string]*ui.SVG{}
	_ = fs.WalkDir(assets, "assets/icons", func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			result[strings.TrimSuffix(filepath.Base(path), ".svg")] = ui.MustParseSVG(mustAsset(path))
		}
		return nil
	})
	return result
}

type palette struct {
	App, Chrome, Main, Panel, Elevated, Subtle, Hover, Active, Selected, Input, Border, BorderSubtle, BorderStrong, BorderSpecular ui.Color
	Text, Text2, Text3, Text4, Accent, AccentHover, AccentSoft, AccentSofter, AccentText, SecondaryAccent, SecondarySoft, Selection  ui.Color
	Success, SuccessSoft, Danger, DangerSoft, Warning, WarningSoft, Info, InfoSoft                                                ui.Color
	AddBG, AddText, AddGutter, RemoveBG, RemoveText, RemoveGutter, Code, CodeBorder, Terminal, TerminalText, TerminalDim, Overlay ui.Color
	// Ink fills primary buttons and switches that are on, as Claude's do:
	// near black in light mode, near white in dark mode.
	Ink, InkHover, InkText ui.Color
	// Thumb is the raised part of a segmented control or a switch.
	Thumb ui.Color
	// Prose is the font of the assistant's replies and of titles.
	Prose  string
	Preset string
	Dark   bool
	Scale  float32
}

// Fonts. Both UI and prose default to modern sans-serif; serif remains an
// option in settings. Code, diffs, git metadata, telemetry and keycaps use mono.
const (
	sansFont   = "Inter, Segoe UI Variable Text, Segoe UI, PingFang SC, Microsoft YaHei UI"
	serifFont  = "Source Han Serif SC, Noto Serif SC, Noto Serif CJK SC, Georgia, Cambria, Songti SC, STZhongsong, STSong, SimSun, Microsoft YaHei UI"
	systemFont = "Segoe UI, Microsoft YaHei UI"
	monoFont   = "JetBrains Mono, Cascadia Code, Cascadia Mono, Consolas, Microsoft YaHei UI"
)

var themePresets = []struct{ ID, Label string }{
	{"light", "浅色"},
	{"dark", "深色"},
}

const (
	fontMicro   float32 = 10 // Tiny counters, keycaps, chart axis ticks, diff stats
	fontCaption float32 = 11 // Badges, timestamps, muted hints, section subtitles, status pills
	fontSmall   float32 = 12 // Code, diffs, secondary lists, form inputs, composer chips, compact controls
	fontBody    float32 = 13 // Sidebar items, standard buttons, settings rows, tool group headers
	fontProse   float32 = 14 // Conversation title, chat messages, composer input, markdown body, approval title
	fontSubhead float32 = 16 // Brand wordmark, H3 headings, command palette search
	fontHeading float32 = 18 // H2 markdown headings
	fontTitle   float32 = 20 // Settings / modal titles, H1 markdown headings
	fontPreview float32 = 24 // Font card specimen preview
	fontHero    float32 = 32 // Welcome greeting headline
)

func (p palette) font(size float32) float32 {
	if p.Scale <= 0 {
		return size
	}
	return size * p.Scale
}

func resolveThemePreset(themePref, _ string, systemDark bool) string {
	switch themePref {
	case "light", "daylight", "daylight-paper":
		return "light"
	case "dark", "mono-carbon", "t3-noir", "warm-ink":
		return "dark"
	default:
		if systemDark {
			return "dark"
		}
		return "light"
	}
}

func paletteFor(preset string) palette {
	h := ui.Hex
	if preset == "dark" || preset == "mono-carbon" || preset == "t3-noir" || preset == "warm-ink" {
		return palette{
			App: h("#191d20"), Chrome: h("#191d20"), Main: h("#181818"), Panel: h("#181818"), Elevated: h("#202020"), Subtle: h("#212427"),
			Hover: ui.RGBA(255, 255, 255, 0.055), Active: ui.RGBA(255, 255, 255, 0.095), Selected: ui.RGBA(255, 255, 255, 0.10), Input: h("#1f1f1f"),
			BorderSubtle: ui.RGBA(255, 255, 255, 0.07), Border: ui.RGBA(255, 255, 255, 0.11), BorderStrong: ui.RGBA(255, 255, 255, 0.22), BorderSpecular: ui.RGBA(255, 255, 255, 0.06),
			Text: h("#f5f5f5"), Text2: h("#c9cdd1"), Text3: h("#8b9299"), Text4: h("#5d646b"),
			Accent: h("#ffffff"), AccentHover: h("#e4e4e7"), AccentSoft: ui.RGBA(255, 255, 255, 0.11), AccentSofter: ui.RGBA(255, 255, 255, 0.06), AccentText: h("#ffffff"),
			SecondaryAccent: h("#d4d4d8"), SecondarySoft: ui.RGBA(212, 212, 216, 0.10), Selection: ui.RGBA(255, 255, 255, 0.22),
			Success: h("#34d399"), SuccessSoft: ui.RGBA(52, 211, 153, 0.13), Danger: h("#f87171"), DangerSoft: ui.RGBA(248, 113, 113, 0.14), Warning: h("#fbbf24"), WarningSoft: ui.RGBA(251, 191, 36, 0.14), Info: h("#60a5fa"), InfoSoft: ui.RGBA(96, 165, 250, 0.14),
			AddBG: ui.RGBA(52, 211, 153, 0.10), AddText: h("#6ee7b7"), AddGutter: ui.RGBA(52, 211, 153, 0.22), RemoveBG: ui.RGBA(248, 113, 113, 0.10), RemoveText: h("#fca5a5"), RemoveGutter: ui.RGBA(248, 113, 113, 0.22),
			Code: h("#121212"), CodeBorder: ui.RGBA(255, 255, 255, 0.08), Terminal: h("#101010"), TerminalText: h("#e5e7eb"), TerminalDim: h("#8b9299"), Overlay: ui.RGBA(0, 0, 0, 0.56),
			Ink: h("#ffffff"), InkHover: h("#e4e4e7"), InkText: h("#111111"), Thumb: h("#2a2f34"), Preset: "dark", Dark: true,
		}
	}
	return palette{
		App: h("#fafafa"), Chrome: h("#fafafa"), Main: h("#ffffff"), Panel: h("#ffffff"), Elevated: h("#ffffff"), Subtle: h("#f4f4f5"),
		Hover: ui.RGBA(0, 0, 0, 0.045), Active: ui.RGBA(0, 0, 0, 0.075), Selected: ui.RGBA(0, 0, 0, 0.07), Input: h("#ffffff"),
		BorderSubtle: ui.RGBA(0, 0, 0, 0.065), Border: ui.RGBA(0, 0, 0, 0.10), BorderStrong: ui.RGBA(0, 0, 0, 0.20), BorderSpecular: ui.RGBA(255, 255, 255, 0.80),
		Text: h("#111111"), Text2: h("#3f3f46"), Text3: h("#71717a"), Text4: h("#a1a1aa"),
		Accent: h("#111111"), AccentHover: h("#27272a"), AccentSoft: ui.RGBA(17, 17, 17, 0.08), AccentSofter: ui.RGBA(17, 17, 17, 0.045), AccentText: h("#111111"),
		SecondaryAccent: h("#52525b"), SecondarySoft: ui.RGBA(82, 82, 91, 0.09), Selection: ui.RGBA(17, 17, 17, 0.16),
		Success: h("#15803d"), SuccessSoft: ui.RGBA(21, 128, 61, 0.10), Danger: h("#dc2626"), DangerSoft: ui.RGBA(220, 38, 38, 0.09), Warning: h("#b45309"), WarningSoft: ui.RGBA(180, 83, 9, 0.11), Info: h("#1d4ed8"), InfoSoft: ui.RGBA(29, 78, 216, 0.10),
		AddBG: ui.RGBA(21, 128, 61, 0.08), AddText: h("#166534"), AddGutter: ui.RGBA(21, 128, 61, 0.18), RemoveBG: ui.RGBA(220, 38, 38, 0.08), RemoveText: h("#991b1b"), RemoveGutter: ui.RGBA(220, 38, 38, 0.18),
		Code: h("#f7f7f8"), CodeBorder: ui.RGBA(0, 0, 0, 0.075), Terminal: h("#141414"), TerminalText: h("#e5e7eb"), TerminalDim: h("#9ca3af"), Overlay: ui.RGBA(0, 0, 0, 0.26),
		Ink: h("#111111"), InkHover: h("#27272a"), InkText: h("#ffffff"), Thumb: h("#ffffff"), Preset: "light", Dark: false,
	}
}

func colors(dark bool) palette {
	if dark {
		return paletteFor("dark")
	}
	return paletteFor("light")
}

// proseFont is the font replies are set in, as the settings choose it.
func proseFont(choice string) string {
	switch choice {
	case "serif":
		return serifFont
	case "system":
		return systemFont
	}
	return sansFont
}

func (d *desktop) theme(c *ui.Context) palette {
	preset := resolveThemePreset(d.preferences.Theme, d.preferences.DarkPreset, c.Theme().Dark)
	p := paletteFor(preset)
	dark := p.Dark
	p.Prose = proseFont(d.preferences.ChatFont)
	t := *c.Theme()
	t.Dark = dark
	t.Background = p.App
	t.Surface = p.Elevated
	t.SurfaceHover = p.Elevated.Mix(p.Text, 0.04)
	t.SurfacePressed = p.Elevated.Mix(p.Text, 0.08)
	t.Border = p.Border
	t.Text = p.Text
	t.TextMuted = p.Text3
	t.Accent = p.Ink
	t.AccentHover = p.InkHover
	t.AccentPressed = p.InkHover
	t.AccentText = p.InkText
	t.Danger = p.Danger
	t.Warning = p.Warning
	t.Success = p.Success
	t.Selection = p.Selection
	t.Focus = p.Accent.Alpha(0.45)
	t.FontSize = 14 * d.preferences.FontScale * max(1, c.Preferences().TextScale)
	p.Scale = t.FontSize / 14
	t.Font = sansFont
	t.Radius = 8
	t.Spacing = 3
	t.Scrollbar = p.BorderStrong
	t.ScrollbarWidth = 4
	t.Inverse = p.Ink
	t.InverseText = p.InkText
	c.SetTheme(&t)
	root := c.Root().TextColor(p.Text).Font(t.Font).FontSize(t.FontSize).LineHeight(1.5)
	root.Background(p.App)
	d.lastDark = dark
	appReduceMotion = d.preferences.ReduceMotion
	if d.preferences.ReduceMotion {
		c.DisableAnimations()
	}
	return p
}

// addSpecularTop paints a subtle 1px top highlight edge to give engineered panels crisp elevation.
func addSpecularTop(e ui.Element, p palette, inset float32) ui.Element {
	return e.DrawOver(func(painter *ui.Painter, r ui.Rect) {
		if r.W <= inset*2 {
			return
		}
		painter.Fill(ui.Rect{X: r.X + inset, Y: r.Y + 1, W: r.W - inset*2, H: 1}, p.BorderSpecular, 0)
	})
}

func icon(c *ui.Context, name string, size float32, color ui.Color) {
	if svg := icons[name]; svg != nil {
		ui.Icon(c, svg).FontSize(size).TextColor(color).Shrink(0)
	}
}

var fastMotion = ui.ElementTransition{Colors: true, Duration: 140 * time.Millisecond}
var panelMotion = ui.ElementTransition{Size: true, Position: true, Animation: &ui.Animation{Spring: ui.SpringOptions{Duration: 420 * time.Millisecond, Bounce: 0.06}}}
var enterMotion = ui.ElementTransition{Duration: 220 * time.Millisecond, Ease: ui.CubicBezier(0.2, 0.8, 0.2, 1), Enter: &ui.Motion{Y: 8, Opacity: 0}, Exit: &ui.Motion{Y: 4, Opacity: 0}}

// styleButton dresses a button as Claude's: a quiet outline, or ink for
// the primary action, rounded as macOS rounds its push buttons.
func styleButton(e ui.Element, p palette, primary bool) ui.Element {
	e.Height(30).Padding(0, 12).Gap(6).Radius(7).FontSize(p.font(fontBody)).FontWeight(550).Cursor(ui.CursorDefault)
	fill, color, border := ui.Transparent, p.Text2, p.Border
	if primary {
		fill, color, border = p.Ink, p.InkText, ui.Transparent
	}
	if e.Hovered() {
		if primary {
			fill = p.InkHover
		} else {
			fill = p.Hover
			color = p.Text
			border = p.BorderStrong
		}
	}
	e.Background(fill).TextColor(color).Border(1, border).Transition(fastMotion)
	target := float32(1)
	if e.Pressed() {
		target = 0.96
	}
	e.AnimatePose(ui.Pose{Scale: target}, pressMotion)
	return e
}

func button(c *ui.Context, p palette, label, iconName string, primary bool) ui.Element {
	label = tr(label)
	e := styleButton(ui.ButtonBase(c).Label(label), p, primary)
	e.Children(func() {
		if iconName != "" {
			icon(c, iconName, 14, eText(p, primary))
		}
		ui.Text(c, label).NoWrap().Shrink(0)
	})
	return e
}
func eText(p palette, primary bool) ui.Color {
	if primary {
		return p.InkText
	}
	return p.Text2
}

func iconButton(c *ui.Context, p palette, name, label string) ui.Element {
	label = tr(label)
	e := ui.ButtonBase(c).Label(label).Size(28, 28).Center().Radius(7).TextColor(p.Text3).Transition(fastMotion)
	if e.Hovered() {
		e.Background(p.Hover).TextColor(p.Text)
	}
	target := float32(1)
	if e.Pressed() {
		target = 0.9
	}
	e.AnimatePose(ui.Pose{Scale: target}, pressMotion)
	e.Children(func() {
		color := p.Text3
		if e.Hovered() {
			color = p.Text
		}
		icon(c, name, 15, color)
	})
	e.Tooltip(label)
	return e
}

func badge(c *ui.Context, p palette, text string, color, bg ui.Color) ui.Element {
	return ui.Text(c, tr(text)).FontSize(p.font(fontCaption)).FontWeight(550).Padding(2, 6).Radius(6).TextColor(color).Background(bg).SingleLine().Shrink(0)
}

func muted(c *ui.Context, p palette, text string) ui.Element {
	return ui.Text(c, tr(text)).FontSize(p.font(fontCaption)).TextColor(p.Text3)
}

func spinner(c *ui.Context, p palette) {
	ring(c, 14, p.Text3)
}

// glassy fills e with Liquid Glass, rounded by radius, as macOS 26 floats
// its bars, buttons and popovers; tint colors it a little, by its alpha.
func glassy(e ui.Element, radius float32, tint ui.Color) ui.Element {
	return e.Radius(radius).Material(glass.Glass{Tint: tint})
}

func formatDuration(d time.Duration) string {
	seconds := int(d.Seconds())
	if seconds < 60 {
		return fmtInt(seconds) + tr(" 秒")
	}
	return fmtInt(seconds/60) + tr(" 分 ") + fmtInt(seconds%60) + tr(" 秒")
}
