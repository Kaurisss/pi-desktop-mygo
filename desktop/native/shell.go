package main

import (
	"fmt"
	"os"
	"os/user"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"pi.desktop/internal/model"
)

func (d *desktop) view(c *ui.Context) {
	setUILanguage(d.preferences.Language)
	p := d.theme(c)
	root := ui.Column(c).Fill()
	if d.framePainted != nil {
		root.DrawOver(func(_ *ui.Painter, _ ui.Rect) {
			if d.framePainted != nil {
				d.framePainted()
			}
		})
	}
	root.Background(p.Chrome).Children(func() {
		d.titlebar(c, p)
		ui.Row(c).Grow(1).AlignItems(ui.Stretch).Background(p.Chrome).Children(func() {
			if !d.preferences.LeftCollapsed {
				ui.Column(c.Key("sidebar")).Width(d.preferences.SidebarWidth).FillHeight().ClipX().Background(p.Chrome).Children(func() {
					d.sidebar(c, p)
				})
				d.splitter(c, p, &d.preferences.SidebarWidth, 200, 400, false)
			}
			shell := ui.Row(c.Key("workspace-shell")).Grow(1).Basis(0).MinWidth(360).FillHeight().
				Margin(0, 0, 8, 0).Clip().Radius(12, 0, 0, 12).Border(1, p.Border).Background(p.Main)
			if !p.Dark {
				shell.Shadow(0, 2, 10, -2, ui.RGBA(0, 0, 0, 0.055))
			}
			shell.Children(func() {
				fullWork := !d.preferences.RightCollapsed && d.workMaximized
				if !fullWork {
					ui.Column(c.Key("main")).Grow(1).Basis(0).MinWidth(360).FillHeight().Clip().Background(p.Main).Children(func() {
						v := d.current()
						if len(v.Items) == 0 && !v.Busy && !v.Loading {
							d.welcome(c, p)
						} else {
							d.header(c, p)
							d.conversationBody(c, p)
						}
						if d.preferences.RightCollapsed {
							// Single shared anchor across welcome, conversation, and loading views so
							// "显示标签页" never shifts position and aligns identically with workTabBar.
							ui.Row(c).Absolute().Top(0).Left(0).Right(0).Height(46).BorderWidth(0, 0, 1, 0).BorderColor(ui.Transparent).Padding(0, 10).Justify(ui.End).AlignItems(ui.Center).PassThrough().Children(func() {
								if iconButton(c, p, "PanelRightOpen", tr("显示标签页")).Size(30, 30).Clicked() {
									d.setRightCollapsed(false)
								}
							})
						}
					})
				}
				if !d.preferences.RightCollapsed {
					if !fullWork {
						d.innerSplitter(c, p, &d.preferences.WorkWidth, 280, 680)
					}
					workCol := ui.Column(c.Key("work")).FillHeight().Clip().Background(p.Main)
					if fullWork {
						workCol.Grow(1).Basis(0).MinWidth(0)
					} else {
						workCol.Width(d.preferences.WorkWidth)
					}
					workCol.Children(func() {
						d.workPanel(c, p)
					})
				}
			})
		})
	})
	d.shortcuts(c)
	d.overlays(c, p)
	d.toastView(c, p)
}

// conversationBody lays the feed under a floating composer: what scrolls
// fades smoothly above the composer while keeping the composer and its footer
// on a crisp, solid surface with no bleed-through.
func (d *desktop) conversationBody(c *ui.Context, p palette) {
	ui.Box(c.Key("body")).Grow(1).Basis(0).MinHeight(0).FillWidth().Children(func() {
		d.feed(c, p)
		dock := ui.Column(c.Key("dock")).Absolute().Left(0).Right(0).Bottom(0).PassThrough()
		dock.Children(func() {
			// Smooth top feather fading scrolled feed content out completely before the composer card.
			ui.Box(c).FillWidth().Height(28).PassThrough().LinearGradient(ui.LinearGradient{
				Angle: 180,
				Stops: []ui.GradientStop{
					{Color: p.Main.Alpha(0), At: 0},
					{Color: p.Main.Alpha(0.55), At: 0.45},
					{Color: p.Main.Alpha(0.94), At: 0.85},
					{Color: p.Main, At: 1},
				},
			})
			// 100% opaque surface beneath the composer card, shadow, and footer bar so
			// scrolled text underneath never shows through.
			ui.Column(c).FillWidth().Padding(4, 0, 0, 0).Background(p.Main).PassThrough().Children(func() {
				d.composer(c, p, false)
			})
		})
		d.dockHeight = dock.LayoutBounds().H
	})
}

// header is the bar over the conversation: its title, branch pill, run
// state and quick workspace actions.
func (d *desktop) header(c *ui.Context, p palette) {
	v := d.current()
	ui.Row(c).Height(46).Shrink(0).Padding(0, 10, 0, 16).Gap(8).BorderWidth(0, 0, 1, 0).BorderColor(p.BorderSubtle).Background(p.Main).Children(func() {
		title := ui.ButtonBase(c).Label(tr("任务操作")).Height(30).Padding(0, 6, 0, 8).Gap(4).Radius(7).MaxWidth(340).Shrink(1).MinWidth(0).Transition(fastMotion)
		if title.Hovered() {
			title.Background(p.Hover)
		}
		title.Children(func() {
			ui.Text(c, v.title(d.sessions)).SingleLine().Shrink(1).FontSize(p.font(fontProse)).FontWeight(600).TextColor(p.Text)
			icon(c, "ChevronDown", 13, p.Text3)
		})
		var session *model.Session
		for i := range d.sessions {
			if d.sessions[i].ID == v.SessionID {
				session = &d.sessions[i]
			}
		}
		if session != nil && title.Clicked() {
			d.openDropdownBelow(title, d.sessionMenuItems(*session))
		}
		if v.State.Branch != "" {
			wt := v.State.Branch
			if v.Workspace != "" {
				wt = basename(v.Workspace) + " · " + v.State.Branch
			}
			ui.Row(c).Height(22).Padding(0, 7).Gap(4).Radius(5).Background(p.Subtle).Border(1, p.BorderSubtle).Shrink(0).Children(func() {
				icon(c, "GitBranch", 11, p.Accent)
				ui.Text(c, wt).NoWrap().Font(monoFont).FontSize(p.font(fontMicro)).TextColor(p.Text2)
			})
		}
		d.runState(c, p, v)
		for _, status := range v.State.StatusItems {
			ui.Row(c.Key("ext-status-"+status.Key)).Height(22).Padding(0, 7).Gap(4).Radius(5).Background(p.Subtle).Border(1, p.BorderSubtle).Shrink(0).Children(func() {
				ui.Text(c, status.Text).NoWrap().Font(monoFont).FontSize(p.font(fontMicro)).TextColor(p.Text2)
			})
		}
		ui.Spacer(c)
		if len(v.Changes) > 0 {
			chg := ui.ButtonBase(c).Label(tr("提交与改动")).Height(26).Padding(0, 9).Gap(5).Radius(6).Background(p.Elevated).Border(1, p.Border).Shrink(0).Transition(fastMotion)
			if chg.Hovered() {
				chg.Background(p.Hover).BorderColor(p.BorderStrong)
			}
			chg.Children(func() {
				icon(c, "GitCompare", 12, p.Text2)
				ui.Text(c, tr("提交与改动")).NoWrap().FontSize(p.font(fontCaption)).FontWeight(550).TextColor(p.Text2)
			})
			if chg.Clicked() {
				d.openWorkKind("changes")
				d.setRightCollapsed(false)
			}
		}
		if d.preferences.RightCollapsed {
			// Reserve space for the shared top-right "显示标签页" toggle overlaid on main.
			ui.Box(c).Width(30).Shrink(0)
		}
	})
}

