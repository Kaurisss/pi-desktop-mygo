package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"pi.desktop/internal/model"
)

type contextMenuItem struct {
	Icon     string
	Label    string
	Shortcut string
	Danger   bool
	Disabled bool
	Divider  bool
	Run      func()
}

type contextMenuState struct {
	X, Y       float32
	Items      []contextMenuItem
	justOpened bool
}

func (d *desktop) openContextMenu(x, y float32, items []contextMenuItem) {
	if len(items) == 0 {
		return
	}
	d.menuOpen = ""
	d.ctxMenu = &contextMenuState{
		X:          x,
		Y:          y,
		Items:      items,
		justOpened: true,
	}
}

func (d *desktop) openContextMenuAt(el ui.Element, items []contextMenuItem) {
	b := el.Bounds()
	x, y := b.X+b.W/2, b.Y+b.H
	if px, py, ok := el.PointerPosition(); ok {
		x, y = b.X+px, b.Y+py
	}
	d.openContextMenu(x, y, items)
}

func (d *desktop) openDropdownBelow(el ui.Element, items []contextMenuItem) {
	b := el.Bounds()
	d.openContextMenu(b.X, b.Y+b.H+4, items)
}

func (d *desktop) startRename(session model.Session) {
	d.ctxMenu = nil
	d.menuOpen = ""
	d.focusPrompt = false
	d.renameID = session.ID
	d.renameText = session.Title
	d.modal = "rename"
}

func (d *desktop) contextMenuOverlay(c *ui.Context, p palette) {
	menu := d.ctxMenu
	if menu == nil {
		return
	}
	justOpened := menu.justOpened
	menu.justOpened = false

	winW, winH := c.Size()
	menuW := float32(214)
	menuH := float32(10)
	for _, item := range menu.Items {
		if item.Divider {
			menuH += 9
		} else {
			menuH += 32
		}
	}
	x := menu.X
	y := menu.Y
	if winW > 0 && x+menuW+8 > winW {
		x = max(8, winW-menuW-8)
	}
	if winH > 0 && y+menuH+8 > winH {
		y = max(8, y-menuH)
		if y+menuH+8 > winH {
			y = max(8, winH-menuH-8)
		}
	}
	x = max(8, x)
	y = max(8, y)

	ui.Overlay(c, func() {
		shadowAlpha := float32(0.18)
		if p.Dark {
			shadowAlpha = 0.42
		}
		panel := ui.Column(c.Key("custom-context-menu")).Absolute().Left(x).Top(y).Width(menuW).
			Padding(5).Radius(11).Clip().Background(p.Elevated).Border(1, p.Border).
			Shadow(0, 12, 32, -6, ui.RGBA(0, 0, 0, shadowAlpha)).
			Transition(ui.ElementTransition{
				Duration: 130 * time.Millisecond,
				Ease:     ui.CubicBezier(0.2, 0.85, 0.25, 1),
				Enter:    &ui.Motion{Y: -4, Scale: 0.98, Opacity: 0},
			})
		panel.FocusGroup(ui.Vertical)
		panel.Children(func() {
			for i, item := range menu.Items {
				item := item
				if item.Divider {
					ui.Box(c.Key(fmt.Sprintf("ctx-div-%d", i))).FillWidth().Height(1).Margin(4, 6).Background(p.BorderSubtle)
					continue
				}
				row := ui.ButtonBase(c.Key(fmt.Sprintf("ctx-item-%d-%s", i, item.Label))).Label(tr(item.Label)).
					FillWidth().Height(32).Padding(0, 10).Gap(9).Radius(7).Justify(ui.Start).
					Disabled(item.Disabled).Transition(fastMotion)
				if row.Hovered() && !item.Disabled {
					if item.Danger {
						row.Background(p.DangerSoft)
					} else {
						row.Background(p.Hover)
					}
				}
				row.Children(func() {
					iconColor := p.Text3
					textColor := p.Text
					switch {
					case item.Disabled:
						iconColor, textColor = p.Text4, p.Text4
					case item.Danger:
						iconColor, textColor = p.Danger, p.Danger
					case row.Hovered():
						iconColor = p.Text
					}
					if item.Icon != "" {
						icon(c, item.Icon, 14, iconColor)
					}
					ui.Text(c, tr(item.Label)).Grow(1).SingleLine().FontSize(p.font(fontBody)).FontWeight(450).TextColor(textColor)
					if item.Shortcut != "" {
						ui.Text(c, item.Shortcut).NoWrap().Shrink(0).FontSize(p.font(fontSmall)).TextColor(p.Text3)
					}
				})
				if row.Clicked() && !item.Disabled {
					d.ctxMenu = nil
					if item.Run != nil {
						item.Run()
					}
				}
			}
		})
		if (!justOpened && panel.PressedOutside()) || panel.OverlayShortcut(0, ui.KeyEscape) {
			d.ctxMenu = nil
		}
	})
}

