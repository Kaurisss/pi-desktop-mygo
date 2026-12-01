package main

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"
	"pi.desktop/internal/content"
	"pi.desktop/internal/model"
)

var toolNames = map[string]struct{ Label, Done, Icon string }{
	"read": {"读取", "已读取", "FileText"}, "ls": {"浏览", "已浏览", "FolderOpen"},
	"grep": {"搜索", "已搜索", "Search"}, "find": {"查找", "已查找", "Search"},
	"edit": {"编辑", "已编辑", "Pencil"}, "write": {"创建", "已创建", "Pencil"},
	"bash": {"运行", "已运行", "SquareTerminal"}, "powershell": {"运行", "已运行", "SquareTerminal"},
	"delegate": {"子助手", "已委派", "Bot"}, "read_artifact": {"读取归档", "已读取归档", "Archive"},
}

func toolTarget(item *model.FeedItem) string {
	for _, key := range []string{"path", "command", "pattern", "task", "artifact_id"} {
		if value := model.String(item.Args[key]); value != "" {
			return value
		}
	}
	return item.Name
}

// feedWidth is the measure of the conversation, as Claude keeps its column.
const feedWidth = 800

func (d *desktop) feedTaskStrip(c *ui.Context, p palette, v *conversation) {
	done := 0
	var visible []model.Task
	for _, task := range v.Tasks {
		if task.Status == "done" {
			done++
		} else {
			visible = append(visible, task)
		}
	}
	if len(visible) == 0 && len(v.Tasks) > 0 {
		visible = v.Tasks[len(v.Tasks)-1:]
	}
	ui.Column(c).FillWidth().MaxWidth(feedWidth).Margin(0, ui.Auto).Padding(6, 28, 2, 28).Children(func() {
		ui.Column(c).FillWidth().Padding(7, 12).Gap(4).Radius(10).Border(1, p.BorderSubtle).Background(p.Subtle.Alpha(0.82)).Children(func() {
			ui.Row(c).Gap(8).Children(func() {
				icon(c, "ListTodo", 13, p.Accent)
				ui.Text(c, fmt.Sprintf("TASKS %d/%d", done, len(v.Tasks))).Font(monoFont).FontSize(p.font(fontMicro)).FontWeight(600).TextColor(p.Text3)
				ui.Row(c).Width(72).Height(5).Radius(99).Clip().Background(p.Active).Children(func() {
					ui.Box(c).WidthPercent(100 * float32(done) / float32(max(1, len(v.Tasks)))).FillHeight().Radius(99).Background(p.Accent)
				})
				ui.Text(c, tr("任务进度")).FontSize(p.font(fontCaption)).FontWeight(550).TextColor(p.Text3)
				ui.Spacer(c)
				if iconButton(c, p, "ArrowUpRight", tr("查看任务进度")).Size(20, 20).Clicked() {
					d.openWorkKind("tasks")
					d.setRightCollapsed(false)
				}
			})
			for _, task := range visible[:min(2, len(visible))] {
				ui.Row(c).Gap(8).Children(func() {
					switch task.Status {
					case "done":
						ui.Box(c).Size(14, 14).Shrink(0).Radius(99).Background(p.Ink).Center().Children(func() { icon(c, "Check", 9, p.InkText) })
					case "running":
						ui.Box(c).Size(14, 14).Shrink(0).Center().Children(func() { spark(c, 12, p.Accent, true) })
					case "failed":
						icon(c, "CircleAlert", 14, p.Danger)
					default:
						ui.Box(c).Size(14, 14).Shrink(0).Center().Children(func() { ui.Box(c).Size(6, 6).Radius(99).Background(p.BorderStrong) })
					}
					title := ui.Text(c, task.Title).Grow(1).SingleLine().FontSize(p.font(fontSmall)).TextColor(p.Text2)
					statusColor := p.Text3
					switch task.Status {
					case "done":
						title.Strikethrough().TextColor(p.Text3)
					case "running":
						title.FontWeight(550)
						statusColor = p.AccentText
					case "failed":
						statusColor = p.Danger
					}
					status := map[string]string{"done": tr("完成"), "running": tr("进行中"), "failed": tr("失败"), "pending": tr("待执行")}[task.Status]
					ui.Text(c, status).NoWrap().Shrink(0).FontSize(p.font(fontCaption)).TextColor(statusColor)
				})
			}
			if len(visible) > 2 {
				ui.Text(c, fmt.Sprintf("+%d", len(visible)-2)).FontSize(p.font(fontCaption)).TextColor(p.Text4)
			}
		})
	})
}

func (d *desktop) feed(c *ui.Context, p palette) {
	v := d.current()
	ui.Column(c).Fill().Children(func() {
		if len(v.Tasks) > 0 && (d.preferences.RightCollapsed || d.tab != 3) {
			d.feedTaskStrip(c, p, v)
		}
		if v.Loading {
			ui.Row(c).Grow(1).Center().Gap(8).Children(func() { spinner(c, p); muted(c, p, tr("正在恢复会话…")) })
			return
		}
		if v.History != nil && v.History.Cursor.HasMore() {
			if button(c, p, tr("加载更早历史"), "ChevronUp", false).Disabled(v.HistoryLoading).Clicked() {
				d.loadEarlierHistory(v)
			}
		}
		v.List.FollowEnd = true
		if !reduceMotion(c) {
			v.List.FollowAnimation = &ui.Smooth
		} else {
			v.List.FollowAnimation = nil
		}
		v.List.Key = func(i int) any { return v.Rows[i].ID }
		bottom := max(150, d.dockHeight) + 12
		ui.Box(c).Grow(1).Basis(0).MinHeight(0).FillWidth().Children(func() {
			ui.List(c, &v.List, len(v.Rows), func(i int) {
				row := v.Rows[i]
				ui.Column(c).FillWidth().MaxWidth(feedWidth).Margin(0, ui.Auto).Padding(0, 28).Children(func() {
					d.feedRow(c, p, row, i == len(v.Rows)-1)
				})
			}).Fill().Gap(16).Padding(16, 0, bottom, 0).ScrollbarInsets(16, 0, bottom-12, 0).Label(tr("对话记录")).Role(ui.RoleList)
			ui.Box(c).Absolute().Top(0).Left(0).Right(0).Height(16).PassThrough().Material(glass.ScrollEdge{Background: p.Main})
			if !v.List.AtEnd() {
				ui.Row(c).Absolute().Bottom(bottom - 4).Left(0).Right(0).Justify(ui.Center).PassThrough().Children(func() {
					back := ui.ButtonBase(c).Label(tr("回到最新")).Size(32, 32).Center().Radius(99).Background(p.Elevated).Border(1, p.Border).Transition(enterMotion)
					if p.Dark {
						back.Shadow(0, 4, 14, -2, ui.RGBA(0, 0, 0, 0.45))
					} else {
						back.Shadow(0, 3, 10, -2, ui.RGBA(0, 0, 0, 0.10))
					}
					iconColor := p.Text2
					if back.Hovered() {
						back.Background(p.Subtle)
						iconColor = p.Text
					}
					back.Tooltip(tr("回到最新"))
					back.Children(func() {
						icon(c, "ArrowDown", 15, iconColor)
					})
					if back.Clicked() {
						v.List.ScrollToEnd()
					}
				})
			}
		})
	})
}

var promptMentionPattern = regexp.MustCompile(`(?:^|[\s(（])(@[^\s@，。；：,;:)]+)`)

