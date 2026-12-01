package main

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"pi.desktop/internal/model"
)

type settingsState struct {
	Tab           string
	NavQuery      string
	Error         string
	Status        string
	TraceQuery    string
	Working       bool
	ModelQuery    string
	ProviderQuery string
	EditProvider  string
	APIKeyDraft   string
}

var settingsTabs = []struct{ ID, Icon, Label string }{
	{"general", "Palette", "通用"},
	{"model", "SlidersHorizontal", "模型与思考"},
	{"providers", "ShieldCheck", "Provider 鉴权"},
	{"extensions", "Blocks", "扩展与技能"},
	{"shortcuts", "Keyboard", "快捷键"},
	{"inspector", "Activity", "运行记录"},
	{"about", "Info", "关于"},
}

func (d *desktop) openSettings(tab string) {
	d.modal = ""
	d.settings = &settingsState{Tab: tab}
	d.loadConfiguration()
}

func (d *desktop) settingsView(c *ui.Context, p palette) {
	s := d.settings
	open := s != nil
	if !open {
		return
	}
	ui.DialogBase(c, &open, func(back, panel ui.Element) {
		back.Material(modalBackdrop{p.Overlay})
		_, height := c.Size()
		panel.Width(980).MaxWidthPercent(95).Height(min(740, height-64)).Padding(0).Radius(13).Clip().Background(p.Main).Border(1, p.Border).
			Shadow(0, 30, 80, -12, ui.RGBA(0, 0, 0, 0.32)).Label(tr("设置")).Row().
			Transition(ui.ElementTransition{Duration: 260 * time.Millisecond, Ease: ui.CubicBezier(0.2, 0.9, 0.25, 1), Enter: &ui.Motion{Scale: 0.96, Opacity: 0}, Exit: &ui.Motion{Scale: 0.98, Opacity: 0}})
		d.settingsNav(c, p, s)
		ui.Column(c).Grow(1).Basis(0).FillHeight().Children(func() {
			label := ""
			for _, tab := range settingsTabs {
				if tab.ID == s.Tab {
					label = tab.Label
				}
			}
			ui.Row(c).Height(64).Shrink(0).Padding(0, 14, 0, 36).Children(func() {
				ui.Text(c, tr(label)).Font(sansFont).FontSize(p.font(fontTitle)).FontWeight(600).Grow(1)
				if iconButton(c, p, "X", tr("关闭设置")).Clicked() {
					open = false
				}
			})
			ui.Scroll(c.Key(s.Tab)).Grow(1).Basis(0).MinHeight(0).Padding(4, 36, 32, 36).Children(func() {
				if s.Error != "" {
					ui.Text(c, localizeNotice(s.Error)).Margin(0, 0, 12, 0).Padding(10, 14).Radius(10).Background(p.DangerSoft).FontSize(p.font(fontSmall))
				}
				if s.Status != "" {
					ui.Text(c, s.Status).Margin(0, 0, 12, 0).Padding(10, 14).Radius(10).Background(p.SuccessSoft).FontSize(p.font(fontSmall)).TextColor(p.Success)
				}
				if d.current().Busy {
					ui.Text(c, tr("模型与思考强度在下一次请求生效。")).Margin(0, 0, 12, 0).Padding(10, 14).Radius(10).Background(p.WarningSoft).FontSize(p.font(fontSmall))
				}
				d.settingsContent(c, p, s)
			})
		})
	})
	if !open {
		d.settings = nil
	}
}

