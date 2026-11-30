package main

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"pi.desktop/internal/model"
)

func TestFilterChangesByScopeAndTreeNodes(t *testing.T) {
	v := newConversation("conv-changes", "/repo", initialState())
	v.Items = []*model.FeedItem{
		{ID: "u1", Kind: "user", Text: "第一轮"},
		{ID: "t1", Kind: "tool", Name: "edit", Args: map[string]any{"path": "old.go"}},
		{ID: "u2", Kind: "user", Text: "第二轮"},
		{ID: "t2", Kind: "tool", Name: "edit", Args: map[string]any{"path": "desktop/native/attachments.go"}},
		{ID: "t3", Kind: "tool", Name: "write", Args: map[string]any{"file_path": "/repo/desktop/pi-sidecar/src/router.ts"}},
	}
	v.Changes = []model.Change{
		{Path: "desktop/native/attachments.go", Status: " M", Additions: 6, Deletions: 2},
		{Path: "desktop/native/work_tabs.go", Status: "M ", Additions: 12, Deletions: 4},
		{Path: "desktop/pi-sidecar/src/router.ts", Status: "MM", Additions: 36, Deletions: 11},
		{Path: "notes.md", Status: "??", Additions: 8, Deletions: 0},
	}

	if got := activeChangesScope(v); got != "last_turn" {
		t.Fatalf("expected default scope last_turn when last turn edited changed files, got %q", got)
	}
	if got := filterChangesByScope(v, "last_turn"); len(got) != 2 {
		t.Fatalf("expected 2 last_turn files, got %+v", got)
	}
	if got := filterChangesByScope(v, "staged"); len(got) != 2 {
		t.Fatalf("expected 2 staged files (M  and MM), got %+v", got)
	}
	if got := filterChangesByScope(v, "unstaged"); len(got) != 3 {
		t.Fatalf("expected 3 unstaged files ( M, MM, ??), got %+v", got)
	}
	if got := filterChangesByScope(v, "all"); len(got) != 4 {
		t.Fatalf("expected 4 total files, got %+v", got)
	}

	nodes := buildChangeTreeNodes(v.Changes, map[string]bool{}, "")
	if len(nodes) < 7 {
		t.Fatalf("expected nested folder + file nodes, got %d: %+v", len(nodes), nodes)
	}
	filtered := buildChangeTreeNodes(v.Changes, map[string]bool{}, "router")
	if len(filtered) != 1 || filtered[0].Path != "desktop/pi-sidecar/src/router.ts" {
		t.Fatalf("expected filter 'router' to match only router.ts, got %+v", filtered)
	}
}