// runState says what the conversation is doing: running for how long, or
// waiting for the user to decide.
func (d *desktop) runState(c *ui.Context, p palette, v *conversation) {
	waiting := false
	for _, item := range v.Items {
		if item.ApprovalID != "" {
			waiting = true
			break
		}
	}
	switch {
	case waiting:
		ui.Row(c.Key("state-waiting")).Height(24).Shrink(0).Padding(0, 9).Gap(6).Radius(99).Background(p.WarningSoft).Border(1, p.Warning.Alpha(0.3)).Transition(enterMotion).Children(func() {
			pulse(c, 6, 6, 3, p.Warning, 1600*time.Millisecond, 0.45, 1)
			ui.Text(c, tr("等待你的确认")).NoWrap().FontSize(p.font(fontCaption)).FontWeight(550).TextColor(p.Warning)
		})
	case v.Busy:
		ui.Row(c.Key("state-running")).Height(24).Shrink(0).Padding(0, 9, 0, 7).Gap(5).Radius(99).Background(p.AccentSoft).Border(1, p.Accent.Alpha(0.28)).Label(tr("任务处理中")).Transition(enterMotion).Children(func() {
			spark(c, 12, p.Accent, true)
			ui.Text(c, tr("运行中")+" ·").NoWrap().FontSize(p.font(fontCaption)).TextColor(p.AccentText)
			ui.Text(c, formatDuration(time.Since(v.StartedAt))).NoWrap().Font(monoFont).FontSize(p.font(fontCaption)).TextColor(p.AccentText)
		})
		c.After(time.Second)
	}
}

func (d *desktop) splitter(c *ui.Context, p palette, width *float32, minWidth, maxWidth float32, right bool) {
	e := ui.Box(c).Width(6).FillHeight().Focusable().Label(tr("调整面板宽度")).Cursor(ui.CursorResizeEW)
	e.Children(func() {
		line := ui.Box(c).Width(2).FillHeight().Margin(12, 2).Radius(2)
		if e.Hovered() || e.Pressed() || e.FocusVisible() {
			line.Background(p.Accent)
		}
		line.Transition(fastMotion)
	})
	delta := float32(0)
	if dx, _, dragging := e.Dragged(); dragging {
		delta = dx
		if right {
			delta = -dx
		}
	}
	if e.Shortcut(0, ui.KeyLeft) {
		delta = -8
		if right {
			delta = 8
		}
	}
	if e.Shortcut(0, ui.KeyRight) {
		delta = 8
		if right {
			delta = -8
		}
	}
	if e.DoubleClicked() {
		if right {
			*width = 400
		} else {
			*width = 268
		}
		d.persist()
	}
	if delta != 0 {
		*width = max(minWidth, min(maxWidth, *width+delta))
		d.persist()
	}
}

// innerSplitter draws a continuous 1px vertical divider between the main
// conversation surface and the connected right workbench panel.
func (d *desktop) innerSplitter(c *ui.Context, p palette, width *float32, minWidth, maxWidth float32) {
	e := ui.Box(c).Width(5).FillHeight().Focusable().Label(tr("调整工作台宽度")).Cursor(ui.CursorResizeEW)
	e.Draw(func(painter *ui.Painter, r ui.Rect) {
		color := p.BorderSubtle
		lineW := float32(1)
		if e.Hovered() || e.Pressed() || e.FocusVisible() {
			color = p.Accent
			lineW = 2
		}
		painter.Fill(ui.Rect{X: r.X + (r.W-lineW)/2, Y: r.Y, W: lineW, H: r.H}, color, 0)
	})
	delta := float32(0)
	if dx, _, dragging := e.Dragged(); dragging {
		delta = -dx
	}
	if e.Shortcut(0, ui.KeyLeft) {
		delta = 8
	}
	if e.Shortcut(0, ui.KeyRight) {
		delta = -8
	}
	if e.DoubleClicked() {
		*width = 400
		d.persist()
	}
	if delta != 0 {
		*width = max(minWidth, min(maxWidth, *width+delta))
		d.persist()
	}
}

type titlebarTab struct {
	Session               model.Session
	DraftKey              string
	Title                 string
	Active, Busy, Waiting bool
}

func (d *desktop) sessionStatus(sessionID string) (active, busy, waiting, unread bool, matched *conversation) {
	cur := d.current()
	active = sessionID != "" && cur.SessionID == sessionID
	for _, view := range d.views {
		if view.SessionID == sessionID && sessionID != "" {
			if matched == nil {
				matched = view
			}
			busy = busy || view.Busy
			unread = unread || view.Unread
			for _, item := range view.Items {
				if item.ApprovalID != "" {
					waiting = true
					break
				}
			}
		}
	}
	return
}

func (d *desktop) sessionMeta(session model.Session) (branch string, add, del int) {
	for _, view := range d.views {
		if view.SessionID == session.ID {
			if view.State.Branch != "" {
				branch = view.State.Branch
			}
			for _, ch := range view.Changes {
				add += ch.Additions
				del += ch.Deletions
			}
			if branch != "" || add+del > 0 {
				return branch, add, del
			}
		}
	}
	if cur := d.current(); cur.SessionID == session.ID {
		branch = cur.State.Branch
		for _, ch := range cur.Changes {
			add += ch.Additions
			del += ch.Deletions
		}
	}
	return branch, add, del
}

