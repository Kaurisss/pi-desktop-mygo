package main

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"pi.desktop/internal/content"
	"pi.desktop/internal/model"
)

var diffHunkHeaderRe = regexp.MustCompile(`^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@(.*)$`)

func changeIsStaged(status string) bool {
	return len(status) > 0 && status[0] != ' ' && status[0] != '?'
}

func changeIsUnstaged(status string) bool {
	if status == "??" {
		return true
	}
	return len(status) >= 2 && status[1] != ' '
}

func normalizeWorkspaceRelPath(ws, raw string) string {
	p := strings.TrimSpace(raw)
	if p == "" {
		return ""
	}
	if ws != "" && filepath.IsAbs(p) {
		if rel, err := filepath.Rel(ws, p); err == nil && !strings.HasPrefix(rel, "..") {
			p = rel
		}
	}
	p = filepath.ToSlash(p)
	if ws != "" {
		wsSlash := strings.TrimRight(filepath.ToSlash(ws), "/")
		if wsSlash != "" && len(p) > len(wsSlash) && strings.EqualFold(p[:len(wsSlash)], wsSlash) && p[len(wsSlash)] == '/' {
			p = p[len(wsSlash)+1:]
		}
	}
	p = strings.TrimPrefix(p, "./")
	return p
}

// lastTurnEditedPaths returns workspace-relative file paths edited or written
// by the agent after the most recent user message.
func lastTurnEditedPaths(v *conversation) map[string]bool {
	if v == nil || len(v.Items) == 0 {
		return nil
	}
	lastUser := -1
	for i := len(v.Items) - 1; i >= 0; i-- {
		if v.Items[i].Kind == "user" {
			lastUser = i
			break
		}
	}
	start := 0
	if lastUser >= 0 {
		start = lastUser + 1
	}
	paths := map[string]bool{}
	for i := start; i < len(v.Items); i++ {
		item := v.Items[i]
		if item.Kind != "tool" {
			continue
		}
		name := strings.ToLower(item.Name)
		switch name {
		case "edit", "write", "write_file", "edit_file", "multi_edit", "create", "create_file", "apply_patch", "patch":
			for _, key := range []string{"path", "file_path", "filePath", "target"} {
				if raw := model.String(item.Args[key]); raw != "" {
					if rel := normalizeWorkspaceRelPath(v.Workspace, raw); rel != "" {
						paths[strings.ToLower(rel)] = true
					}
				}
			}
		}
	}
	if len(paths) == 0 {
		return nil
	}
	return paths
}

func filterChangesByScope(v *conversation, scope string) []model.Change {
	if v == nil || len(v.Changes) == 0 {
		return nil
	}
	switch scope {
	case "staged":
		out := make([]model.Change, 0, len(v.Changes))
		for _, ch := range v.Changes {
			if changeIsStaged(ch.Status) {
				out = append(out, ch)
			}
		}
		return out
	case "unstaged":
		out := make([]model.Change, 0, len(v.Changes))
		for _, ch := range v.Changes {
			if changeIsUnstaged(ch.Status) {
				out = append(out, ch)
			}
		}
		return out
	case "last_turn":
		edited := lastTurnEditedPaths(v)
		if len(edited) == 0 {
			return nil
		}
		out := make([]model.Change, 0, len(edited))
		for _, ch := range v.Changes {
			norm := strings.ToLower(strings.TrimPrefix(filepath.ToSlash(ch.Path), "./"))
			if edited[norm] {
				out = append(out, ch)
			}
		}
		return out
	default:
		return v.Changes
	}
}

func activeChangesScope(v *conversation) string {
	if v == nil {
		return "all"
	}
	if v.ChangesScope != "" {
		return v.ChangesScope
	}
	if len(filterChangesByScope(v, "last_turn")) > 0 {
		return "last_turn"
	}
	return "all"
}

func changesScopeLabel(scope string) string {
	switch scope {
	case "last_turn":
		return tr("上一轮")
	case "unstaged":
		return tr("未暂存")
	case "staged":
		return tr("已暂存")
	default:
		return tr("全部变更")
	}
}

func (d *desktop) changeDiffStatsFor(v *conversation, scope string, ch model.Change) (int, int) {
	if v != nil && v.ChangesDiffCache != nil {
		if entry := v.ChangesDiffCache[scope+"\x00"+ch.Path]; entry != nil && entry.Loaded && entry.Version == v.ChangesVersion {
			if len(entry.Lines) > 0 {
				return entry.Additions, entry.Deletions
			}
		}
	}
	return ch.Additions, ch.Deletions
}

