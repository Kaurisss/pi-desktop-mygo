package main

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"pi.desktop/internal/model"
)

type extensionDialogState struct {
	Request    model.ExtensionUIRequest
	InputText  string
	Submitting bool
}

func (d *desktop) handleExtensionUIRequest(clientKey, sessionID string, req model.ExtensionUIRequest) {
	if req.Method == "closeDialog" {
		if d.extDialog != nil && d.extDialog.Request.ID == req.ID {
			d.extDialog = nil
			d.promoteNextExtensionDialog()
		} else {
			d.extDialogQueue = slices.DeleteFunc(d.extDialogQueue, func(q model.ExtensionUIRequest) bool {
				return q.ID == req.ID
			})
		}
		return
	}

	var v *conversation
	if isSideChatKey(clientKey) {
		if d.sideChats != nil {
			v = d.sideChats[clientKey]
		}
		if v == nil {
			return
		}
	} else {
		if clientKey != "" {
			v = d.views[clientKey]
			if v == nil && d.sideChats != nil {
				v = d.sideChats[clientKey]
			}
		}
		if v == nil && sessionID != "" {
			for _, candidate := range d.views {
				if candidate.SessionID == sessionID {
					v = candidate
					break
				}
			}
			if v == nil && d.sideChats != nil {
				for _, candidate := range d.sideChats {
					if candidate.SessionID == sessionID {
						v = candidate
						break
					}
				}
			}
		}
		if v == nil {
			if clientKey != "" || sessionID != "" {
				// Event targets a closed conversation or another window; drop it.
				return
			}
			v = d.mainConversation()
		}
	}
	if v == nil {
		return
	}

	switch req.Method {
	case "notify":
		tone := req.NotifyType
		if tone == "" {
			tone = "info"
		}
		d.toast(tr("Pi 扩展通知"), req.Message, tone)
	case "setStatus":
		items := slices.DeleteFunc(slices.Clone(v.State.StatusItems), func(e model.StatusEntry) bool {
			return e.Key == req.StatusKey
		})
		if strings.TrimSpace(req.StatusText) != "" {
			items = append(items, model.StatusEntry{Key: req.StatusKey, Text: req.StatusText})
		}
		v.State.StatusItems = items
	case "setWidget":
		widgets := slices.DeleteFunc(slices.Clone(v.State.Widgets), func(w model.WidgetEntry) bool {
			return w.Key == req.WidgetKey
		})
		if len(req.WidgetLines) > 0 {
			widgets = append(widgets, model.WidgetEntry{
				Key:       req.WidgetKey,
				Lines:     req.WidgetLines,
				Placement: req.WidgetPlacement,
			})
		}
		v.State.Widgets = widgets
	case "setTitle":
		if !v.isSideChat() && d.window != nil && strings.TrimSpace(req.Title) != "" {
			d.window.SetTitle(req.Title)
		}
	case "set_editor_text":
		v.Draft = req.Text
		if v.isSideChat() {
			v.SideFocusPrompt = true
		} else {
			d.focusPrompt = true
		}
	case "openUrl":
		if req.URL != "" {
			url := req.URL
			go func() {
				_ = mygo.Shell.OpenExternal(url)
			}()
		}
		title := req.Title
		if title == "" {
			title = tr("浏览器授权")
		}
		d.toast(title, req.Message, "info")
		if req.UserCode != "" {
			d.enqueueExtensionDialog(req)
		}
	case "confirm", "select", "input", "editor":
		d.enqueueExtensionDialog(req)
		title := req.Title
		if title == "" {
			title = tr("Pi 需要你的输入")
		}
		d.signal(v, title, req.Message)
	}
}

func (d *desktop) enqueueExtensionDialog(req model.ExtensionUIRequest) {
	if d.extDialog == nil {
		d.extDialog = &extensionDialogState{
			Request:   req,
			InputText: req.Prefill,
		}
		return
	}
	d.extDialogQueue = append(d.extDialogQueue, req)
}

func (d *desktop) promoteNextExtensionDialog() {
	if d.extDialog != nil || len(d.extDialogQueue) == 0 {
		return
	}
	next := d.extDialogQueue[0]
	d.extDialogQueue = d.extDialogQueue[1:]
	d.extDialog = &extensionDialogState{
		Request:   next,
		InputText: next.Prefill,
	}
}

func (d *desktop) resolveExtensionDialog(value string, confirmed, cancelled bool) {
	dlg := d.extDialog
	if dlg == nil || dlg.Submitting {
		return
	}
	req := dlg.Request
	d.extDialog = nil
	d.promoteNextExtensionDialog()

	// Informational device-code dialog does not expect a bridge reply.
	if req.Method == "openUrl" {
		return
	}

	params := map[string]any{"id": req.ID}
	if cancelled {
		params["cancelled"] = true
	} else if req.Method == "confirm" {
		params["confirmed"] = confirmed
	} else {
		params["value"] = value
	}
	d.request(d.current(), "respondExtensionUI", params, nil, func(err error) {
		if err != nil {
			d.toast(tr("扩展交互响应失败"), err.Error(), "error")
		}
	})
}

