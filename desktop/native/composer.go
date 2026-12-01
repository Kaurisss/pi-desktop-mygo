package main

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"pi.desktop/internal/model"
)

type suggestion struct{ Value, Detail, Kind string }
type completionState struct {
	Items           []suggestion
	Index, From, To int
	Query           string
	Dismissed       bool
}

var mentionPattern = regexp.MustCompile(`(?:^|\s)@([^\s@]*)$`)

func pathScore(path, query string) int {
	p, q := strings.ToLower(path), strings.ToLower(query)
	if q == "" {
		return 0
	}
	if p == q {
		return 10000
	}
	base := strings.ToLower(basename(path))
	if strings.HasPrefix(base, q) {
		return 5000 - len(path)
	}
	if strings.Contains(base, q) {
		return 3000 - len(path)
	}
	if strings.Contains(p, q) {
		return 1000 - len(path)
	}
	next, gaps, last := 0, 0, -1
	runes := []rune(q)
	for i, r := range p {
		if r == runes[next] {
			if last >= 0 {
				gaps += i - last - 1
			}
			last = i
			next++
			if next == len(runes) {
				return 500 - gaps - len(path)
			}
		}
	}
	return -1
}

func (d *desktop) suggestions(v *conversation, caret int) *completionState {
	runes := []rune(v.Draft)
	caret = max(0, min(caret, len(runes)))
	before := string(runes[:caret])
	var items []suggestion
	from := 0
	query := ""
	if match := mentionPattern.FindStringSubmatchIndex(before); match != nil {
		query = before[match[2]:match[3]]
		from = utf8.RuneCountInString(before[:match[2]]) - 1
		type scored struct {
			Path  string
			Score int
		}
		var paths []scored
		for _, path := range v.Files {
			score := pathScore(path, query)
			if score >= 0 || query == "" {
				paths = append(paths, scored{path, score})
			}
		}
		sort.SliceStable(paths, func(i, j int) bool {
			if paths[i].Score == paths[j].Score {
				return len(paths[i].Path) < len(paths[j].Path)
			}
			return paths[i].Score > paths[j].Score
		})
		for _, path := range paths[:min(8, len(paths))] {
			items = append(items, suggestion{path.Path, dirname(path.Path), "file"})
		}
	} else if strings.HasPrefix(v.Draft, "/") && !strings.Contains(v.Draft, "\n") {
		verb, tail, hasSpace := strings.Cut(v.Draft, " ")
		verb = strings.ToLower(verb)
		query = v.Draft
		if hasSpace || isSubmenu(verb) {
			switch verb {
			case "/model":
				for _, m := range d.models {
					detail := m.Provider
					if !m.Available {
						detail = tr("未配置")
					}
					items = append(items, suggestion{m.ID, detail, "value"})
				}
			case "/effort", "/thinking":
				opts, ok := resolveEffortOptions(v.State.AvailableEfforts)
				if !ok {
					opts = defaultEffortOptions
				}
				for _, e := range opts {
					items = append(items, suggestion{e.Value, tr("思考强度"), "value"})
				}
			case "/skill":
				for _, s := range d.piConfig.Resources.Skills {
					items = append(items, suggestion{s.Name, s.Description, "value"})
				}
			}
			items = filterSuggestions(items, tail)
		} else {
			prefix := strings.TrimPrefix(verb, "/")
			for _, command := range v.State.Commands {
				if strings.HasPrefix(strings.ToLower(command.Name), prefix) {
					items = append(items, suggestion{"/" + command.Name, tr(command.Summary), "command"})
				}
			}
		}
	}
	if len(items) == 0 {
		return nil
	}
	if len(items) > 10 {
		items = items[:10]
	}
	state := &completionState{Items: items, From: from, To: caret, Query: query}
	if d.completion != nil && d.completion.Query == query {
		state.Index = min(d.completion.Index, len(items)-1)
		state.Dismissed = d.completion.Dismissed
	}
	return state
}

func filterSuggestions(items []suggestion, query string) []suggestion {
	result := make([]suggestion, 0, len(items))
	q := strings.ToLower(query)
	for _, item := range items {
		if strings.Contains(strings.ToLower(item.Value+" "+item.Detail), q) {
			result = append(result, item)
		}
	}
	return result[:min(8, len(result))]
}
func isSubmenu(verb string) bool {
	switch verb {
	case "/model", "/effort", "/thinking", "/permissions", "/skill":
		return true
	}
	return false
}

// completionUndo is what Cmd+Z puts back after a completion was accepted:
// an app edit joins the typing before it in the input's own history.
type completionUndo struct {
	before, after string
	caret         int
}

// setCaret puts the caret of the composer at n runes in the next frame.
func (d *desktop) setCaret(n int) {
	d.pendingCaret, d.caretPending = n, true
}

// replaceRunes swaps the runes of text from..to for insert and reports the
// caret after it, as a text input replaces its selection.
func replaceRunes(text string, from, to int, insert string) (string, int) {
	runes := []rune(text)
	from, to = min(max(from, 0), len(runes)), min(max(to, 0), len(runes))
	if from > to {
		from, to = to, from
	}
	out := string(runes[:from]) + insert + string(runes[to:])
	return out, from + len([]rune(insert))
}

// pickSuggestion applies a completion to text and returns the new text, the
// caret after it and whether the result is sent right away.
func (d *desktop) pickSuggestion(text string, index int) (string, int, bool) {
	state := d.completion
	if state == nil || index < 0 || index >= len(state.Items) {
		return text, len([]rune(text)), false
	}
	item := state.Items[index]
	d.completion = nil
	switch {
	case item.Kind == "file":
		out, caret := replaceRunes(text, state.From, state.To, "@"+item.Value+" ")
		return out, caret, false
	case item.Kind == "value":
		verb, _, _ := strings.Cut(text, " ")
		out := verb + " " + item.Value
		return out, len([]rune(out)), true
	case isSubmenu(item.Value):
		out := item.Value + " "
		return out, len([]rune(out)), false
	default:
		return item.Value, len([]rune(item.Value)), true
	}
}