func (d *desktop) titlebarTabs() []titlebarTab {
	cur := d.current()
	limit := 4
	showDraft := cur.SessionID == "" && (len(d.sessions) == 0 || len(cur.Items) > 0 || len(d.views) > 1)
	if showDraft {
		limit = 3
	}
	selected := map[string]bool{}
	if len(d.sessions) <= limit {
		for _, s := range d.sessions {
			selected[s.ID] = true
		}
	} else {
		var urgent, normal []model.Session
		for _, s := range d.sessions {
			active, busy, waiting, _, _ := d.sessionStatus(s.ID)
			if active || waiting || busy || s.Status == "running" {
				urgent = append(urgent, s)
			} else {
				normal = append(normal, s)
			}
		}
		for _, s := range append(urgent, normal...) {
			if len(selected) >= limit {
				break
			}
			selected[s.ID] = true
		}
	}
	tabs := make([]titlebarTab, 0, limit+1)
	for _, s := range d.sessions {
		if !selected[s.ID] {
			continue
		}
		active, busy, waiting, _, _ := d.sessionStatus(s.ID)
		tabs = append(tabs, titlebarTab{
			Session: s,
			Title:   s.Title,
			Active:  active,
			Busy:    busy || s.Status == "running",
			Waiting: waiting,
		})
	}
	if showDraft {
		waiting := false
		for _, item := range cur.Items {
			if item.ApprovalID != "" {
				waiting = true
				break
			}
		}
		tabs = append(tabs, titlebarTab{
			DraftKey: cur.Key,
			Title:    cur.title(d.sessions),
			Active:   true,
			Busy:     cur.Busy,
			Waiting:  waiting,
		})
	}
	return tabs
}

func (d *desktop) telemetrySummary(v *conversation) (tpsText, cacheText, costText string) {
	tpsText, cacheText = "—", "—"
	if stats := v.State.Statistics; stats != nil {
		if stats.LastTPS != nil {
			tpsText = fmt.Sprintf("%.1f", *stats.LastTPS)
		} else if stats.TPS != nil {
			tpsText = fmt.Sprintf("%.1f", *stats.TPS)
		}
		if stats.Cost != nil {
			costText = formatUSD(*stats.Cost)
		}
	}
	if usage := v.State.Usage; usage != nil && usage.Available && usage.Input > 0 {
		pct := min(100, float64(usage.CacheRead)/float64(usage.Input)*100)
		cacheText = fmt.Sprintf("%.0f%%", pct)
	}
	return
}

type menuRow struct {
	Label    string
	Shortcut string
	Checked  bool
	Disabled bool
	Divider  bool
	Run      func()
}

func (d *desktop) titlebarMenu(c *ui.Context, p palette, id, label string, items []menuRow) {
	open := d.menuOpen == id
	btn := ui.ButtonBase(c.Key("menu-"+id)).Label(tr(label)).Height(28).Padding(0, 9).Radius(7).
		FontSize(p.font(fontSmall)).FontWeight(500).Transition(fastMotion)
	if open {
		btn.Background(p.Elevated).TextColor(p.Text)
		if !p.Dark {
			btn.Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.06))
		}
	} else if btn.Hovered() {
		btn.Background(p.Hover).TextColor(p.Text)
		if d.menuOpen != "" {
			d.menuOpen = id
		}
	} else {
		btn.TextColor(p.Text2)
	}
	btn.Children(func() {
		ui.Text(c, tr(label)).NoWrap()
	})
	if btn.Clicked() {
		d.ctxMenu = nil
		if open {
			d.menuOpen = ""
		} else {
			d.menuOpen = id
		}
	}
	popOpen := d.menuOpen == id
	ui.PopoverBase(c, btn, &popOpen, func(panel ui.Element) {
		panel.Width(232).Padding(6).Margin(4, 0, 0, 0).Radius(12).Clip().
			Background(p.Elevated).Border(1, p.Border).
			Shadow(0, 12, 32, -6, ui.RGBA(0, 0, 0, 0.18))
		panel.FocusGroup(ui.Vertical)
		for i, item := range items {
			item := item
			if item.Divider {
				ui.Box(c.Key(fmt.Sprintf("div-%d", i))).FillWidth().Height(1).Margin(5, 6).Background(p.BorderSubtle)
				continue
			}
			row := ui.ButtonBase(c.Key(fmt.Sprintf("item-%d-%s", i, item.Label))).Label(tr(item.Label)).
				FillWidth().Height(34).Padding(0, 12).Gap(10).Radius(7).Justify(ui.Start).
				Disabled(item.Disabled).Transition(fastMotion)
			if row.Hovered() && !item.Disabled {
				row.Background(p.Hover)
			}
			row.Children(func() {
				textColor := p.Text
				if item.Disabled {
					textColor = p.Text4
				}
				ui.Text(c, tr(item.Label)).Grow(1).SingleLine().FontSize(p.font(fontBody)).TextColor(textColor)
				if item.Checked {
					icon(c, "Check", 13, p.Accent)
				} else if item.Shortcut != "" {
					ui.Text(c, item.Shortcut).NoWrap().Shrink(0).FontSize(p.font(fontSmall)).TextColor(p.Text3)
				}
			})
			if row.Clicked() && item.Run != nil {
				d.menuOpen = ""
				item.Run()
			}
		}
	})
	if open && !popOpen {
		d.menuOpen = ""
	}
}