func userPromptBody(c *ui.Context, p palette, text string) {
	if !strings.Contains(text, "@") {
		ui.Text(c, text).FontSize(p.font(fontProse)).LineHeight(1.6).TextColor(p.Text).Selectable()
		return
	}
	matches := promptMentionPattern.FindAllStringSubmatchIndex(text, -1)
	if len(matches) == 0 {
		ui.Text(c, text).FontSize(p.font(fontProse)).LineHeight(1.6).TextColor(p.Text).Selectable()
		return
	}
	spans := make([]ui.Span, 0, len(matches)*2+1)
	pos := 0
	for _, m := range matches {
		start, end := m[2], m[3]
		if start > pos {
			spans = append(spans, ui.Span{Text: text[pos:start], Color: p.Text})
		}
		spans = append(spans, ui.Span{
			Text:       text[start:end],
			Font:       monoFont,
			Size:       p.font(fontSmall),
			Weight:     550,
			Color:      p.AccentText,
			Background: p.AccentSoft,
			Radius:     4,
		})
		pos = end
	}
	if pos < len(text) {
		spans = append(spans, ui.Span{Text: text[pos:], Color: p.Text})
	}
	ui.RichText(c, spans...).FontSize(p.font(fontProse)).LineHeight(1.6).Selectable()
}

func (d *desktop) message(c *ui.Context, p palette, item *model.FeedItem, last bool) {
	v := d.current()
	switch item.Kind {
	case "user":
		if v.EditingItemID == item.ID && !v.Busy {
			d.userPromptEditCard(c, p, v, item)
			return
		}
		turn := ui.Column(c).AlignItems(ui.End).Gap(6).Margin(6, 0, 0, 0).Transition(enterMotion)
		turn.Children(func() {
			if len(item.Attachments) > 0 {
				d.attachmentChips(c, p, item.Attachments, false)
			}
			card := ui.Column(c).MaxWidthPercent(86).Padding(10, 14).Gap(6).Radius(10).Background(p.Elevated).Border(1, p.Border)
			if !p.Dark {
				card.Shadow(0, 1, 3, 0, ui.RGBA(20, 20, 19, 0.05))
			}
			card.Children(func() {
				var meta []string
				if v.State.Branch != "" {
					meta = append(meta, v.State.Branch)
				}
				if !item.StartedAt.IsZero() {
					meta = append(meta, item.StartedAt.Format("15:04"))
				}
				if len(meta) > 0 {
					ui.Row(c).Gap(6).Children(func() {
						ui.Text(c, strings.Join(meta, " · ")).Font(monoFont).FontSize(p.font(fontMicro)).TextColor(p.Text3)
					})
				}
				userPromptBody(c, p, item.Text)
			})
			actions := ui.Row(c).Height(26).Gap(2).Margin(-2, 0, 0, 0)
			if !turn.Hovered() && !turn.FocusWithin() {
				actions.Opacity(0)
			}
			actions.Transition(fastMotion).Children(func() {
				if iconButton(c, p, "Copy", tr("复制消息")).Size(26, 26).Clicked() {
					c.WriteClipboard(item.Text)
				}
				if !v.Busy && !v.EditingSubmitting && item.EntryID != "" && iconButton(c, p, "GitBranch", tr("从此消息分叉新会话")).Size(26, 26).Clicked() {
					d.forkFromEntry(v, item.EntryID)
				}
				if !v.Busy && !v.Loading && !v.EditingSubmitting && item.EntryID != "" && iconButton(c, p, "PencilLine", tr("编辑")).Size(26, 26).Clicked() {
					v.EditingItemID = item.ID
					v.EditingEntryID = item.EntryID
					v.EditingDraft = item.Text
					v.EditingAttachments = append([]model.Attachment(nil), item.Attachments...)
					v.EditingFocus = true
				}
			})
		})
	case "assistant":
		turn := ui.Column(c).Gap(6).Transition(enterMotion)
		turn.Children(func() {
			d.markdown(c, p, item.Text)
			if item.Pending {
				pulse(c, 8, 16, 2, p.Text3, time.Second, 0.15, 1)
			} else if last {
				actions := ui.Row(c).Height(28).Gap(2).Margin(2, 0, 0, -4).Transition(fastMotion)
				actions.Children(func() {
					ui.Box(c).Size(28, 28).Center().Children(func() { spark(c, 16, p.Accent, false) })
					if iconButton(c, p, "Copy", tr("复制回复")).Size(28, 28).Clicked() {
						c.WriteClipboard(item.Text)
					}
				})
			} else {
				actions := ui.Row(c).Absolute().Top(-2).Right(0).Height(26).Gap(2).Transition(fastMotion)
				if !turn.Hovered() && !turn.FocusWithin() {
					actions.Opacity(0)
				}
				actions.Children(func() {
					if iconButton(c, p, "Copy", tr("复制回复")).Size(26, 26).Clicked() {
						c.WriteClipboard(item.Text)
					}
				})
			}
		})
	case "thinking":
		ui.Row(c).Height(28).Gap(10).Transition(enterMotion).Children(func() {
			spark(c, 18, p.Accent, true)
			shimmer(c, p, tr(item.Text)).Grow(1).Basis(0).MinWidth(0)
			if elapsed := time.Since(item.StartedAt); elapsed >= 2*time.Second {
				muted(c, p, formatDuration(elapsed)).NoWrap().Shrink(0).FontSize(p.font(fontCaption)).TextColor(p.Text4)
			}
		})
		c.After(time.Second)
	case "reasoning":
		d.reasoningView(c, p, item)
	case "notice":
		color := p.Text3
		name := "Info"
		if item.Tone == "warning" {
			color = p.Warning
			name = "TriangleAlert"
		}
		if item.Tone == "error" {
			color = p.Danger
			name = "CircleAlert"
		}
		ui.Row(c).Gap(8).Padding(4, 0).AlignItems(ui.Start).Transition(enterMotion).Children(func() {
			ui.Box(c).Height(20).Center().Children(func() { icon(c, name, 14, color) })
			ui.Text(c, localizeNotice(item.Text)).Grow(1).FontSize(p.font(fontSmall)).TextColor(p.Text2).Selectable()
		})
	case "summary":
		label, name, color := tr("已完成"), "CircleCheck", p.Text4
		if item.Interrupted {
			label, name, color = tr("已停止"), "CircleSlash", p.Warning
		} else if !item.Success {
			label, name, color = tr("已结束"), "TriangleAlert", p.Warning
		}
		text := label + tr(" · 用时 ") + formatDuration(item.EndedAt.Sub(item.StartedAt))
		if item.Text != "" && item.Text != "0" {
			text += " · " + item.Text + tr(" 个操作")
		}
		ui.Row(c).Height(24).Gap(10).Children(func() {
			ui.Box(c).Grow(1).Height(1).Background(p.BorderSubtle)
			icon(c, name, 12, color)
			ui.Text(c, text).NoWrap().Shrink(0).FontSize(p.font(fontCaption)).TextColor(p.Text4)
			ui.Box(c).Grow(1).Height(1).Background(p.BorderSubtle)
		})
	case "approval":
		d.approval(c, p, item)
	}
}