// promptKey handles the keys of the composer that type no text: Enter
// sends, the arrows walk the completions or the history, Tab accepts and
// Escape dismisses a completion. It runs between frames and goes through k.
func (d *desktop) promptKey(v *conversation, k ui.TextKey) bool {
	defer func() {
		if d.window != nil {
			d.window.Invalidate()
		}
	}()
	plain := k.Mods == 0
	if undo := d.completionUndo; undo != nil && k.Mods == ui.Cmd && k.Key == ui.KeyZ {
		d.completionUndo = nil
		if k.Text() == undo.after {
			v.Draft = undo.before
			k.SetText(undo.before)
			d.setCaret(undo.caret)
			return true
		}
	}
	if k.Mods == ui.Shift && k.Key == ui.KeyTab {
		options, supported := resolveEffortOptions(v.State.AvailableEfforts)
		if supported {
			index := 0
			for i, option := range options {
				if option.Value == v.State.Effort {
					index = i
					break
				}
			}
			v.State.Effort = options[(index+1)%len(options)].Value
			d.changeStateFor(v, "setThinkingLevel", map[string]any{"level": v.State.Effort})
			return true
		}
	}
	if state := d.completion; state != nil && !state.Dismissed && len(state.Items) > 0 && plain {
		switch k.Key {
		case ui.KeyDown:
			state.Index = (state.Index + 1) % len(state.Items)
			return true
		case ui.KeyUp:
			state.Index = (state.Index + len(state.Items) - 1) % len(state.Items)
			return true
		case ui.KeyEscape:
			state.Dismissed = true
			return true
		case ui.KeyTab, ui.KeyEnter:
			before := k.Text()
			out, caret, send := d.pickSuggestion(before, state.Index)
			v.Draft = out
			d.completionUndo = &completionUndo{before: before, after: out, caret: state.To}
			if send {
				d.submit()
				k.SetText(v.Draft)
				return true
			}
			k.SetText(out)
			d.setCaret(caret)
			d.focusPrompt = true
			return true
		}
	}
	if k.Key == ui.KeyEnter {
		send := (d.preferences.SendKey == "enter" && plain) || (d.preferences.SendKey != "enter" && k.Mods == ui.Cmd)
		if !send {
			return false
		}
		v.Draft = k.Text()
		d.submit()
		k.SetText(v.Draft)
		return true
	}
	text := k.Text()
	if plain && (text == "" || d.historyIndex >= 0) && (k.Key == ui.KeyUp || k.Key == ui.KeyDown) {
		next := d.historyIndex
		if k.Key == ui.KeyUp {
			next = min(len(d.history)-1, next+1)
		} else {
			next = max(-1, next-1)
		}
		if next == d.historyIndex {
			return len(d.history) > 0
		}
		if d.historyIndex == -1 {
			d.historyDraft = text
		}
		d.historyIndex = next
		if next < 0 {
			v.Draft = d.historyDraft
		} else {
			v.Draft = d.history[next]
		}
		k.SetText(v.Draft)
		d.setCaret(len([]rune(v.Draft)))
		return true
	}
	return false
}

// popoverMaterial floats a popover on a crisp elevated surface with a uniform
// 1px border on all four sides and a soft depth shadow.
func popoverMaterial(panel ui.Element, p palette) ui.Element {
	shadowAlpha := float32(0.14)
	if p.Dark {
		shadowAlpha = 0.42
	}
	return panel.Radius(11).Clip().Background(p.Elevated).Border(1, p.Border).
		Shadow(0, 12, 32, -6, ui.RGBA(0, 0, 0, shadowAlpha))
}