func (d *desktop) overlays(c *ui.Context, p palette) {
	if d.ctxMenu != nil {
		d.contextMenuOverlay(c, p)
	}
	if d.imagePreview != nil {
		d.imagePreviewOverlay(c, p)
	}
	if d.settings != nil {
		d.settingsView(c, p)
	}
	if d.extDialog != nil {
		d.extensionDialogOverlay(c, p)
	}
	if d.modal == "" {
		return
	}
	open := true
	ui.DialogBase(c, &open, func(back, panel ui.Element) {
		back.Material(modalBackdrop{p.Overlay})
		panel.Width(640).MaxWidthPercent(90).MaxHeightPercent(90).Padding(0).Radius(13).Clip().Background(p.Elevated).Border(1, p.Border).Shadow(0, 30, 80, -12, ui.RGBA(0, 0, 0, 0.32)).
			Transition(ui.ElementTransition{Duration: 240 * time.Millisecond, Ease: ui.CubicBezier(0.2, 0.9, 0.25, 1), Enter: &ui.Motion{Scale: 0.96, Opacity: 0}, Exit: &ui.Motion{Scale: 0.98, Opacity: 0}})
		switch d.modal {
		case "session-tree":
			d.sessionTreeView(c, p, panel, &open)
		case "palette":
			back.Material(modalBackdrop{p.Overlay.Alpha(0.12)})
			panel.Width(680).Radius(13).Margin(110, ui.Auto, ui.Auto, ui.Auto)
			d.commandPalette(c, p, panel)
		case "shortcuts":
			ui.Row(c).Height(60).Padding(0, 16, 0, 24).Children(func() {
				ui.Text(c, tr("键盘快捷键")).Font(sansFont).FontSize(p.font(fontTitle)).FontWeight(600).Grow(1)
				if iconButton(c, p, "X", tr("关闭快捷键")).Clicked() {
					open = false
				}
			})
			ui.Scroll(c).MaxHeight(520).Padding(0, 24, 24, 24).Children(func() { shortcutList(c, p) })
		case "rename":
			panel.Width(420).Padding(22, 24, 20, 24).Gap(12).Label(tr("重命名任务"))
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				ui.Text(c, tr("重命名对话")).Font(sansFont).FontSize(p.font(fontHeading)).FontWeight(600).Grow(1)
				if iconButton(c, p, "X", tr("取消")).Size(26, 26).Clicked() {
					open = false
				}
			})
			input := ui.TextInput(c, &d.renameText).Label(tr("重命名任务")).Placeholder(tr("输入新的对话标题…")).
				FillWidth().Height(36).Radius(8).AutoFocus()
			submitRename := func() {
				trimmed := strings.TrimSpace(d.renameText)
				if trimmed == "" {
					d.toast(tr("重命名失败"), tr("对话标题不能为空"), "warning")
					return
				}
				d.sessionAction("renameSession", d.renameID, map[string]any{"title": trimmed})
				d.renameID = ""
				open = false
			}
			if input.Submitted() {
				submitRename()
			}
			if input.Shortcut(0, ui.KeyEscape) {
				open = false
			}
			ui.Row(c).FillWidth().Margin(4, 0, 0, 0).Gap(8).Justify(ui.End).Children(func() {
				if button(c, p, tr("取消"), "", false).Height(32).Clicked() {
					open = false
				}
				if button(c, p, tr("保存"), "Check", true).Height(32).Clicked() {
					submitRename()
				}
			})
		case "delete":
			// An alert, as macOS centers one: icon, title, text, and two
			// buttons sharing the width.
			panel.Width(380).Padding(26, 24, 20, 24).Gap(10).AlignItems(ui.Center).Label(tr("删除任务"))
			ui.Box(c).Size(48, 48).Radius(10).Background(p.DangerSoft).Center().Margin(0, 0, 4, 0).Children(func() { icon(c, "Trash2", 22, p.Danger) })
			ui.Text(c, tr("删除任务？")).Font(sansFont).FontSize(p.font(fontTitle)).FontWeight(600)
			ui.Text(c, tr("对话记录、运行事件和归档输出将被永久删除，工作区中的文件不受影响。")).TextAlign(ui.Center).FontSize(p.font(fontSmall)).LineHeight(1.55).TextColor(p.Text3)
			ui.Row(c).FillWidth().Margin(10, 0, 0, 0).Gap(8).Children(func() {
				if button(c, p, tr("取消"), "", false).Grow(1).Basis(0).Height(34).Justify(ui.Center).Clicked() {
					open = false
				}
				if button(c, p, tr("删除"), "Trash2", true).Grow(1).Basis(0).Height(34).Justify(ui.Center).Background(p.Danger).TextColor(ui.Hex("#ffffff")).Clicked() {
					d.sessionAction("deleteSession", d.deleteID, nil)
					d.deleteID = ""
					open = false
				}
			})
		}
	})
	if !open {
		if d.modal == "session-tree" {
			if !d.tree.Switching {
				d.closeSessionTree()
			}
			return
		}
		if d.modal == "rename" {
			d.renameID = ""
		}
		d.modal = ""
	}
}