func (d *desktop) userPromptEditCard(c *ui.Context, p palette, v *conversation, item *model.FeedItem) {
	editor := ui.Column(c.Key("edit-prompt-"+item.ID)).FillWidth().Margin(6, 0, 2, 0).Radius(14).Background(p.Input).Border(1, p.Border).Transition(fastMotion)
	if editor.FocusWithin() {
		editor.BorderColor(p.BorderStrong)
	}
	if p.Dark {
		editor.Shadow(0, 4, 16, -4, ui.RGBA(0, 0, 0, 0.34))
	} else {
		editor.Shadow(0, 2, 12, -2, ui.RGBA(0, 0, 0, 0.06))
	}
	editor.Children(func() {
		if len(v.EditingAttachments) > 0 {
			beforeAtt := len(v.EditingAttachments)
			ui.Column(c).Padding(10, 12, 0, 12).Gap(6).Children(func() {
				ui.Scroll(c).FillWidth().MaxHeight(112).Children(func() {
					d.attachmentChipsList(c, p, &v.EditingAttachments, true)
				})
				if problem := d.attachmentProblem(v, v.EditingAttachments); problem != "" {
					ui.Text(c, problem).FontSize(p.font(fontCaption)).TextColor(p.Warning)
				}
			})
			if len(v.EditingAttachments) != beforeAtt {
				v.EditingFocus = true
			}
		}
		lines := strings.Count(v.EditingDraft, "\n") + 1
		input := ui.TextAreaBase(c.Key("edit-input-"+item.ID), &v.EditingDraft).Label(tr("编辑提示词")).Placeholder(tr("修改提示词…")).
			FillWidth().Height(min(220, float32(lines)*22.5+24)).MinHeight(52).
			Padding(12, 16, 4, 16).FontSize(p.font(fontProse)).LineHeight(1.55)
		composing := input.Composing()
		if v.EditingFocus {
			input.Focus()
			n := len([]rune(v.EditingDraft))
			input.SetTextSelection(n, n)
			v.EditingFocus = false
		}
		input.OnTextKey(func(k ui.TextKey) bool {
			if composing {
				return false
			}
			plain := k.Mods == 0
			if k.Key == ui.KeyEscape && plain {
				if v.EditingSubmitting {
					return true
				}
				v.clearEditing()
				if v.isSideChat() {
					v.SideFocusPrompt = true
				} else {
					d.focusPrompt = true
				}
				return true
			}
			if k.Key == ui.KeyEnter {
				send := (d.preferences.SendKey == "enter" && plain) || (d.preferences.SendKey != "enter" && k.Mods == ui.Cmd)
				if !send {
					return false
				}
				v.EditingDraft = k.Text()
				d.submitEditPrompt(v)
				return true
			}
			return false
		})
		ui.Row(c).Padding(4, 10, 10, 14).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Grow(1).Basis(0).MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
				icon(c, "GitBranch", 13, p.Text3)
				ui.Text(c, tr("发送时将回退上下文至此处")).Grow(1).Basis(0).MinWidth(0).SingleLine().FontSize(p.font(fontCaption)).TextColor(p.Text3)
			})
			cancel := button(c, p, "取消", "", false).Radius(8).Disabled(v.EditingSubmitting)
			if cancel.Clicked() {
				v.clearEditing()
			}
			canSend := !v.EditingSubmitting && !v.Busy && !v.Loading &&
				(strings.TrimSpace(v.EditingDraft) != "" || len(v.EditingAttachments) > 0)
			send := button(c, p, "发送", "ArrowUp", true).Radius(8).Disabled(!canSend)
			if !canSend {
				send.Opacity(0.45)
			}
			if v.EditingSubmitting {
				spinner(c, p)
			}
			if send.Clicked() {
				d.submitEditPrompt(v)
			}
		})
	})
}

// shimmer sets text with a soft band of light moving across it, the way
// Claude shows a step in progress, in frames that only paint.
func shimmer(c *ui.Context, p palette, text string) ui.Element {
	still := reduceMotion(c)
	e := ui.Text(c, text).SingleLine().FontSize(p.font(fontBody)).TextColor(p.Text2)
	e.DrawOver(func(painter *ui.Painter, r ui.Rect) {
		if still || r.W <= 0 {
			return
		}
		painter.AnimationFrame()
		period := int64(2200)
		t := float32(painter.Now().UnixMilli()%period) / float32(period)
		band := max(48, r.W*0.35)
		x := r.X - band + (r.W+2*band)*t
		veil := p.Main.Alpha(0.62)
		painter.Clip(r, 0, func() {
			painter.Fill(ui.Rect{X: r.X, Y: r.Y, W: max(0, x-r.X), H: r.H}, veil, 0)
			painter.FillGradient(ui.Rect{X: x, Y: r.Y, W: band / 2, H: r.H}, ui.LinearGradient{From: veil, To: ui.Transparent, Angle: 90}, 0)
			painter.FillGradient(ui.Rect{X: x + band/2, Y: r.Y, W: band / 2, H: r.H}, ui.LinearGradient{From: ui.Transparent, To: veil, Angle: 90}, 0)
			painter.Fill(ui.Rect{X: x + band, Y: r.Y, W: max(0, r.X+r.W-x-band), H: r.H}, veil, 0)
		})
	})
	return e
}

// disclosure is a chevron that turns down as what it discloses opens.
func disclosure(c *ui.Context, p palette, open bool) {
	chevron := ui.Box(c).Size(14, 14).Center().Shrink(0).Children(func() { icon(c, "ChevronRight", 12, p.Text4) })
	turn := float32(0)
	if open {
		turn = 90
	}
	chevron.AnimatePose(ui.Pose{Rotate: turn}, ui.Snappy)
}

func formatCompactDuration(d time.Duration) string {
	seconds := max(0, int(d.Seconds()))
	if seconds < 60 {
		return fmtInt(seconds) + "s"
	}
	return fmtInt(seconds/60) + "m " + fmtInt(seconds%60) + "s"
}

func (d *desktop) reasoningView(c *ui.Context, p palette, item *model.FeedItem) {
	v := d.current()
	key := "reasoning-" + item.ID
	open := v.Open[key]
	root := ui.Column(c.Key(key)).FillWidth().Gap(4).Transition(enterMotion)
	scroll := ui.Local(root, "scroll", func() ui.ScrollState { return ui.ScrollState{} })
	root.Children(func() {
		label := tr("思考过程")
		if !item.Pending && !item.StartedAt.IsZero() && !item.EndedAt.IsZero() {
			label = trf("用时 %s", formatCompactDuration(item.EndedAt.Sub(item.StartedAt)))
		} else if item.Interrupted {
			label = tr("思考已中断")
		}
		head := ui.ButtonBase(c).Label(tr("思考过程")).Description(tr("模型接口返回的推理内容")).Expanded(open).Height(26).Padding(0, 6, 0, 0).Gap(6).Radius(6).Justify(ui.Start).Transition(fastMotion)
		textColor := p.Text3
		if head.Hovered() {
			textColor = p.Text2
		}
		head.Children(func() {
			if item.Pending {
				spark(c, 13, p.Accent, true)
				shimmer(c, p, tr("正在思考…")).FontSize(p.font(fontBody))
			} else {
				ui.Text(c, label).NoWrap().FontSize(p.font(fontBody)).TextColor(textColor)
			}
			disclosure(c, p, open)
		})
		if head.Clicked() {
			v.Open[key] = !open
		}
		if open {
			if item.Pending && scroll.Y >= scroll.MaxY-1 {
				scroll.Y = math.MaxFloat32
			}
			ui.Scroll(c).FillWidth().MaxHeight(220).TrackScroll(scroll).Margin(2, 0, 4, 7).Padding(2, 12, 2, 16).BorderWidth(0, 0, 0, 1).BorderColor(p.BorderSubtle).Transition(enterMotion).Children(func() {
				ui.Text(c, item.Text).FillWidth().Selectable().FontSize(p.font(fontSmall)).LineHeight(1.65).TextColor(p.Text3)
			})
		}
	})
}