func (d *desktop) titlebar(c *ui.Context, p palette) {
	v := d.current()
	bar := c.TitleBar()
	mode := "system"
	switch d.preferences.Theme {
	case "light", "daylight", "daylight-paper":
		mode = "light"
	case "dark", "mono-carbon", "t3-noir", "warm-ink":
		mode = "dark"
	}
	// Left padding = bar.Left + 11.5 aligns the 15px PanelLeft icon inside the 28px
	// button optically with the 18px icon rail of the sidebar below.
	ui.Row(c).Height(40).Shrink(0).Padding(0, bar.Right+8, 0, bar.Left+11.5).Gap(4).AlignItems(ui.Center).Background(p.Chrome).
		DragWindow().Children(func() {
		name, label := "PanelLeft", tr("收拢左侧面板")
		if d.preferences.LeftCollapsed {
			name, label = "PanelLeftOpen", tr("展开左侧面板")
		}
		if iconButton(c, p, name, label).Size(28, 28).Clicked() {
			d.preferences.LeftCollapsed = !d.preferences.LeftCollapsed
			d.persist()
		}
		if d.preferences.LeftCollapsed {
			if iconButton(c, p, "SquarePen", tr("新对话")).Size(28, 28).Clicked() {
				d.newSession(v.Workspace)
			}
		}
		ui.Row(c).Gap(2).Shrink(0).AlignItems(ui.Center).Children(func() {
			d.titlebarMenu(c, p, "file", "文件", []menuRow{
				{Label: "新建窗口", Shortcut: "Ctrl+Shift+N", Run: func() {
					if d.openNewWindow != nil {
						d.openNewWindow(v.Workspace)
					}
				}},
				{Label: "新对话", Shortcut: "Ctrl+N", Run: func() { d.newSession(v.Workspace) }},
				{Divider: true},
				{Label: "打开工作区…", Shortcut: "Ctrl+O", Run: func() { d.chooseWorkspace() }},
				{Divider: true},
				{Label: "关闭窗口", Shortcut: "Ctrl+W", Run: func() {
					if d.window != nil {
						d.window.Close()
					}
				}},
				{Label: "退出 Pi Desktop", Shortcut: "Ctrl+Q", Run: func() { mygo.App.Quit() }},
			})
			d.titlebarMenu(c, p, "edit", "编辑", []menuRow{
				{Label: "搜索对话", Shortcut: "Ctrl+Shift+F", Run: func() {
					d.preferences.LeftCollapsed = false
					d.focusSearch = true
					d.persist()
				}},
				{Label: "快捷操作", Shortcut: "Ctrl+K", Run: func() {
					d.modal = "palette"
					d.paletteQuery = ""
				}},
				{Divider: true},
				{Label: "停止当前任务", Shortcut: "Ctrl+.", Disabled: !v.Busy, Run: func() { d.cancel(v) }},
				{Label: "清空当前视图", Shortcut: "Ctrl+L", Disabled: v.Busy, Run: func() {
					v.Items = nil
					v.rebuildRows()
				}},
			})
			d.titlebarMenu(c, p, "view", "视图", []menuRow{
				{Label: "左侧面板", Shortcut: "Ctrl+B", Checked: !d.preferences.LeftCollapsed, Run: func() {
					d.preferences.LeftCollapsed = !d.preferences.LeftCollapsed
					d.persist()
				}},
				{Label: "右侧工作台", Shortcut: "Ctrl+Shift+B", Checked: !d.preferences.RightCollapsed, Run: func() {
					d.setRightCollapsed(!d.preferences.RightCollapsed)
				}},
				{Divider: true},
				{Label: "浅色主题", Checked: mode == "light", Run: func() {
					d.preferences.Theme = "light"
					d.applyAppearance()
					d.persist()
				}},
				{Label: "深色主题", Checked: mode == "dark", Run: func() {
					d.preferences.Theme = "dark"
					d.applyAppearance()
					d.persist()
				}},
				{Label: "跟随系统", Checked: mode == "system", Run: func() {
					d.preferences.Theme = "system"
					d.applyAppearance()
					d.persist()
				}},
				{Divider: true},
				{Label: "放大界面", Run: func() {
					d.preferences.FontScale = min(1.2, d.preferences.FontScale+0.1)
					d.persist()
				}},
				{Label: "缩小界面", Run: func() {
					d.preferences.FontScale = max(0.85, d.preferences.FontScale-0.1)
					d.persist()
				}},
				{Label: "还原默认缩放", Run: func() {
					d.preferences.FontScale = 1
					d.persist()
				}},
			})
			d.titlebarMenu(c, p, "help", "帮助", []menuRow{
				{Label: "键盘快捷键", Shortcut: "Ctrl+/", Run: func() { d.modal = "shortcuts" }},
				{Label: "重新加载 Pi 资源", Run: func() {
					d.reloadPiResources(func(err error) {
						if err == nil {
							d.toast(tr("Pi 资源"), tr("已重新加载扩展、技能和提示模板"), "success")
						}
					})
				}},
				{Label: "打开 ~/.pi/agent 目录", Disabled: d.piConfig.AgentDir == "", Run: func() {
					dir := d.piConfig.AgentDir
					go func() { _ = mygo.Shell.OpenPath(dir) }()
				}},
				{Divider: true},
				{Label: "关于 Pi Desktop", Run: func() { d.openSettings("about") }},
			})
		})
		ui.Spacer(c)
	})
}

func sidebarActionRow(c *ui.Context, p palette, iconName, label, shortcut string) ui.Element {
	row := ui.ButtonBase(c).Label(tr(label)).FillWidth().Height(34).Padding(0, 10).Gap(8).Radius(8).Justify(ui.Start).Transition(fastMotion)
	if row.Hovered() {
		row.Background(p.Hover)
	}
	row.Children(func() {
		icon(c, iconName, 15, p.Text2)
		ui.Text(c, tr(label)).Grow(1).SingleLine().FontSize(p.font(fontBody)).FontWeight(450).TextColor(p.Text)
		if shortcut != "" && row.Hovered() {
			ui.Text(c, shortcut).NoWrap().Shrink(0).FontSize(p.font(fontCaption)).TextColor(p.Text3)
		}
	})
	return row
}

const defaultVisibleProjectSessions = 5