func (d *desktop) composer(c *ui.Context, p palette, home bool) {
	v := d.current()
	isSideChat := v.isSideChat()
	compact := home || isSideChat
	ui.Column(c.Key("composer-area-"+v.Key)).FillWidth().MaxWidth(feedWidth).Margin(0, ui.Auto).
		Padding(func() []float32 {
			if home {
				return []float32{0}
			}
			if isSideChat {
				return []float32{0, 12, 12, 12}
			}
			return []float32{0, 28, 10, 28}
		}()...).Gap(6).Children(func() {
		notice := v.Error
		if d.bridgeFailed {
			notice = d.bridgeError
		}
		if notice != "" {
			ui.Row(c).Padding(9, 12).Radius(10).Border(1, p.Danger.Alpha(0.28)).Background(p.DangerSoft).Gap(9).Transition(enterMotion).Children(func() {
				icon(c, "CircleAlert", 15, p.Danger)
				ui.Text(c, localizeNotice(notice)).Grow(1).FontSize(p.font(fontSmall)).MaxHeight(100).Selectable()
				if !d.bridgeFailed && iconButton(c, p, "X", tr("关闭提示")).Size(22, 22).Clicked() {
					v.Error = ""
				}
			})
		}
		if v.UnknownCommand != "" && strings.TrimSpace(v.Draft) == v.UnknownCommand {
			ui.Row(c).Padding(8, 10, 8, 12).Radius(10).Border(1, p.BorderSubtle).Background(p.Subtle).Gap(8).Children(func() {
				ui.Text(c, trf("未找到命令 %s", strings.Fields(v.UnknownCommand)[0])).Grow(1).FontSize(p.font(fontSmall)).TextColor(p.Text2)
				if button(c, p, tr("按文字发送"), "", false).Height(28).Disabled(v.Uploading || v.Loading || v.EditingSubmitting).Clicked() {
					d.submitDraft(true)
				}
			})
		}
		if len(v.State.Widgets) > 0 {
			ui.Column(c).Gap(4).Children(func() {
				for _, w := range v.State.Widgets {
					ui.Column(c.Key("widget-"+w.Key)).FillWidth().Padding(7, 12).Radius(8).Border(1, p.BorderSubtle).Background(p.Subtle.Alpha(0.85)).Gap(2).Children(func() {
						for _, line := range w.Lines {
							ui.Text(c, line).Font(monoFont).FontSize(p.font(fontCaption)).TextColor(p.Text2)
						}
					})
				}
			})
		}
		if len(v.Queue) > 0 {
			ui.Column(c).Gap(5).Children(func() {
				remove := -1
				for i, prompt := range v.Queue {
					chip := ui.Row(c.Key(fmt.Sprintf("queue-%d-%s", i, prompt.Text))).Height(32).Padding(0, 6, 0, 10).Gap(8).Radius(8).Background(p.Elevated).Border(1, p.Border).Transition(enterMotion)
					chip.Children(func() {
						icon(c, "Clock", 13, p.Accent)
						ui.Text(c, fmt.Sprintf("QUEUED #%d", i+1)).NoWrap().Shrink(0).Font(monoFont).FontSize(p.font(fontMicro)).FontWeight(600).TextColor(p.AccentText)
						if prompt.Mode != "" {
							ui.Text(c, prompt.Mode).NoWrap().Font(monoFont).FontSize(p.font(fontMicro)).TextColor(p.Text3)
						}
						text := prompt.Text
						if len(prompt.Attachments) > 0 {
							text += fmt.Sprintf(tr(" · %d 个附件"), len(prompt.Attachments))
						}
						ui.Text(c, text).Grow(1).Basis(0).SingleLine().FontSize(p.font(fontSmall)).TextColor(p.Text2)
						if iconButton(c, p, "X", fmt.Sprintf(tr("取消排队消息 %d"), i+1)).Size(22, 22).Clicked() {
							remove = i
						}
					})
				}
				if remove >= 0 {
					d.deleteQueuedPrompt(v, remove)
				}
			})
		}
		waitingApproval := !home && d.pendingApproval() != nil
		composer := ui.Column(c).Radius(14).Border(1, p.Border).Transition(fastMotion)
		if waitingApproval && !composer.FocusWithin() {
			composer.Background(p.Subtle).BorderColor(p.BorderSubtle)
			if p.Dark {
				composer.Shadow(0, 2, 10, -4, ui.RGBA(0, 0, 0, 0.20))
			} else {
				composer.Shadow(0, 2, 10, -4, ui.RGBA(0, 0, 0, 0.04))
			}
		} else {
			composer.Background(p.Input).BorderColor(p.Border)
			if p.Dark {
				composer.Shadow(0, 4, 16, -4, ui.RGBA(0, 0, 0, 0.32))
			} else {
				composer.Shadow(0, 2, 12, -2, ui.RGBA(0, 0, 0, 0.06))
			}
		}
		composer.Children(func() {
			if v.Uploading {
				ui.Row(c).Padding(12, 16, 0, 16).Gap(8).Children(func() { spinner(c, p); muted(c, p, tr("正在添加附件…")) })
			}
			if len(v.Attachments) > 0 {
				ui.Column(c).Padding(10, 12, 0, 12).Gap(6).Children(func() {
					ui.Scroll(c).FillWidth().MaxHeight(112).Children(func() { d.attachmentChips(c, p, v.Attachments, true) })
					if problem := d.attachmentProblem(v, v.Attachments); problem != "" {
						ui.Text(c, problem).FontSize(p.font(fontCaption)).TextColor(p.Warning)
					}
				})
			}
			placeholder := tr("描述任务，输入 / 使用 Pi 命令或 Skill，@ 引用文件")
			if v.Workspace == "" {
				placeholder = tr("先打开工作区，再描述你想完成的任务…")
			} else if v.Busy {
				if d.queueMode == "followUp" {
					placeholder = tr("排队后续消息（Follow-up），当前回合结束后发送…")
				} else {
					placeholder = tr("输入引导消息（Steer），工具调用结束后立即插入…")
				}
			} else if isSideChat {
				placeholder = tr("发消息进行临时对话…")
			} else if !home {
				placeholder = tr("回复 Pi…")
			}
			lines := strings.Count(v.Draft, "\n") + 1
			minHeight := float32(52)
			if home {
				minHeight = 68
			} else if isSideChat {
				minHeight = 44
			}
			inputLabel := tr("任务输入")
			if isSideChat {
				inputLabel = tr("临时聊天输入框")
			}
			input := ui.TextAreaBase(c, &v.Draft).Label(inputLabel).Placeholder(placeholder).FillWidth().Height(min(240, float32(lines)*22.5+24)).MinHeight(minHeight).
				Padding(12, 16, 4, 16).FontSize(p.font(fontProse)).LineHeight(1.55)
			if isSideChat {
				if v.SideFocusPrompt {
					input.Focus()
					v.SideFocusPrompt = false
				}
			} else if d.focusPrompt {
				input.Focus()
				d.focusPrompt = false
			}
			_, caret := input.TextSelection()
			if !isSideChat && d.caretPending {
				input.SetTextSelection(d.pendingCaret, d.pendingCaret)
				d.caretPending = false
			}
			input.OnTextKey(func(k ui.TextKey) bool {
				var handled bool
				d.withConversation(v, func() { handled = d.promptKey(v, k) })
				return handled
			})
			input.OnPaste(func(text string) bool { return d.handlePromptPaste(v, text) })
			if input.Changed() && !isSideChat {
				d.historyIndex = -1
			}
			if input.Focused() && !input.Composing() {
				d.completion = d.suggestions(v, caret)
				d.completionKey = v.Key
			}
			ui.Row(c).Padding(4, 10, 10, 10).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Row(c).Grow(1).Basis(0).MinWidth(0).Gap(4).AlignItems(ui.Center).Children(func() {
					attachDisabled := v.Workspace == "" || v.Uploading
					attach := ui.ButtonBase(c).Label(tr("添加附件")).Tooltip(tr("添加附件")).
						Size(30, 30).Center().Radius(8).Disabled(attachDisabled).Transition(fastMotion)
					if attach.Hovered() && !attachDisabled {
						attach.Background(p.Hover)
					}
					attach.Children(func() {
						icColor := p.Text2
						if attachDisabled {
							icColor = p.Text4
						} else if attach.Hovered() {
							icColor = p.Text
						}
						icon(c, "Plus", 16, icColor)
					})
					if attach.Clicked() {
						d.chooseAttachments(v)
					}
				})
				ui.Row(c).Shrink(0).Gap(6).AlignItems(ui.Center).Children(func() {
					if compact {
						// Home and side chat have no footer; the ring alone says how full the context is.
						d.contextMeter(c, p, true)
					}
					d.modelMenu(c, p, compact)
					stopping := v.Busy && strings.TrimSpace(v.Draft) == "" && len(v.Attachments) == 0
					ready := stopping || ((strings.TrimSpace(v.Draft) != "" || len(v.Attachments) > 0) && (v.Workspace != "" || strings.HasPrefix(v.Draft, "/")) && !v.Loading && !v.Uploading && !v.EditingSubmitting && d.attachmentProblem(v, v.Attachments) == "")
					name, label := "ArrowUp", tr("发送任务")
					if v.Busy {
						name, label = "ListPlus", tr("加入队列")
					}
					if stopping {
						name, label = "Square", tr("停止任务")
					}
					send := ui.ButtonBase(c).Label(label).Size(30, 30).Shrink(0).Radius(8).Center().Disabled(!ready).Transition(fastMotion)
					bg, color := p.Accent.Alpha(0.38), p.InkText
					if ready {
						bg = p.Accent
					}
					if stopping {
						if waitingApproval {
							bg, color = p.Hover, p.Text3
							send.Border(1, p.Border)
							if send.Hovered() {
								bg, color = p.Active, p.Text
							}
						} else {
							bg, color = p.Ink, p.InkText
						}
					} else if send.Hovered() && ready {
						bg = p.AccentHover
					}
					scale := float32(1)
					if send.Pressed() {
						scale = 0.9
					}
					send.AnimatePose(ui.Pose{Scale: scale}, pressMotion)
					send.Background(bg).Children(func() {
						if stopping {
							ui.Box(c).Size(10, 10).Radius(2).Background(color)
						} else {
							icon(c, name, 15, color)
						}
					})
					if send.Clicked() {
						if stopping {
							d.cancel(v)
						} else {
							d.submit()
						}
					}
				})
			})
			if d.completion != nil && !d.completion.Dismissed && (d.completionKey == "" || d.completionKey == v.Key) {
				d.suggestionOverlay(c, p, composer, input, compact)
			}
		})
		if dropped := composer.DroppedFiles(); len(dropped) > 0 {
			var media []string
			for _, path := range dropped {
				if isMediaPath(path) {
					media = append(media, path)
					continue
				}
				if relative, err := relativeFile(v.Workspace, path); err == nil {
					v.Draft += func() string {
						if v.Draft != "" && !strings.HasSuffix(v.Draft, " ") {
							return " "
						}
						return ""
					}() + "@" + relative + " "
				}
			}
			if len(media) > 0 {
				d.addAttachments(v, media)
			}
			if !isSideChat {
				d.focusPrompt = true
			}
		}
		if composer.FileDragOver() {
			composer.BorderColor(p.Accent).BorderStyle(ui.BorderDashed)
		}
		if !compact {
			d.composerFoot(c, p, v)
		}
	})
}