// settingsNav is the sheet's sidebar: title, search field, and animated active tab pill.
func (d *desktop) settingsNav(c *ui.Context, p palette, s *settingsState) {
	ui.Column(c).Width(232).Shrink(0).FillHeight().Padding(20, 12).Gap(12).BorderWidth(0, 1, 0, 0).BorderColor(p.BorderSubtle).Background(p.Chrome).Children(func() {
		ui.Text(c, tr("设置")).Padding(0, 10).Font(sansFont).FontSize(p.font(fontTitle)).FontWeight(600)
		ui.Row(c).Height(32).Padding(0, 10).Gap(7).Radius(7).Background(p.Active).Children(func() {
			icon(c, "Search", 13, p.Text3)
			ui.TextInput(c, &s.NavQuery).Label(tr("搜索设置")).Placeholder(tr("搜索设置")).Grow(1).Basis(0).MinWidth(0).Height(30).Padding(0).
				Background(ui.Transparent).Border(0, ui.Transparent).FontSize(p.font(fontSmall))
		})
		list := ui.Column(c).FillWidth().Gap(2)
		query := strings.ToLower(strings.TrimSpace(s.NavQuery))
		visible := 0
		active := -1
		for _, tab := range settingsTabs {
			if query != "" && !strings.Contains(strings.ToLower(tr(tab.Label)), query) && !strings.Contains(tab.ID, query) {
				continue
			}
			if tab.ID == s.Tab {
				active = visible
			}
			visible++
		}
		if active >= 0 {
			y := list.AnimateTo("pill", float32(active)*34, ui.Animation{Spring: ui.SpringOptions{Duration: 380 * time.Millisecond, Bounce: 0.12}})
			list.Draw(func(painter *ui.Painter, r ui.Rect) {
				pill := ui.Rect{X: r.X, Y: r.Y + y, W: r.W, H: 32}
				if p.Dark {
					painter.Fill(pill, p.Active, 7)
					return
				}
				painter.Shadow(pill, 7, 0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.06))
				painter.Fill(pill, p.Elevated, 7)
				painter.Stroke(pill, p.BorderSubtle, 7, 1)
			})
		}
		list.Children(func() {
			for _, tab := range settingsTabs {
				if query != "" && !strings.Contains(strings.ToLower(tr(tab.Label)), query) && !strings.Contains(tab.ID, query) {
					continue
				}
				current := s.Tab == tab.ID
				b := ui.ButtonBase(c).Label(tr(tab.Label)).FillWidth().Height(32).Padding(0, 10).Gap(10).Radius(7).Justify(ui.Start).
					FontSize(p.font(fontBody)).TextColor(p.Text2).Cursor(ui.CursorDefault).Transition(fastMotion)
				if current {
					b.TextColor(p.Text).FontWeight(550)
				} else if b.Hovered() {
					b.Background(p.Hover).TextColor(p.Text)
				}
				b.Children(func() {
					color := p.Text3
					if current {
						color = p.Text
					}
					icon(c, tab.Icon, 15, color)
					ui.Text(c, tr(tab.Label)).NoWrap()
				})
				if b.Clicked() {
					s.Tab = tab.ID
					s.Error = ""
					s.Status = ""
				}
			}
			if visible == 0 {
				muted(c, p, tr("没有匹配的设置")).Padding(8, 10)
			}
		})
	})
}

func (d *desktop) settingsContent(c *ui.Context, p palette, s *settingsState) {
	v := d.current()
	switch s.Tab {
	case "general":
		d.generalSettings(c, p)
	case "model":
		d.piModelSettings(c, p, s)
	case "providers":
		d.piProviderSettings(c, p, s)
	case "extensions":
		d.piResourcesSettings(c, p, s)
	case "shortcuts":
		shortcutList(c, p)
	case "inspector":
		d.inspectorSettings(c, p, s, v)
	case "about":
		d.aboutSettings(c, p)
	}
}