func (d *desktop) ensureChangeDiff(v *conversation, scope, relPath string) *changeDiffEntry {
	if v.ChangesDiffCache == nil {
		v.ChangesDiffCache = map[string]*changeDiffEntry{}
	}
	key := scope + "\x00" + relPath
	if entry, ok := v.ChangesDiffCache[key]; ok && entry.Version == v.ChangesVersion {
		return entry
	}
	entry := &changeDiffEntry{
		Version: v.ChangesVersion,
		Scope:   scope,
		Loading: true,
	}
	v.ChangesDiffCache[key] = entry
	if d.files == nil || v.Workspace == "" {
		entry.Loading = false
		entry.Loaded = true
		return entry
	}
	root := v.Workspace
	filesSvc := d.files
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		var text string
		var err error
		if scoped, ok := filesSvc.(scopedDiffService); ok {
			text, err = scoped.DiffMode(ctx, root, relPath, scope)
		} else {
			text, err = filesSvc.Diff(ctx, root, relPath)
		}
		var parsed []modelDiffLine
		var styled []codeLine
		var add, del int
		if err == nil {
			parsed = convertDiff(text)
			add, del = content.DiffStats(parsed)
			if len(parsed) > 0 {
				var rawCode strings.Builder
				for i, line := range parsed {
					if i > 0 {
						rawCode.WriteByte('\n')
					}
					if line.Type == "add" || line.Type == "remove" || line.Type == "context" {
						rawCode.WriteString(line.Text)
					}
				}
				styled = highlight(rawCode.String(), filepath.Ext(relPath))
			}
		}
		d.schedule(func() {
			if v.ChangesDiffCache[key] != entry {
				return
			}
			entry.Loading = false
			entry.Loaded = true
			if err != nil {
				entry.Error = err.Error()
				return
			}
			entry.Raw = text
			entry.Lines = parsed
			entry.Styled = styled
			entry.Additions = add
			entry.Deletions = del
		})
	}()
	return entry
}

type changeTreeNode struct {
	Name   string
	Path   string
	Folder bool
	Depth  int
	Change model.Change
}