func TestWorkChangesToolbarScopesJumpPopoverAndHideTree(t *testing.T) {
	r := newTestRig(t, "conversation")
	r.d.preferences.RightCollapsed = false
	r.d.preferences.WorkWidth = 640

	v := r.d.mainConversation()
	v.Items = append(v.Items,
		&model.FeedItem{ID: "u-last", Kind: "user", Text: "修复附件与标签页"},
		&model.FeedItem{ID: "t-e1", Kind: "tool", Name: "edit", Args: map[string]any{"path": "desktop/native/attachments.go"}},
		&model.FeedItem{ID: "t-e2", Kind: "tool", Name: "edit", Args: map[string]any{"path": "desktop/native/work_tabs.go"}},
		&model.FeedItem{ID: "t-e3", Kind: "tool", Name: "edit", Args: map[string]any{"path": "desktop/pi-sidecar/src/router.ts"}},
	)
	v.Changes = []model.Change{
		{Path: "desktop/native/attachments.go", Status: " M", Additions: 6, Deletions: 2},
		{Path: "desktop/native/work_tabs.go", Status: "M ", Additions: 14, Deletions: 3},
		{Path: "desktop/pi-sidecar/src/router.ts", Status: "MM", Additions: 36, Deletions: 11},
	}
	v.ChangesVersion++

	// Pre-populate diff cache with realistic diffs so headless render displays full diff stream immediately.
	sampleDiff := convertDiff(fixtureDiff())
	var rawBuf []byte
	for i, ln := range sampleDiff {
		if i > 0 {
			rawBuf = append(rawBuf, '\n')
		}
		if ln.Type == "add" || ln.Type == "remove" || ln.Type == "context" {
			rawBuf = append(rawBuf, ln.Text...)
		}
	}
	sampleStyled := highlight(string(rawBuf), ".go")
	v.ChangesDiffCache = map[string]*changeDiffEntry{}
	for _, sc := range []string{"last_turn", "all", "unstaged", "staged"} {
		for _, ch := range v.Changes {
			v.ChangesDiffCache[sc+"\x00"+ch.Path] = &changeDiffEntry{
				Version:   v.ChangesVersion,
				Scope:     sc,
				Loaded:    true,
				Raw:       fixtureDiff(),
				Lines:     sampleDiff,
				Styled:    sampleStyled,
				Additions: ch.Additions,
				Deletions: ch.Deletions,
			}
		}
	}

	r.d.openWorkKind("changes")
	r.ui.Frame()

	// Verify toolbar left scope switcher + right tree visible.
	for _, expected := range []string{"上一轮", "已更改的文件", "attachments.go", "router.ts"} {
		if !r.ui.HasText(expected) {
			t.Fatalf("changes panel missing %q", expected)
		}
	}

	outDir := os.Getenv("CAPTURE_CHANGES_PREVIEW")
	capture := func(name, theme string) {
		if outDir == "" {
			return
		}
		_ = os.MkdirAll(outDir, 0755)
		r.d.preferences.ReduceMotion = true
		r.d.preferences.Theme = theme
		r.ui.Frame()
		r.settle()
		f, err := os.Create(filepath.Join(outDir, name+"-"+theme+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, r.ui.Image()); err != nil {
			_ = f.Close()
			t.Fatal(err)
		}
		_ = f.Close()
		r.d.preferences.Theme = "light"
		r.ui.Frame()
		r.settle()
		r.d.preferences.ReduceMotion = false
		r.ui.Frame()
	}

	capture("changes-split", "light")
	capture("changes-split", "dark")

	r.d.workMaximized = true
	r.ui.Frame()
	capture("changes-fullview", "light")
	capture("changes-fullview", "dark")
	r.d.workMaximized = false
	r.ui.Frame()

	// 1. Switch scope via left scope dropdown ("上一轮" -> "已暂存").
	click(t, r.ui, "上一轮")
	r.ui.Frame()
	if r.d.ctxMenu == nil || len(r.d.ctxMenu.Items) != 4 {
		t.Fatalf("expected 4 scope options in left dropdown, got %+v", r.d.ctxMenu)
	}
	r.d.ctxMenu.Items[3].Run() // 已暂存
	r.d.ctxMenu = nil
	r.ui.Frame()
	if v.ChangesScope != "staged" {
		t.Fatalf("expected scope staged, got %q", v.ChangesScope)
	}
	if !r.ui.HasText("已暂存") {
		t.Fatal("toolbar should show 已暂存 after switching scope")
	}

	// Switch back to all for jump & options checks.
	v.ChangesScope = "all"
	r.ui.Frame()

	// 2. Open "变更选项" dropdown on the right.
	click(t, r.ui, "变更选项")
	r.ui.Frame()
	if r.d.ctxMenu == nil || len(r.d.ctxMenu.Items) < 5 {
		t.Fatalf("expected 变更选项 dropdown items, got %+v", r.d.ctxMenu)
	}
	r.d.ctxMenu = nil
	r.ui.Frame()

	// 3. Open "跳转到文件" popover, verify search input + jump to collapsed file.
	v.ChangesCollapsed["desktop/pi-sidecar/src/router.ts"] = true
	click(t, r.ui, "跳转到文件")
	r.ui.Frame()
	if !v.ChangesJumpOpen {
		t.Fatal("expected 跳转到文件 popover to open")
	}
	if _, ok := r.ui.Find("搜索变更文件"); !ok {
		t.Fatal("jump popover missing search input")
	}
	capture("changes-jump-popover", "light")
	capture("changes-jump-popover", "dark")

	// Clicking a file in jump popover closes popover, expands section, and selects it.
	click(t, r.ui, "跳转到 desktop/pi-sidecar/src/router.ts")
	r.ui.Frame()
	if v.ChangesJumpOpen {
		t.Fatal("jump popover should close after selecting a file")
	}
	if v.ChangesSelectedPath != "desktop/pi-sidecar/src/router.ts" {
		t.Fatalf("expected selected path router.ts, got %q", v.ChangesSelectedPath)
	}
	if v.ChangesCollapsed["desktop/pi-sidecar/src/router.ts"] {
		t.Fatal("jumping to a collapsed file should expand it")
	}

	// 4. Toggle "隐藏文件树" button on the far right.
	click(t, r.ui, "隐藏文件树")
	r.ui.Frame()
	if !v.ChangesTreeHidden {
		t.Fatal("expected ChangesTreeHidden=true after clicking 隐藏文件树")
	}
	if r.ui.HasText("已更改的文件") {
		t.Fatal("right file tree should be hidden when ChangesTreeHidden=true")
	}
	click(t, r.ui, "显示文件树")
	r.ui.Frame()
	if v.ChangesTreeHidden {
		t.Fatal("expected ChangesTreeHidden=false after clicking 显示文件树")
	}
	if !r.ui.HasText("已更改的文件") {
		t.Fatal("right file tree should reappear after clicking 显示文件树")
	}
}