func (d *desktop) sidebar(c *ui.Context, p palette) {
	v := d.current()
	ui.Column(c).Fill().Children(func() {
		ui.Column(c).Padding(4, 8, 4, 8).Gap(2).Children(func() {
			if sidebarActionRow(c, p, "SquarePen", "新对话", "Ctrl+N").Clicked() {
				d.newSession(v.Workspace)
			}
			search := ui.Row(c).Height(32).Padding(0, 8, 0, 10).Gap(9).Radius(8).Background(ui.Transparent).Transition(fastMotion)
			if search.FocusWithin() {
				search.Background(p.Elevated).Border(1, p.Border)
			} else if search.Hovered() {
				search.Background(p.Hover)
			}
			search.Children(func() {
				icon(c, "Search", 14, p.Text3)
				input := ui.TextInputBase(c, &d.search).Grow(1).Placeholder(tr("搜索项目或对话")).Label(tr("搜索对话")).FontSize(p.font(fontBody))
				if d.focusSearch {
					input.Focus()
					d.focusSearch = false
				}
				if d.search != "" && iconButton(c, p, "X", tr("清除搜索")).Size(20, 20).Clicked() {
					d.search = ""
				}
			})
		})
		ui.Scroll(c).Grow(1).Padding(2, 8, 8, 8).Children(func() {
			list := ui.Column(c.Key("session-list"))
			d.sessionListBounds = list.Bounds()
			list.Children(func() {
				d.activeRowSeen = false
				query := strings.TrimSpace(d.search)
				searching := query != ""
				tree := buildWorkspaceTree(
					d.sessions,
					v.Workspace,
					d.recent,
					d.justOpenedWorkspace,
					d.hiddenWorkspaces,
					query,
					func(s model.Session) string {
						branch, _, _ := d.sessionMeta(s)
						return branch
					},
				)
				if len(tree.Pinned) > 0 {
					sideHeading(c, p, tr("置顶"))
					for _, session := range tree.Pinned {
						d.sessionRow(c, p, session, true, false)
					}
				}
				ui.Row(c).Padding(10, 4, 4, 10).Gap(2).Children(func() {
					ui.Text(c, tr("项目")).Grow(1).FontSize(p.font(fontCaption)).FontWeight(550).TextColor(p.Text3)
					if iconButton(c, p, "FolderPlus", tr("打开工作区")).Size(22, 22).Clicked() {
						d.chooseWorkspace()
					}
					if iconButton(c, p, "RefreshCw", tr("刷新对话列表")).Size(22, 22).Clicked() {
						d.refreshSessions(v)
					}
				})
				for _, project := range tree.Projects {
					d.projectGroupView(c, p, project, searching)
				}
				if len(tree.Unassigned) > 0 {
					sideHeading(c, p, tr("最近"))
					for _, session := range tree.Unassigned {
						d.sessionRow(c, p, session, false, false)
					}
				}
				if len(tree.Pinned) == 0 && len(tree.Projects) == 0 && len(tree.Unassigned) == 0 {
					if searching {
						muted(c, p, tr("没有匹配的项目或对话")).Padding(12, 10).FontSize(p.font(fontSmall))
					} else {
						ui.Column(c).Padding(10, 8).Gap(8).Children(func() {
							muted(c, p, tr("暂无项目工作区")).FontSize(p.font(fontSmall))
							if button(c, p, "打开工作区", "FolderPlus", false).Clicked() {
								d.chooseWorkspace()
							}
						})
					}
				}
			})
			if !d.activeRowSeen {
				d.activeRowY = -1
			}
		})
		d.sidebarFooter(c, p)
	})
}

func (d *desktop) projectGroupView(c *ui.Context, p palette, project workspaceGroup, searching bool) {
	v := d.current()
	exists := d.workspaceAvailable(project.Root)
	isCurrentWorkspace := v.Workspace != "" && samePath(v.Workspace, project.Root)
	isActiveDraft := isCurrentWorkspace && v.SessionID == ""
	collapsed := !searching && d.collapsedProjects[project.Key]

	ui.Column(c.Key("project-"+project.Key)).Margin(0, 0, 6, 0).Children(func() {
		row := ui.Row(c).Height(32).Padding(0, 4, 0, 6).Gap(2).Radius(8).Transition(fastMotion)
		if isActiveDraft {
			row.Background(p.Active)
		} else if row.Hovered() {
			row.Background(p.Hover)
		}
		row.Children(func() {
			tip := project.Root
			if !exists {
				tip += " " + tr("（目录不存在）")
			}
			main := ui.ButtonBase(c).Label(basename(project.Root)).Tooltip(tip).
				Grow(1).Basis(0).MinWidth(0).FillHeight().Padding(0, 4).Gap(8).Justify(ui.Start)
			main.Children(func() {
				iconColor := p.Text2
				textColor := p.Text2
				weight := 450
				switch {
				case !exists:
					iconColor, textColor = p.Text4, p.Text4
				case isActiveDraft:
					iconColor, textColor, weight = p.Text, p.Text, 550
				case isCurrentWorkspace:
					iconColor, textColor, weight = p.Text2, p.Text, 500
				case row.Hovered():
					iconColor, textColor = p.Text, p.Text
				}
				icon(c, "Folder", 15, iconColor)
				ui.Text(c, basename(project.Root)).Grow(1).Basis(0).MinWidth(0).SingleLine().
					FontSize(p.font(fontBody)).FontWeight(weight).TextColor(textColor)
			})
			if main.Clicked() {
				d.selectWorkspace(project.Root)
			}
			if main.RightClicked() {
				d.openContextMenuAt(main, d.projectMenuItems(project, collapsed, exists))
			}
			if row.Hovered() {
				if iconButton(c, p, "SquarePen", tr("在此工作区新建对话")).Size(22, 22).Clicked() {
					d.newSession(project.Root)
				}
				if len(project.Sessions) > 0 && !searching {
					chevIcon, chevLabel := "ChevronDown", tr("折叠对话")
					if collapsed {
						chevIcon, chevLabel = "ChevronRight", tr("展开对话")
					}
					if iconButton(c, p, chevIcon, chevLabel).Size(22, 22).Clicked() {
						if collapsed {
							delete(d.collapsedProjects, project.Key)
						} else {
							if d.collapsedProjects == nil {
								d.collapsedProjects = map[string]bool{}
							}
							d.collapsedProjects[project.Key] = true
						}
					}
				}
			} else if collapsed && len(project.Sessions) > 0 {
				ui.Row(c).Gap(2).Padding(0, 4, 0, 2).Shrink(0).Children(func() {
					ui.Text(c, fmt.Sprint(len(project.Sessions))).NoWrap().Font(monoFont).FontSize(p.font(fontMicro)).TextColor(p.Text4)
					icon(c, "ChevronRight", 12, p.Text4)
				})
			}
		})
		if row.RightClicked() {
			d.openContextMenuAt(row, d.projectMenuItems(project, collapsed, exists))
		}

		if collapsed || len(project.Sessions) == 0 {
			return
		}
		expanded := searching || d.expandedProjects[project.Key]
		limit := len(project.Sessions)
		if !expanded && limit > defaultVisibleProjectSessions {
			limit = defaultVisibleProjectSessions
		}
		for _, session := range project.Sessions[:limit] {
			d.sessionRow(c, p, session, false, true)
		}
		if !searching && len(project.Sessions) > defaultVisibleProjectSessions {
			toggleLabel := tr("展开显示")
			toggleTip := trf("显示全部 %d 条对话", len(project.Sessions))
			if expanded {
				toggleLabel = tr("收起")
				toggleTip = tr("仅显示最近对话")
			}
			more := ui.ButtonBase(c.Key("more-"+project.Key)).Label(toggleLabel).Tooltip(toggleTip).
				FillWidth().Height(28).Padding(0, 8, 0, 33).Radius(7).Justify(ui.Start).Transition(fastMotion)
			if more.Hovered() {
				more.Background(p.Hover)
			}
			more.Children(func() {
				color := p.Text3
				if more.Hovered() {
					color = p.Text2
				}
				ui.Text(c, toggleLabel).SingleLine().FontSize(p.font(fontSmall)).FontWeight(450).TextColor(color)
			})
			if more.Clicked() {
				if d.expandedProjects == nil {
					d.expandedProjects = map[string]bool{}
				}
				if expanded {
					delete(d.expandedProjects, project.Key)
				} else {
					d.expandedProjects[project.Key] = true
				}
			}
		}
	})
}