func buildChangeTreeNodes(changes []model.Change, collapsed map[string]bool, query string) []changeTreeNode {
	q := strings.ToLower(strings.TrimSpace(query))
	if q != "" {
		out := make([]changeTreeNode, 0, len(changes))
		for _, ch := range changes {
			if strings.Contains(strings.ToLower(ch.Path), q) {
				out = append(out, changeTreeNode{
					Name:   basename(ch.Path),
					Path:   ch.Path,
					Folder: false,
					Depth:  0,
					Change: ch,
				})
			}
		}
		return out
	}

	children := map[string][]changeTreeNode{}
	seen := map[string]bool{}
	for _, ch := range changes {
		norm := strings.TrimPrefix(filepath.ToSlash(ch.Path), "./")
		parts := strings.Split(norm, "/")
		for i := range parts {
			nodePath := strings.Join(parts[:i+1], "/")
			isFolder := i < len(parts)-1
			key := nodePath
			if isFolder {
				key = "dir:" + nodePath
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			parent := strings.Join(parts[:i], "/")
			node := changeTreeNode{
				Name:   parts[i],
				Path:   nodePath,
				Folder: isFolder,
				Depth:  i,
			}
			if !isFolder {
				node.Path = ch.Path
				node.Change = ch
			}
			children[parent] = append(children[parent], node)
		}
	}

	var result []changeTreeNode
	var walk func(parent string)
	walk = func(parent string) {
		list := children[parent]
		sort.Slice(list, func(i, j int) bool {
			if list[i].Folder != list[j].Folder {
				return list[i].Folder
			}
			return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
		})
		for _, node := range list {
			result = append(result, node)
			if node.Folder && !collapsed[node.Path] {
				walk(node.Path)
			}
		}
	}
	walk("")
	return result
}

func compactDirPrefix(relPath string) string {
	dir := dirname(relPath)
	if dir == "" || dir == "." {
		return ""
	}
	r := []rune(dir)
	if len(r) > 22 {
		return "…" + string(r[len(r)-21:]) + "/"
	}
	return dir + "/"
}

func (d *desktop) workChangesBody(c *ui.Context, p palette, v *conversation) {
	if v == nil {
		return
	}
	if v.ChangesCollapsed == nil {
		v.ChangesCollapsed = map[string]bool{}
	}
	if v.ChangesTreeCollapsed == nil {
		v.ChangesTreeCollapsed = map[string]bool{}
	}

	scope := activeChangesScope(v)
	scopedChanges := filterChangesByScope(v, scope)

	totalAdd, totalDel := 0, 0
	for _, ch := range scopedChanges {
		a, r := d.changeDiffStatsFor(v, scope, ch)
		totalAdd += a
		totalDel += r
	}

	// Ensure selection points to a valid file when changes exist.
	if len(scopedChanges) > 0 {
		found := false
		for _, ch := range scopedChanges {
			if ch.Path == v.ChangesSelectedPath {
				found = true
				break
			}
		}
		if !found {
			v.ChangesSelectedPath = scopedChanges[0].Path
		}
	} else {
		v.ChangesSelectedPath = ""
	}

	// --- Top Toolbar (Left: Scope switcher + stats | Right: 变更选项, 跳转到文件 popover, 隐藏文件树) ---
	ui.Row(c).Height(40).Shrink(0).Padding(0, 10, 0, 10).Gap(6).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(p.BorderSubtle).Children(func() {
		scopeLabel := changesScopeLabel(scope)
		scopeBtn := ui.ButtonBase(c.Key("chg-scope-"+v.Key)).Label(scopeLabel).Height(28).Padding(0, 8).Gap(6).
			Radius(7).AlignItems(ui.Center).Cursor(ui.CursorDefault).Transition(fastMotion)
		if scopeBtn.Hovered() {
			scopeBtn.Background(p.Hover)
		}
		scopeBtn.Children(func() {
			ui.Text(c, scopeLabel).FontSize(p.font(fontSmall)).FontWeight(550).TextColor(p.Text).NoWrap()
			icon(c, "ChevronDown", 13, p.Text3)
			if totalAdd > 0 || totalDel > 0 {
				ui.Row(c).Gap(4).Margin(2, 0, 0, 0).AlignItems(ui.Center).Children(func() {
					ui.Text(c, fmt.Sprintf("+%d", totalAdd)).Font(monoFont).FontSize(p.font(fontCaption)).FontWeight(550).TextColor(p.Success).NoWrap()
					ui.Text(c, fmt.Sprintf("−%d", totalDel)).Font(monoFont).FontSize(p.font(fontCaption)).FontWeight(550).TextColor(p.Danger).NoWrap()
				})
			}
		})
		if scopeBtn.Clicked() {
			scopes := []struct {
				Key, Label, Icon string
			}{
				{"last_turn", "上一轮", "History"},
				{"all", "全部变更", "FileDiff"},
				{"unstaged", "未暂存", "PencilLine"},
				{"staged", "已暂存", "Check"},
			}
			items := make([]contextMenuItem, 0, len(scopes))
			for _, sc := range scopes {
				sc := sc
				count := len(filterChangesByScope(v, sc.Key))
				hint := fmtInt(count)
				if sc.Key == scope {
					hint = fmtInt(count) + " ✓"
				}
				items = append(items, contextMenuItem{
					Icon:     sc.Icon,
					Label:    sc.Label,
					Shortcut: hint,
					Run: func() {
						v.ChangesScope = sc.Key
					},
				})
			}
			d.openDropdownBelow(scopeBtn, items)
		}

		ui.Spacer(c)

		// 1. "变更" 选项菜单
		optBtn := iconButton(c, p, "Ellipsis", tr("变更选项")).Size(28, 28).Shrink(0)
		if optBtn.Clicked() {
			treeToggleLabel := "隐藏文件树"
			if v.ChangesTreeHidden {
				treeToggleLabel = "显示文件树"
			}
			d.openDropdownBelow(optBtn, []contextMenuItem{
				{Icon: "RefreshCw", Label: "刷新变更", Run: func() { d.refresh(v, true) }},
				{Icon: "Plus", Label: "全部暂存", Disabled: len(v.Changes) == 0, Run: func() { d.stage("", true, false) }},
				{Divider: true},
				{Icon: "ChevronDown", Label: "全部展开", Disabled: len(scopedChanges) == 0, Run: func() {
					for _, ch := range scopedChanges {
						delete(v.ChangesCollapsed, ch.Path)
					}
				}},
				{Icon: "ChevronUp", Label: "全部折叠", Disabled: len(scopedChanges) == 0, Run: func() {
					for _, ch := range scopedChanges {
						v.ChangesCollapsed[ch.Path] = true
					}
				}},
				{Divider: true},
				{Icon: "Folder", Label: treeToggleLabel, Run: func() {
					v.ChangesTreeHidden = !v.ChangesTreeHidden
				}},
			})
		}

		// 2. 跳转到文件 Popover
		jumpBtn := iconButton(c, p, "FileSearch", tr("跳转到文件")).Size(28, 28).Shrink(0)
		if v.ChangesJumpOpen {
			jumpBtn.Background(p.Subtle)
		}
		if jumpBtn.Clicked() {
			v.ChangesJumpOpen = !v.ChangesJumpOpen
			if v.ChangesJumpOpen {
				v.ChangesJumpQuery = ""
			}
		}
		ui.PopoverBase(c, jumpBtn, &v.ChangesJumpOpen, func(panel ui.Element) {
			panel.AttachTo(jumpBtn, ui.AnchorTopRight, ui.AnchorBottomRight)
			popoverMaterial(panel.Key("changes-jump-"+v.Key).Width(300).Padding(8).Margin(6, 0, 0, 0), p)
			panel.FocusGroup(ui.Vertical)

			var jumpSubmit bool
			ui.Row(c).FillWidth().Height(30).Padding(0, 8).Gap(6).Radius(7).Background(p.Subtle).Border(1, p.BorderSubtle).AlignItems(ui.Center).Children(func() {
				icon(c, "Search", 13, p.Text3)
				inp := ui.TextInputBase(c, &v.ChangesJumpQuery).Label(tr("搜索变更文件")).Placeholder(tr("搜索变更文件…")).
					Grow(1).Basis(0).MinWidth(0).FontSize(p.font(fontSmall)).AutoFocus()
				if inp.Submitted() {
					jumpSubmit = true
				}
				if v.ChangesJumpQuery != "" {
					if iconButton(c, p, "X", tr("清除")).Size(20, 20).Clicked() {
						v.ChangesJumpQuery = ""
					}
				}
			})

			q := strings.ToLower(strings.TrimSpace(v.ChangesJumpQuery))
			matched := make([]model.Change, 0, len(scopedChanges))
			for _, ch := range scopedChanges {
				if q == "" || strings.Contains(strings.ToLower(ch.Path), q) {
					matched = append(matched, ch)
				}
			}
			selectFile := func(path string) {
				v.ChangesSelectedPath = path
				delete(v.ChangesCollapsed, path)
				v.ChangesScrollToPath = path
				v.ChangesJumpOpen = false
			}
			if jumpSubmit && len(matched) > 0 {
				selectFile(matched[0].Path)
				return
			}

			ui.Scroll(c).FillWidth().MaxHeight(280).Margin(6, 0, 0, 0).Children(func() {
				if len(matched) == 0 {
					ui.Text(c, tr("没有匹配的变更文件")).Padding(12, 8).FontSize(p.font(fontCaption)).TextColor(p.Text3).TextAlign(ui.Center).FillWidth()
					return
				}
				ui.Column(c).FillWidth().Gap(2).Children(func() {
					for _, ch := range matched {
						ch := ch
						selected := ch.Path == v.ChangesSelectedPath
						a, r := d.changeDiffStatsFor(v, scope, ch)
						row := ui.ButtonBase(c.Key("jmp-"+ch.Path)).Label(tr("跳转到")+" "+ch.Path).FillWidth().MinHeight(34).Padding(5, 8).Gap(8).
							Radius(7).AlignItems(ui.Center).Justify(ui.Start).Cursor(ui.CursorDefault).Transition(fastMotion)
						if selected {
							row.Background(p.Subtle)
						} else if row.Hovered() {
							row.Background(p.Hover)
						}
						row.Children(func() {
							icon(c, "FileCode2", 13, p.Text3)
							ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(1).Children(func() {
								ui.Text(c, basename(ch.Path)).SingleLine().FontSize(p.font(fontSmall)).FontWeight(550).TextColor(p.Text)
								if dir := dirname(ch.Path); dir != "" && dir != "." {
									ui.Text(c, dir).SingleLine().Font(monoFont).FontSize(p.font(fontMicro)).TextColor(p.Text4)
								}
							})
							d.diffStat(c, p, a, r)
						})
						if row.Clicked() {
							selectFile(ch.Path)
						}
					}
				})
			})
		})

		// 3. 隐藏/显示右侧文件树按钮
		treeIcon, treeLabel := "FolderOpen", tr("隐藏文件树")
		if v.ChangesTreeHidden {
			treeIcon, treeLabel = "Folder", tr("显示文件树")
		}
		treeBtn := iconButton(c, p, treeIcon, treeLabel).Size(28, 28).Shrink(0)
		if !v.ChangesTreeHidden {
			treeBtn.Background(p.Subtle)
		}
		if treeBtn.Clicked() {
			v.ChangesTreeHidden = !v.ChangesTreeHidden
		}
	})

	// --- Main Split Area: Left Multi-File Diff Stream + Right Collapsible Changed-Files Tree ---
	ui.Row(c).Grow(1).Basis(0).MinHeight(0).FillWidth().Children(func() {
		// Left: Diff stream
		ui.Scroll(c.Key("changes-diff-scroll-"+v.Key)).Grow(1).Basis(0).MinWidth(0).FillHeight().Children(func() {
			if len(scopedChanges) == 0 {
				d.workChangesEmpty(c, p, v, scope)
				return
			}
			ui.Column(c).FillWidth().Padding(0, 0, 16, 0).Children(func() {
				for i, ch := range scopedChanges {
					d.workChangeFileSection(c, p, v, scope, ch, i > 0)
				}
			})
		})

		// Right: Collapsible changed-files tree
		if !v.ChangesTreeHidden {
			d.workChangesFileTree(c, p, v, scope, scopedChanges)
		}
	})
}

func (d *desktop) workChangesEmpty(c *ui.Context, p palette, v *conversation, scope string) {
	msg := tr("工作区没有未提交的改动。")
	switch scope {
	case "last_turn":
		msg = tr("上一轮未修改文件。")
	case "unstaged":
		msg = tr("当前没有未暂存的改动。")
	case "staged":
		msg = tr("当前没有已暂存的改动。")
	}
	ui.Column(c).FillWidth().Padding(40, 20).Gap(10).Center().Children(func() {
		icon(c, "FileDiff", 22, p.Text4)
		ui.Text(c, msg).FontSize(p.font(fontSmall)).TextColor(p.Text3).TextAlign(ui.Center)
		if scope != "all" && len(v.Changes) > 0 {
			if button(c, p, tr("查看全部变更"), "", false).Height(28).Radius(7).FontSize(p.font(fontCaption)).Clicked() {
				v.ChangesScope = "all"
			}
		}
	})
}

func (d *desktop) workChangeFileSection(c *ui.Context, p palette, v *conversation, scope string, ch model.Change, topBorder bool) {
	collapsed := v.ChangesCollapsed[ch.Path]
	selected := v.ChangesSelectedPath == ch.Path
	add, del := d.changeDiffStatsFor(v, scope, ch)

	sec := ui.Column(c.Key("chg-sec-" + scope + "-" + ch.Path)).FillWidth()
	if v.ChangesScrollToPath == ch.Path {
		sec.ScrollIntoView()
		v.ChangesScrollToPath = ""
	}
	sec.Children(func() {
		topW := float32(0)
		if topBorder {
			topW = 1
		}
		headerBG := p.Subtle.Alpha(0.55)
		if selected {
			headerBG = p.Subtle
		}
		ui.Row(c).FillWidth().Height(36).Padding(0, 8, 0, 10).Gap(6).AlignItems(ui.Center).
			Background(headerBG).BorderWidth(topW, 0, 1, 0).BorderColor(p.BorderSubtle).Children(func() {
			toggle := ui.ButtonBase(c).Label(ch.Path).Grow(1).Basis(0).MinWidth(0).FillHeight().Gap(6).
				Justify(ui.Start).AlignItems(ui.Center).Background(ui.Transparent).Cursor(ui.CursorDefault)
			toggle.Children(func() {
				disclosure(c, p, !collapsed)
				icon(c, "FileCode2", 13, p.Text3)
				ui.Row(c).Grow(1).Basis(0).MinWidth(0).Gap(0).AlignItems(ui.Center).Children(func() {
					if prefix := compactDirPrefix(ch.Path); prefix != "" {
						ui.Text(c, prefix).SingleLine().FontSize(p.font(fontCaption)).TextColor(p.Text3).Shrink(1).MinWidth(0)
					}
					ui.Text(c, basename(ch.Path)).SingleLine().FontSize(p.font(fontSmall)).FontWeight(600).TextColor(p.Text).Shrink(0)
				})
			})
			if toggle.Clicked() {
				v.ChangesSelectedPath = ch.Path
				if collapsed {
					delete(v.ChangesCollapsed, ch.Path)
				} else {
					v.ChangesCollapsed[ch.Path] = true
				}
			}

			d.diffStat(c, p, add, del)

			isStaged := changeIsStaged(ch.Status)
			if scope == "staged" || (isStaged && !changeIsUnstaged(ch.Status)) {
				if iconButton(c, p, "Minus", tr("取消暂存")).Size(24, 24).Shrink(0).Clicked() {
					d.stage(ch.Path, false, true)
				}
			} else {
				if iconButton(c, p, "Plus", tr("暂存此文件")).Size(24, 24).Shrink(0).Clicked() {
					d.stage(ch.Path, false, false)
				}
			}

			more := iconButton(c, p, "Ellipsis", tr("文件操作")).Size(24, 24).Shrink(0)
			if more.Clicked() {
				d.openChangeFileMenu(c, more, v, ch)
			}
		})

		if collapsed {
			return
		}

		entry := d.ensureChangeDiff(v, scope, ch.Path)
		if entry.Loading {
			ui.Row(c).FillWidth().Padding(12, 14).Gap(8).AlignItems(ui.Center).Background(p.Main).Children(func() {
				spinner(c, p)
				muted(c, p, tr("正在读取差异…")).FontSize(p.font(fontCaption))
			})
			return
		}
		if entry.Error != "" {
			ui.Text(c, entry.Error).FillWidth().Padding(10, 14).FontSize(p.font(fontCaption)).TextColor(p.Danger).Background(p.Main)
			return
		}
		if len(entry.Lines) == 0 {
			emptyText := strings.TrimSpace(entry.Raw)
			if emptyText == "" {
				emptyText = tr("没有可显示的差异")
			}
			ui.Text(c, emptyText).FillWidth().Padding(10, 14).FontSize(p.font(fontCaption)).TextColor(p.Text3).Background(p.Main)
			return
		}

		d.workChangeDiffBody(c, p, v, scope, ch.Path, entry)
	})
}

func (d *desktop) openChangeFileMenu(c *ui.Context, anchor ui.Element, v *conversation, ch model.Change) {
	ws := v.Workspace
	path := ch.Path
	items := []contextMenuItem{
		{Icon: "FileText", Label: "打开完整文件", Run: func() { d.openPreview("file", path, "") }},
		{Icon: "AtSign", Label: "在输入框中引用", Run: func() { d.insertMention(path) }},
		{Icon: "Copy", Label: "复制路径", Run: func() {
			c.WriteClipboard(path)
			d.toast(tr("已复制路径"), path, "info")
		}},
		{Divider: true},
		{Icon: "FolderSearch", Label: "在文件夹中显示", Run: func() { d.reveal(ws, path) }},
		{Icon: "ExternalLink", Label: "用默认应用打开", Run: func() { d.openPath(ws, path) }},
		{Divider: true},
	}
	if changeIsStaged(ch.Status) {
		items = append(items, contextMenuItem{Icon: "Minus", Label: "取消暂存", Run: func() { d.stage(path, false, true) }})
	}
	if changeIsUnstaged(ch.Status) {
		items = append(items, contextMenuItem{Icon: "Plus", Label: "暂存此文件", Run: func() { d.stage(path, false, false) }})
	}
	d.openDropdownBelow(anchor, items)
}

func (d *desktop) workChangeDiffBody(c *ui.Context, p palette, v *conversation, scope, relPath string, entry *changeDiffEntry) {
	// Filter out verbose git headers ("diff --git", "index", "---", "+++").
	type visibleLine struct {
		line     modelDiffLine
		styled   codeLine
		hasStyle bool
		gapText  string
	}
	visible := make([]visibleLine, 0, len(entry.Lines))
	prevNew := 0
	for i, line := range entry.Lines {
		if line.Type == "meta" {
			continue
		}
		if line.Type == "hunk" {
			gapText := ""
			if m := diffHunkHeaderRe.FindStringSubmatch(line.Text); m != nil {
				newStart, _ := strconv.Atoi(m[2])
				if newStart > 1 {
					skipped := newStart - 1 - prevNew
					if skipped > 0 {
						gapText = trf("%d 行未修改", skipped)
					}
				}
				if gapText == "" {
					if ctxTail := strings.TrimSpace(m[3]); ctxTail != "" {
						gapText = ctxTail
					}
				}
			}
			if gapText != "" {
				visible = append(visible, visibleLine{line: line, gapText: gapText})
			}
			continue
		}
		if line.NewLine > prevNew {
			prevNew = line.NewLine
		}
		vl := visibleLine{line: line}
		if i < len(entry.Styled) {
			vl.styled = entry.Styled[i]
			vl.hasStyle = true
		}
		visible = append(visible, vl)
	}

	if len(visible) == 0 {
		ui.Text(c, tr("没有可显示的差异")).FillWidth().Padding(10, 14).FontSize(p.font(fontCaption)).TextColor(p.Text3).Background(p.Main)
		return
	}

	expandKey := "chg-all-" + scope + "-" + relPath
	expanded := v.Open[expandKey]
	limit := 140
	shown := len(visible)
	if !expanded && shown > limit {
		shown = limit
	}

	hscroll := ui.ScrollHorizontal(c.Key("chg-hscroll-" + scope + "-" + relPath)).FillWidth().Background(p.Main).ScrollbarAxes(true, false)
	hscrollW := hscroll.Bounds().W
	hscroll.Children(func() {
		col := ui.Column(c).Grow(1).Font(monoFont).FontSize(p.font(fontSmall))
		if hscrollW > 0 {
			col.MinWidth(hscrollW)
		}
		col.Children(func() {
			for i := 0; i < shown; i++ {
				vl := visible[i]
				if vl.line.Type == "hunk" {
					ui.Row(c).FillWidth().Height(24).Padding(0, 12).AlignItems(ui.Center).
						Background(p.Subtle.Alpha(0.75)).BorderWidth(0, 0, 1, 0).BorderColor(p.BorderSubtle).Children(func() {
						ui.Text(c, vl.gapText).Font(sansFont).FontSize(p.font(fontMicro)).TextColor(p.Text3).NoWrap()
					})
					continue
				}

				bg, barColor, numColor := ui.Transparent, ui.Transparent, p.Text4
				lineNum := vl.line.NewLine
				switch vl.line.Type {
				case "add":
					bg, barColor, numColor = p.AddBG, p.Success, p.AddText
				case "remove":
					bg, barColor, numColor = p.RemoveBG, p.Danger, p.RemoveText
					lineNum = vl.line.OldLine
				}
				numLabel := ""
				if lineNum > 0 {
					numLabel = fmtInt(lineNum)
				}
				ui.Row(c).FillWidth().Background(bg).AlignItems(ui.Stretch).Children(func() {
					ui.Box(c).Width(2.5).Shrink(0).Background(barColor)
					ui.Text(c, numLabel).Width(38).Shrink(0).TextAlign(ui.End).Padding(2, 8, 2, 4).
						Font(monoFont).FontSize(p.font(fontMicro)).TextColor(numColor).NoWrap()
					if vl.hasStyle && len(vl.styled) > 0 {
						ui.Row(c).Padding(2, 12, 2, 4).Children(func() {
							codeText(c, p, vl.styled)
						})
					} else {
						txt := vl.line.Text
						if txt == "" {
							txt = " "
						}
						txtColor := p.Text2
						if vl.line.Type == "add" {
							txtColor = p.AddText
						} else if vl.line.Type == "remove" {
							txtColor = p.RemoveText
						}
						ui.Text(c, txt).Padding(2, 12, 2, 4).TextColor(txtColor).NoWrap().Selectable().LineHeight(1.55)
					}
				})
			}
		})
	})

	if shown < len(visible) {
		if button(c, p, fmt.Sprintf(tr("显示全部 %d 行"), len(visible)), "ChevronDown", false).
			FillWidth().Height(28).Radius(0).Border(0, ui.Transparent).Background(p.Subtle.Alpha(0.5)).
			FontSize(p.font(fontCaption)).Justify(ui.Center).Clicked() {
			v.Open[expandKey] = true
		}
	}
}

func (d *desktop) workChangesFileTree(c *ui.Context, p palette, v *conversation, scope string, changes []model.Change) {
	treeW := float32(204)
	if d.workMaximized {
		treeW = 240
	} else if d.preferences.WorkWidth > 0 && d.preferences.WorkWidth < 520 {
		treeW = 168
	}
	nodes := buildChangeTreeNodes(changes, v.ChangesTreeCollapsed, v.ChangesFilter)

	ui.Column(c.Key("chg-tree-"+v.Key)).Width(treeW).Shrink(0).FillHeight().
		BorderWidth(0, 0, 0, 1).BorderColor(p.BorderSubtle).Background(p.Chrome.Alpha(0.35)).Children(func() {
		// Filter input
		ui.Row(c).Height(30).Shrink(0).Margin(8, 8, 6, 8).Padding(0, 8).Gap(6).Radius(8).
			Background(p.Subtle).Border(1, p.BorderSubtle).AlignItems(ui.Center).Children(func() {
			icon(c, "Search", 13, p.Text3)
			ui.TextInputBase(c, &v.ChangesFilter).Label(tr("筛选文件")).Placeholder(tr("筛选文件…")).
				Grow(1).Basis(0).MinWidth(0).FontSize(p.font(fontCaption))
			if v.ChangesFilter != "" {
				if iconButton(c, p, "X", tr("清除")).Size(18, 18).Clicked() {
					v.ChangesFilter = ""
				}
			}
		})

		// Section header
		ui.Row(c).Height(26).Shrink(0).Padding(0, 10).Gap(6).AlignItems(ui.Center).Children(func() {
			icon(c, "ChevronDown", 11, p.Text3)
			ui.Text(c, tr("已更改的文件")).Grow(1).SingleLine().FontSize(p.font(fontCaption)).FontWeight(600).TextColor(p.Text3)
			if len(changes) > 0 {
				ui.Text(c, fmtInt(len(changes))).Font(monoFont).FontSize(p.font(fontMicro)).TextColor(p.Text4)
			}
		})

		// Folder-grouped changed-files list
		ui.Scroll(c.Key("chg-tree-scroll-"+v.Key)).Grow(1).Basis(0).MinHeight(0).FillWidth().Padding(2, 6, 8, 6).Children(func() {
			if len(nodes) == 0 {
				ui.Text(c, tr("没有匹配的文件")).Padding(14, 8).FontSize(p.font(fontCaption)).TextColor(p.Text3).TextAlign(ui.Center).FillWidth()
				return
			}
			ui.Column(c).FillWidth().Gap(1).Children(func() {
				for _, node := range nodes {
					node := node
					indent := 6 + float32(node.Depth)*12
					if node.Folder {
						isCollapsed := v.ChangesTreeCollapsed[node.Path]
						row := ui.ButtonBase(c.Key("chg-dir-"+node.Path)).Label(node.Path).FillWidth().Height(26).
							Padding(0, 6, 0, indent).Gap(5).Radius(6).Justify(ui.Start).AlignItems(ui.Center).Cursor(ui.CursorDefault).Transition(fastMotion)
						if row.Hovered() {
							row.Background(p.Hover)
						}
						row.Children(func() {
							disclosure(c, p, !isCollapsed)
							ui.Text(c, node.Name).SingleLine().Grow(1).Basis(0).MinWidth(0).FontSize(p.font(fontCaption)).TextColor(p.Text2)
							ui.Box(c).Size(5, 5).Radius(99).Shrink(0).Background(p.Accent.Alpha(0.65))
						})
						if row.Clicked() {
							if isCollapsed {
								delete(v.ChangesTreeCollapsed, node.Path)
							} else {
								v.ChangesTreeCollapsed[node.Path] = true
							}
						}
						continue
					}

					selected := node.Path == v.ChangesSelectedPath
					add, del := d.changeDiffStatsFor(v, scope, node.Change)
					letter := statusLetter(node.Change.Status)
					row := ui.ButtonBase(c.Key("chg-file-"+node.Path)).Label(node.Path).FillWidth().Height(28).
						Padding(0, 6, 0, indent+4).Gap(5).Radius(7).Justify(ui.Start).AlignItems(ui.Center).Cursor(ui.CursorDefault).Transition(fastMotion)
					if selected {
						row.Background(p.Subtle)
					} else if row.Hovered() {
						row.Background(p.Hover)
					}
					row.Children(func() {
						iconColor := p.Text3
						textColor := p.Text2
						if selected {
							iconColor = p.Text2
							textColor = p.Text
						}
						icon(c, "FileCode2", 12, iconColor)
						t := ui.Text(c, node.Name).SingleLine().Grow(1).Basis(0).MinWidth(0).FontSize(p.font(fontCaption)).TextColor(textColor)
						if selected {
							t.FontWeight(550)
						}
						if add > 0 || del > 0 {
							ui.Row(c).Gap(3).Shrink(0).Children(func() {
								if add > 0 {
									ui.Text(c, fmt.Sprintf("+%d", add)).Font(monoFont).FontSize(p.font(fontMicro)).TextColor(p.Success).NoWrap()
								}
								if del > 0 {
									ui.Text(c, fmt.Sprintf("−%d", del)).Font(monoFont).FontSize(p.font(fontMicro)).TextColor(p.Danger).NoWrap()
								}
							})
						}
						badgeColor, badgeBG := p.Warning, p.WarningSoft
						switch letter {
						case "A", "U":
							badgeColor, badgeBG = p.Success, p.SuccessSoft
						case "D":
							badgeColor, badgeBG = p.Danger, p.DangerSoft
						}
						ui.Box(c).Size(16, 16).Shrink(0).Radius(4).Background(badgeBG).Center().Children(func() {
							ui.Text(c, letter).Font(monoFont).FontSize(p.font(fontMicro) - 1).FontWeight(700).TextColor(badgeColor)
						})
					})
					if row.Clicked() {
						v.ChangesSelectedPath = node.Path
						delete(v.ChangesCollapsed, node.Path)
						v.ChangesScrollToPath = node.Path
					}
					if row.RightClicked() {
						d.openChangeFileMenu(c, row, v, node.Change)
					}
				}
			})
		})
	})
}
