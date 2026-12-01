package main

import (
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

type effortOption struct {
	Value, Label string
}

var defaultEffortOptions = []effortOption{
	{"off", "关闭"},
	{"minimal", "极低"},
	{"low", "低"},
	{"medium", "中"},
	{"high", "高"},
	{"xhigh", "极高"},
}

var knownEffortLabels = map[string]string{
	"off":     "关闭",
	"minimal": "极低",
	"low":     "低",
	"medium":  "中",
	"high":    "高",
	"xhigh":   "极高",
	"max":     "Max",
}

func effortLabel(value string) string {
	if value == "" {
		return tr("关闭")
	}
	if value == "max" {
		return "Max"
	}
	if raw, ok := knownEffortLabels[value]; ok {
		return tr(raw)
	}
	return value
}

func resolveEffortOptions(available []string) ([]effortOption, bool) {
	if len(available) == 0 {
		return defaultEffortOptions, false
	}
	seen := make(map[string]bool, len(available))
	opts := make([]effortOption, 0, len(available))
	for _, raw := range available {
		val := strings.TrimSpace(raw)
		if val == "" || seen[val] {
			continue
		}
		seen[val] = true
		label := val
		if known, ok := knownEffortLabels[val]; ok {
			label = known
		}
		opts = append(opts, effortOption{Value: val, Label: label})
	}
	if len(opts) < 2 {
		return defaultEffortOptions, false
	}
	return opts, true
}

type effortSliderState struct {
	Value     float64
	External  string
	OptionKey string
	Dragging  bool
}

type effortLivePreview struct {
	Active bool
	Value  string
}

func effortSlider(c *ui.Context, p palette, value string, available []string, changed func(string)) {
	effortSliderWithPreview(c, p, value, available, nil, changed)
}

func effortSliderWithPreview(c *ui.Context, p palette, value string, available []string, preview *effortLivePreview, changed func(string)) {
	options, supported := resolveEffortOptions(available)
	optionKey := strings.Join(available, ",")
	root := ui.Column(c).FillWidth().Gap(0)
	state := ui.Local(root, "effort", func() effortSliderState { return effortSliderState{} })
	if !state.Dragging && (state.External != value || state.OptionKey != optionKey) {
		state.Value = 0
		for i, option := range options {
			if option.Value == value {
				state.Value = float64(i)
				break
			}
		}
		state.External = value
		state.OptionKey = optionKey
	}
	maxIdx := max(1, len(options)-1)
	idx := max(0, min(len(options)-1, int(math.Round(state.Value))))
	if preview != nil {
		if supported && state.Dragging {
			preview.Active = true
			preview.Value = options[idx].Value
		} else {
			preview.Active = false
			preview.Value = ""
		}
	}

	root.Children(func() {
		// Axis labels directly above the slider track.
		ui.Row(c).FillWidth().Margin(4, 0, 6, 0).Children(func() {
			ui.Text(c, "Faster").FontSize(p.font(fontCaption)).TextColor(p.Text3)
			ui.Spacer(c)
			ui.Text(c, "Smarter").FontSize(p.font(fontCaption)).TextColor(p.Text3)
		})

		ui.Column(c).FillWidth().Disabled(!supported).Children(func() {
			const thumbW float32 = 20
			const pad float32 = 2
			const edgeInset float32 = thumbW/2 + pad

			slider := ui.SliderBase(c, &state.Value, 0, float64(maxIdx)).Step(1).
				Label(tr("思考强度滑条")).Height(28).FillWidth().Radius(9)
			slider.PaddingX(edgeInset)

			targetPos := float32(state.Value) / float32(maxIdx)
			position := slider.Animate("effort-position", targetPos, 100*time.Millisecond)

			slider.Draw(func(canvas *ui.Painter, r ui.Rect) {
				const trackR float32 = 9
				const thumbR float32 = 7

				// Monochrome black-and-white slider palette.
				var trackBg, trackBorder, fillBg, thumbFill, dotOnFill, dotOnTrack ui.Color
				if p.Dark {
					trackBg = ui.RGB(16, 16, 18)
					trackBorder = ui.RGBA(255, 255, 255, 0.14)
					fillBg = ui.RGB(244, 244, 246)
					thumbFill = ui.RGB(18, 18, 20)
					dotOnFill = ui.RGBA(0, 0, 0, 0.38)
					dotOnTrack = ui.RGBA(255, 255, 255, 0.30)
				} else {
					trackBg = ui.RGB(255, 255, 255)
					trackBorder = ui.RGBA(0, 0, 0, 0.14)
					fillBg = ui.RGB(20, 20, 22)
					thumbFill = ui.RGB(255, 255, 255)
					dotOnFill = ui.RGBA(255, 255, 255, 0.45)
					dotOnTrack = ui.RGBA(0, 0, 0, 0.28)
				}

				canvas.Fill(r, trackBg, trackR)
				canvas.Stroke(r, trackBorder, trackR, 1)

				span := max(0, r.W-2*edgeInset)
				cx := r.X + edgeInset + span*position
				thumb := ui.Rect{
					X: cx - thumbW/2,
					Y: r.Y + pad,
					W: thumbW,
					H: max(0, r.H-2*pad),
				}

				fillW := min(r.W, (thumb.X+thumb.W+pad)-r.X)
				if !supported {
					fillCol := fillBg.Alpha(0.24)
					if fillW > 0 {
						canvas.Clip(r, trackR, func() {
							canvas.Fill(ui.Rect{X: r.X, Y: r.Y, W: fillW, H: r.H}, fillCol, trackR)
						})
					}
				} else if fillW > 0 {
					canvas.Clip(r, trackR, func() {
						canvas.Fill(ui.Rect{X: r.X, Y: r.Y, W: fillW, H: r.H}, fillBg, trackR)
					})
				}

				// Discrete step dots evenly distributed across the track.
				const dotSize float32 = 3.5
				for i := range options {
					dotX := r.X + edgeInset + span*float32(i)/float32(maxIdx)
					dotCol := dotOnTrack
					if !supported {
						dotCol = dotOnTrack.Alpha(0.45)
					} else if dotX <= thumb.X+thumb.W {
						dotCol = dotOnFill
					}
					canvas.Fill(ui.Rect{
						X: dotX - dotSize/2,
						Y: r.Y + r.H/2 - dotSize/2,
						W: dotSize,
						H: dotSize,
					}, dotCol, dotSize/2)
				}

				// Inset monochrome rounded-rectangle thumb with concentric radius.
				if supported {
					shadowAlpha := float32(0.22)
					if !p.Dark {
						shadowAlpha = 0.16
					}
					canvas.Shadow(thumb, thumbR, 0, 1, 3, 0, ui.RGBA(0, 0, 0, shadowAlpha))
				}
				if !supported {
					thumbFill = thumbFill.Alpha(0.75)
				}
				canvas.Fill(thumb, thumbFill, thumbR)
			})

			commit := slider.Changed() && !slider.Pressed()
			if slider.Pressed() {
				state.Dragging = true
				if preview != nil && supported {
					cur := options[max(0, min(len(options)-1, int(math.Round(state.Value))))].Value
					if !preview.Active || preview.Value != cur {
						preview.Active = true
						preview.Value = cur
						c.AnimationFrame()
					}
				}
			} else if state.Dragging {
				state.Dragging = false
				if preview != nil {
					preview.Active = false
					preview.Value = ""
				}
				commit = true
			}
			if supported && commit {
				selected := options[max(0, min(len(options)-1, int(math.Round(state.Value))))].Value
				if selected != state.External {
					state.External = selected
					changed(selected)
				}
			}
		})

		if !supported {
			muted(c, p, tr("选择支持思考强度的模型后可调整")).Margin(6, 0, 0, 0).FontSize(p.font(fontCaption))
		}
	})
}