func (d *desktop) extensionDialogOverlay(c *ui.Context, p palette) {
	dlg := d.extDialog
	if dlg == nil {
		return
	}
	req := dlg.Request
	open := true
	ui.DialogBase(c, &open, func(back, panel ui.Element) {
		back.Material(modalBackdrop{p.Overlay})
		width := float32(480)
		if req.Method == "editor" {
			width = 620
		}
		panel.Width(width).MaxWidthPercent(92).MaxHeightPercent(85).Padding(22, 24).Gap(12).Radius(13).Clip().
			Background(p.Elevated).Border(1, p.Border).Shadow(0, 30, 80, -12, ui.RGBA(0, 0, 0, 0.32)).
			Transition(ui.ElementTransition{Duration: 200 * time.Millisecond, Ease: ui.CubicBezier(0.2, 0.9, 0.25, 1), Enter: &ui.Motion{Scale: 0.96, Opacity: 0}})

		title := req.Title
		if title == "" {
			title = tr("Pi 扩展交互")
		}
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			iconName := "Sparkles"
			switch req.Method {
			case "confirm":
				iconName = "ShieldCheck"
			case "openUrl":
				iconName = "ExternalLink"
			case "select":
				iconName = "Layers"
			}
			icon(c, iconName, 17, p.Accent)
			ui.Text(c, title).Font(sansFont).FontSize(p.font(fontTitle)).FontWeight(600).Grow(1)
			if iconButton(c, p, "X", tr("取消")).Clicked() {
				open = false
			}
		})

		if strings.TrimSpace(req.Message) != "" {
			ui.Text(c, req.Message).FontSize(p.font(fontBody)).LineHeight(1.55).TextColor(p.Text2).Selectable()
		}

		switch req.Method {
		case "confirm":
			ui.Row(c).FillWidth().Margin(6, 0, 0, 0).Gap(8).Justify(ui.End).Children(func() {
				if button(c, p, tr("取消"), "", false).Height(34).Clicked() {
					d.resolveExtensionDialog("", false, false)
				}
				if button(c, p, tr("确认"), "Check", true).Height(34).Clicked() {
					d.resolveExtensionDialog("", true, false)
				}
			})

		case "select":
			ui.Scroll(c).FillWidth().MaxHeight(340).Children(func() {
				ui.Column(c).FillWidth().Gap(6).Children(func() {
					for i, opt := range req.Options {
						row := ui.ButtonBase(c.Key(i)).Label(opt.Label).FillWidth().Padding(10, 12).Gap(4).Radius(8).
							Border(1, p.BorderSubtle).Background(p.Panel).Justify(ui.Start).Transition(fastMotion)
						if row.Hovered() {
							row.Background(p.Hover).BorderColor(p.BorderStrong)
						}
						row.Children(func() {
							ui.Column(c).Grow(1).Gap(2).Children(func() {
								ui.Text(c, opt.Label).FontSize(p.font(fontBody)).FontWeight(550).TextColor(p.Text)
								if opt.Description != "" {
									muted(c, p, opt.Description).FontSize(p.font(fontCaption))
								}
							})
							icon(c, "ChevronRight", 14, p.Text3)
						})
						if row.Clicked() {
							d.resolveExtensionDialog(opt.Value, false, false)
						}
					}
				})
			})
			ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
				if button(c, p, tr("取消"), "", false).Height(32).Clicked() {
					d.resolveExtensionDialog("", false, true)
				}
			})

		case "input":
			inp := ui.TextInput(c, &dlg.InputText).Label(title).Placeholder(req.Placeholder).
				FillWidth().Height(36).Radius(8).Border(1, p.Border).Background(p.Panel).AutoFocus()
			if req.Secret {
				inp.Password()
			}
			if inp.Submitted() {
				d.resolveExtensionDialog(dlg.InputText, false, false)
			}
			ui.Row(c).FillWidth().Margin(4, 0, 0, 0).Gap(8).Justify(ui.End).Children(func() {
				if button(c, p, tr("取消"), "", false).Height(34).Clicked() {
					d.resolveExtensionDialog("", false, true)
				}
				if button(c, p, tr("提交"), "Check", true).Height(34).Clicked() {
					d.resolveExtensionDialog(dlg.InputText, false, false)
				}
			})

		case "editor":
			ui.TextArea(c, &dlg.InputText).Label(title).FillWidth().Height(220).Padding(10, 12).Radius(8).
				Border(1, p.Border).Background(p.Panel).Font(monoFont).FontSize(p.font(fontSmall)).AutoFocus()
			ui.Row(c).FillWidth().Margin(4, 0, 0, 0).Gap(8).Justify(ui.End).Children(func() {
				if button(c, p, tr("取消"), "", false).Height(34).Clicked() {
					d.resolveExtensionDialog("", false, true)
				}
				if button(c, p, tr("保存"), "Check", true).Height(34).Clicked() {
					d.resolveExtensionDialog(dlg.InputText, false, false)
				}
			})

		case "openUrl":
			if req.UserCode != "" {
				ui.Row(c).FillWidth().Padding(12, 16).Radius(10).Border(1, p.Border).Background(p.Subtle).Center().Gap(12).Children(func() {
					ui.Text(c, req.UserCode).Font(monoFont).FontSize(p.font(fontTitle)).FontWeight(700).TextColor(p.AccentText).Selectable()
					if button(c, p, tr("复制代码"), "Copy", false).Height(30).Clicked() {
						c.WriteClipboard(req.UserCode)
						d.toast(tr("已复制"), req.UserCode, "success")
					}
				})
			}
			ui.Row(c).FillWidth().Margin(4, 0, 0, 0).Gap(8).Justify(ui.End).Children(func() {
				if req.URL != "" && button(c, p, tr("重新打开浏览器"), "ExternalLink", false).Height(34).Clicked() {
					url := req.URL
					go func() { _ = mygo.Shell.OpenExternal(url) }()
				}
				if button(c, p, tr("关闭"), "", true).Height(34).Clicked() {
					d.resolveExtensionDialog("", false, true)
				}
			})
		}
	})
	if !open {
		d.resolveExtensionDialog("", false, true)
	}
}