func countOutputLines(s string) int {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return 0
	}
	return strings.Count(s, "\n") + 1
}

// toolGroupSummary produces a concise Codex-style summary phrase and icon for a
// group of tool operations (e.g. "编辑了文件、运行了命令、搜索了代码").
func toolGroupSummary(tools []*model.FeedItem, running bool) (string, string) {
	has := map[string]bool{}
	for _, item := range tools {
		switch item.Name {
		case "edit", "write":
			has["edit"] = true
		case "read", "ls":
			has["read"] = true
		case "bash", "powershell":
			has["bash"] = true
		case "grep", "find":
			has["search"] = true
		case "delegate":
			has["delegate"] = true
		default:
			has["other"] = true
		}
	}
	type cat struct {
		key, done, active, icon string
	}
	order := []cat{
		{"edit", "编辑了文件", "正在编辑文件", "Pencil"},
		{"read", "查看了文件", "正在查看文件", "FileText"},
		{"bash", "运行了命令", "正在运行命令", "SquareTerminal"},
		{"search", "搜索了代码", "正在搜索代码", "Search"},
		{"delegate", "委派了子任务", "委派了子任务", "Bot"},
		{"other", "执行了操作", "正在执行操作", "Hammer"},
	}
	var parts []string
	groupIcon := "Hammer"
	for _, entry := range order {
		if !has[entry.key] {
			continue
		}
		if len(parts) == 0 {
			groupIcon = entry.icon
		}
		if running {
			parts = append(parts, tr(entry.active))
		} else {
			parts = append(parts, tr(entry.done))
		}
	}
	if len(parts) == 0 {
		if running {
			return tr("正在执行操作"), groupIcon
		}
		return tr("执行了操作"), groupIcon
	}
	return strings.Join(parts, tr("、")), groupIcon
}

// feedRow renders one grouped row in either the main feed or a side chat pane.
func (d *desktop) feedRow(c *ui.Context, p palette, row model.FeedRow, last bool) {
	switch {
	case row.Process != nil:
		d.processGroup(c, p, row)
	case row.Tools != nil:
		d.toolGroup(c, p, row)
	default:
		d.message(c, p, row.Item, last)
	}
}

// processGroup collapses a turn's intermediate steps (reasoning, interim assistant
// commentary, and tool calls) into one ChatGPT-style expandable summary row.
func (d *desktop) processGroup(c *ui.Context, p palette, row model.FeedRow) {
	v := d.current()
	running := false
	interrupted := row.Summary != nil && row.Summary.Interrupted
	failed := 0
	var tools []*model.FeedItem
	var earliest, latest time.Time
	considerStamp := func(ts time.Time, start bool) {
		if ts.IsZero() {
			return
		}
		if earliest.IsZero() || ts.Before(earliest) {
			earliest = ts
		}
		if latest.IsZero() || ts.After(latest) {
			latest = ts
		}
		_ = start
	}
	for _, item := range row.Process {
		if item.Pending {
			running = true
		}
		if item.Interrupted {
			interrupted = true
		}
		if item.Kind == "tool" {
			tools = append(tools, item)
			if !item.Pending && !item.Interrupted && !item.Success {
				failed++
			}
		}
		considerStamp(item.StartedAt, true)
		considerStamp(item.EndedAt, false)
	}
	var elapsed time.Duration
	if row.Summary != nil && !row.Summary.StartedAt.IsZero() && !row.Summary.EndedAt.IsZero() && row.Summary.EndedAt.After(row.Summary.StartedAt) {
		elapsed = row.Summary.EndedAt.Sub(row.Summary.StartedAt)
	} else if !earliest.IsZero() {
		if running {
			elapsed = time.Since(earliest)
		} else if !latest.IsZero() && latest.After(earliest) {
			elapsed = latest.Sub(earliest)
		}
	}
	var label string
	if running {
		if len(tools) > 0 {
			label, _ = toolGroupSummary(tools, true)
		} else {
			label = tr("正在思考…")
		}
		if elapsed >= 2*time.Second {
			label += " · " + formatDuration(elapsed)
		}
		if !earliest.IsZero() {
			c.After(time.Second)
		}
	} else {
		if elapsed > 0 {
			dur := elapsed
			if dur < time.Second {
				dur = time.Second
			}
			label = trf("用时 %s", formatDuration(dur))
		} else if len(tools) > 0 {
			label, _ = toolGroupSummary(tools, false)
		} else {
			label = tr("思考过程")
		}
		if interrupted {
			label = tr("已中断") + " · " + label
		}
	}
	key := "process-" + row.ID
	open, stored := v.Open[key]
	if !stored {
		open = d.preferences.ExpandTools
	}
	ui.Column(c.Key(key)).FillWidth().Gap(4).Children(func() {
		accessLabel := label
		if len(tools) == 0 {
			accessLabel = tr("思考过程")
		}
		head := ui.ButtonBase(c).Label(accessLabel).Description(tr("展开或收起运行过程")).Expanded(open).
			Height(26).Padding(0, 6, 0, 0).Gap(6).Radius(6).Justify(ui.Start).Transition(fastMotion)
		headerColor := p.Text3
		if head.Hovered() || running {
			headerColor = p.Text2
		}
		head.Children(func() {
			if running {
				spark(c, 13, p.Accent, true)
				shimmer(c, p, label).FontSize(p.font(fontBody))
			} else {
				ui.Text(c, label).SingleLine().Shrink(1).MinWidth(0).FontSize(p.font(fontBody)).TextColor(headerColor)
			}
			if failed > 0 && !running {
				ui.Text(c, "· "+fmt.Sprintf(tr("%d 个失败"), failed)).NoWrap().Shrink(0).FontSize(p.font(fontCaption)).TextColor(p.Danger)
			}
			disclosure(c, p, open)
		})
		if head.Clicked() {
			v.Open[key] = !open
		}
		if !open {
			d.collapsedToolImages(c, p, tools)
			return
		}
		ui.Column(c).FillWidth().Padding(4, 0, 2, 0).Gap(10).
			Transition(ui.ElementTransition{Duration: 220 * time.Millisecond, Ease: ui.CubicBezier(0.2, 0.8, 0.2, 1), Enter: &ui.Motion{Collapse: true}, Exit: &ui.Motion{Collapse: true}}).
			Children(func() {
				n := len(row.Process)
				for i := 0; i < n; {
					item := row.Process[i]
					if item.Kind == "tool" {
						j := i + 1
						for j < n && row.Process[j].Kind == "tool" {
							j++
						}
						if j-i == 1 {
							d.stepWith(c, p, item, false)
						} else {
							d.toolGroup(c, p, model.FeedRow{ID: item.ID, Tools: row.Process[i:j]})
						}
						i = j
						continue
					}
					switch item.Kind {
					case "assistant":
						d.renderProcessTextStep(c, p, v, item, false, n > 1)
					case "reasoning":
						d.renderProcessTextStep(c, p, v, item, true, n > 1)
					case "thinking":
						ui.Row(c).Height(24).Gap(8).Children(func() {
							spark(c, 14, p.Accent, true)
							shimmer(c, p, tr(item.Text)).Grow(1).Basis(0).MinWidth(0)
						})
					case "approval":
						d.approval(c, p, item)
					}
					i++
				}
			})
	})
}