type paletteAction struct {
	Group, Label, Hint, Icon string
	Run                      func()
}

func (d *desktop) commandPalette(c *ui.Context, p palette, panel ui.Element) {
	v := d.current()
	actions := []paletteAction{
		{tr("操作"), tr("新建对话"), "Ctrl N", "SquarePen", func() { d.newSession(v.Workspace) }},
		{tr("操作"), tr("新建窗口"), "Ctrl Shift N", "Plus", func() {
			if d.openNewWindow != nil {
				d.openNewWindow(v.Workspace)
			}
		}},
		{tr("操作"), tr("打开工作区"), "Ctrl O", "FolderOpen", d.chooseWorkspace},
		{tr("操作"), tr("打开设置"), "Ctrl ,", "Settings2", func() { d.openSettings("general") }},
		{tr("操作"), tr("查看键盘快捷键"), "Ctrl /", "Keyboard", func() { d.modal = "shortcuts" }},
		{tr("操作"), tr("切换左侧面板"), "Ctrl B", "PanelLeft", func() { d.preferences.LeftCollapsed = !d.preferences.LeftCollapsed; d.persist() }},
		{tr("操作"), tr("切换右侧工作台"), "Ctrl Shift B", "PanelRight", func() { d.setRightCollapsed(!d.preferences.RightCollapsed) }},
		{tr("操作"), tr("切换深浅色主题"), "Ctrl Shift L", "Palette", d.toggleTheme},
	}
	for _, preset := range themePresets {
		preset := preset
		actions = append(actions, paletteAction{tr("外观"), tr("主题") + " · " + tr(preset.Label), preset.ID, "Palette", func() {
			d.preferences.Theme = preset.ID
			d.applyAppearance()
			d.persist()
		}})
	}
	for _, session := range d.sessions {
		actions = append(actions, paletteAction{tr("任务"), session.Title, basename(session.Workspace), "ArrowUpRight", func() { d.openSession(session) }})
	}
	if strings.TrimSpace(d.paletteQuery) != "" {
		for _, path := range v.Files {
			actions = append(actions, paletteAction{tr("文件"), basename(path), dirname(path), "FileCode2", func() { d.insertMention(path) }})
		}
	}
	filtered := make([]paletteAction, 0, len(actions))
	for _, action := range actions {
		if pathScore(action.Label+" "+action.Hint, d.paletteQuery) >= 0 {
			filtered = append(filtered, action)
		}
	}
	if len(filtered) > 25 {
		filtered = filtered[:25]
	}
	d.paletteIndex = max(0, min(d.paletteIndex, len(filtered)-1))
	run := func(index int) {
		if index >= 0 && index < len(filtered) {
			action := filtered[index]
			d.modal = ""
			action.Run()
		}
	}
	panel.Label(tr("快捷操作"))
	ui.Row(c).Height(64).Padding(0, 20).Gap(12).BorderWidth(0, 0, 1, 0).BorderColor(p.BorderSubtle).Children(func() {
		icon(c, "Search", 20, p.Text2)
		input := ui.TextInputBase(c, &d.paletteQuery).Grow(1).Label(tr("搜索操作和任务")).Placeholder(tr("搜索操作、任务或文件…")).AutoFocus().FontSize(p.font(fontSubhead))
		count := len(filtered)
		input.OnTextKey(func(k ui.TextKey) bool {
			if k.Mods != 0 || count == 0 || (k.Key != ui.KeyUp && k.Key != ui.KeyDown) {
				return false
			}
			if k.Key == ui.KeyDown {
				d.paletteIndex = (d.paletteIndex + 1) % count
			} else {
				d.paletteIndex = (d.paletteIndex + count - 1) % count
			}
			if d.window != nil {
				d.window.Invalidate()
			}
			return true
		})
		if input.Changed() {
			d.paletteIndex = 0
		}
		if input.Submitted() {
			run(d.paletteIndex)
		}
		keycap(c, p, "Esc")
	})
	ui.Scroll(c).MaxHeight(420).Padding(8).Children(func() {
		for i, action := range filtered {
			if i == 0 || filtered[i-1].Group != action.Group {
				ui.Text(c, action.Group).Padding(10, 12, 6, 12).FontSize(p.font(fontCaption)).FontWeight(600).TextColor(p.Text3)
			}
			selected := i == d.paletteIndex
			row := ui.ButtonBase(c).Label(action.Label).FillWidth().Height(42).Padding(0, 10).Gap(12).Radius(7).Cursor(ui.CursorDefault)
			if selected {
				row.Background(p.Active)
			} else if row.Hovered() {
				row.Background(p.Hover)
			}
			row.Children(func() {
				ui.Box(c).Size(28, 28).Shrink(0).Radius(6).Background(p.Elevated).Border(1, p.BorderSubtle).Center().Children(func() {
					icon(c, action.Icon, 15, p.Text2)
				})
				ui.Text(c, action.Label).Grow(1).SingleLine().FontSize(p.font(fontBody))
				if isShortcut(action.Hint) {
					keys(c, p, action.Hint)
				} else {
					muted(c, p, action.Hint).SingleLine().Font(monoFont).FontSize(p.font(fontCaption))
				}
			})
			if row.Clicked() {
				run(i)
			}
		}
		if len(filtered) == 0 {
			empty(c, p, tr("没有匹配“")+d.paletteQuery+tr("”的结果"))
		}
	})
	ui.Row(c).Height(40).Padding(0, 18).Gap(16).BorderWidth(1, 0, 0, 0).BorderColor(p.BorderSubtle).Children(func() {
		for _, hint := range [][2]string{{"↑↓", "选择"}, {"↵", "打开"}, {"Esc", "关闭"}} {
			ui.Row(c).Gap(6).Children(func() {
				keycap(c, p, hint[0])
				muted(c, p, hint[1]).FontSize(p.font(fontCaption))
			})
		}
	})
}

