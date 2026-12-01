package main

import (
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
)

// settingsRows counts the rows drawn in the current group, so every row
// after the first draws the hairline that divides an Apple grouped list.
var settingsRows int

// section is a titled group: a heading, and below it a raised, rounded
// card that holds the rows, as System Settings groups its options.
func section(c *ui.Context, p palette, title, description string, fn func()) {
	ui.Column(c).FillWidth().Margin(0, 0, 20, 0).Gap(8).Children(func() {
		ui.Column(c).Padding(0, 4).Gap(2).Children(func() {
			ui.Text(c, tr(title)).FontSize(p.font(fontBody)).FontWeight(600).TextColor(p.Text)
			if description != "" {
				muted(c, p, description).FontSize(p.font(fontCaption)).LineHeight(1.5)
			}
		})
		group(c, p, fn)
	})
}

func group(c *ui.Context, p palette, fn func()) {
	saved := settingsRows
	settingsRows = 0
	e := ui.Column(c).FillWidth().Padding(10, 16).Gap(12).Radius(10).Background(p.Elevated).Border(1, p.BorderSubtle)
	if !p.Dark {
		e.Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.035))
	}
	e.Children(fn)
	settingsRows = saved
}

func settingsRow(c *ui.Context, p palette, label, description string, fn func()) {
	settingsRowLead(c, p, nil, label, description, fn)
}

func drawSettingsDivider(e ui.Element, p palette) {
	e.Draw(func(painter *ui.Painter, r ui.Rect) {
		painter.Fill(ui.Rect{X: r.X, Y: r.Y - 6.5, W: r.W, H: 1}, p.BorderSubtle, 0)
	})
}

// groupedBlock adds a flat section item separated by a hairline after the first item,
// avoiding nested cards inside settings groups.
func groupedBlock(c *ui.Context, p palette, gap float32, fn func()) ui.Element {
	divided := settingsRows > 0
	settingsRows++
	col := ui.Column(c).FillWidth().Padding(2, 0).Gap(gap)
	if divided {
		drawSettingsDivider(col, p)
	}
	col.Children(fn)
	return col
}

// settingsRowLead is a row that begins with lead, an avatar or an icon.
func settingsRowLead(c *ui.Context, p palette, lead func(), label, description string, fn func()) {
	divided := settingsRows > 0
	settingsRows++
	row := ui.Row(c).FillWidth().MinHeight(40).Padding(2, 0).Gap(16)
	if divided {
		drawSettingsDivider(row, p)
	}
	row.Children(func() {
		if lead != nil {
			lead()
		}
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(1).Children(func() {
			ui.Text(c, tr(label)).FontSize(p.font(fontBody)).FontWeight(500)
			if description != "" {
				muted(c, p, description).FontSize(p.font(fontCaption)).LineHeight(1.45)
			}
		})
		fn()
	})
}

func field(c *ui.Context, p palette, label string, value *string, password bool) ui.Element {
	var e ui.Element
	ui.Column(c).Gap(5).Children(func() {
		ui.Text(c, tr(label)).FontSize(p.font(fontSmall)).TextColor(p.Text2)
		e = ui.TextInput(c, value).Label(tr(label)).FillWidth().Height(32).FontSize(p.font(fontSmall))
		if password {
			e.Password()
		}
	})
	return e
}

type segmentedState struct{ X, W []float32 }

// segmented is a macOS segmented control: a sunken track and a raised
// thumb that springs from the old choice to the new.
func segmented(c *ui.Context, p palette, label, value string, options [][2]string, changed func(string)) {
	selected := value
	row := ui.Row(c).Gap(2).Padding(2).Radius(7).Background(p.Active).Role(ui.RoleRadioGroup).FocusGroup(ui.Horizontal).Label(tr(label))
	state := ui.Local(row, "segments", func() segmentedState { return segmentedState{} })
	if len(state.X) != len(options) {
		state.X, state.W = make([]float32, len(options)), make([]float32, len(options))
	}
	index := slices.IndexFunc(options, func(o [2]string) bool { return o[0] == value })
	ready := index >= 0 && state.W[index] > 0
	if ready {
		// The thumb is painted by the track, under the labels, which an
		// absolute child, painted above them, could not be.
		spring := ui.Animation{Spring: ui.SpringOptions{Duration: 340 * time.Millisecond, Bounce: 0.14}}
		x, w := row.AnimateTo("x", state.X[index], spring), row.AnimateTo("w", state.W[index], spring)
		row.Draw(func(painter *ui.Painter, r ui.Rect) {
			thumb := ui.Rect{X: r.X + x, Y: r.Y + 2, W: w, H: r.H - 4}
			painter.Shadow(thumb, 6, 0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.14))
			painter.Fill(thumb, p.Thumb, 6)
		})
	}
	row.Children(func() {
		origin := row.Bounds()
		for i, option := range options {
			e := ui.RadioBase(c, &selected, option[0]).Label(tr(option[1])).Height(26).Padding(0, 12).Radius(6).Center().
				FontSize(p.font(fontSmall)).TextColor(p.Text3).Cursor(ui.CursorDefault)
			if option[0] == value {
				e.TextColor(p.Text).FontWeight(550)
				if !ready {
					e.Background(p.Thumb)
				}
			} else if e.Hovered() {
				e.TextColor(p.Text2)
			}
			e.Children(func() { ui.Text(c, tr(option[1])).NoWrap() })
			if b := e.Bounds(); b.W > 0 {
				state.X[i], state.W[i] = b.X-origin.X, b.W
			}
			if e.Changed() {
				changed(selected)
			}
		}
	})
}

