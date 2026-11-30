package main

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

type effortSliderState struct {
	Value    float64
	External string
	Dragging bool
}

func effortSlider(c *ui.Context, p palette, value string, supported bool, changed func(string)) {
	root := ui.Column(c).FillWidth().Gap(4)
	state := ui.Local(root, "effort", func() effortSliderState { return effortSliderState{} })
	if !state.Dragging && state.External != value {
		state.Value = 0
		for i, option := range effortOptions {
			if option.Value == value {
				state.Value = float64(i)
			}
		}
		state.External = value
	}
	root.Children(func() {
		ui.Row(c).Children(func() {
			muted(c, p, tr("思考强度")).Grow(1)
			label := effortOptions[int(math.Round(state.Value))].Label
			if !supported {
				label = tr("不可用")
			}
			badge(c, p, label, p.Text2, p.Active)
		})
		ui.Column(c).FillWidth().Disabled(!supported).Children(func() {
			n := float32(len(effortOptions))
			slider := ui.SliderBase(c, &state.Value, 0, float64(len(effortOptions)-1)).Step(1).
				Label(tr("思考强度滑条")).Height(32).FillWidth().Radius(8)
			inset := float32(12)
			if w := slider.Bounds().W; w > 0 {
				inset = w / (2 * n)
			}
			slider.PaddingX(inset)
			position := slider.Animate("effort-position", float32(state.Value)/float32(len(effortOptions)-1), 100*time.Millisecond)
			slider.Draw(func(canvas *ui.Painter, r ui.Rect) {
				drawInset := r.W / (2 * n)
				track := ui.Rect{X: r.X + drawInset, Y: r.Y + r.H/2 - 3, W: max(0, r.W-2*drawInset), H: 6}
				fill := p.Ink
				if !supported {
					fill = p.Text4
				}
				pill := ui.Rect{X: track.X - 3, Y: track.Y, W: track.W + 6, H: track.H}
				canvas.Fill(pill, p.Active, 3)
				x := track.X + track.W*position
				if x > track.X {
					canvas.Fill(ui.Rect{X: pill.X, Y: track.Y, W: (x - pill.X) + 3, H: track.H}, fill, 3)
				}
				for i := range effortOptions {
					tx := track.X + track.W*float32(i)/float32(len(effortOptions)-1)
					tick := p.BorderStrong
					if tx <= x {
						tick = p.InkText.Alpha(0.6)
					}
					canvas.Fill(ui.Rect{X: tx - 1.5, Y: track.Y + 1.5, W: 3, H: 3}, tick, 2)
				}
				// A capsule thumb, white and raised, as a macOS slider's.
				thumb := ui.Rect{X: x - 11, Y: r.Y + r.H/2 - 8, W: 22, H: 16}
				canvas.Shadow(thumb, 8, 0, 1, 4, 0, ui.RGBA(0, 0, 0, 0.2))
				canvas.Fill(thumb, p.Thumb, 8)
				canvas.Stroke(thumb, p.Border, 8, 1)
			})
			commit := slider.Changed() && !slider.Pressed()
			if slider.Pressed() {
				state.Dragging = true
			} else if state.Dragging {
				state.Dragging = false
				commit = true
			}
			if supported && commit {
				changed(effortOptions[int(math.Round(state.Value))].Value)
			}
			ui.Row(c).FillWidth().Children(func() {
				for i, option := range effortOptions {
					b := ui.ButtonBase(c).Label(tr("思考强度：") + tr(option.Label)).Grow(1).Basis(0).Height(26).Radius(8).Center().FontSize(p.font(fontCaption)).TextColor(p.Text3)
					if i == int(math.Round(state.Value)) && supported {
						b.TextColor(p.Text).FontWeight(600)
					} else if b.Hovered() {
						b.Background(p.Hover)
					}
					b.Children(func() { ui.Text(c, tr(option.Label)).NoWrap() })
					if b.Clicked() && supported {
						state.Value = float64(i)
						changed(option.Value)
					}
				}
			})
		})
		if !supported {
			muted(c, p, tr("选择支持思考强度的模型后可调整")).FontSize(p.font(fontCaption))
		}
	})
}