// composerFoot is the T3 Pinned Context Bar directly below the composer.
func (d *desktop) composerFoot(c *ui.Context, p palette, v *conversation) {
	ui.Row(c).FillWidth().Height(26).Padding(0, 4).Gap(8).Children(func() {
		ui.Row(c).Grow(1).Basis(0).MinWidth(0).Gap(6).Children(func() {
			if v.Workspace != "" {
				ws := ui.ButtonBase(c).Label(tr("选择工作区")).Height(22).Padding(0, 6).Gap(4).Radius(5).Shrink(1).MinWidth(0).Transition(fastMotion)
				if ws.Hovered() {
					ws.Background(p.Hover)
				}
				ws.Children(func() {
					icon(c, "Folder", 11, p.Text3)
					ui.Text(c, basename(v.Workspace)).SingleLine().Shrink(1).MinWidth(0).Font(monoFont).FontSize(p.font(fontCaption)).TextColor(p.Text3)
				})
				if ws.Clicked() {
					d.chooseWorkspace()
				}
			}
			if v.State.Branch != "" {
				br := ui.ButtonBase(c).Label(tr("当前分支")).Height(22).Padding(0, 6).Gap(4).Radius(5).Shrink(0).Background(p.Subtle).Border(1, p.BorderSubtle).Transition(fastMotion)
				if br.Hovered() {
					br.Background(p.Hover).BorderColor(p.BorderStrong)
				}
				br.Children(func() {
					icon(c, "GitBranch", 11, p.Accent)
					ui.Text(c, v.State.Branch).NoWrap().Font(monoFont).FontSize(p.font(fontCaption)).FontWeight(600).TextColor(p.Text2)
				})
				if br.Clicked() {
					d.openWorkKind("changes")
					d.setRightCollapsed(false)
				}
			}
			d.permissionMenu(c, p, false)
		})
		ui.Row(c).Gap(6).Shrink(0).Children(func() {
			if len(v.Changes) > 0 {
				add, del := 0, 0
				for _, ch := range v.Changes {
					add += ch.Additions
					del += ch.Deletions
				}
				changes := ui.ButtonBase(c).Label(tr("查看改动")).Height(22).Padding(0, 6).Gap(5).Radius(5).Transition(fastMotion)
				if changes.Hovered() {
					changes.Background(p.Hover)
				}
				changes.Children(func() {
					d.diffStat(c, p, add, del)
					ui.Text(c, trf("· %d 处改动", len(v.Changes))).NoWrap().Font(monoFont).FontSize(p.font(fontCaption)).TextColor(p.Text3)
				})
				if changes.Clicked() {
					d.openWorkKind("changes")
					d.setRightCollapsed(false)
				}
			}
			d.contextMeter(c, p, false)
		})
	})
}

func (d *desktop) suggestionOverlay(c *ui.Context, p palette, anchor, input ui.Element, home bool) {
	state := d.completion
	if state == nil {
		return
	}
	ui.Overlay(c, func() {
		at, self := ui.AnchorTopLeft, ui.AnchorBottomLeft
		if home {
			at, self = ui.AnchorBottomLeft, ui.AnchorTopLeft
		}
		list := ui.Column(c).AttachTo(anchor, at, self).Width(anchor.Bounds().W).Margin(8, 0).Padding(6)
		popoverMaterial(list, p).Transition(ui.ElementTransition{Duration: 180 * time.Millisecond, Ease: ui.CubicBezier(0.2, 0.8, 0.2, 1), Enter: &ui.Motion{Y: 6, Scale: 0.98}}).Role(ui.RoleList).Label(tr("输入建议")).Children(func() {
			label := tr("命令建议")
			if state.Items[0].Kind == "file" {
				label = tr("引用本地文件")
			}
			ui.Row(c).Padding(5, 8).Children(func() {
				muted(c, p, label).Grow(1).FontSize(p.font(fontCaption))
				muted(c, p, tr("↑↓ 选择 · Tab 插入")).FontSize(p.font(fontCaption))
			})
			for i, item := range state.Items {
				row := ui.ButtonBase(c).Label(item.Value+" "+item.Detail).Height(34).Radius(7).Padding(0, 10).Gap(10).Role(ui.RoleListItem)
				if i == state.Index || row.Hovered() {
					row.Background(p.Hover)
				}
				row.Children(func() {
					name := "Slash"
					title := item.Value
					if item.Kind == "file" {
						name = "FileCode2"
						title = basename(item.Value)
					}
					icon(c, name, 14, p.Text3)
					ui.Text(c, title).SingleLine().MaxWidth(240).FontSize(p.font(fontBody)).FontWeight(550).TextColor(p.Text)
					muted(c, p, item.Detail).Grow(1).SingleLine().FontSize(p.font(fontCaption))
					if i == state.Index {
						icon(c, "CornerDownLeft", 12, p.Text4)
					}
				})
				if row.Clicked() {
					v := d.current()
					out, caret, send := d.pickSuggestion(v.Draft, i)
					v.Draft = out
					if send {
						d.submit()
					} else {
						d.setCaret(caret)
						d.focusPrompt = true
					}
				}
			}
		})
	})
}

// shortModel is a model's name without its provider's prefix.
func shortModel(id string) string {
	if i := strings.LastIndex(id, "/"); i >= 0 {
		return id[i+1:]
	}
	return id
}

type modelAccordionState struct {
	EffortH float32
	Preview effortLivePreview
}

var modelAccordionMotion = ui.Animation{
	Duration: 260 * time.Millisecond,
	Ease:     ui.CubicBezier(0.22, 1, 0.36, 1),
}