// processTextSummary reports whether an intermediate thought/commentary step spans
// multiple lines or exceeds a single compact row, plus its first-line preview and
// non-empty line count.
func processTextSummary(text string) (long bool, preview string, lines int) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return false, "", 0
	}
	width := 0
	for _, r := range trimmed {
		if r == '\n' {
			continue
		}
		if r > 0x7f {
			width += 2
		} else {
			width++
		}
	}
	for _, raw := range strings.Split(trimmed, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		lines++
		if preview == "" {
			preview = line
		}
	}
	return lines > 1 || width > 140, preview, lines
}

func (d *desktop) renderProcessTextStep(c *ui.Context, p palette, v *conversation, item *model.FeedItem, mutedProse, allowFold bool) {
	if strings.TrimSpace(item.Text) == "" {
		return
	}
	renderBody := func() {
		if mutedProse {
			ui.Text(c, item.Text).FillWidth().Selectable().FontSize(p.font(fontSmall)).LineHeight(1.65).TextColor(p.Text3)
		} else {
			d.markdown(c, p, item.Text)
		}
	}
	long, preview, lines := processTextSummary(item.Text)
	if !allowFold || !long {
		renderBody()
		return
	}
	key := "step-" + item.ID
	open, stored := v.Open[key]
	if !stored {
		open = d.preferences.ExpandTools
	}
	ui.Column(c.Key(key)).FillWidth().Gap(4).Children(func() {
		head := ui.ButtonBase(c).Label(preview).Description(tr("展开或收起思考内容")).Expanded(open).
			FillWidth().Height(26).Padding(0, 6, 0, 0).Gap(8).Radius(6).Justify(ui.Start).Transition(fastMotion)
		textColor := p.Text2
		if mutedProse {
			textColor = p.Text3
		}
		if head.Hovered() || open {
			textColor = p.Text
		}
		head.Children(func() {
			if item.Pending {
				spark(c, 13, p.Accent, true)
			}
			ui.Text(c, preview).Shrink(1).MinWidth(0).SingleLine().FontSize(p.font(fontBody)).TextColor(textColor)
			if lines > 1 {
				ui.Text(c, trf("%d 行", lines)).NoWrap().Shrink(0).FontSize(p.font(fontCaption)).TextColor(p.Text4)
			}
			disclosure(c, p, open)
		})
		if head.Clicked() {
			v.Open[key] = !open
		}
		if open {
			ui.Column(c).FillWidth().Margin(2, 0, 4, 7).Padding(2, 0, 2, 14).BorderWidth(0, 0, 0, 1).BorderColor(p.BorderSubtle).
				Transition(ui.ElementTransition{Duration: 220 * time.Millisecond, Ease: ui.CubicBezier(0.2, 0.8, 0.2, 1), Enter: &ui.Motion{Collapse: true}, Exit: &ui.Motion{Collapse: true}}).
				Children(renderBody)
		}
	})
}

// toolGroup is the activity of a turn: a quiet borderless summary header on
// the canvas that expands onto a vertical rail of individual operations.
func (d *desktop) toolGroup(c *ui.Context, p palette, row model.FeedRow) {
	v := d.current()
	running := false
	failed := 0
	for _, item := range row.Tools {
		if item.Pending {
			running = true
		}
		if !item.Success && !item.Pending && !item.Interrupted {
			failed++
		}
	}
	if len(row.Tools) == 1 {
		d.tool(c, p, row.Tools[0], false)
		return
	}
	open, stored := v.Open["group-"+row.ID]
	if !stored {
		open = d.preferences.ExpandTools
	}
	label, groupIcon := toolGroupSummary(row.Tools, running)
	ui.Column(c).FillWidth().Gap(2).Children(func() {
		head := ui.ButtonBase(c).Label(label).Expanded(open).Height(28).Gap(8).Padding(0, 6, 0, 0).Radius(6).Justify(ui.Start).Transition(fastMotion)
		headerColor := p.Text3
		if head.Hovered() || running {
			headerColor = p.Text2
		}
		head.Children(func() {
			ui.Box(c).Size(15, 15).Center().Shrink(0).Children(func() {
				if running {
					ring(c, 13, p.Text3)
				} else {
					icon(c, groupIcon, 14, headerColor)
				}
			})
			ui.Text(c, label).SingleLine().Shrink(1).MinWidth(0).FontSize(p.font(fontBody)).TextColor(headerColor)
			if failed > 0 {
				ui.Text(c, "· "+fmt.Sprintf(tr("%d 个失败"), failed)).NoWrap().Shrink(0).FontSize(p.font(fontCaption)).TextColor(p.Danger)
			}
			disclosure(c, p, open)
		})
		if head.Clicked() {
			v.Open["group-"+row.ID] = !open
		}
		if open {
			ui.Column(c).FillWidth().Margin(2, 0, 4, 7).Padding(2, 0, 2, 16).BorderWidth(0, 0, 0, 1).BorderColor(p.BorderSubtle).Gap(6).
				Transition(ui.ElementTransition{Duration: 220 * time.Millisecond, Ease: ui.CubicBezier(0.2, 0.8, 0.2, 1), Enter: &ui.Motion{Collapse: true}, Exit: &ui.Motion{Collapse: true}}).
				Children(func() {
					for _, item := range row.Tools {
						d.step(c, p, item)
					}
				})
		}
		if !open {
			d.collapsedToolImages(c, p, row.Tools)
		}
	})
}

func (d *desktop) collapsedToolImages(c *ui.Context, p palette, tools []*model.FeedItem) {
	for _, item := range tools {
		if item.Success && len(item.Attachments) > 0 {
			ui.Column(c).Margin(4, 0, 4, 23).Children(func() { d.readImages(c, p, item.Attachments) })
		}
	}
}

// tool shows one step directly on the canvas without a heavy card wrapper.
func (d *desktop) tool(c *ui.Context, p palette, item *model.FeedItem, force bool) {
	ui.Column(c).FillWidth().Margin(2, 0).Children(func() {
		d.stepWith(c, p, item, force)
	})
}

func (d *desktop) step(c *ui.Context, p palette, item *model.FeedItem) {
	d.stepWith(c, p, item, false)
}

func (d *desktop) openChildSession(v *conversation, childID string) {
	for _, session := range d.sessions {
		if session.ID == childID {
			d.openSession(session)
			return
		}
	}
	var detail model.Detail
	d.request(v, "getSession", map[string]any{"sessionId": childID}, &detail, func(err error) {
		if err != nil {
			d.error(v, err)
		} else {
			d.openSession(detail.Summary)
		}
	})
}