// appearanceCard is one choice of theme preset, shown as a little window.
func appearanceCard(c *ui.Context, p palette, label, kind string, selected bool) ui.Element {
	e := ui.ButtonBase(c).Label(tr(label)).Column().Gap(8).AlignItems(ui.Center).Cursor(ui.CursorDefault)
	e.Children(func() {
		frame := ui.Box(c).Size(132, 84).Padding(3).Radius(10).Border(2, ui.Transparent).Transition(fastMotion)
		if selected {
			frame.BorderColor(p.Accent)
		} else if e.Hovered() {
			frame.BorderColor(p.BorderStrong)
		}
		frame.Children(func() {
			ui.Box(c).FillWidth().FillHeight().Radius(7).Border(1, p.Border).Draw(func(painter *ui.Painter, r ui.Rect) {
				switch kind {
				case "dark":
					miniWindow(painter, r, colors(true), 0, 0)
				case "light":
					miniWindow(painter, r, colors(false), 0, 0)
				default:
					miniWindow(painter, r, colors(false), 0, 0)
					painter.Clip(ui.Rect{X: r.X + r.W/2, Y: r.Y, W: r.W / 2, H: r.H}, 0, func() { miniWindow(painter, r, colors(true), 0, 0) })
				}
			})
		})
		text := ui.Text(c, tr(label)).FontSize(p.font(fontSmall)).TextColor(p.Text2)
		if selected {
			text.TextColor(p.Text).FontWeight(600)
		}
	})
	target := float32(1)
	if e.Pressed() {
		target = 0.97
	}
	e.AnimatePose(ui.Pose{Scale: target}, pressMotion)
	return e
}

// miniWindow paints the Floating App Shell in miniature in palette k:
// connected top titlebar + left sidebar, and one unified floating content+work sheet.
func miniWindow(painter *ui.Painter, r ui.Rect, k palette, _, _ float32) {
	painter.Fill(r, k.Chrome, 7)
	for i := range 4 {
		c := k.Text4.Alpha(0.55)
		if i == 0 {
			c = k.Accent.Alpha(0.85)
		}
		painter.Fill(ui.Rect{X: r.X + 7, Y: r.Y + 15 + float32(i)*9, W: 20 - float32(i%2)*4, H: 3}, c, 1.5)
	}
	shell := ui.Rect{X: r.X + 34, Y: r.Y + 10, W: r.W - 39, H: r.H - 15}
	painter.Shadow(shell, 5, 0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.08))
	painter.Fill(shell, k.Main, 5)
	painter.Stroke(shell, k.Border, 5, 1)
	splitX := shell.X + shell.W*0.64
	painter.Fill(ui.Rect{X: splitX, Y: shell.Y, W: 1, H: shell.H}, k.BorderSubtle, 0)
	painter.Fill(ui.Rect{X: shell.X + 8, Y: shell.Y + 8, W: 6, H: 6}, k.Accent, 3)
	for i, w := range []float32{0.52, 0.44, 0.34} {
		painter.Fill(ui.Rect{X: shell.X + 8, Y: shell.Y + 21 + float32(i)*7, W: (shell.W - 16) * w, H: 3}, k.Text3.Alpha(0.55), 1.5)
	}
	input := ui.Rect{X: shell.X + 6, Y: shell.Y + shell.H - 15, W: splitX - shell.X - 12, H: 10}
	painter.Fill(input, k.Elevated, 4)
	painter.Stroke(input, k.Border, 4, 1)
	painter.Fill(ui.Rect{X: input.X + input.W - 9, Y: input.Y + 2, W: 6, H: 6}, k.Accent, 3)
}

// fontCard is one choice of the replies' typeface, shown as "Aa 文".
func fontCard(c *ui.Context, p palette, label, font string, selected bool) ui.Element {
	e := ui.ButtonBase(c).Label(tr(label)).Grow(1).Basis(0).MinHeight(104).Padding(16, 12).Gap(6).Radius(10).Column().Center().
		Background(p.Main).Border(1, p.Border).Cursor(ui.CursorDefault).Transition(fastMotion)
	if selected {
		e.Border(2, p.Accent).Background(p.Elevated)
	} else if e.Hovered() {
		e.BorderColor(p.BorderStrong)
	}
	e.Children(func() {
		ui.Text(c, tr("Aa 文")).Font(font).FontSize(p.font(fontPreview)).LineHeight(1.25).TextColor(p.Text)
		labelColor := p.Text3
		if selected {
			labelColor = p.Text
		}
		ui.Text(c, tr(label)).FontSize(p.font(fontSmall)).LineHeight(1.4).TextColor(labelColor)
	})
	target := float32(1)
	if e.Pressed() {
		target = 0.97
	}
	e.AnimatePose(ui.Pose{Scale: target}, pressMotion)
	return e
}