func (d *desktop) modelMenu(c *ui.Context, p palette, home bool) {
	v := d.current()
	isSideChat := v.isSideChat()
	openPtr := &d.modelOpen
	listOpenPtr := &d.modelListOpen
	if isSideChat {
		openPtr = &v.SideModelOpen
		listOpenPtr = &v.SideModelListOpen
	}
	label := shortModel(v.State.Model)
	modelSupports := false
	for _, m := range d.models {
		if m.ID == v.State.Model {
			if m.Name != "" {
				label = m.Name
			}
			modelSupports = m.SupportsEffort
		}
	}
	if label == "" {
		label = tr("配置模型")
	}
	availableEfforts := v.State.AvailableEfforts
	if len(availableEfforts) == 0 && modelSupports {
		availableEfforts = make([]string, len(defaultEffortOptions))
		for i, opt := range defaultEffortOptions {
			availableEfforts[i] = opt.Value
		}
	}
	_, supports := resolveEffortOptions(availableEfforts)

	chipEffortLabel := tr("关")
	if v.State.Effort != "" && v.State.Effort != "off" {
		chipEffortLabel = effortLabel(v.State.Effort)
	}

	var chip ui.Element
	if isSideChat {
		tip := label
		if supports {
			tip += " · " + chipEffortLabel
		}
		chip = ui.ButtonBase(c).Label(tr("切换模型")).Tooltip(tip).Size(30, 30).Center().Radius(8).Shrink(0).Transition(fastMotion)
		if chip.Hovered() || *openPtr {
			chip.Background(p.Hover)
		}
		chip.Children(func() {
			icColor := p.Text2
			if chip.Hovered() || *openPtr {
				icColor = p.Text
			}
			icon(c, "Cpu", 15, icColor)
		})
	} else {
		chip = ui.ButtonBase(c).Label(tr("切换模型")).Height(30).Padding(0, 8).Gap(5).Radius(8).MaxWidth(280).Shrink(0).Transition(fastMotion)
		if chip.Hovered() || *openPtr {
			chip.Background(p.Hover)
		}
		chip.Children(func() {
			labelColor := p.Text2
			if chip.Hovered() || *openPtr {
				labelColor = p.Text
			}
			textWidth, _ := c.MeasureText(0, ui.Span{Text: label, Font: monoFont, Size: p.font(fontCaption), Weight: 500})
			ui.Text(c, label).SingleLine().Width(min(175, textWidth+2)).Shrink(1).Font(monoFont).FontSize(p.font(fontCaption)).TextColor(labelColor).Tooltip(label)
			if supports {
				effortColor := p.Text4
				if v.State.Effort != "" && v.State.Effort != "off" {
					effortColor = p.AccentText
				}
				// Reserve a fixed slot width sized for the widest effort label ("· 极高" / "· XHigh")
				// so switching thinking levels never causes the button to jump horizontally.
				slotW := float32(44)
				if p.Scale > 0 {
					slotW *= p.Scale
				}
				ui.Text(c, "· "+chipEffortLabel).NoWrap().Shrink(0).Width(slotW).TextAlign(ui.Start).
					Font(monoFont).FontSize(p.font(fontCaption)).FontWeight(600).TextColor(effortColor)
			}
			if svg := icons["ChevronDown"]; svg != nil {
				arrow := ui.Icon(c, svg).FontSize(11).TextColor(p.Text3).Shrink(0)
				target := float32(0)
				if *openPtr {
					target = 180
				}
				arrow.AnimatePose(ui.Pose{Rotate: target}, ui.Snappy)
			}
		})
	}
	if chip.Clicked() {
		*openPtr = !*openPtr
		*listOpenPtr = false
		d.modelQuery = ""
	}
	popupW := float32(316)
	if isSideChat {
		popupW = 300
	}
	ui.PopoverBase(c, chip, openPtr, func(panel ui.Element) {
		available := composerPopoverUp(c, panel, chip, popupW)
		popoverMaterial(panel.Key("model-popup-"+v.Key).Padding(10, 0, 12, 0), p).Radius(14)
		panel.FocusGroup(ui.Vertical)

		acc := ui.Local(panel, "model-accordion", func() modelAccordionState {
			return modelAccordionState{EffortH: 64 * max(1, p.Scale)}
		})

		expandTarget := float32(0)
		if *listOpenPtr {
			expandTarget = 1
		}
		expand := panel.AnimateTo("model-list-accordion", expandTarget, modelAccordionMotion)

		displayEffort := v.State.Effort
		if acc.Preview.Active && acc.Preview.Value != "" {
			displayEffort = acc.Preview.Value
		}
		effortSub := tr("不可用")
		if supports {
			effortSub = effortLabel(displayEffort)
		}

		// Top centered ghost button showing the active model name on line 1 and current thinking effort on line 2.
		ui.Row(c).FillWidth().Justify(ui.Center).Padding(0, 14, 4, 14).Children(func() {
			toggleLabel := tr("展开模型列表")
			if *listOpenPtr {
				toggleLabel = tr("收起模型列表")
			}
			modelBtn := ui.ButtonBase(c.Key("model-header-toggle")).
				Label(toggleLabel).
				Tooltip(label).
				Padding(5, 12).
				Radius(8).
				MaxWidth(popupW - 28).
				Transition(fastMotion)
			if modelBtn.Hovered() || modelBtn.FocusVisible() {
				modelBtn.Background(p.Hover)
			} else if *listOpenPtr {
				modelBtn.Background(p.Hover.Alpha(0.65))
			}
			modelBtn.Children(func() {
				ui.Column(c).AlignItems(ui.Center).Gap(1).Children(func() {
					ui.Row(c).Justify(ui.Center).AlignItems(ui.Center).Gap(5).Children(func() {
						ui.Text(c, label).SingleLine().Shrink(1).
							FontSize(p.font(fontBody)).FontWeight(550).TextColor(p.Text)
						if svg := icons["ChevronUp"]; svg != nil {
							chev := ui.Icon(c, svg).FontSize(12).TextColor(p.Text3).Shrink(0)
							rot := float32(0)
							if *listOpenPtr {
								rot = 180
							}
							chev.AnimatePose(ui.Pose{Rotate: rot}, ui.Snappy)
						}
					})
					ui.Text(c, effortSub).NoWrap().
						FontSize(p.font(fontCaption)).FontWeight(500).TextColor(p.Text3)
				})
			})
			if modelBtn.Clicked() {
				*listOpenPtr = !*listOpenPtr
				if !*listOpenPtr {
					d.modelQuery = ""
				}
			}
		})

		// Accordion section 1: Model list (expands smoothly upward when header button is clicked).
		if expand > 0.005 {
			query := strings.ToLower(strings.TrimSpace(d.modelQuery))
			hasAvailable := false
			for _, m := range d.models {
				if m.Available {
					hasAvailable = true
					break
				}
			}
			filtered := make([]model.Model, 0, min(len(d.models), 64))
			totalMatches := 0
			for _, m := range d.models {
				if query == "" {
					if hasAvailable && !m.Available {
						continue
					}
					if !hasAvailable && totalMatches >= 40 {
						continue
					}
				} else {
					hay := strings.ToLower(m.ID + " " + m.Name + " " + m.Provider)
					if !strings.Contains(hay, query) {
						continue
					}
				}
				totalMatches++
				if len(filtered) < 60 {
					filtered = append(filtered, m)
				}
			}

			scale := max(float32(1), p.Scale)
			maxBody := max(140, min(330, available-84*scale))
			searchH := float32(38)
			manageH := float32(40)
			hintH := float32(0)
			if totalMatches > len(filtered) {
				hintH = 20 * scale
			}
			var scrollH float32
			if len(filtered) == 0 {
				scrollH = 52 * scale
			} else {
				scrollH = max(50, min(float32(len(filtered))*50, maxBody-searchH-manageH-hintH-8))
			}
			fullListH := min(maxBody, 8+searchH+scrollH+hintH+manageH)

			listWrap := ui.Column(c.Key("model-list-drawer")).FillWidth().Clip()
			if expand < 0.995 {
				listWrap.Height(fullListH * expand).Opacity(min(1, expand*1.35))
			} else {
				listWrap.Height(fullListH)
			}
			listWrap.Children(func() {
				ui.Column(c).FillWidth().Height(fullListH).Padding(8, 0, 0, 0).Children(func() {
					ui.Row(c).FillWidth().Padding(0, 14, 8, 14).Children(func() {
						ui.Row(c).Grow(1).Height(30).Padding(0, 8).Gap(6).Radius(7).Background(p.Active).Children(func() {
							icon(c, "Search", 12, p.Text3)
							ui.TextInput(c, &d.modelQuery).Label(tr("搜索模型")).Placeholder(tr("搜索模型或 Provider…")).Grow(1).Basis(0).MinWidth(0).Height(28).Padding(0).
								Background(ui.Transparent).Border(0, ui.Transparent).FontSize(p.font(fontSmall))
						})
					})
					if len(filtered) == 0 {
						muted(c, p, tr("没有匹配的模型，请先在 Provider 鉴权中配置 API Key 或 OAuth。")).Padding(6, 14).FontSize(p.font(fontCaption))
					} else {
						// ui.Scroll spans the full popover width so the scrollbar mounts flush to the popover edge.
						ui.Scroll(c).FillWidth().Height(scrollH).Padding(0, 12).Children(func() {
							for _, m := range filtered {
								name := m.Name
								if name == "" {
									name = shortModel(m.ID)
								}
								selected := m.ID == v.State.Model
								row := ui.ButtonBase(c).Label(tr("切换至 ")+m.ID).FillWidth().Height(50).Padding(6, 8).Gap(8).Justify(ui.Start).Radius(7).
									Role(ui.RoleRadio).Checked(selected).Disabled(!m.Available).Transition(fastMotion)
								if row.Hovered() || row.FocusVisible() {
									row.Background(p.Hover)
								}
								row.Children(func() {
									ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(2).Children(func() {
										ui.Text(c, name).SingleLine().FontSize(p.font(fontBody)).FontWeight(550).TextColor(p.Text)
										detail := m.Provider
										detail += " · " + capabilityLabel(m.InputCapabilities)
										if !m.Available {
											detail += tr(" · 未配置鉴权")
										}
										muted(c, p, detail).SingleLine().FontSize(p.font(fontCaption))
									})
									if selected {
										icon(c, "Check", 15, p.Accent)
									}
								})
								if row.Clicked() {
									*listOpenPtr = false
									d.modelQuery = ""
									params := map[string]any{"model": m.ID}
									if isSideChat {
										params["persist"] = false
									}
									d.changeStateFor(v, "setModel", params)
								}
							}
						})
						if totalMatches > len(filtered) {
							muted(c, p, fmt.Sprintf(tr("显示前 %d / %d 个匹配模型，可输入关键字缩小范围"), len(filtered), totalMatches)).Padding(4, 14).FontSize(p.font(fontMicro))
						}
					}
					ui.Row(c).FillWidth().Padding(6, 14, 0, 14).Children(func() {
						manage := ui.ButtonBase(c).Label(tr("配置 Provider 鉴权与模型")).FillWidth().Height(34).Padding(0, 8).Gap(8).Radius(7).Justify(ui.Start).Transition(fastMotion)
						if manage.Hovered() || manage.FocusVisible() {
							manage.Background(p.Hover)
						}
						manage.Children(func() {
							icon(c, "Settings2", 14, p.Text3)
							ui.Text(c, tr("配置 Provider 鉴权与模型")).FontSize(p.font(fontSmall)).TextColor(p.Text2)
						})
						if manage.Clicked() {
							*openPtr = false
							*listOpenPtr = false
							d.modelQuery = ""
							d.openSettings("providers")
						}
					})
				})
			})
		}

		// Accordion section 2: Effort slider (shown when folded, smoothly collapses as model list expands).
		effortReveal := 1 - expand
		if effortReveal > 0.005 {
			effortWrap := ui.Column(c.Key("model-effort-drawer")).FillWidth().Clip()
			if expand > 0.005 {
				effortWrap.Height(acc.EffortH * effortReveal).Opacity(max(0, 1-expand*1.45))
			}
			effortWrap.Children(func() {
				effortInner := ui.Column(c).FillWidth().Padding(4, 14, 2, 14)
				effortInner.Children(func() {
					effortSliderWithPreview(c, p, v.State.Effort, availableEfforts, &acc.Preview, func(value string) {
						params := map[string]any{"level": value}
						if isSideChat {
							params["persist"] = false
						}
						d.changeStateFor(v, "setThinkingLevel", params)
					})
				})
				if expand <= 0.005 {
					if h := effortInner.Bounds().H; h > 36 {
						acc.EffortH = h
					}
				}
			})
		}
	})
	if !*openPtr {
		*listOpenPtr = false
		d.modelQuery = ""
	}
}