// stepWith renders a single operation row: muted outline icon, concise action
// line (command, search query, or edited file + diff stat), and optional
// expanded output/diff/Shell panel directly below.
func (d *desktop) stepWith(c *ui.Context, p palette, item *model.FeedItem, force bool) {
	v := d.current()
	meta := toolNames[item.Name]
	meta.Label, meta.Done = tr(meta.Label), tr(meta.Done)
	if meta.Label == "" {
		meta.Label = item.Name
		meta.Done = item.Name
		meta.Icon = "Hammer"
	}
	waiting := false
	for _, approval := range v.Items {
		if approval.ApprovalID != "" && approval.Name == item.Name && item.Pending {
			waiting = true
		}
	}
	open, stored := v.Open["tool-"+item.ID]
	if !stored {
		open = force || d.preferences.ExpandTools
	}
	isShell := item.Name == "bash" || item.Name == "powershell"
	isEdit := item.Name == "edit" || item.Name == "write"
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		head := ui.ButtonBase(c).Label(meta.Label+" "+toolTarget(item)).Expanded(open).FillWidth().Height(26).Gap(8).Padding(0, 4, 0, 0).Radius(6).Justify(ui.Start).Transition(fastMotion)
		active := open || head.Hovered() || item.Pending
		textColor := p.Text3
		if open || (isShell && active) {
			textColor = p.Text
		} else if active {
			textColor = p.Text2
		}
		iconColor := p.Text3
		switch {
		case !item.Success && !item.Pending && !item.Interrupted:
			iconColor = p.Danger
		case item.Name == "delegate":
			iconColor = p.SecondaryAccent
		case active:
			iconColor = p.Text2
		}
		head.Children(func() {
			ui.Box(c).Size(16, 16).Center().Shrink(0).Children(func() {
				if item.Pending && !waiting {
					ring(c, 13, p.Text3)
				} else {
					icon(c, meta.Icon, 14, iconColor)
				}
			})
			verb := meta.Done
			if item.Pending {
				verb = meta.Label
			}
			switch {
			case isShell:
				ui.Text(c, toolTarget(item)).Grow(1).Basis(0).MinWidth(0).SingleLine().FontSize(p.font(fontBody)).TextColor(textColor)
			case item.Name == "grep" || item.Name == "find":
				target := model.String(item.Args["pattern"])
				if target == "" {
					target = toolTarget(item)
				}
				if path := model.String(item.Args["path"]); path != "" {
					target += tr(" 于 ") + path
				}
				ui.Text(c, verb+"："+target).Grow(1).Basis(0).MinWidth(0).SingleLine().FontSize(p.font(fontBody)).TextColor(textColor)
			case isEdit:
				ui.Text(c, verb+" "+toolTarget(item)).Shrink(1).MinWidth(0).SingleLine().FontSize(p.font(fontBody)).TextColor(textColor)
				if !item.Pending && item.Success {
					add, del := content.DiffStats(d.itemDiff(item))
					if add+del > 0 {
						ui.Row(c).Gap(5).Shrink(0).Children(func() {
							ui.Text(c, fmt.Sprintf("+%d", add)).NoWrap().FontSize(p.font(fontSmall)).FontWeight(500).TextColor(p.Success)
							ui.Text(c, fmt.Sprintf("-%d", del)).NoWrap().FontSize(p.font(fontSmall)).FontWeight(500).TextColor(p.Danger)
						})
					}
				}
			default:
				ui.Text(c, verb+" "+toolTarget(item)).Shrink(1).MinWidth(0).SingleLine().FontSize(p.font(fontBody)).TextColor(textColor)
				if item.Name == "read" && !item.Pending && item.Success {
					if n := countOutputLines(item.Output); n > 0 {
						ui.Text(c, trf("%d 行", n)).NoWrap().Shrink(0).FontSize(p.font(fontCaption)).TextColor(p.Text4)
					}
				}
			}
			switch {
			case waiting:
				badge(c, p, tr("等待批准"), p.Warning, p.WarningSoft)
			case item.Interrupted:
				badge(c, p, tr("已中断"), p.Warning, p.WarningSoft)
			case !item.Success && !item.Pending:
				ui.Text(c, tr("失败")).NoWrap().Shrink(0).FontSize(p.font(fontCaption)).TextColor(p.Danger)
			}
			if open || head.Hovered() {
				disclosure(c, p, open)
			}
		})
		if head.Clicked() {
			v.Open["tool-"+item.ID] = !open
		}
		if item.Name == "delegate" && (item.ChildSessionID != "" || model.String(item.Args["kind"]) != "") {
			handoff := ui.Row(c).Margin(2, 0, 4, 0).Padding(9, 12, 9, 14).Gap(10).Radius(10).Background(p.Subtle).Border(1, p.Border)
			handoff.Children(func() {
				ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(3).Children(func() {
					ui.Row(c).Gap(6).Children(func() {
						title := "Pi Subagent"
						if kind := model.String(item.Args["kind"]); kind != "" {
							title += " · " + kind
						}
						ui.Text(c, title).FontSize(p.font(fontSmall)).FontWeight(600).TextColor(p.Text).SingleLine().Shrink(1)
						tagText := "DONE"
						if item.Pending {
							tagText = "RUNNING"
						}
						ui.Text(c, tagText).Font(monoFont).FontSize(p.font(fontMicro)).FontWeight(600).Padding(1, 5).Radius(4).
							Background(p.SecondarySoft).TextColor(p.SecondaryAccent).NoWrap().Shrink(0)
					})
					sub := toolTarget(item)
					if item.ChildSessionID != "" {
						sub = model.ChildSummary(item)
					}
					ui.Text(c, sub).SingleLine().Font(monoFont).FontSize(p.font(fontCaption)).TextColor(p.Text3)
				})
				if item.ChildSessionID != "" {
					if button(c, p, tr("查看子会话"), "ArrowUpRight", false).Height(26).Radius(6).Padding(0, 9).FontSize(p.font(fontCaption)).Clicked() {
						d.openChildSession(v, item.ChildSessionID)
					}
				}
			})
		} else if item.ChildSessionID != "" {
			ui.Text(c, model.ChildSummary(item)).SingleLine().Margin(0, 0, 2, 24).FontSize(p.font(fontSmall)).TextColor(p.Text3)
		}
		if item.Success && len(item.Attachments) > 0 {
			ui.Column(c).Margin(2, 0, 4, 0).Children(func() { d.readImages(c, p, item.Attachments) })
		}
		if open {
			ui.Column(c).FillWidth().Margin(0, 0, 4, 0).Gap(8).Transition(ui.ElementTransition{Duration: 220 * time.Millisecond, Ease: ui.CubicBezier(0.2, 0.8, 0.2, 1), Enter: &ui.Motion{Collapse: true}, Exit: &ui.Motion{Collapse: true}}).Children(func() {
				d.toolDetail(c, p, v, item)
			})
		}
	})
}

func (d *desktop) toolDetail(c *ui.Context, p palette, v *conversation, item *model.FeedItem) {
	if len(item.ChildProgress) > 0 {
		ui.Column(c).Gap(4).Children(func() {
			for _, step := range item.ChildProgress {
				ui.Text(c, step.Name+" · "+model.ChildStatusLabel(step.Status)).SingleLine().FontSize(p.font(fontSmall)).TextColor(p.Text2)
			}
		})
	}
	switch item.Name {
	case "bash", "powershell":
		d.terminal(c, p, model.String(item.Args["command"]), item.Output, terminalStatus(item))
	case "edit", "write":
		if item.Success || item.Pending {
			d.diffViewWithHeader(c, p, d.itemDiff(item), model.String(item.Args["path"]), item.ID, 40)
		} else if item.Output != "" {
			logText(c, p, item.Output, 180)
		}
	default:
		if item.Output != "" {
			logText(c, p, item.Output, 280)
		} else {
			data, _ := json.MarshalIndent(item.Args, "", "  ")
			logText(c, p, string(data), 220)
		}
	}
	if item.ChildSessionID != "" && item.Name != "delegate" && button(c, p, tr("查看子会话"), "ArrowUpRight", false).Clicked() {
		d.openChildSession(v, item.ChildSessionID)
	}
	if item.ArtifactID != "" {
		a := v.Artifacts[item.ID]
		if a == nil && button(c, p, tr("查看完整归档输出"), "Archive", false).Clicked() {
			d.loadArtifact(item)
		}
		if a != nil {
			if a.Text != "" {
				logText(c, p, a.Text, 320)
			}
			if a.Error != "" {
				ui.Text(c, a.Error).TextColor(p.Danger)
			}
			if a.HasMore && button(c, p, tr("加载更多"), "ChevronDown", false).Disabled(a.Loading).Clicked() {
				d.loadArtifact(item)
			}
			if a.Loading {
				spinner(c, p)
			}
		}
	}
}