func (d *desktop) projectMenuItems(project workspaceGroup, collapsed, exists bool) []contextMenuItem {
	items := []contextMenuItem{
		{Icon: "SquarePen", Label: "在此工作区新建对话", Run: func() { d.newSession(project.Root) }},
	}
	if d.openNewWindow != nil {
		items = append(items, contextMenuItem{
			Icon:  "ExternalLink",
			Label: "在新窗口中打开",
			Run:   func() { d.openNewWindow(project.Root) },
		})
	}
	items = append(items, contextMenuItem{
		Icon:     "FolderOpen",
		Label:    "在文件夹中显示",
		Disabled: !exists,
		Run: func() {
			root := project.Root
			go func() { _ = mygo.Shell.OpenPath(root) }()
		},
	})
	if len(project.Sessions) > 0 {
		items = append(items, contextMenuItem{Divider: true})
		label := "折叠对话"
		ic := "ChevronUp"
		if collapsed {
			label = "展开对话"
			ic = "ChevronDown"
		}
		items = append(items, contextMenuItem{
			Icon:  ic,
			Label: label,
			Run: func() {
				if collapsed {
					delete(d.collapsedProjects, project.Key)
				} else {
					if d.collapsedProjects == nil {
						d.collapsedProjects = map[string]bool{}
					}
					d.collapsedProjects[project.Key] = true
				}
			},
		})
	}
	items = append(items,
		contextMenuItem{Divider: true},
		contextMenuItem{
			Icon:   "Trash2",
			Label:  "从列表移除",
			Danger: true,
			Run:    func() { d.removeWorkspace(project.Root) },
		},
	)
	return items
}

// sideHeading labels a group of the sidebar.
func sideHeading(c *ui.Context, p palette, label string) {
	ui.Text(c, label).FontSize(p.font(fontCaption)).FontWeight(550).TextColor(p.Text3).Padding(12, 10, 4, 10)
}

// sidebarFooter contains only the single Settings entry, matching ChatGPT's clean footer.
func (d *desktop) sidebarFooter(c *ui.Context, p palette) {
	ui.Column(c).Shrink(0).Padding(6, 8, 10, 8).Background(p.Chrome).Children(func() {
		if sidebarActionRow(c, p, "Settings2", "设置", "Ctrl+,").Clicked() {
			d.openSettings("general")
		}
	})
}

// userName is who the greeting greets: the account's name, as Windows
// shows it, capitalized.
var userName = sync.OnceValue(func() string {
	name := os.Getenv("USERNAME")
	if name == "" {
		name = os.Getenv("USER")
	}
	if current, err := user.Current(); err == nil && name == "" {
		name = current.Username
	}
	if i := strings.LastIndexAny(name, `\/`); i >= 0 {
		name = name[i+1:]
	}
	if name == "" {
		return "Pi"
	}
	runes := []rune(name)
	return strings.ToUpper(string(runes[:1])) + string(runes[1:])
})

func (d *desktop) sessionRow(c *ui.Context, p palette, session model.Session, pinned, nested bool) {
	marginY := float32(2)
	rowHeight := float32(32)
	if nested {
		marginY = 1
		rowHeight = 30
	}
	ui.Column(c.Key("session-"+session.ID)).Margin(marginY, 0).Children(func() {
		active, busy, waiting, unread, _ := d.sessionStatus(session.ID)
		busy = busy || session.Status == "running"
		row := ui.Row(c).Height(rowHeight).Radius(8).Transition(fastMotion)
		if nested {
			row.Padding(0, 4, 0, 0)
		} else {
			row.Padding(0, 4)
		}
		if active {
			row.Background(p.Active)
			b := row.Bounds()
			if b.H > 0 && d.sessionListBounds.H > 0 {
				d.activeRowY = b.Y - d.sessionListBounds.Y
				d.activeRowSeen = true
			}
		} else if row.Hovered() {
			row.Background(p.Hover)
		}
		row.Children(func() {
			main := ui.ButtonBase(c).Label(session.Title).Grow(1).Basis(0).MinWidth(0).FillHeight().Justify(ui.Start)
			if nested {
				main.Padding(0, 4, 0, 0).Gap(0)
			} else {
				main.Padding(0, 6).Gap(7)
			}
			main.Children(func() {
				if nested {
					// 33px left gutter aligns child text directly under the parent folder name
					// while reserving room for running/waiting/unread status dots without shifting text.
					ui.Row(c).Width(33).FillHeight().Center().Shrink(0).Children(func() {
						switch {
						case waiting:
							pulse(c, 6, 6, 3, p.Warning, 1600*time.Millisecond, 0.5, 1).Tooltip(tr("等待你的确认"))
						case busy:
							pulse(c, 6, 6, 3, p.Accent, 1600*time.Millisecond, 0.45, 1)
						case unread:
							ui.Box(c).Size(6, 6).Radius(99).Background(p.Accent).Shrink(0)
						}
					})
				} else {
					switch {
					case waiting:
						pulse(c, 6, 6, 3, p.Warning, 1600*time.Millisecond, 0.5, 1).Tooltip(tr("等待你的确认"))
					case busy:
						pulse(c, 6, 6, 3, p.Accent, 1600*time.Millisecond, 0.45, 1)
					case unread:
						ui.Box(c).Size(6, 6).Radius(99).Background(p.Accent).Shrink(0)
					}
					if pinned {
						icon(c, "Pin", 11, p.Text3)
					}
				}
				color, weight := p.Text2, 450
				if active {
					color, weight = p.Text, 550
				} else if row.Hovered() {
					color = p.Text
				}
				ui.Text(c, session.Title).Grow(1).Basis(0).MinWidth(0).SingleLine().FontSize(p.font(fontBody)).FontWeight(weight).TextColor(color)
				if pinned && session.Workspace != "" && !row.Hovered() {
					ui.Text(c, basename(session.Workspace)).NoWrap().Shrink(0).MaxWidth(76).SingleLine().FontSize(p.font(fontMicro)).TextColor(p.Text4)
				}
			})
			if main.DoubleClicked() {
				d.startRename(session)
			} else if main.Clicked() {
				d.openSession(session)
			}
			if main.RightClicked() {
				d.openContextMenuAt(main, d.sessionMenuItems(session))
			}
			if row.Hovered() {
				more := iconButton(c, p, "Ellipsis", tr("任务操作")).Size(22, 22)
				if more.Clicked() {
					d.openDropdownBelow(more, d.sessionMenuItems(session))
				}
			}
		})
		if row.RightClicked() {
			d.openContextMenuAt(row, d.sessionMenuItems(session))
		}
	})
}