// composerPopoverUp prefers opening above and right-aligned with the anchor so
// upward accordion expansion keeps the bottom-right corner pinned beside the send button
// even when switching between short and long model names.
func composerPopoverUp(c *ui.Context, panel, anchor ui.Element, width float32) float32 {
	w, h := c.Size()
	r := anchor.Bounds()
	above, below := max(0, r.Y-12), max(0, h-r.Y-r.H-12)
	up := above >= 220 || above >= below
	available := below
	if up {
		available = above
		panel.AttachTo(anchor, ui.AnchorTopRight, ui.AnchorBottomRight)
	} else {
		panel.AttachTo(anchor, ui.AnchorBottomRight, ui.AnchorTopRight)
	}
	panel.Width(min(width, w-24)).MaxHeight(available).Margin(6, 0).Clip()
	return available
}

// Attached popovers only flip sides; their content must fit the chosen side.
func composerPopover(c *ui.Context, panel, anchor ui.Element, width float32, home bool) float32 {
	w, h := c.Size()
	r := anchor.Bounds()
	above, below := max(0, r.Y-12), max(0, h-r.Y-r.H-12)
	up := !home || above > below
	available := below
	if up {
		available = above
		panel.AttachTo(anchor, ui.AnchorTopLeft, ui.AnchorBottomLeft)
	}
	panel.Width(min(width, w-24)).MaxHeight(available).Margin(6, 0).Clip()
	return available
}