func terminalStatus(item *model.FeedItem) string {
	switch {
	case item.Pending:
		return "running"
	case item.Interrupted:
		return "interrupted"
	case !item.Success:
		return "failed"
	default:
		return "success"
	}
}

func (d *desktop) terminal(c *ui.Context, p palette, command, output, status string) {
	box := ui.Column(c).FillWidth().Radius(12).Background(p.Terminal).Border(1, p.CodeBorder).Padding(10, 14, 10, 14).Gap(8)
	box.Children(func() {
		ui.Text(c, "Shell").FontSize(p.font(fontSmall)).TextColor(p.Text3)
		if command != "" {
			ui.RichText(c, ui.Span{Text: "$ ", Color: p.Text3}, ui.Span{Text: command, Color: p.TerminalText}).
				Font(monoFont).FontSize(p.font(fontSmall)).LineHeight(1.55).Selectable()
		}
		if output != "" {
			text := strings.TrimRight(output, "\n")
			lines := strings.Count(text, "\n") + 1
			ui.TextAreaBase(c, &text).ReadOnly(true).Label(tr("命令输出")).
				Height(min(220, float32(lines)*19+4)).
				Font(monoFont).FontSize(p.font(fontSmall)).TextColor(p.TerminalDim).LineHeight(1.55)
		}
		if status != "" && status != "preview" {
			ui.Row(c).FillWidth().Justify(ui.End).Gap(4).Margin(2, 0, 0, 0).Children(func() {
				switch status {
				case "running":
					ring(c, 11, p.Text3)
					ui.Text(c, tr("运行中")).NoWrap().FontSize(p.font(fontSmall)).TextColor(p.Text3)
				case "interrupted":
					icon(c, "CircleSlash", 12, p.Warning)
					ui.Text(c, tr("已中断")).NoWrap().FontSize(p.font(fontSmall)).TextColor(p.Warning)
				case "failed":
					icon(c, "X", 12, p.Danger)
					ui.Text(c, tr("失败")).NoWrap().FontSize(p.font(fontSmall)).TextColor(p.Danger)
				default:
					icon(c, "Check", 12, p.Text3)
					ui.Text(c, tr("成功")).NoWrap().FontSize(p.font(fontSmall)).TextColor(p.Text3)
				}
			})
		}
	})
}
func logText(c *ui.Context, p palette, source string, maxHeight float32) {
	text := source
	ui.Column(c).FillWidth().Radius(12).Background(p.Code).Border(1, p.CodeBorder).Padding(10, 14).Children(func() {
		ui.TextAreaBase(c, &text).ReadOnly(true).Label(tr("工具输出")).Height(min(maxHeight, float32(strings.Count(source, "\n")+1)*18+8)).Font(monoFont).FontSize(p.font(fontSmall)).TextColor(p.Text2).LineHeight(1.6)
	})
}

func approvalShortcutTarget(items []*model.FeedItem) *model.FeedItem {
	for _, item := range items {
		if item.Kind == "approval" && item.ApprovalID != "" {
			if item.Deciding {
				return nil
			}
			return item
		}
	}
	return nil
}

func (d *desktop) approval(c *ui.Context, p palette, item *model.FeedItem) {
	if item.ApprovalID == "" {
		label := tr("已拒绝")
		name, color := "ShieldX", p.Text4
		if item.Granted {
			label = tr("已批准")
			name, color = "ShieldCheck", p.Text3
		}
		ui.Row(c).Gap(8).Height(26).Children(func() {
			icon(c, name, 14, color)
			ui.Text(c, label+" · "+toolTarget(item)).SingleLine().Font(monoFont).FontSize(p.font(fontSmall)).TextColor(p.Text3)
		})
		return
	}
	border := p.Warning.Alpha(0.38)
	card := ui.Column(c).Radius(10).Clip().Border(1, border).Background(p.Elevated).Transition(ui.ElementTransition{Duration: 260 * time.Millisecond, Ease: ui.CubicBezier(0.2, 0.8, 0.2, 1), Enter: &ui.Motion{Y: 10, Scale: 0.98}}).Role(ui.RoleGroup).Label(tr("需要你的批准"))
	if p.Dark {
		card.Shadow(0, 14, 36, -8, ui.RGBA(0, 0, 0, 0.55))
	} else {
		card.Shadow(0, 10, 28, -8, ui.RGBA(20, 20, 19, 0.14))
	}
	question, iconName := tr("允许 Pi 编辑这个文件吗？"), "Pencil"
	switch item.Name {
	case "bash", "powershell":
		question, iconName = tr("允许 Pi 运行这条命令吗？"), "SquareTerminal"
	case "write":
		question, iconName = tr("允许 Pi 写入这个文件吗？"), "Pencil"
	case "workspace_trust":
		question, iconName = tr("信任此工作区的插件并启动其 MCP 服务吗？"), "ShieldCheck"
	case "edit":
	default:
		question, iconName = trf("允许 Pi 使用 %s 吗？", item.Name), "Hammer"
	}
	card.Children(func() {
		ui.Row(c).Padding(12, 16).Gap(12).Gradient(p.WarningSoft, ui.Transparent, 90).BorderWidth(0, 0, 1, 0).BorderColor(p.BorderSubtle).Children(func() {
			ui.Box(c).Size(32, 32).Radius(7).Background(p.WarningSoft).Border(1, p.Warning.Alpha(0.35)).Center().Shrink(0).Children(func() { icon(c, iconName, 16, p.Warning) })
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(3).Children(func() {
				ui.Text(c, question).FontSize(p.font(fontProse)).FontWeight(600).TextColor(p.Text)
				ui.Row(c).Gap(6).Children(func() {
					ui.Text(c, "PERMISSION HARNESS").Font(monoFont).FontSize(p.font(fontMicro)).FontWeight(600).TextColor(p.Text3)
					ui.Text(c, "· "+toolTarget(item)).Font(monoFont).FontSize(p.font(fontMicro)).TextColor(p.Text3).SingleLine().Shrink(1).MinWidth(0)
					if item.GrantRule != "" {
						ui.Text(c, "· Rule: "+item.GrantRule).Font(monoFont).FontSize(p.font(fontMicro)).TextColor(p.Text3).SingleLine().Shrink(1).MinWidth(0)
					}
					if item.Name == "edit" {
						add, del := content.DiffStats(d.itemDiff(item))
						d.diffStat(c, p, add, del)
					}
				})
			})
		})
		ui.Column(c).Padding(12, 16, 0, 16).Children(func() {
			if item.Name == "bash" || item.Name == "powershell" {
				d.terminal(c, p, model.String(item.Args["command"]), "", "preview")
			} else if item.Name == "edit" {
				d.diffViewWithHeader(c, p, d.itemDiff(item), model.String(item.Args["path"]), item.ID, 40)
			} else {
				if path := model.String(item.Args["path"]); path != "" {
					ui.Text(c, path).Font(monoFont).FontSize(p.font(fontSmall)).TextColor(p.Text2).Margin(0, 0, 8, 0)
				}
				text := model.String(item.Args["content"])
				if text == "" {
					data, _ := json.MarshalIndent(item.Args, "", "  ")
					text = string(data)
				}
				logText(c, p, text, 240)
			}
		})
		ui.Column(c).Margin(12, 0, 0, 0).Padding(10, 16, 12, 16).Gap(8).BorderWidth(1, 0, 0, 0).BorderColor(p.BorderSubtle).Background(p.Subtle.Alpha(0.65)).Children(func() {
			ui.Row(c).Gap(6).Children(func() {
				icon(c, "Keyboard", 12, p.Text3)
				ui.Text(c, tr("按键盘快捷键可直接响应审批")).Font(monoFont).FontSize(p.font(fontMicro)).TextColor(p.Text3)
			})
			ui.Row(c).FillWidth().Wrap().Justify(ui.End).Gap(7).Children(func() {
				key := func(label, k string, primary, danger bool) ui.Element {
					b := styleButton(ui.ButtonBase(c).Label(label), p, primary).Height(31).Radius(7).Padding(0, 10, 0, 11)
					if danger && b.Hovered() {
						b.Background(p.DangerSoft).BorderColor(p.Danger).TextColor(p.Danger)
					}
					b.Children(func() {
						ui.Text(c, label).NoWrap()
						color, bg, keyBorder := p.Text3, p.Elevated, p.Border
						if primary {
							color, bg, keyBorder = p.InkText.Alpha(0.85), p.InkText.Alpha(0.14), p.InkText.Alpha(0.18)
						} else if danger && b.Hovered() {
							color, bg, keyBorder = p.Danger, p.DangerSoft, p.Danger.Alpha(0.4)
						}
						ui.Text(c, k).Font(monoFont).FontSize(p.font(fontMicro)).FontWeight(600).Padding(1, 5).Radius(4).
							TextColor(color).Background(bg).Border(1, keyBorder)
					})
					return b
				}
				if key(tr("拒绝"), "N", false, true).Disabled(item.Deciding).Clicked() {
					d.decide(item, false, false)
				}
				// Trust is kept per plugin fingerprint; "always allow" has no meaning there.
				trust := item.Name == "workspace_trust"
				if item.GrantRule != "" && key(tr("本会话允许：")+item.GrantRule, "A", false, false).Disabled(item.Deciding).Clicked() {
					d.decide(item, true, true)
				}
				if item.GrantRule != "" && key(tr("写入项目规则"), "P", false, false).Disabled(item.Deciding).Clicked() {
					d.decideScope(item, true, "project")
				}
				approve := tr("批准执行")
				if trust {
					approve = tr("信任并启动")
				}
				if key(approve, "Y", true, false).Disabled(item.Deciding).Clicked() {
					d.decide(item, true, false)
				}
			})
		})
	})
	if approvalShortcutTarget(d.current().Items) != item {
		return
	}
	if card.Shortcut(0, ui.KeyY) {
		d.decide(item, true, false)
	}
	if item.GrantRule != "" && card.Shortcut(0, ui.KeyA) {
		d.decide(item, true, true)
	}
	if item.GrantRule != "" && card.Shortcut(0, ui.KeyP) {
		d.decideScope(item, true, "project")
	}
	if card.Shortcut(0, ui.KeyN) || card.Shortcut(0, ui.KeyEscape) {
		d.decide(item, false, false)
	}
}