func (d *desktop) generalSettings(c *ui.Context, p palette) {
	section(c, p, tr("外观"), tr("跟随系统时会随 Windows 深浅色切换"), func() {
		mode := "system"
		switch d.preferences.Theme {
		case "light", "daylight", "daylight-paper":
			mode = "light"
		case "dark", "mono-carbon", "t3-noir", "warm-ink":
			mode = "dark"
		}
		settingsRow(c, p, tr("外观模式"), "", func() {
			segmented(c, p, tr("外观模式"), mode, [][2]string{{"light", "浅色"}, {"dark", "深色"}, {"system", "跟随系统"}}, func(value string) {
				d.preferences.Theme = value
				d.applyAppearance()
				d.persist()
			})
		})
		ui.Row(c).Wrap().Gap(12).Padding(6, 0).Role(ui.RoleRadioGroup).Label(tr("主题")).Children(func() {
			for _, opt := range [][2]string{{"light", "浅色"}, {"dark", "深色"}, {"system", "跟随系统"}} {
				if appearanceCard(c, p, opt[1], opt[0], mode == opt[0]).Clicked() && mode != opt[0] {
					d.preferences.Theme = opt[0]
					d.applyAppearance()
					d.persist()
				}
			}
		})
	})
	section(c, p, tr("语言与输入"), "", func() {
		settingsRow(c, p, tr("界面语言"), tr("仅切换界面语言，不影响模型回复或自定义指令。"), func() {
			segmented(c, p, tr("界面语言"), d.preferences.Language, [][2]string{{"zh", "中文"}, {"en", "English"}}, func(value string) {
				d.preferences.Language = normalizeLanguage(value)
				setUILanguage(d.preferences.Language)
				d.persist()
			})
		})
		settingsRow(c, p, tr("发送方式"), tr("Enter 发送，Shift + Enter 换行"), func() {
			segmented(c, p, tr("发送方式"), d.preferences.SendKey, [][2]string{{"enter", "Enter"}, {"mod-enter", "Ctrl + Enter"}}, func(value string) { d.preferences.SendKey = value; d.persist() })
		})
		settingsRow(c, p, tr("默认展开工具详情"), tr("在对话中直接显示每一步的参数与输出"), func() {
			if toggle(c, p, &d.preferences.ExpandTools, tr("默认展开工具详情")).Changed() {
				d.persist()
			}
		})
		settingsRow(c, p, tr("系统通知"), tr("窗口不在前台时，任务完成或需要审批会发出桌面通知"), func() {
			if toggle(c, p, &d.preferences.Notifications, tr("系统通知")).Changed() {
				d.persist()
			}
		})
	})
	section(c, p, tr("对话字体"), tr("Pi 回复所用的字体"), func() {
		ui.Row(c).FillWidth().Gap(10).Padding(6, 0).Children(func() {
			for _, option := range [][2]string{{"sans", "默认无衬线"}, {"serif", "衬线"}, {"system", "系统"}} {
				choice := d.preferences.ChatFont
				if choice == "" {
					choice = "sans"
				}
				if fontCard(c, p, option[1], proseFont(option[0]), choice == option[0]).Clicked() {
					d.preferences.ChatFont = option[0]
					d.persist()
				}
			}
		})
	})
	section(c, p, tr("窗口"), "", func() {
		settingsRow(c, p, tr("界面缩放"), tr("调整对话与面板的文字大小"), func() {
			segmented(c, p, tr("界面缩放"), fmt.Sprintf("%.1f", d.preferences.FontScale), [][2]string{{"0.9", tr("紧凑")}, {"1.0", tr("标准")}, {"1.1", tr("宽松")}}, func(value string) {
				n, _ := strconv.ParseFloat(value, 32)
				d.preferences.FontScale = float32(n)
				d.persist()
			})
		})
		settingsRow(c, p, tr("半透明侧栏"), tr("让侧栏和标题栏透出桌面的 Mica 材质（Windows 11）"), func() {
			translucent := !d.preferences.SolidSidebar
			if toggle(c, p, &translucent, tr("半透明侧栏")).Changed() {
				d.preferences.SolidSidebar = !translucent
				d.applyVibrancy()
				d.persist()
			}
		})
		settingsRow(c, p, tr("减少动态效果"), tr("关闭弹簧、淡入与闪烁等动画"), func() {
			if toggle(c, p, &d.preferences.ReduceMotion, tr("减少动态效果")).Changed() {
				d.persist()
			}
		})
	})
	d.updateSettings(c, p)
}

func (d *desktop) inspectorSettings(c *ui.Context, p palette, s *settingsState, v *conversation) {
	section(c, p, tr("会话运行记录"), fmt.Sprintf(tr("会话 %s · %d 轮 · 上下文 %d tokens"), v.SessionID, v.State.Rounds, v.State.ContextTokens), func() {
		field(c, p, tr("筛选事件"), &s.TraceQuery, false)
		if len(v.Trace) == 0 {
			empty(c, p, tr("开始任务后，这里会记录每一个运行事件。"))
		}
		for i := len(v.Trace) - 1; i >= max(0, len(v.Trace)-150); i-- {
			event := v.Trace[i]
			if !strings.Contains(event.Type, s.TraceQuery) {
				continue
			}
			key := fmt.Sprintf("event-%d", event.Seq)
			ui.Column(c).Margin(4, 0, 0, 0).Radius(8).Border(1, p.BorderSubtle).Background(p.Panel).Children(func() {
				if button(c, p, fmt.Sprintf("#%d  %s  %s", event.Seq, event.Type, model.Time(event.Timestamp).Format("15:04:05")), "ChevronDown", false).FillWidth().Border(0, ui.Transparent).Clicked() {
					v.Open[key] = !v.Open[key]
				}
				if v.Open[key] {
					data, _ := json.MarshalIndent(event.Data, "", "  ")
					logText(c, p, string(data), 260)
				}
			})
		}
	})
}

func (d *desktop) aboutSettings(c *ui.Context, p palette) {
	desc := tr("基于 Pi Coding Agent SDK 的原生桌面工作台。配置与会话共享于 ~/.pi/agent。")
	if d.piConfig.AgentDir != "" {
		desc = trf("基于 Pi Coding Agent SDK 的原生桌面工作台。数据目录：%s", d.piConfig.AgentDir)
	}
	section(c, p, "Pi Desktop", desc, func() {
		for _, entry := range [][2]string{{tr("版本"), appVersion}, {"Pi SDK", "@earendil-works/pi-coding-agent"}, {"MyGo", "0.10.0"}, {tr("渲染器"), tr("原生 Direct3D 11")}, {tr("平台"), "Windows x64"}} {
			settingsRow(c, p, entry[0], "", func() { ui.Text(c, entry[1]).FontSize(p.font(fontBody)) })
		}
		d.checkUpdateButton(c, p)
	})
}
