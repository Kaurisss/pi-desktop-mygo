package main

import (
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"pi.desktop/internal/model"
)

type workTab struct {
	ID             string
	Kind           string // "newtab", "chat", "changes", "terminal", "files", "tasks", "browser"
	Title          string
	Query          string
	ChatKey        string
	URL            string
	URLDraft       string
	Browser        *mygo.WebView
	BrowserLoading bool
	BrowserError   string
	CanBack        bool
	CanFwd         bool
}

func legacyTabKind(index int) string {
	switch index {
	case 1:
		return "files"
	case 2:
		return "terminal"
	case 3:
		return "tasks"
	default:
		return "changes"
	}
}

func kindToLegacyTab(kind string) int {
	switch kind {
	case "files":
		return 1
	case "terminal":
		return 2
	case "tasks":
		return 3
	default:
		return 0
	}
}

func (d *desktop) ensureWorkTabs() *workTab {
	conv := d.mainConversation()
	if conv == nil {
		return &workTab{ID: "wtab-empty", Kind: "newtab"}
	}
	if len(conv.WorkTabs) == 0 {
		tab := &workTab{ID: fmt.Sprintf("wtab-%d", d.next.Add(1)), Kind: "newtab"}
		conv.WorkTabs = []*workTab{tab}
		conv.ActiveWorkTab = tab.ID
	}
	if d.tab != d.lastLegacyTab {
		target := legacyTabKind(d.tab)
		conv.WorkTabIndex = d.tab
		d.lastLegacyTab = d.tab
		return d.openWorkKind(target)
	}
	for _, tab := range conv.WorkTabs {
		if tab.ID == conv.ActiveWorkTab {
			return tab
		}
	}
	conv.ActiveWorkTab = conv.WorkTabs[0].ID
	return conv.WorkTabs[0]
}

func (d *desktop) addNewWorkTab() *workTab {
	conv := d.mainConversation()
	if conv == nil {
		return nil
	}
	d.preview = nil
	tab := &workTab{ID: fmt.Sprintf("wtab-%d", d.next.Add(1)), Kind: "newtab"}
	conv.WorkTabs = append(conv.WorkTabs, tab)
	conv.ActiveWorkTab = tab.ID
	return tab
}

func (d *desktop) openWorkKind(kind string) *workTab {
	conv := d.mainConversation()
	if conv == nil {
		return nil
	}
	d.preview = nil
	if len(conv.WorkTabs) == 0 {
		d.addNewWorkTab()
	}
	// Reuse existing tab for singleton workspace tools (changes/files/terminal/tasks).
	if kind != "chat" && kind != "browser" && kind != "newtab" {
		for _, tab := range conv.WorkTabs {
			if tab.Kind == kind {
				conv.ActiveWorkTab = tab.ID
				conv.WorkTabIndex = kindToLegacyTab(kind)
				d.tab = conv.WorkTabIndex
				d.lastLegacyTab = d.tab
				return tab
			}
		}
	}
	// If the active tab is an empty "newtab", transform it in place.
	active := d.activeWorkTabPtr()
	if active != nil && active.Kind == "newtab" && kind != "newtab" {
		d.configureWorkTab(active, kind)
		return active
	}
	tab := &workTab{ID: fmt.Sprintf("wtab-%d", d.next.Add(1))}
	d.configureWorkTab(tab, kind)
	conv.WorkTabs = append(conv.WorkTabs, tab)
	conv.ActiveWorkTab = tab.ID
	return tab
}

func (d *desktop) activeWorkTabPtr() *workTab {
	conv := d.mainConversation()
	if conv == nil {
		return nil
	}
	for _, tab := range conv.WorkTabs {
		if tab.ID == conv.ActiveWorkTab {
			return tab
		}
	}
	return nil
}

func (d *desktop) configureWorkTab(tab *workTab, kind string) {
	conv := d.mainConversation()
	tab.Kind = kind
	tab.Query = ""
	switch kind {
	case "chat":
		tab.Title = ""
		d.ensureSideChat(tab)
	case "changes", "files", "terminal", "tasks":
		idx := kindToLegacyTab(kind)
		if conv != nil {
			conv.WorkTabIndex = idx
		}
		d.tab = idx
		d.lastLegacyTab = idx
	}
}