// keycap is one key, drawn as a raised chip.
func keycap(c *ui.Context, p palette, key string) ui.Element {
	return ui.Text(c, key).Font(monoFont).FontSize(p.font(fontMicro)).FontWeight(550).TextColor(p.Text2).MinWidth(20).TextAlign(ui.Center).
		Padding(1, 6).Radius(5).Background(p.Elevated).Border(1, p.Border).Shadow(0, 1, 0, 0, p.Border).SingleLine().Shrink(0)
}

// keys is a shortcut such as "Ctrl Shift B", a keycap per key.
func keys(c *ui.Context, p palette, shortcut string) {
	ui.Row(c).Gap(3).Shrink(0).Children(func() {
		for _, key := range strings.Fields(shortcut) {
			keycap(c, p, key)
		}
	})
}

func isShortcut(hint string) bool {
	return strings.HasPrefix(hint, "Ctrl ") || strings.HasPrefix(hint, "Cmd ") || strings.HasPrefix(hint, "Alt ")
}

var shortcutGroups = []struct {
	Title string
	Items [][2]string
}{
	{"常用", [][2]string{{"Ctrl K", "搜索操作与任务"}, {"Ctrl N", "新建任务"}, {"Ctrl T", "新建并行会话"}, {"Ctrl ,", "打开设置"}, {"Ctrl /", "查看快捷键"}, {"Ctrl Shift F", "搜索任务"}}},
	{"任务", [][2]string{{"Enter", "发送（可改为 Ctrl Enter）"}, {"Shift Enter", "换行"}, {"Ctrl .", "停止当前任务"}, {"↑ / ↓", "在空输入框中浏览历史"}, {"/ · @", "命令与文件引用"}, {"Ctrl L", "清空当前视图"}}},
	{"审批", [][2]string{{"Y", "批准执行"}, {"A", "本会话始终允许该工具"}, {"P", "写入项目规则"}, {"N / Esc", "拒绝"}}},
	{"界面", [][2]string{{"Ctrl B", "收拢任务侧栏"}, {"Ctrl Shift B", "收拢工作台"}, {"Alt 1-4", "切换并行会话标签"}, {"Ctrl 1-4", "切换工作台标签"}, {"Ctrl Shift M", "新建侧边聊天"}, {"Ctrl Shift L", "切换主题预设"}, {"Ctrl Shift [ / ]", "切换到上 / 下一个任务"}}},
}

func shortcutList(c *ui.Context, p palette) {
	for _, group := range shortcutGroups {
		section(c, p, group.Title, "", func() {
			for _, entry := range group.Items {
				settingsRow(c, p, entry[1], "", func() {
					if strings.Contains(entry[0], " / ") || strings.Contains(entry[0], " · ") {
						keycap(c, p, entry[0])
					} else {
						keys(c, p, entry[0])
					}
				})
			}
		})
	}
}