func (d *desktop) sessionMenuItems(session model.Session) []contextMenuItem {
	pinLabel, pinIcon := "置顶", "Pin"
	if session.Pinned {
		pinLabel, pinIcon = "取消置顶", "PinOff"
	}
	running := false
	for _, view := range d.views {
		if view.SessionID == session.ID && view.Busy {
			running = true
		}
	}
	return []contextMenuItem{
		{Icon: "Pencil", Label: "重命名", Run: func() { d.startRename(session) }},
		{Icon: pinIcon, Label: pinLabel, Run: func() {
			d.sessionAction("pinSession", session.ID, map[string]any{"pinned": !session.Pinned})
		}},
		{Divider: true},
		{Icon: "Trash2", Label: "删除任务", Danger: true, Disabled: running, Run: func() {
			d.deleteID = session.ID
			d.modal = "delete"
		}},
	}
}

// greeting greets by the time of day, as Claude does.
func greeting(now time.Time) string {
	switch hour := now.Hour(); {
	case hour >= 5 && hour < 11:
		return tr("早上好")
	case hour >= 11 && hour < 13:
		return tr("中午好")
	case hour >= 13 && hour < 18:
		return tr("下午好")
	}
	return tr("晚上好")
}

var suggestionPrompts = []struct{ Icon, Label, Prompt string }{
	{"GitCompare", "审查改动", "审查当前工作区未提交的改动，指出问题与风险。"},
	{"Bug", "定位问题", "帮我定位并修复这个问题："},
	{"FlaskConical", "补充测试", "为最近改动的代码补充测试，并运行它们。"},
	{"BookOpen", "了解项目", "梳理这个项目的结构、入口和关键模块。"},
	{"Hammer", "实现功能", "实现以下功能："},
}

func (d *desktop) welcome(c *ui.Context, p palette) {
	v := d.current()
	_, height := c.Size()
	ui.Box(c).Fill().Children(func() {
		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).FillWidth().MinHeight(height - 64).Center().Children(func() {
				ui.Column(c).FillWidth().MaxWidth(720).Padding(32, 32, 48, 32).Margin(0, ui.Auto).Children(func() {
					if v.Workspace != "" {
						ui.Column(c).FillWidth().AlignItems(ui.Center).Gap(14).Margin(0, 0, 26, 0).Transition(enterMotion).Children(func() {
							spark(c, 38, p.Accent, false)
							ui.Row(c).FillWidth().Justify(ui.Center).AlignItems(ui.Center).Wrap().Gap(6).Children(func() {
								ui.Text(c, tr("你想在")).Font(p.Prose).FontSize(p.font(fontHero)).FontWeight(600).TextColor(p.Text).LetterSpacing(-0.4)
								wsBtn := ui.ButtonBase(c).Label(tr("切换工作区")).Tooltip(v.Workspace).
									Padding(0, 2, 4, 2).Cursor(ui.CursorPointer).Transition(fastMotion)
								wsColor := p.Text
								dotColor := p.Text3
								if wsBtn.Hovered() {
									wsColor = p.Text3
									dotColor = p.Text2
								}
								wsBtn.DrawOver(func(painter *ui.Painter, r ui.Rect) {
									y := r.Y + r.H - 2
									dot := float32(2)
									step := float32(5)
									for x := r.X + 1; x+dot <= r.X+r.W-1; x += step {
										painter.Fill(ui.Rect{X: x, Y: y, W: dot, H: dot}, dotColor, dot/2)
									}
								})
								wsBtn.Children(func() {
									ui.Text(c, basename(v.Workspace)).Font(p.Prose).FontSize(p.font(fontHero)).FontWeight(600).TextColor(wsColor).LetterSpacing(-0.4).SingleLine().MaxWidth(320)
								})
								if wsBtn.Clicked() {
									d.chooseWorkspace()
								}
								ui.Text(c, tr("中构建什么？")).Font(p.Prose).FontSize(p.font(fontHero)).FontWeight(600).TextColor(p.Text).LetterSpacing(-0.4)
							})
						})
					} else {
						ui.Row(c).FillWidth().Justify(ui.Center).Gap(14).Margin(0, 0, 26, 0).Transition(enterMotion).Children(func() {
							spark(c, 34, p.Accent, false)
							ui.Text(c, greeting(time.Now())+tr("，")+userName()).Font(p.Prose).FontSize(p.font(fontHero)).FontWeight(600).TextColor(p.Text).LetterSpacing(-0.4).SingleLine().MinWidth(0).Shrink(1)
						})
					}
					d.composer(c, p, true)
					ui.Row(c).Wrap().Justify(ui.Center).Gap(8).Margin(16, 0, 0, 0).Children(func() {
						for _, s := range suggestionPrompts {
							pill := ui.ButtonBase(c).Label(tr(s.Label)).Height(34).Padding(0, 14, 0, 12).Gap(7).Radius(7).Border(1, p.Border).Background(p.Elevated.Alpha(0.55)).Transition(fastMotion)
							if pill.Hovered() {
								pill.Background(p.Hover).BorderColor(p.BorderStrong)
							}
							scale := float32(1)
							if pill.Pressed() {
								scale = 0.96
							}
							pill.AnimatePose(ui.Pose{Scale: scale}, pressMotion)
							pill.Children(func() {
								icon(c, s.Icon, 14, p.Text3)
								ui.Text(c, tr(s.Label)).NoWrap().FontSize(p.font(fontBody)).TextColor(p.Text2)
							})
							if pill.Clicked() {
								v.Draft = tr(s.Prompt)
								d.setCaret(len([]rune(v.Draft)))
								d.focusPrompt = true
							}
						}
					})
					d.recentTasks(c, p)
				})
			})
		})
	})
}