func (d *desktop) diffView(c *ui.Context, p palette, lines []content.DiffLine, id string, limit int) {
	d.diffViewWithHeader(c, p, lines, "", id, limit)
}

func (d *desktop) diffViewWithHeader(c *ui.Context, p palette, lines []content.DiffLine, filePath, id string, limit int) {
	v := d.current()
	expanded := v.Open["diff-all-"+id]
	if len(lines) == 0 {
		muted(c, p, tr("没有可显示的差异"))
		return
	}
	count := len(lines)
	if limit > 0 && !expanded {
		count = min(limit, count)
	}
	previewRow := id == "preview-row"
	frame := ui.Column(c).FillWidth().Clip().Radius(12).Border(1, p.CodeBorder).Background(p.Code).Font(monoFont).FontSize(p.font(fontSmall))
	if previewRow {
		// The preview lists the lines one by one; each is a bare row.
		frame.Radius(0).Border(0, ui.Transparent).Padding(0).Background(ui.Transparent)
	}
	frame.Children(func() {
		if !previewRow {
			hunkLabel := ""
			for _, line := range lines {
				if line.Type == "hunk" {
					hunkLabel = line.Text
					break
				}
			}
			if filePath != "" || hunkLabel != "" {
				add, del := content.DiffStats(lines)
				ui.Row(c).Height(28).Padding(0, 12).Gap(8).Background(p.Elevated.Alpha(0.65)).BorderWidth(0, 0, 1, 0).BorderColor(p.BorderSubtle).Children(func() {
					if filePath != "" {
						ui.Text(c, filePath).Font(monoFont).FontSize(p.font(fontCaption)).TextColor(p.Text2).SingleLine().Shrink(1).MinWidth(0)
					}
					ui.Spacer(c)
					d.diffStat(c, p, add, del)
					if hunkLabel != "" {
						ui.Text(c, hunkLabel).Font(monoFont).FontSize(p.font(fontMicro)).TextColor(p.Text4).SingleLine().Shrink(1).MinWidth(0)
					}
				})
			}
		}
		for _, line := range lines[:count] {
			bg, gutterBG, color, numColor, sign := ui.Transparent, ui.Transparent, p.Text2, p.Text4, " "
			switch line.Type {
			case "add":
				bg, gutterBG, color, numColor, sign = p.AddBG, p.AddGutter, p.AddText, p.AddText, "+"
			case "remove":
				bg, gutterBG, color, numColor, sign = p.RemoveBG, p.RemoveGutter, p.RemoveText, p.RemoveText, "−"
			case "hunk":
				bg, color = p.Subtle.Alpha(0.5), p.Text3
			case "meta":
				bg, color = p.Subtle.Alpha(0.5), p.Text3
			}
			ui.Row(c).Background(bg).AlignItems(ui.Stretch).Children(func() {
				if line.Type != "meta" && line.Type != "hunk" {
					oldLabel, newLabel := "", ""
					if line.OldLine > 0 {
						oldLabel = fmtInt(line.OldLine)
					}
					if line.NewLine > 0 {
						newLabel = fmtInt(line.NewLine)
					}
					ui.Text(c, oldLabel).Width(36).TextAlign(ui.End).Padding(2, 6, 2, 4).Background(gutterBG).TextColor(numColor).FontSize(p.font(fontMicro)).Shrink(0)
					ui.Text(c, newLabel).Width(36).TextAlign(ui.End).Padding(2, 6, 2, 4).Background(gutterBG).BorderWidth(0, 1, 0, 0).BorderColor(p.BorderSubtle).TextColor(numColor).FontSize(p.font(fontMicro)).Shrink(0)
					ui.Text(c, sign).Width(18).TextAlign(ui.Center).TextColor(color).Padding(2, 0).Shrink(0)
				}
				text := line.Text
				if text == "" {
					text = " "
				}
				row := ui.Text(c, text).Grow(1).Padding(2, 10, 2, 0).TextColor(color).NoWrap().Selectable().LineHeight(1.6)
				if line.Type == "hunk" || line.Type == "meta" {
					row.Padding(2, 12).FontSize(p.font(fontCaption))
				}
			})
		}
		if count < len(lines) && button(c, p, fmt.Sprintf(tr("显示全部 %d 行"), len(lines)), "ChevronDown", false).FillWidth().Border(0, ui.Transparent).Radius(0).Clicked() {
			v.Open["diff-all-"+id] = true
		}
	})
}

func filepathExt(path string) string {
	index := strings.LastIndex(path, ".")
	if index < 0 {
		return ""
	}
	return path[index:]
}