func (d *desktop) permissionMenu(c *ui.Context, p palette, home bool) {
	v := d.current()
	mode := d.queueMode
	if mode != "followUp" {
		mode = "steer"
	}
	label := "Steer"
	iconName := "Zap"
	if mode == "followUp" {
		label = "Follow-up"
		iconName = "ListPlus"
	}
	chip := ui.ButtonBase(c).Label(tr("Pi 运行与队列模式")).Height(28).Padding(0, 8, 0, 8).Gap(5).Radius(7).Border(1, p.BorderSubtle).Background(p.Subtle).Shrink(0).Transition(fastMotion)
	if !home {
		chip.Height(22).Padding(0, 6).Radius(5).Border(0, ui.Transparent).Background(ui.Transparent)
	}
	if chip.Hovered() || d.permissionOpen {
		chip.Background(p.Hover)
		if home {
			chip.BorderColor(p.BorderStrong)
		}
	}
	chip.Children(func() {
		icon(c, iconName, 12, p.Accent)
		text := ui.Text(c, label).NoWrap().Shrink(0).FontSize(p.font(fontCaption)).TextColor(p.Text2)
		if !home {
			text.Font(monoFont)
		}
	})
	if chip.Clicked() {
		d.permissionOpen = !d.permissionOpen
	}
	ui.PopoverBase(c, chip, &d.permissionOpen, func(panel ui.Element) {
		if !home {
			panel.AttachTo(chip, ui.AnchorTopLeft, ui.AnchorBottomLeft)
		}
		popoverMaterial(panel.Width(320).Padding(8).Margin(6, 0), p)
		panel.FocusGroup(ui.Vertical)
		ui.Text(c, tr("运行中发送模式")).Padding(4, 8, 6, 8).FontSize(p.font(fontCaption)).FontWeight(600).TextColor(p.Text3)
		for _, opt := range []struct{ val, title, desc, ic string }{
			{"steer", "Steer（立即引导）", "当前工具调用完成后立即插入，用于中途纠偏", "Zap"},
			{"followUp", "Follow-up（回合后追加）", "等待当前回合完全结束后再作为下一轮发送", "ListPlus"},
		} {
			selected := mode == opt.val
			row := ui.ButtonBase(c).Label(opt.title).FillWidth().Padding(8, 10).Gap(10).Radius(7).Justify(ui.Start).Transition(fastMotion)
			if selected {
				row.Background(p.Active)
			} else if row.Hovered() {
				row.Background(p.Hover)
			}
			row.Children(func() {
				icon(c, opt.ic, 14, p.Accent)
				ui.Column(c).Grow(1).Gap(2).Children(func() {
					ui.Text(c, tr(opt.title)).FontSize(p.font(fontSmall)).FontWeight(600).TextColor(p.Text)
					muted(c, p, opt.desc).FontSize(p.font(fontCaption))
				})
				if selected {
					icon(c, "Check", 14, p.Accent)
				}
			})
			if row.Clicked() {
				d.queueMode = opt.val
				d.permissionOpen = false
			}
		}
		if !home && v.SessionID != "" {
			ui.Column(c).FillWidth().Margin(6, 0, 0, 0).Padding(6, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(p.BorderSubtle).Children(func() {
				compactBtn := ui.ButtonBase(c).Label(tr("手动压缩上下文")).FillWidth().Height(34).Padding(0, 10).Gap(8).Radius(7).Justify(ui.Start).Disabled(v.Busy || v.State.Compacting)
				if compactBtn.Hovered() {
					compactBtn.Background(p.Hover)
				}
				compactBtn.Children(func() {
					icon(c, "Archive", 14, p.Text3)
					ui.Text(c, tr("手动压缩上下文 (/compact)")).FontSize(p.font(fontSmall)).TextColor(p.Text2)
				})
				if compactBtn.Clicked() {
					d.permissionOpen = false
					d.changeStateFor(v, "compactSession", nil)
					d.toast(tr("上下文压缩"), tr("正在压缩当前会话上下文…"), "info")
				}
			})
		}
	})
}

func drawDiagonalStripes(painter *ui.Painter, r ui.Rect, radius float32, bg, stripe ui.Color) {
	painter.Fill(r, bg, radius)
	if r.W <= 0 || r.H <= 0 {
		return
	}
	painter.Clip(r, radius, func() {
		var path ui.Path
		const stripeW, step float32 = 2.2, 5.0
		y0, y1 := r.Y+r.H+1, r.Y-1
		span := r.H + 2
		for x := r.X - span; x < r.X+r.W+stripeW; x += step {
			path.MoveTo(x, y0)
			path.LineTo(x+stripeW, y0)
			path.LineTo(x+span+stripeW, y1)
			path.LineTo(x+span, y1)
			path.Close()
		}
		painter.FillPath(&path, stripe)
	})
}

func (d *desktop) contextMeter(c *ui.Context, p palette, home bool) {
	v := d.current()
	percent := 0
	if v.State.ContextWindow > 0 {
		percent = int(math.Round(min(1, float64(v.State.ContextTokens)/float64(v.State.ContextWindow)) * 100))
	}
	chip := ui.ButtonBase(c).Label(tr("上下文窗口详情")).Height(22).Radius(5).Padding(0, 6).Gap(6).TextColor(p.Text3).Transition(fastMotion)
	if chip.Hovered() {
		chip.Background(p.Hover)
	}
	chip.Children(func() {
		if home {
			contextRing(c, p, percent)
		} else {
			barColor := p.Success
			if percent >= 65 {
				barColor = p.Warning
			}
			if percent >= 85 {
				barColor = p.Danger
			}
			ui.Row(c).Width(44).Height(4).Radius(99).Clip().Background(p.Active).Children(func() {
				ui.Box(c).WidthPercent(float32(max(0, min(100, percent)))).FillHeight().Radius(99).Background(barColor)
			})
			ui.Text(c, fmt.Sprintf("%d%% · %s", percent, number(v.State.ContextTokens))).Font(monoFont).FontSize(p.font(fontCaption)).TextColor(p.Text3).NoWrap()
		}
	})
	if home {
		chip.Size(28, 28).Radius(7).Padding(0).Center().Tooltip(trf("上下文 %d%%", percent))
	} else {
		chip.Tooltip(trf("上下文 %d%%", percent))
	}
	ctxOpen := &d.contextOpen
	if v.isSideChat() {
		ctxOpen = &v.SideContextOpen
	}
	if chip.Clicked() {
		*ctxOpen = !*ctxOpen
		if *ctxOpen {
			d.refreshState(v)
		}
	}
	ui.PopoverBase(c, chip, ctxOpen, func(panel ui.Element) {
		available := composerPopover(c, panel, chip, 316, home)
		popoverMaterial(panel.Padding(14, 16), p)
		ui.Scroll(c).FillWidth().MaxHeight(available - 20).Children(func() {
			window := max(1, v.State.ContextWindow)
			exactPct := min(100, float64(v.State.ContextTokens)/float64(window)*100)
			ui.Row(c).FillWidth().AlignItems(ui.End).Children(func() {
				ui.Row(c).Grow(1).Gap(5).AlignItems(ui.End).Children(func() {
					ui.Text(c, number(v.State.ContextTokens)).Font(sansFont).FontSize(p.font(18)).FontWeight(700).LineHeight(1.05).TextColor(p.Text)
					ui.Text(c, fmt.Sprintf("/ %s tokens", number(v.State.ContextWindow))).Font(sansFont).FontSize(p.font(fontSmall)).TextColor(p.Text3).Padding(0, 0, 1, 0)
				})
				ui.Text(c, fmt.Sprintf("%.1f%%", exactPct)).Font(sansFont).FontSize(p.font(fontBody)).FontWeight(500).TextColor(p.Text2).Padding(0, 0, 1, 0)
			})

			sysColor, msgColor, toolColor := ui.Hex("#8b5cf6"), ui.Hex("#3b82f6"), ui.Hex("#d97706")
			trackBg, stripeBg, stripeLine := ui.Hex("#e4e4e7"), ui.Hex("#d4d4d8"), ui.Hex("#a1a1aa")
			if p.Dark {
				sysColor, msgColor, toolColor = ui.Hex("#a78bfa"), ui.Hex("#529cf8"), ui.Hex("#deb352")
				trackBg, stripeBg, stripeLine = ui.Hex("#2f3136"), ui.Hex("#3a3c42"), ui.Hex("#565961")
			}
			parts := []struct {
				Key, Label string
				Color      ui.Color
			}{
				{"system", tr("系统提示词"), sysColor},
				{"messages", tr("对话消息"), msgColor},
				{"tools", tr("工具定义"), toolColor},
			}
			reserve := max(0, min(v.State.ContextWindow-v.State.ContextTokens, v.State.ReserveTokens))
			remaining := max(0, v.State.ContextWindow-v.State.ContextTokens-reserve)

			// Seamless multi-color segmented progress bar with diagonal reserve hatching.
			ui.Row(c).FillWidth().Height(10).Margin(9, 0, 10, 0).Gap(0).Radius(5).Clip().Background(trackBg).
				Role(ui.RoleProgress).Label(tr("上下文窗口")).Value(fmt.Sprintf("%.1f%%", exactPct)).Children(func() {
				for _, part := range parts {
					val := v.State.Breakdown[part.Key]
					if val <= 0 {
						continue
					}
					pct := min(100, 100*float32(val)/float32(window))
					ui.Box(c).WidthPercent(pct).MinWidth(3).FillHeight().Background(part.Color)
				}
				if reserve > 0 {
					resPct := min(100, 100*float32(reserve)/float32(window))
					ui.Box(c).WidthPercent(resPct).MinWidth(4).FillHeight().Draw(func(painter *ui.Painter, r ui.Rect) {
						drawDiagonalStripes(painter, r, 0, stripeBg, stripeLine)
					})
				}
			})

			for _, entry := range parts {
				ui.Row(c).FillWidth().Height(20).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(8, 8).Shrink(0).Radius(99).Background(entry.Color)
					ui.Text(c, entry.Label).Grow(1).FontSize(p.font(fontSmall)).TextColor(p.Text2)
					ui.Text(c, number(v.State.Breakdown[entry.Key])).Font(monoFont).FontSize(p.font(fontSmall)).TextColor(p.Text)
				})
			}

			ui.Box(c).FillWidth().Height(1).Margin(6, 0, 6, 0).Background(p.BorderSubtle)

			if reserve > 0 {
				ui.Row(c).FillWidth().Height(20).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(8, 8).Shrink(0).Draw(func(painter *ui.Painter, r ui.Rect) {
						drawDiagonalStripes(painter, r, 2, stripeBg, stripeLine)
					})
					ui.Text(c, tr("回复预留")).Grow(1).FontSize(p.font(fontSmall)).TextColor(p.Text3)
					ui.Text(c, number(reserve)).Font(monoFont).FontSize(p.font(fontSmall)).TextColor(p.Text2)
				})
			}
			ui.Row(c).FillWidth().Height(20).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(8, 8).Shrink(0).Radius(2).Background(trackBg)
				ui.Text(c, tr("剩余额度")).Grow(1).FontSize(p.font(fontSmall)).TextColor(p.Text3)
				ui.Text(c, number(remaining)).Font(monoFont).FontSize(p.font(fontSmall)).TextColor(p.Text2)
			})

			usage := v.State.Usage
			known := usage != nil && usage.Available
			stats := v.State.Statistics
			type contextMetric struct{ Label, Value string }
			var metrics []contextMetric
			if known {
				if usage.Input > 0 {
					metrics = append(metrics, contextMetric{tr("缓存命中率"), fmt.Sprintf("%.1f%%", min(100, float64(usage.CacheRead)/float64(usage.Input)*100))})
				}
				if usage.CacheRead > 0 || usage.CacheWrite > 0 {
					metrics = append(metrics, contextMetric{tr("缓存读取 / 写入"), number(usage.CacheRead) + " / " + number(usage.CacheWrite)})
				}
			}
			if stats != nil {
				if stats.LastTPS != nil {
					metrics = append(metrics, contextMetric{tr("最近生成 TPS"), fmt.Sprintf("%.1f tok/s", *stats.LastTPS)})
				}
				if stats.TPS != nil {
					metrics = append(metrics, contextMetric{tr("平均生成 TPS"), fmt.Sprintf("%.1f tok/s", *stats.TPS)})
				}
				if stats.RequestTPS != nil {
					metrics = append(metrics, contextMetric{tr("请求整体速度"), fmt.Sprintf("%.1f tok/s", *stats.RequestTPS)})
				}
				if len(stats.Samples) > 0 {
					if wait := stats.Samples[len(stats.Samples)-1].FirstTokenSeconds; wait != nil {
						metrics = append(metrics, contextMetric{tr("最近首字等待"), fmt.Sprintf(tr("%.2f 秒"), *wait)})
					}
				}
				if stats.Cost != nil {
					metrics = append(metrics, contextMetric{tr("估算费用"), formatUSD(*stats.Cost)})
				}
			}
			if known || len(metrics) > 0 {
				ui.Box(c).FillWidth().Height(1).Margin(6, 0, 6, 0).Background(p.BorderSubtle)
				if known {
					ui.Row(c).FillWidth().Height(18).AlignItems(ui.Center).Children(func() {
						muted(c, p, tr("本会话累计")).Grow(1).FontSize(p.font(fontCaption))
						ui.Text(c, fmt.Sprintf("↑ %s　↓ %s", number(usage.Input), number(usage.Output))).Font(monoFont).FontSize(p.font(fontCaption)).TextColor(p.Text2)
					})
				}
				for pair := 0; pair*2 < len(metrics); pair++ {
					slice := metrics[pair*2 : min(len(metrics), pair*2+2)]
					ui.Row(c).FillWidth().Margin(4, 0, 0, 0).Gap(10).Children(func() {
						for _, metric := range slice {
							ui.Column(c).Grow(1).Basis(0).Gap(1).Children(func() {
								muted(c, p, metric.Label).FontSize(p.font(fontMicro)).SingleLine().Shrink(1)
								ui.Text(c, metric.Value).Font(monoFont).FontSize(p.font(fontCaption)).FontWeight(550).TextColor(p.Text)
							})
						}
						if len(slice) == 1 {
							ui.Box(c).Grow(1).Basis(0)
						}
					})
				}
			}
			if percent >= 40 && button(c, p, tr("立即压缩上下文"), "Layers", false).FillWidth().Margin(8, 0, 0, 0).Disabled(v.SessionID == "" || v.Busy).Clicked() {
				d.contextOpen = false
				d.slash("/compact", v)
			}
		})
	})
}

func relativeFile(root, path string) (string, error) {
	resolved, err := resolveWorkspace(root, path)
	if err != nil {
		return "", err
	}
	return relativeWorkspace(root, resolved)
}
func (d *desktop) insertMention(path string) {
	v := d.current()
	if v.Draft != "" && !strings.HasSuffix(v.Draft, " ") {
		v.Draft += " "
	}
	v.Draft += "@" + path + " "
	d.workMaximized = false
	d.focusPrompt = true
}
func (d *desktop) pendingApproval() *model.FeedItem {
	for _, item := range d.current().Items {
		if item.ApprovalID != "" {
			return item
		}
	}
	return nil
}