// recentTasks lists the last few tasks under the welcome composer.
func (d *desktop) recentTasks(c *ui.Context, p palette) {
	var recent []model.Session
	for _, s := range d.sessions {
		if k := workspaceKey(s.Workspace); k != "" && d.hiddenWorkspaces[k] {
			continue
		}
		recent = append(recent, s)
	}
	slices.SortStableFunc(recent, func(a, b model.Session) int { return strings.Compare(b.UpdatedAt, a.UpdatedAt) })
	if len(recent) == 0 {
		return
	}
	recent = recent[:min(4, len(recent))]
	ui.Column(c).Margin(36, 0, 0, 0).Gap(2).Children(func() {
		ui.Row(c).Padding(0, 10, 6, 10).Children(func() {
			ui.Text(c, tr("最近任务")).FontSize(p.font(fontSmall)).FontWeight(550).TextColor(p.Text3)
		})
		ui.Column(c).Gap(1).Children(func() {
			for _, session := range recent {
				row := ui.ButtonBase(c.Key("recent-"+session.ID)).Label(tr("打开任务 ")+session.Title).FillWidth().Height(38).Padding(0, 10).Gap(10).Radius(7).Justify(ui.Start).Transition(fastMotion)
				if row.Hovered() {
					row.Background(p.Hover)
				}
				row.Children(func() {
					icon(c, "MessageSquare", 14, p.Text3)
					ui.Text(c, session.Title).Grow(1).Basis(0).MinWidth(0).SingleLine().FontSize(p.font(fontBody)).TextColor(p.Text2)
					ui.Text(c, basename(session.Workspace)).NoWrap().Shrink(0).Font(monoFont).FontSize(p.font(fontCaption)).TextColor(p.Text4)
					stamp := session.UpdatedAt
					if stamp == "" {
						stamp = session.CreatedAt
					}
					ui.Text(c, relativeTime(stamp)).NoWrap().Shrink(0).Width(52).TextAlign(ui.End).Font(monoFont).FontSize(p.font(fontCaption)).TextColor(p.Text4)
				})
				if row.Clicked() {
					d.openSession(session)
				}
			}
		})
	})
}

func (d *desktop) shortcuts(c *ui.Context) {
	v := d.current()
	if c.Shortcut(ui.Cmd, ui.KeyK) {
		if d.modal == "palette" {
			d.modal = ""
		} else {
			d.modal = "palette"
			d.paletteQuery = ""
		}
		return
	}
	if d.modal != "" || d.settings != nil {
		return
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyN) {
		if d.openNewWindow != nil {
			d.openNewWindow(v.Workspace)
		}
	}
	if c.Shortcut(ui.Cmd, ui.KeyN) {
		d.newSession(v.Workspace)
	}
	if c.Shortcut(ui.Cmd, ui.KeyO) {
		d.chooseWorkspace()
	}
	if c.Shortcut(ui.Cmd, ui.KeyW) {
		if d.window != nil {
			d.window.Close()
		}
	}
	if c.Shortcut(ui.Cmd, ui.KeyQ) {
		mygo.App.Quit()
	}
	if c.Shortcut(ui.Cmd, ui.KeyComma) || c.Shortcut(ui.Cmd, ui.KeyI) {
		d.openSettings("general")
	}
	if c.Shortcut(ui.Cmd, ui.KeySlash) {
		d.modal = "shortcuts"
	}
	if c.Shortcut(ui.Cmd, ui.KeyB) {
		d.preferences.LeftCollapsed = !d.preferences.LeftCollapsed
		d.persist()
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyB) {
		d.setRightCollapsed(!d.preferences.RightCollapsed)
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyL) {
		d.toggleTheme()
	}
	if c.Shortcut(ui.Cmd, ui.KeyL) && !v.Busy {
		v.Items = nil
		v.rebuildRows()
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyF) {
		d.preferences.LeftCollapsed = false
		d.focusSearch = true
		d.persist()
	}
	if c.Shortcut(ui.Cmd, ui.KeyPeriod) && v.Busy {
		d.cancel(v)
	}
	for i, key := range []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4} {
		if c.Shortcut(ui.Cmd, key) {
			d.openWorkKind(legacyTabKind(i))
			d.setRightCollapsed(false)
		}
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyM) {
		d.openWorkKind("chat")
		d.setRightCollapsed(false)
	}
	offset := 0
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyBracketLeft) {
		offset = -1
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyBracketRight) {
		offset = 1
	}
	if offset != 0 && len(d.sessions) > 0 {
		index := 0
		for i, s := range d.sessions {
			if s.ID == v.SessionID {
				index = i
				break
			}
		}
		d.openSession(d.sessions[(index+offset+len(d.sessions))%len(d.sessions)])
	}
}

func (d *desktop) setRightCollapsed(collapsed bool) {
	d.preferences.RightCollapsed = collapsed
	if collapsed {
		d.workMaximized = false
	}
	d.persist()
}

func (d *desktop) toggleTheme() {
	current := resolveThemePreset(d.preferences.Theme, d.preferences.DarkPreset, d.lastDark)
	next := "dark"
	if current == "dark" {
		next = "light"
	}
	d.preferences.Theme = next
	d.applyAppearance()
	d.persist()
}

func (d *desktop) toastView(c *ui.Context, p palette) {
	now := time.Now()
	d.toasts = slices.DeleteFunc(d.toasts, func(t toast) bool { return now.Sub(t.At) > 6*time.Second })
	if len(d.toasts) == 0 {
		return
	}
	ui.Overlay(c, func() {
		ui.Column(c).Absolute().Right(18).Bottom(18).Width(320).Gap(8).Children(func() {
			for _, entry := range d.toasts {
				shadowAlpha := float32(0.14)
				if p.Dark {
					shadowAlpha = 0.42
				}
				toastCard := ui.Column(c.Key(entry.ID)).Padding(12, 14).Radius(11).Clip().Background(p.Elevated).Border(1, p.Border).Shadow(0, 12, 32, -6, ui.RGBA(0, 0, 0, shadowAlpha)).Transition(enterMotion)
				toastCard.Children(func() {
					ui.Row(c).Gap(8).Children(func() {
						icon(c, "CircleCheck", 15, p.Success)
						ui.Text(c, tr(entry.Title)).FontSize(p.font(fontBody)).FontWeight(600).Grow(1)
						if iconButton(c, p, "X", tr("关闭通知")).Size(20, 20).Clicked() {
							d.toasts = slices.DeleteFunc(d.toasts, func(t toast) bool { return t.ID == entry.ID })
						}
					})
					if entry.Detail != "" {
						muted(c, p, entry.Detail).Margin(5, 0, 0, 0)
					}
					if entry.SessionID != "" && button(c, p, tr("查看任务"), "ArrowUpRight", false).Margin(6, 0, 0, 0).Clicked() {
						for _, s := range d.sessions {
							if s.ID == entry.SessionID {
								d.openSession(s)
								break
							}
						}
					}
				})
			}
		})
	})
	c.After(time.Second)
}

func (d *desktop) title() string { return fmt.Sprintf("Pi Desktop - %s", d.current().title(d.sessions)) }