func (d *desktop) closeWorkTab(id string) {
	conv := d.mainConversation()
	if conv == nil {
		return
	}
	idx := -1
	for i, tab := range conv.WorkTabs {
		if tab.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	tab := conv.WorkTabs[idx]
	d.disposeWorkTabResources(tab)
	conv.WorkTabs = append(conv.WorkTabs[:idx], conv.WorkTabs[idx+1:]...)
	if len(conv.WorkTabs) == 0 {
		d.addNewWorkTab()
		return
	}
	if conv.ActiveWorkTab == id {
		next := min(idx, len(conv.WorkTabs)-1)
		conv.ActiveWorkTab = conv.WorkTabs[next].ID
		conv.WorkTabIndex = kindToLegacyTab(conv.WorkTabs[next].Kind)
		d.tab = conv.WorkTabIndex
		d.lastLegacyTab = d.tab
	}
}

func (d *desktop) disposeConversationWorkTabs(conv *conversation) {
	if conv == nil {
		return
	}
	for _, tab := range conv.WorkTabs {
		d.disposeWorkTabResources(tab)
	}
	conv.WorkTabs = nil
	conv.ActiveWorkTab = ""
}

func (d *desktop) setSideChatTabTitle(chatKey, text string) {
	firstLine := strings.TrimSpace(strings.SplitN(text, "\n", 2)[0])
	if firstLine == "" {
		return
	}
	r := []rune(firstLine)
	if len(r) > 12 {
		firstLine = string(r[:12]) + "…"
	}
	for _, conv := range d.views {
		for _, tab := range conv.WorkTabs {
			if tab.ChatKey == chatKey && tab.Title == "" {
				tab.Title = firstLine
				return
			}
		}
	}
}

func (d *desktop) disposeWorkTabResources(tab *workTab) {
	if tab == nil {
		return
	}
	if tab.Browser != nil {
		tab.Browser.Destroy()
		tab.Browser = nil
	}
	if tab.ChatKey != "" {
		if chat, ok := d.sideChats[tab.ChatKey]; ok {
			if d.client != nil {
				if chat.Busy {
					d.request(chat, "cancelTurn", nil, nil, func(error) {})
				}
				d.request(chat, "closeSlot", nil, nil, func(error) {})
			}
			delete(d.sideChats, tab.ChatKey)
		}
		tab.ChatKey = ""
	}
}

func (d *desktop) workTabMeta(tab *workTab) (label, iconName string) {
	switch tab.Kind {
	case "chat":
		title := tab.Title
		if title == "" {
			title = tr("侧边聊天")
		}
		return title, "MessageSquare"
	case "changes":
		return tr("变更"), "FileDiff"
	case "terminal":
		return tr("终端"), "SquareTerminal"
	case "files":
		return tr("文件"), "FolderOpen"
	case "tasks":
		return tr("任务"), "ListTodo"
	case "browser":
		title := tab.Title
		if title == "" {
			title = shortHost(tab.URL)
		}
		if title == "" {
			title = tr("浏览器")
		}
		return title, "Monitor"
	default:
		return tr("新标签页"), "Plus"
	}
}

func shortHost(raw string) string {
	u, err := url.Parse(raw)
	if err == nil && u.Host != "" {
		return u.Host
	}
	return strings.TrimPrefix(strings.TrimPrefix(raw, "https://"), "http://")
}

func looksLikeURL(input string) bool {
	s := strings.TrimSpace(input)
	if s == "" || strings.ContainsAny(s, " \t\r\n") {
		return false
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(lower, "localhost") || strings.HasPrefix(lower, "127.0.0.1") ||
		strings.HasPrefix(lower, "[::1]") {
		return true
	}
	// Plain domain with TLD (e.g. github.com or docs.python.org/3) without local code file extension.
	if strings.Contains(s, ".") && !strings.HasPrefix(s, ".") && !strings.Contains(s, `\`) {
		hostPart := strings.SplitN(s, "/", 2)[0]
		if strings.Contains(hostPart, ":") {
			return true
		}
		ext := strings.ToLower(filepathExt(hostPart))
		codeExts := map[string]bool{
			".go": true, ".ts": true, ".tsx": true, ".js": true, ".jsx": true, ".json": true,
			".md": true, ".css": true, ".html": true, ".yml": true, ".yaml": true, ".toml": true,
			".ps1": true, ".sh": true, ".py": true, ".rs": true, ".c": true, ".h": true, ".cpp": true,
			".cs": true, ".xaml": true, ".txt": true, ".png": true, ".jpg": true, ".svg": true,
		}
		if ext != "" && !codeExts[ext] {
			return true
		}
	}
	return false
}

func normalizeBrowserURL(input string) string {
	s := strings.TrimSpace(input)
	if s == "" {
		return "http://localhost:3000"
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return s
	}
	if strings.HasPrefix(lower, "localhost") || strings.HasPrefix(lower, "127.0.0.1") || strings.HasPrefix(lower, "[::1]") {
		return "http://" + s
	}
	return "https://" + s
}

func (d *desktop) activateWorkTab(conv *conversation, tab *workTab) {
	if conv == nil || tab == nil {
		return
	}
	conv.ActiveWorkTab = tab.ID
	d.preview = nil
	if tab.Kind == "changes" || tab.Kind == "files" || tab.Kind == "terminal" || tab.Kind == "tasks" {
		conv.WorkTabIndex = kindToLegacyTab(tab.Kind)
		d.tab = conv.WorkTabIndex
		d.lastLegacyTab = d.tab
	}
}

func (d *desktop) workTabBar(c *ui.Context, p palette) {
	conv := d.mainConversation()
	if conv == nil {
		return
	}
	ui.Row(c).Height(46).Padding(0, 10, 0, 10).Gap(6).Shrink(0).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(p.BorderSubtle).Children(func() {
		// Horizontally scrollable tab strip (scoped strictly to the active conversation)
		strip := ui.ScrollHorizontal(c.Key("wt-strip-"+conv.Key)).Label(tr("工作区")).Role(ui.RoleTabList).
			Grow(1).Basis(0).MinWidth(0).FillHeight().Gap(4).AlignItems(ui.Center).ScrollbarAxes(false, false)
		strip.Children(func() {
			for _, tab := range conv.WorkTabs {
				tab := tab
				active := tab.ID == conv.ActiveWorkTab
				label, iconName := d.workTabMeta(tab)
				busyChat := false
				if tab.Kind == "chat" {
					if chat := d.sideChats[tab.ChatKey]; chat != nil && chat.Busy {
						busyChat = true
					}
				}
				minW := float32(74)
				if len(conv.WorkTabs) == 1 {
					minW = 164
				}
				pill := ui.Row(c.Key("wt-"+tab.ID)).Height(32).Padding(0, 6, 0, 10).Gap(6).Radius(9).
					MaxWidth(196).MinWidth(minW).Shrink(1).AlignItems(ui.Center).Transition(fastMotion)
				if active {
					pill.Background(p.Subtle)
				} else if pill.Hovered() {
					pill.Background(p.Hover)
				}
				if active && conv.LastRevealedWorkTab != tab.ID {
					pill.ScrollIntoView()
					conv.LastRevealedWorkTab = tab.ID
				}
				pill.Children(func() {
					sel := ui.ButtonBase(c).Label(label).Selected(active).Role(ui.RoleTab).
						Grow(1).Basis(0).MinWidth(0).FillHeight().Gap(7).Justify(ui.Start).
						Background(ui.Transparent).Cursor(ui.CursorDefault)
					textColor, iconColor := p.Text3, p.Text3
					if active {
						textColor, iconColor = p.Text, p.Text2
					} else if pill.Hovered() {
						textColor, iconColor = p.Text2, p.Text2
					}
					sel.Children(func() {
						if busyChat || tab.BrowserLoading {
							ring(c, 12, p.Text3)
						} else {
							icon(c, iconName, 13, iconColor)
						}
						t := ui.Text(c, label).SingleLine().Grow(1).Basis(0).MinWidth(0).FontSize(p.font(fontSmall)).TextColor(textColor)
						if active {
							t.FontWeight(500)
						}
					})
					if sel.Clicked() {
						d.activateWorkTab(conv, tab)
					}
					closeBtn := ui.ButtonBase(c).Label(tr("关闭标签页")+" "+label).Size(20, 20).Shrink(0).Radius(6).Center().Transition(fastMotion)
					closeColor := p.Text4
					if closeBtn.Hovered() {
						closeBtn.Background(p.Hover)
						closeColor = p.Text
					} else if active {
						closeColor = p.Text3
					}
					closeBtn.Children(func() { icon(c, "X", 11, closeColor) })
					if closeBtn.Clicked() {
						d.closeWorkTab(tab.ID)
					}
				})
			}
		})

		// Overflow tab-switcher button when narrow panels cannot show all tabs at once.
		stripW := strip.Bounds().W
		if stripW <= 0 {
			stripW = max(120, float32(d.preferences.WorkWidth)-130)
		}
		neededW := float32(len(conv.WorkTabs))*74 + float32(max(0, len(conv.WorkTabs)-1))*4
		if len(conv.WorkTabs) > 1 && neededW > stripW {
			allBtn := iconButton(c, p, "ChevronDown", tr("全部标签页")).Size(26, 26).Shrink(0)
			if allBtn.Clicked() {
				items := make([]contextMenuItem, 0, len(conv.WorkTabs))
				for _, tab := range conv.WorkTabs {
					tab := tab
					label, iconName := d.workTabMeta(tab)
					mark := ""
					if tab.ID == conv.ActiveWorkTab {
						mark = "✓"
					}
					items = append(items, contextMenuItem{
						Icon:     iconName,
						Label:    label,
						Shortcut: mark,
						Run: func() {
							d.activateWorkTab(conv, tab)
						},
					})
				}
				d.openDropdownBelow(allBtn, items)
			}
		}

		// Show "+" new tab button outside the scroll strip so it stays reachable even when tabs overflow.
		hasNonNew := false
		for _, tab := range conv.WorkTabs {
			if tab.Kind != "newtab" {
				hasNonNew = true
				break
			}
		}
		if hasNonNew && len(conv.WorkTabs) < 8 {
			if iconButton(c, p, "Plus", tr("新建标签页")).Size(28, 28).Shrink(0).Clicked() {
				d.addNewWorkTab()
			}
		}

		// Right action cluster: expand-width toggle + circular collapse button (matching ChatGPT).
		expandLabel := tr("加宽右侧面板")
		if d.workMaximized {
			expandLabel = tr("恢复面板宽度")
		}
		expandBtn := ui.ButtonBase(c).Label(expandLabel).Size(28, 28).Shrink(0).Radius(7).Center().Transition(fastMotion)
		expColor := p.Text3
		if expandBtn.Hovered() {
			expandBtn.Background(p.Hover)
			expColor = p.Text
		}
		expandBtn.Tooltip(expandLabel)
		expandBtn.Children(func() {
			ui.Box(c).Size(13, 13).Draw(func(painter *ui.Painter, r ui.Rect) {
				s := float32(1.4)
				arm := float32(4.5)
				// Top-right bracket
				painter.Fill(ui.Rect{X: r.X + r.W - arm, Y: r.Y, W: arm, H: s}, expColor, 0.5)
				painter.Fill(ui.Rect{X: r.X + r.W - s, Y: r.Y, W: s, H: arm}, expColor, 0.5)
				// Bottom-left bracket
				painter.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - s, W: arm, H: s}, expColor, 0.5)
				painter.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - arm, W: s, H: arm}, expColor, 0.5)
			})
		})
		if expandBtn.Clicked() {
			d.workMaximized = !d.workMaximized
		}

		if iconButton(c, p, "PanelRightClose", tr("收拢右侧面板")).Size(30, 30).Shrink(0).Clicked() {
			d.preferences.RightCollapsed = true
			d.persist()
		}
	})
}

func (d *desktop) workNewTabView(c *ui.Context, p palette, tab *workTab) {
	v := d.current()
	ui.Scroll(c.Key("nt-scroll-"+tab.ID)).Grow(1).Basis(0).MinHeight(0).FillWidth().Padding(56, 20, 24, 20).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(480).Margin(0, ui.Auto).Children(func() {
			// Pill Omnibox: "搜索文件或输入 URL"
			omnibox := ui.Row(c).FillWidth().Height(44).Padding(0, 14, 0, 16).Gap(10).Radius(99).
				Background(p.Elevated).Border(1, p.Border).AlignItems(ui.Center)
			if !p.Dark {
				omnibox.Shadow(0, 2, 10, -2, ui.RGBA(0, 0, 0, 0.06))
			}
			var submitQuery bool
			omnibox.Children(func() {
				icon(c, "Search", 15, p.Text3)
				inp := ui.TextInputBase(c, &tab.Query).Label(tr("搜索文件或输入 URL")).Placeholder(tr("搜索文件或输入 URL")).
					Grow(1).Basis(0).MinWidth(0).FontSize(p.font(fontBody))
				if inp.Submitted() {
					submitQuery = true
				}
				if tab.Query != "" {
					if iconButton(c, p, "X", tr("清除")).Size(22, 22).Clicked() {
						tab.Query = ""
					}
				}
			})

			q := strings.TrimSpace(tab.Query)
			var matchedFiles []string
			if q != "" {
				lower := strings.ToLower(q)
				for _, f := range v.Files {
					if strings.Contains(strings.ToLower(f), lower) {
						matchedFiles = append(matchedFiles, f)
						if len(matchedFiles) >= 6 {
							break
						}
					}
				}
			}
			if submitQuery && q != "" {
				if looksLikeURL(q) {
					d.openTabBrowser(tab, normalizeBrowserURL(q))
					return
				}
				if len(matchedFiles) > 0 {
					d.openWorkKind("files")
					d.openPreview("file", matchedFiles[0], "")
					return
				}
				// Fallback: treat as URL if user explicitly hit Enter and no files matched.
				d.openTabBrowser(tab, normalizeBrowserURL(q))
				return
			}

			if q != "" {
				ui.Column(c).FillWidth().Margin(8, 0, 0, 0).Padding(6).Gap(2).Radius(12).Background(p.Elevated).Border(1, p.Border).Children(func() {
					if looksLikeURL(q) {
						targetURL := normalizeBrowserURL(q)
						row := ui.ButtonBase(c).Label(tr("在内置浏览器打开")+" "+targetURL).FillWidth().Height(34).Padding(0, 10).Gap(8).Radius(8).Justify(ui.Start).Transition(fastMotion)
						if row.Hovered() {
							row.Background(p.Hover)
						}
						row.Children(func() {
							icon(c, "Monitor", 14, p.Text2)
							ui.Text(c, tr("打开网页")).FontSize(p.font(fontSmall)).FontWeight(550).TextColor(p.Text).NoWrap()
							ui.Text(c, targetURL).SingleLine().Grow(1).Basis(0).MinWidth(0).Font(monoFont).FontSize(p.font(fontCaption)).TextColor(p.Text3)
						})
						if row.Clicked() {
							d.openTabBrowser(tab, targetURL)
						}
					}
					for _, path := range matchedFiles {
						path := path
						row := ui.ButtonBase(c).Label(path).FillWidth().Height(32).Padding(0, 10).Gap(8).Radius(8).Justify(ui.Start).Transition(fastMotion)
						if row.Hovered() {
							row.Background(p.Hover)
						}
						row.Children(func() {
							icon(c, "FileText", 13, p.Text3)
							ui.Text(c, basename(path)).NoWrap().FontSize(p.font(fontSmall)).TextColor(p.Text)
							ui.Text(c, dirname(path)).SingleLine().Grow(1).Basis(0).MinWidth(0).Font(monoFont).FontSize(p.font(fontMicro)).TextColor(p.Text4)
						})
						if row.Clicked() {
							d.openWorkKind("files")
							d.openPreview("file", path, "")
						}
					}
					if !looksLikeURL(q) && len(matchedFiles) == 0 {
						ui.Text(c, tr("未找到匹配文件，按 Enter 可按网址打开")).Padding(6, 10).FontSize(p.font(fontCaption)).TextColor(p.Text3)
					}
				})
			}

			// "打开" section header + "..." menu
			ui.Row(c).FillWidth().Margin(26, 2, 10, 2).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tr("打开")).FontSize(p.font(fontBody)).TextColor(p.Text3)
				ui.Spacer(c)
				more := iconButton(c, p, "Ellipsis", tr("更多工作区功能")).Size(26, 26)
				if more.Clicked() {
					d.openDropdownBelow(more, []contextMenuItem{
						{Icon: "ListTodo", Label: "任务与统计", Run: func() { d.configureWorkTab(tab, "tasks") }},
						{Icon: "Monitor", Label: "内置浏览器", Run: func() { d.openTabBrowser(tab, "http://localhost:3000") }},
						{Divider: true},
						{Icon: "RefreshCw", Label: "刷新工作区", Run: func() { d.refresh(v, true) }},
					})
				}
			})

			// 2x2 Action Tile Grid matching ChatGPT screenshot
			tile := func(title, iconName string, badgeText string, onClick func()) {
				card := ui.ButtonBase(c.Key("nt-tile-"+title)).Label(title).Grow(1).Basis(0).MinWidth(0).Height(88).
					Padding(14, 16).Radius(14).Column().AlignItems(ui.Start).Justify(ui.SpaceBetween).
					Background(p.Subtle).Border(1, ui.Transparent).Cursor(ui.CursorDefault).Transition(fastMotion)
				if card.Hovered() {
					card.Background(p.Subtle.Mix(p.Text, 0.04)).BorderColor(p.Border)
				}
				scale := float32(1)
				if card.Pressed() {
					scale = 0.98
				}
				card.AnimatePose(ui.Pose{Scale: scale}, pressMotion)
				card.Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
						icon(c, iconName, 17, p.Text2)
						ui.Spacer(c)
						if badgeText != "" {
							ui.Text(c, badgeText).Font(monoFont).FontSize(p.font(fontMicro)).FontWeight(600).
								Padding(1, 6).Radius(99).Background(p.Elevated).TextColor(p.Text3)
						}
					})
					ui.Text(c, title).FontSize(p.font(fontProse)).FontWeight(450).TextColor(p.Text).SingleLine()
				})
				if card.Clicked() {
					onClick()
				}
			}

			changesBadge := ""
			if len(v.Changes) > 0 {
				changesBadge = fmtInt(len(v.Changes))
			}
			ui.Column(c).FillWidth().Gap(10).Children(func() {
				ui.Row(c).FillWidth().Gap(10).Children(func() {
					tile(tr("侧边聊天"), "MessageSquare", "", func() { d.configureWorkTab(tab, "chat") })
					tile(tr("变更"), "FileDiff", changesBadge, func() { d.configureWorkTab(tab, "changes") })
				})
				ui.Row(c).FillWidth().Gap(10).Children(func() {
					tile(tr("终端"), "SquareTerminal", "", func() { d.configureWorkTab(tab, "terminal") })
					tile(tr("文件"), "FolderOpen", "", func() { d.configureWorkTab(tab, "files") })
				})
			})
		})
	})
}

// --- Ephemeral Side Chat (in-memory Pi SDK session) ---

func (d *desktop) ensureSideChat(tab *workTab) *conversation {
	if d.sideChats == nil {
		d.sideChats = map[string]*conversation{}
	}
	if tab.ChatKey != "" {
		if chat, ok := d.sideChats[tab.ChatKey]; ok {
			return chat
		}
	}
	mainConv := d.mainConversation()
	ws := d.root
	st := initialState()
	parentKey := ""
	if mainConv != nil {
		parentKey = mainConv.Key
		if mainConv.Workspace != "" {
			ws = mainConv.Workspace
		}
		st.Model = mainConv.State.Model
		st.Effort = mainConv.State.Effort
		st.Branch = mainConv.State.Branch
		st.ContextWindow = mainConv.State.ContextWindow
	}
	key := fmt.Sprintf("%ssidechat-%d", d.winPrefix, d.next.Add(1))
	chat := newConversation(key, ws, st)
	chat.ParentKey = parentKey
	if mainConv != nil {
		chat.State.ContextTokens = mainConv.State.ContextTokens
		if len(mainConv.State.Breakdown) > 0 {
			chat.State.Breakdown = map[string]int{}
			for k, v := range mainConv.State.Breakdown {
				chat.State.Breakdown[k] = v
			}
		}
	}
	chat.Loaded = true
	d.sideChats[key] = chat
	tab.ChatKey = key
	return chat
}

func (d *desktop) resetSideChat(chat *conversation) {
	if chat == nil || chat.Loading {
		return
	}
	chat.Items = nil
	chat.History = nil
	chat.HistoryCount = 0
	chat.Error = ""
	chat.Queue = nil
	chat.Trace = nil
	chat.SessionID = ""
	chat.State.SessionID = ""
	chat.State.Usage = nil
	chat.State.Statistics = nil
	chat.State.Rounds = 0
	chat.State.StatusItems = nil
	chat.State.Widgets = nil
	chat.State.ContextTokens = 0
	chat.State.Breakdown = map[string]int{"system": 0, "tools": 0, "messages": 0}
	if chat.ParentKey != "" {
		if parent := d.views[chat.ParentKey]; parent != nil {
			chat.State.ContextTokens = parent.State.ContextTokens
			if len(parent.State.Breakdown) > 0 {
				chat.State.Breakdown = map[string]int{}
				for k, v := range parent.State.Breakdown {
					chat.State.Breakdown[k] = v
				}
			}
		}
	}
	chat.rebuildRows()
	for _, conv := range d.views {
		for _, tab := range conv.WorkTabs {
			if tab.ChatKey == chat.Key {
				tab.Title = ""
			}
		}
	}
	if d.client != nil {
		chat.Loading = true
		var state model.State
		d.request(chat, "resetSession", map[string]any{"ephemeral": true}, &state, func(err error) {
			chat.Loading = false
			if err != nil {
				d.error(chat, err)
				return
			}
			chat.State = state
			chat.SessionID = state.SessionID
		})
	}
}

func (d *desktop) sendSideChatPrompt(tab *workTab, chat *conversation, text string) {
	text = strings.TrimSpace(text)
	if text == "" || chat.Busy || chat.Loading {
		return
	}
	if mainConv := d.mainConversation(); mainConv != nil && mainConv.Workspace != "" && chat.Workspace == "" {
		chat.Workspace = mainConv.Workspace
	}
	chat.Draft = ""
	d.withConversation(chat, func() {
		d.sendAttached(text, chat, nil)
	})
	chat.List.ScrollToEnd()
}

func (d *desktop) workSideChatView(c *ui.Context, p palette, tab *workTab) {
	chat := d.ensureSideChat(tab)
	// Keep side chat synced with the parent conversation's workspace/files for @mentions.
	if mainConv := d.mainConversation(); mainConv != nil {
		if chat.Workspace == "" && mainConv.Workspace != "" {
			chat.Workspace = mainConv.Workspace
		}
		if len(chat.Files) == 0 && len(mainConv.Files) > 0 {
			chat.Files = mainConv.Files
		}
	}

	// Message feed
	ui.Box(c).Grow(1).Basis(0).MinHeight(0).FillWidth().Children(func() {
		if len(chat.Rows) == 0 {
			ui.Column(c).Fill().Center().Padding(24).Gap(10).Children(func() {
				spark(c, 22, p.Text3, false)
				ui.Text(c, tr("临时侧边聊天")).FontSize(p.font(fontProse)).FontWeight(600).TextColor(p.Text)
				ui.Text(c, tr("基于当前主对话上下文随时提问，不会影响主会话或写入历史记录。")).
					MaxWidth(260).TextAlign(ui.Center).FontSize(p.font(fontCaption)).LineHeight(1.5).TextColor(p.Text3)
				ui.Row(c).Wrap().Justify(ui.Center).Gap(6).Margin(6, 0, 0, 0).Children(func() {
					for _, suggestion := range []string{tr("解释当前改动"), tr("梳理项目结构")} {
						s := suggestion
						chip := ui.ButtonBase(c).Label(s).Height(28).Padding(0, 11).Radius(99).
							Background(p.Subtle).Border(1, p.BorderSubtle).Disabled(chat.Busy || chat.Loading).Transition(fastMotion)
						if chip.Hovered() {
							chip.Background(p.Hover).BorderColor(p.Border)
						}
						chip.Children(func() { ui.Text(c, s).FontSize(p.font(fontCaption)).TextColor(p.Text2) })
						if chip.Clicked() {
							d.sendSideChatPrompt(tab, chat, s)
						}
					}
				})
			})
			return
		}
		chat.List.FollowEnd = true
		chat.List.Key = func(i int) any { return chat.Rows[i].ID }
		d.withConversation(chat, func() {
			ui.List(c, &chat.List, len(chat.Rows), func(i int) {
				row := chat.Rows[i]
				ui.Column(c).FillWidth().Padding(0, 14).Children(func() {
					if row.Tools != nil {
						d.toolGroup(c, p, row)
					} else {
						d.message(c, p, row.Item, i == len(chat.Rows)-1)
					}
				})
			}).Fill().Gap(12).Padding(12, 0, 12, 0).Label(tr("临时聊天记录"))
		})
	})

	// Standard Pi composer bound to this ephemeral side-chat conversation.
	d.withConversation(chat, func() {
		d.composer(c, p, false)
	})
}

// --- Embedded WebView2 Browser Tab ---

func (d *desktop) openTabBrowser(tab *workTab, rawURL string) {
	u := normalizeBrowserURL(rawURL)
	tab.Kind = "browser"
	tab.URL = u
	tab.URLDraft = u
	tab.Query = ""
	tab.BrowserError = ""
	if tab.Browser != nil {
		tab.BrowserLoading = true
		_ = tab.Browser.Page().LoadURL(u)
		return
	}
	if d.window == nil || !mygo.WebViewAvailable() {
		return
	}
	bg := "#ffffff"
	if d.lastDark {
		bg = "#181818"
	}
	wv, err := d.window.NewWebView(mygo.WebViewOptions{
		URL: u,
		Page: mygo.PageOptions{
			Untrusted: true,
			DevTools:  mygo.DevToolsEnabled,
		},
		BackgroundColor: bg,
	})
	if err != nil {
		tab.BrowserError = err.Error()
		return
	}
	tab.Browser = wv
	tab.BrowserLoading = true
	pg := wv.Page()
	pg.OnDidNavigate(func(navURL string) {
		d.schedule(func() {
			tab.URL = navURL
			tab.URLDraft = navURL
			tab.CanBack = pg.CanGoBack()
			tab.CanFwd = pg.CanGoForward()
		})
	})
	pg.OnPageTitleUpdated(func(e *mygo.TitleEvent) {
		d.schedule(func() {
			if e != nil && strings.TrimSpace(e.Title) != "" {
				tab.Title = e.Title
			}
		})
	})
	pg.OnDidFinishLoad(func() {
		d.schedule(func() {
			tab.BrowserLoading = false
			tab.BrowserError = ""
			tab.CanBack = pg.CanGoBack()
			tab.CanFwd = pg.CanGoForward()
		})
	})
	pg.OnDidFailLoad(func(e *mygo.LoadError) {
		d.schedule(func() {
			tab.BrowserLoading = false
			if e != nil && e.Description != "" {
				tab.BrowserError = e.Description
			}
		})
	})
}

func (d *desktop) captureBrowserToComposer(tab *workTab) {
	if tab == nil || tab.Browser == nil {
		return
	}
	browser := tab.Browser
	d.captureBrowserWith(browser.CapturePage)
}

func (d *desktop) captureBrowserWith(capture func() ([]byte, error)) {
	if capture == nil {
		return
	}
	targetKey := d.active
	targetConv := d.views[targetKey]
	if targetConv == nil {
		return
	}
	go func() {
		data, err := capture()
		if err != nil {
			d.schedule(func() { d.toast(tr("网页截图失败"), err.Error(), "error") })
			return
		}
		tmp, err := os.CreateTemp("", "pi-browser-*.png")
		if err != nil {
			d.schedule(func() { d.toast(tr("网页截图失败"), err.Error(), "error") })
			return
		}
		path := tmp.Name()
		_, wErr := tmp.Write(data)
		_ = tmp.Close()
		if wErr != nil {
			_ = os.Remove(path)
			d.schedule(func() { d.toast(tr("网页截图失败"), wErr.Error(), "error") })
			return
		}
		d.schedule(func() {
			if d.views[targetKey] != targetConv {
				_ = os.Remove(path)
				return
			}
			d.addAttachmentsWithCallback(targetConv, []string{path}, func(ok bool, reason string, toasted bool) {
				_ = os.Remove(path)
				if !ok || d.views[targetKey] != targetConv {
					if !ok && !toasted && d.views[targetKey] == targetConv {
						if reason == "" {
							reason = tr("未能导入附件")
						}
						d.toast(tr("网页截图未添加"), reason, "warning")
					}
					return
				}
				d.toast(tr("已截取网页"), tr("截图已添加到主对话输入框"), "info")
			})
		})
	}()
}

func (d *desktop) workBrowserView(c *ui.Context, p palette, tab *workTab) {
	ui.Row(c).Height(40).Shrink(0).Padding(0, 8).Gap(4).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(p.BorderSubtle).Children(func() {
		if iconButton(c, p, "ArrowLeft", tr("后退")).Size(26, 26).Disabled(tab.Browser == nil || !tab.CanBack).Clicked() {
			tab.Browser.Page().GoBack()
		}
		if iconButton(c, p, "ArrowRight", tr("前进")).Size(26, 26).Disabled(tab.Browser == nil || !tab.CanFwd).Clicked() {
			tab.Browser.Page().GoForward()
		}
		reloadIcon, reloadLabel := "RefreshCw", tr("刷新页面")
		if tab.BrowserLoading {
			reloadIcon, reloadLabel = "X", tr("停止加载")
		}
		if iconButton(c, p, reloadIcon, reloadLabel).Size(26, 26).Disabled(tab.Browser == nil).Clicked() {
			if tab.BrowserLoading {
				tab.Browser.Page().Stop()
				tab.BrowserLoading = false
			} else {
				tab.BrowserLoading = true
				tab.Browser.Page().Reload()
			}
		}
		ui.Row(c).Grow(1).Basis(0).MinWidth(0).Height(28).Padding(0, 10).Radius(8).
			Background(p.Subtle).Border(1, p.BorderSubtle).AlignItems(ui.Center).Children(func() {
			inp := ui.TextInputBase(c, &tab.URLDraft).Label(tr("浏览器地址栏")).Placeholder("https://...").
				Grow(1).Basis(0).MinWidth(0).Font(monoFont).FontSize(p.font(fontCaption))
			if inp.Submitted() {
				d.openTabBrowser(tab, tab.URLDraft)
			}
		})
		if iconButton(c, p, "Image", tr("截图添加到对话")).Size(26, 26).Disabled(tab.Browser == nil).Clicked() {
			d.captureBrowserToComposer(tab)
		}
		if iconButton(c, p, "Code2", "DevTools").Size(26, 26).Disabled(tab.Browser == nil).Clicked() {
			tab.Browser.Page().OpenDevTools()
		}
		if iconButton(c, p, "ExternalLink", tr("在外部浏览器中打开")).Size(26, 26).Clicked() {
			if tab.URL != "" {
				_ = mygo.Shell.OpenExternal(tab.URL)
			}
		}
	})

	if tab.Browser != nil {
		ui.WebView(c, tab.Browser).Grow(1).Basis(0).MinHeight(0)
		return
	}
	ui.Column(c).Grow(1).Basis(0).MinHeight(0).FillWidth().Center().Padding(24).Gap(8).Children(func() {
		icon(c, "Monitor", 24, p.Text3)
		ui.Text(c, tab.URL).Font(monoFont).FontSize(p.font(fontSmall)).TextColor(p.Text2)
		msg := tr("内置浏览器仅在桌面窗口模式下运行")
		if tab.BrowserError != "" {
			msg = tab.BrowserError
		} else if d.window != nil && !mygo.WebViewAvailable() {
			msg = tr("未检测到 WebView2 Runtime，请在外部浏览器中打开")
		}
		ui.Text(c, msg).FontSize(p.font(fontCaption)).TextColor(p.Text3)
	})
}
