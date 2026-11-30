package main

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"minicode.desktop/internal/model"
)

func TestBuildWorkspaceTreeGroupingStabilityAndSearch(t *testing.T) {
	sessions := []model.Session{
		{ID: "s1", Workspace: `C:\Projects\SSHUI`, Title: "排查启动缓慢"},
		{ID: "s2", Workspace: `C:\Projects\SSHUI\`, Title: "审计并清理遗留代码"},
		{ID: "s3", Workspace: `C:\Projects\frpc-desktop`, Title: "用 MyGo 重构项目"},
		{ID: "s4", Workspace: `C:\Projects\SSHUI`, Title: "置顶任务", Pinned: true},
		{ID: "s5", Workspace: "", Title: "未绑定工作区的会话"},
	}
	recent := []string{`C:\Projects\SwiftSSH Client`, `C:\Projects\frpc-desktop`}

	// Selecting an existing project (frpc-desktop) must not reorder SSHUI below it.
	tree := buildWorkspaceTree(sessions, `C:\Projects\frpc-desktop`, recent, "", nil, "", nil)
	if len(tree.Pinned) != 1 || tree.Pinned[0].ID != "s4" {
		t.Fatalf("expected 1 pinned session, got %+v", tree.Pinned)
	}
	if len(tree.Unassigned) != 1 || tree.Unassigned[0].ID != "s5" {
		t.Fatalf("expected 1 unassigned session, got %+v", tree.Unassigned)
	}
	if len(tree.Projects) != 3 {
		t.Fatalf("expected 3 projects (SSHUI, frpc-desktop, SwiftSSH Client), got %d: %+v", len(tree.Projects), tree.Projects)
	}
	if basename(tree.Projects[0].Root) != "SSHUI" || len(tree.Projects[0].Sessions) != 2 {
		t.Fatalf("expected SSHUI first with 2 merged sessions, got %+v", tree.Projects[0])
	}
	if basename(tree.Projects[1].Root) != "frpc-desktop" || len(tree.Projects[1].Sessions) != 1 {
		t.Fatalf("expected frpc-desktop second with 1 session, got %+v", tree.Projects[1])
	}
	if basename(tree.Projects[2].Root) != "SwiftSSH Client" || len(tree.Projects[2].Sessions) != 0 {
		t.Fatalf("expected empty recent workspace third, got %+v", tree.Projects[2])
	}

	// Brand-new empty workspace explicitly opened via dialog surfaces at top.
	treeNew := buildWorkspaceTree(sessions, `C:\Projects\NewApp`, recent, `C:\Projects\NewApp`, nil, "", nil)
	if len(treeNew.Projects) != 4 || basename(treeNew.Projects[0].Root) != "NewApp" {
		t.Fatalf("expected newly opened empty workspace at top, got %+v", treeNew.Projects)
	}

	// Hidden workspace (even one with sessions) is excluded from projects and pins.
	hidden := map[string]bool{workspaceKey(`C:\Projects\SSHUI`): true}
	treeHidden := buildWorkspaceTree(sessions, `C:\Projects\SSHUI`, recent, "", hidden, "", nil)
	if len(treeHidden.Projects) != 2 || len(treeHidden.Pinned) != 0 {
		t.Fatalf("expected hidden workspace and its sessions excluded, got projects=%+v pinned=%+v", treeHidden.Projects, treeHidden.Pinned)
	}

	// Search filters projects by workspace name or session title.
	treeSearch := buildWorkspaceTree(sessions, "", recent, "", nil, "MyGo", nil)
	if len(treeSearch.Projects) != 1 || basename(treeSearch.Projects[0].Root) != "frpc-desktop" {
		t.Fatalf("expected only frpc-desktop for query 'MyGo', got %+v", treeSearch.Projects)
	}
	treeProjectSearch := buildWorkspaceTree(sessions, "", recent, "", nil, "SwiftSSH", nil)
	if len(treeProjectSearch.Projects) != 1 || basename(treeProjectSearch.Projects[0].Root) != "SwiftSSH Client" {
		t.Fatalf("expected empty workspace matched by folder name, got %+v", treeProjectSearch.Projects)
	}
}

func TestSidebarWorkspaceTreeRenderAndExpandMore(t *testing.T) {
	r := newTestRig(t, "home")
	projA := filepath.Join(t.TempDir(), "SSHUI")
	projB := filepath.Join(t.TempDir(), "frpc-desktop")
	r.d.workspaceExists[workspaceKey(projA)] = true
	r.d.workspaceExists[workspaceKey(projB)] = true

	var sessions []model.Session
	for i := 1; i <= 7; i++ {
		sessions = append(sessions, model.Session{
			ID:        fmt.Sprintf("a-%d", i),
			Workspace: projA,
			Title:     fmt.Sprintf("SSHUI 对话 %d", i),
		})
	}
	sessions = append(sessions, model.Session{
		ID:        "b-1",
		Workspace: projB,
		Title:     "用 MyGo 重构项目",
	})
	r.d.sessions = sessions
	r.d.recent = []string{filepath.Join(t.TempDir(), "SwiftSSH Client"), filepath.Join(t.TempDir(), "missing-project")}
	r.d.workspaceExists[workspaceKey(r.d.recent[0])] = true
	r.d.workspaceExists[workspaceKey(r.d.recent[1])] = false
	r.d.current().Workspace = projA
	r.d.current().SessionID = ""
	r.d.preferences.RightCollapsed = true
	r.ui.Frame()

	if outDir := os.Getenv("CAPTURE_SIDEBAR_PREVIEW"); outDir != "" {
		_ = os.MkdirAll(outDir, 0755)
		r.d.preferences.ReduceMotion = true
		for _, theme := range []string{"light", "dark"} {
			r.d.preferences.Theme = theme
			r.ui.Frame()
			r.settle()
			f, err := os.Create(filepath.Join(outDir, "sidebar-"+theme+".png"))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, r.ui.Image()); err != nil {
				_ = f.Close()
				t.Fatal(err)
			}
			_ = f.Close()
		}
		r.d.preferences.ReduceMotion = false
		r.d.preferences.Theme = "light"
		r.ui.Frame()
	}

	if !r.ui.HasText("项目") || !r.ui.HasText("SSHUI") || !r.ui.HasText("frpc-desktop") {
		t.Fatal("expected Projects heading and workspace folder rows in sidebar")
	}
	if !r.ui.HasText("SSHUI 对话 1") || !r.ui.HasText("SSHUI 对话 5") {
		t.Fatal("expected first 5 sessions visible under SSHUI")
	}
	if r.ui.HasText("SSHUI 对话 6") {
		t.Fatal("6th session should be hidden behind '展开显示' by default")
	}
	if !r.ui.HasText("展开显示") {
		t.Fatal("expected '展开显示' toggle when project has more than 5 sessions")
	}

	// Clicking '展开显示' reveals the remaining sessions and switches to '收起'.
	click(t, r.ui, "展开显示")
	r.ui.Frame()
	if !r.ui.HasText("SSHUI 对话 6") || !r.ui.HasText("SSHUI 对话 7") || !r.ui.HasText("收起") {
		t.Fatal("expected remaining sessions and '收起' button after clicking '展开显示'")
	}

	// Clicking another workspace switches active workspace draft to that project.
	click(t, r.ui, "frpc-desktop")
	r.ui.Frame()
	if !samePath(r.d.current().Workspace, projB) {
		t.Fatalf("expected active workspace %q, got %q", projB, r.d.current().Workspace)
	}
	if r.d.current().SessionID != "" {
		t.Fatalf("expected draft session after clicking project folder, got %q", r.d.current().SessionID)
	}
}

func TestCustomContextMenuWorkspaceRemovalAndSessionRename(t *testing.T) {
	r := newTestRig(t, "home")
	projA := filepath.Join(t.TempDir(), "Desktop")
	projB := filepath.Join(t.TempDir(), "Logic")
	r.d.workspaceExists[workspaceKey(projA)] = true
	r.d.workspaceExists[workspaceKey(projB)] = true
	sessions := []model.Session{
		{ID: "s-1", Workspace: projA, Title: "旧标题"},
		{ID: "s-2", Workspace: projB, Title: "保留对话"},
	}
	r.d.sessions = sessions
	r.d.client.(*fixtureClient).Sessions = sessions
	r.d.current().Workspace = projA
	r.d.current().SessionID = ""
	r.d.preferences.RightCollapsed = true
	r.ui.Frame()

	// Right-clicking a session opens custom floating context menu (not native OS menu).
	if err := r.ui.RightClick("旧标题"); err != nil {
		t.Fatalf("right-click session failed: %v", err)
	}
	r.ui.Frame()
	if r.d.ctxMenu == nil || !r.ui.HasText("重命名") || !r.ui.HasText("删除任务") {
		t.Fatalf("expected custom session context menu to open, ctxMenu=%+v", r.d.ctxMenu)
	}

	// Clicking '重命名' opens the rename dialog and submits the new title.
	click(t, r.ui, "重命名")
	r.ui.Frame()
	if r.d.modal != "rename" || !r.ui.HasText("重命名对话") {
		t.Fatalf("expected rename dialog to open, modal=%q", r.d.modal)
	}
	r.d.renameText = "新对话标题"
	r.ui.Frame()
	click(t, r.ui, "保存")
	r.ui.Frame()
	if r.d.modal != "" || !r.ui.HasText("新对话标题") {
		t.Fatalf("expected renamed session title in sidebar, modal=%q sessions=%+v", r.d.modal, r.d.sessions)
	}

	// Right-clicking a project with sessions shows custom menu with '从列表移除'.
	if err := r.ui.RightClick("Desktop"); err != nil {
		t.Fatalf("right-click project failed: %v", err)
	}
	r.ui.Frame()
	if r.d.ctxMenu == nil || !r.ui.HasText("在此工作区新建对话") || !r.ui.HasText("从列表移除") {
		t.Fatalf("expected custom project context menu with remove option, ctxMenu=%+v", r.d.ctxMenu)
	}

	if outDir := os.Getenv("CAPTURE_CTXMENU_PREVIEW"); outDir != "" {
		_ = os.MkdirAll(outDir, 0755)
		r.d.preferences.ReduceMotion = true
		for _, theme := range []string{"light", "dark"} {
			r.d.preferences.Theme = theme
			r.ui.Frame()
			r.settle()
			f, err := os.Create(filepath.Join(outDir, "ctxmenu-"+theme+".png"))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, r.ui.Image()); err != nil {
				_ = f.Close()
				t.Fatal(err)
			}
			_ = f.Close()
		}
		r.d.preferences.ReduceMotion = false
		r.d.preferences.Theme = "light"
		r.ui.Frame()
	}

	// Clicking '从列表移除' removes the workspace (even with sessions) and switches to Logic.
	click(t, r.ui, "从列表移除")
	r.ui.Frame()
	if !r.d.hiddenWorkspaces[workspaceKey(projA)] {
		t.Fatal("expected removed workspace to be recorded in hiddenWorkspaces")
	}
	if r.ui.HasText("新对话标题") {
		t.Fatal("expected sessions of removed workspace to disappear from sidebar and recent tasks")
	}
	if !samePath(r.d.current().Workspace, projB) {
		t.Fatalf("expected active workspace to fall back to %q, got %q", projB, r.d.current().Workspace)
	}
	// Clear the confirmation toast and verify 'Desktop' is completely gone from the UI.
	r.d.toasts = nil
	r.ui.Frame()
	if _, ok := r.ui.Find("Desktop"); ok {
		t.Fatal("expected removed workspace 'Desktop' to disappear from sidebar and welcome view")
	}
}
