package main

import (
	"context"
	"encoding/json"
	"fmt"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"pi.desktop/internal/bridge"
	"pi.desktop/internal/model"
)

func TestPowerShellUsesCommandPresentation(t *testing.T) {
	meta, ok := toolNames["powershell"]
	if !ok || meta.Icon != "SquareTerminal" {
		t.Fatalf("PowerShell must use the terminal presentation: %+v", meta)
	}
}

func TestFeedToolOperationsTimelineAndShellCard(t *testing.T) {
	r := newTestRig(t, "home")
	v := r.d.current()
	now := time.Now()
	v.SessionID = "feed-ops"
	v.State.SessionID = "feed-ops"
	v.Items = []*model.FeedItem{
		{ID: "r1", Kind: "reasoning", Text: "检查粘贴路径并定位剪切板处理逻辑。", StartedAt: now.Add(-13*time.Minute - 5*time.Second), EndedAt: now},
		{ID: "a0", Kind: "assistant", Text: "我会沿着 AI 输入框的图片粘贴流程查，先用本地剪贴板图片复现。"},
		{ID: "t1", Kind: "tool", Name: "bash", Args: map[string]any{"command": "git status --short --branch; go test ./internal/model"}, Output: "## main\n M desktop/native/feed.go\n M desktop/native/theme.go\nok\tpi.desktop/internal/model\t0.42s", Success: true},
		{ID: "t2", Kind: "tool", Name: "bash", Args: map[string]any{"command": "Get-Content -LiteralPath desktop/native/feed.go | Select-Object -First 120"}, Output: "package main", Success: true},
		{ID: "t3", Kind: "tool", Name: "grep", Args: map[string]any{"pattern": "clipboard image paste", "path": "desktop/native"}, Output: "desktop/native/composer.go:180: OnPaste", Success: true},
		{ID: "t4", Kind: "tool", Name: "read", Args: map[string]any{"path": "desktop/native/composer.go"}, Output: "line1\nline2\nline3\nline4", Success: true},
		{ID: "t5", Kind: "tool", Name: "write", Args: map[string]any{"path": "paste-probe.ps1", "content": "Write-Host 'probe'\nGet-Clipboard -Format Image\n"}, Output: "Applied change to paste-probe.ps1", Success: true},
	}
	v.rebuildRows()
	r.d.preferences.RightCollapsed = true
	r.ui.Frame()

	// Intermediate steps are collapsed by default into a single duration toggle.
	if !r.ui.HasText("用时 13 分 5 秒") {
		t.Fatal("compact turn duration missing")
	}
	if r.ui.HasText("我会沿着 AI 输入框的图片粘贴流程查") || r.ui.HasText("Shell") || r.ui.HasText("已创建 paste-probe.ps1") {
		t.Fatal("intermediate narration or tool details must be collapsed by default")
	}

	// Expanding the process toggle reveals commentary and the tool summary group.
	v.Open["process-"+v.Rows[0].ID] = true
	r.ui.Frame()
	if !r.ui.HasText("我会沿着 AI 输入框的图片粘贴流程查") || !r.ui.HasText("编辑了文件、查看了文件、运行了命令、搜索了代码") {
		t.Fatal("expanded process missing interim commentary or tool summary")
	}

	// Expanding the nested tool group and shell step reveals command output and diff rows.
	v.Open["group-t1"] = true
	v.Open["tool-t1"] = true
	r.ui.Frame()

	if !r.ui.HasText("Shell") || !r.ui.HasText("成功") {
		t.Fatal("expanded shell card missing header or status")
	}
	if !r.ui.HasText("已创建 paste-probe.ps1") {
		t.Fatal("write tool row missing")
	}

	if outDir := os.Getenv("CAPTURE_FEED_PREVIEW"); outDir != "" {
		_ = os.MkdirAll(outDir, 0755)
		r.d.preferences.ReduceMotion = true
		for _, theme := range []string{"light", "dark"} {
			r.d.preferences.Theme = theme
			r.ui.Frame()
			r.settle()
			f, err := os.Create(filepath.Join(outDir, "feed-ops-"+theme+".png"))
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
}

func TestComposerDockBackdropHidesUnderlyingContent(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			d := newDesktop(func(fn func()) { fn() })
			p := colors(theme == "dark")
			probe := color.RGBA{R: 220, G: 20, B: 100, A: 255}
			tester := ui.NewTester(func(c *ui.Context) {
				// Use a solid underlay so every sampled pixel would show through a transparent dock.
				c.Root().Background(ui.RGB(probe.R, probe.G, probe.B)).Children(func() {
					ui.Column(c).Fill().Children(func() { d.conversationBody(c, p) })
				})
			}, 1400, 480)
			tester.Frame()
			input, ok := tester.Find("任务输入")
			if !ok || input.X < 60 {
				t.Fatalf("need a visible composer with room beside it, got %+v", input)
			}
			img := tester.Image()
			x := int(input.X) - 60
			if got := img.RGBAAt(x, int(input.Y)-90); got != probe {
				t.Fatalf("probe is not visible above the dock: got %+v", got)
			}
			want := color.RGBA{R: p.Main.R, G: p.Main.G, B: p.Main.B, A: p.Main.A}
			if got := img.RGBAAt(x, int(input.Y+input.H/2)); got != want {
				t.Fatalf("dock does not hide the surface beneath it: got %+v, want %+v", got, want)
			}
		})
	}
}

func TestComposerDockBackdropOpaqueOverScrolledFeed(t *testing.T) {
	r := newTestRig(t, "conversation")
	v := r.d.current()
	r.d.preferences.RightCollapsed = true
	r.d.preferences.ReduceMotion = true

	var long strings.Builder
	long.WriteString("### 输出内容\n\n")
	for i := 1; i <= 50; i++ {
		long.WriteString("- 密集列表条目：用于验证滚动时底部渐变过渡与输入框/状态栏底部完全不透明遮挡效果。\n")
	}
	long.WriteString("\n结尾一段正文，用于验证最后一条消息滚到底部时不会被底部输入框遮挡。\n")
	v.Items = []*model.FeedItem{
		{ID: "u1", Kind: "user", Text: "查看长列表在输入框底部的遮罩表现"},
		{ID: "a1", Kind: "assistant", Text: long.String()},
	}
	v.rebuildRows()
	r.ui.Frame()
	v.List.HoldPlace()
	v.List.ScrollTo(0, ui.Start)
	r.ui.Frame()
	r.settle()

	outDir := os.Getenv("CAPTURE_FEED_PREVIEW")
	for _, tc := range []struct {
		theme string
		want  color.RGBA
	}{
		{theme: "light", want: color.RGBA{R: 255, G: 255, B: 255, A: 255}},
		{theme: "dark", want: color.RGBA{R: 24, G: 24, B: 24, A: 255}},
	} {
		r.d.preferences.Theme = tc.theme
		r.ui.Frame()
		r.settle()
		if outDir != "" {
			_ = os.MkdirAll(outDir, 0755)
			f, err := os.Create(filepath.Join(outDir, "composer-dock-"+tc.theme+".png"))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, r.ui.Image()); err != nil {
				_ = f.Close()
				t.Fatal(err)
			}
			_ = f.Close()
		}

		// Sample the solid bottom padding margin directly below composerFoot:
		// every pixel beneath the footer controls must equal pure p.Main without bleed-through.
		img := r.ui.Image()
		bounds := img.Bounds()
		yBottom := bounds.Max.Y - 11 // 3px above the 8px bottom shell border -> inside composer 10px bottom padding
		for x := bounds.Min.X + 420; x < bounds.Max.X-120; x += 24 {
			c := color.RGBAModel.Convert(img.At(x, yBottom)).(color.RGBA)
			if c != tc.want {
				t.Fatalf("%s theme scrolled feed leaked into bottom dock padding at (%d,%d): got rgba=%+v want=%+v", tc.theme, x, yBottom, c, tc.want)
			}
		}
	}
}

func TestPendingToolsDoNotAutoExpandAndCollapse(t *testing.T) {
	r := newTestRig(t, "home")
	v := r.d.current()
	r.d.preferences.RightCollapsed = true
	v.SessionID = "pending-tools"
	v.State.SessionID = "pending-tools"
	v.Items = []*model.FeedItem{
		{ID: "b1", Kind: "tool", Name: "bash", Pending: true, Args: map[string]any{"command": "echo first"}, Output: "first-out"},
		{ID: "b2", Kind: "tool", Name: "bash", Pending: true, Args: map[string]any{"command": "echo second"}, Output: "second-out"},
	}
	v.rebuildRows()
	r.ui.Frame()

	if !r.ui.HasText("正在运行命令") || r.ui.HasText("Shell") || r.ui.HasText("echo first") {
		t.Fatal("pending tool group or shell step auto-expanded without ExpandTools")
	}

	click(t, r.ui, "正在运行命令")
	if !r.ui.HasText("echo first") || r.ui.HasText("Shell") {
		t.Fatal("tool group did not expand or individual shell auto-expanded")
	}

	click(t, r.ui, "运行 echo first")
	if !r.ui.HasText("Shell") {
		t.Fatal("pending shell step could not be expanded manually")
	}

	v.Items[0].Pending, v.Items[0].Success = false, true
	v.Items[1].Pending, v.Items[1].Success = false, true
	v.rebuildRows()
	r.ui.Frame()
	if !r.ui.HasText("运行了命令") || !r.ui.HasText("Shell") {
		t.Fatal("manually expanded tool group or shell step collapsed on completion")
	}
}

func TestInlinePromptEditReplacesRegenerateAndRewindsOnSubmit(t *testing.T) {
	r := newTestRig(t, "home")
	r.d.preferences.Theme = "light"
	r.d.preferences.RightCollapsed = true
	v := r.d.current()
	v.Workspace = t.TempDir()
	v.SessionID = "sess-edit-1"
	v.State.SessionID = "sess-edit-1"

	type rpcCall struct {
		Method string
		Params map[string]any
	}
	var callsMu sync.Mutex
	var calls []rpcCall
	navigationDone := make(chan struct{})
	finishNavigation := sync.OnceFunc(func() { close(navigationDone) })
	defer finishNavigation()
	r.d.client = fakeRequester(func(_ context.Context, method string, params any, target any) error {
		m, _ := params.(map[string]any)
		callsMu.Lock()
		calls = append(calls, rpcCall{Method: method, Params: m})
		callsMu.Unlock()
		var payload any
		switch method {
		case "navigateTree":
			<-navigationDone
			payload = map[string]any{
				"cancelled":  false,
				"leafId":     "e1",
				"editorText": "",
				"state":      v.State,
			}
		case "sendPrompt":
			payload = map[string]any{
				"sessionId": "sess-edit-1",
				"runId":     "run-edit-1",
			}
		default:
			payload = map[string]any{"ok": true}
		}
		if target != nil {
			raw, _ := json.Marshal(payload)
			return json.Unmarshal(raw, target)
		}
		return nil
	})

	pdfAtt := model.Attachment{
		AssetID: strings.Repeat("a", 64),
		Kind:    "pdf",
		Name:    "spec.pdf",
		MIME:    "application/pdf",
		Size:    512,
	}
	v.Items = []*model.FeedItem{
		{ID: "u1", Kind: "user", EntryID: "e1", Text: "first prompt"},
		{ID: "a1", Kind: "assistant", Text: "first reply"},
		{ID: "u2", Kind: "user", EntryID: "e2", Text: "second prompt", Attachments: []model.Attachment{pdfAtt}},
		{ID: "a2", Kind: "assistant", Text: "second reply"},
	}
	v.HistoryCount = len(v.Items)
	v.rebuildRows()
	r.ui.Frame()

	// Regenerate button and old Edit-and-resend label must be removed.
	if _, ok := r.ui.Find("重新生成"); ok {
		t.Fatal("unexpected 重新生成 button still present on assistant message")
	}
	if _, ok := r.ui.Find("编辑并重新发送"); ok {
		t.Fatal("unexpected legacy 编辑并重新发送 label still present")
	}

	collectEditButtons := func() []ui.Rect {
		var rects []ui.Rect
		for _, info := range r.ui.AccessAll() {
			if info.Name == "编辑" && info.Description == "编辑" && info.Bounds.W > 0 {
				rects = append(rects, info.Bounds)
			}
		}
		sort.Slice(rects, func(i, j int) bool { return rects[i].Y < rects[j].Y })
		return rects
	}

	editBtns := collectEditButtons()
	if len(editBtns) != 2 {
		t.Fatalf("expected 2 编辑 buttons (one per user message), got %d", len(editBtns))
	}
	u2Edit := editBtns[1]
	r.ui.Move(u2Edit.X+u2Edit.W/2, u2Edit.Y+u2Edit.H/2)
	r.ui.ClickAt(u2Edit.X+u2Edit.W/2, u2Edit.Y+u2Edit.H/2)

	if v.EditingItemID != "u2" || v.EditingEntryID != "e2" || v.EditingDraft != "second prompt" || len(v.EditingAttachments) != 1 {
		t.Fatalf("expected inline edit state populated for u2, got id=%q entry=%q draft=%q att=%d",
			v.EditingItemID, v.EditingEntryID, v.EditingDraft, len(v.EditingAttachments))
	}
	if _, ok := r.ui.Find("编辑提示词"); !ok {
		t.Fatal("inline prompt editor TextArea did not render")
	}
	if _, ok := r.ui.Find("取消"); !ok {
		t.Fatal("inline prompt editor 取消 button missing")
	}
	if _, ok := r.ui.Find("发送"); !ok {
		t.Fatal("inline prompt editor 发送 button missing")
	}

	if outDir := os.Getenv("PI_TEST_SCREENSHOTS"); outDir != "" {
		_ = os.MkdirAll(outDir, 0755)
		for _, theme := range []string{"light", "dark"} {
			r.d.preferences.Theme = theme
			r.ui.Frame()
			r.ui.Advance(250 * time.Millisecond)
			r.ui.Frame()
			f, err := os.Create(filepath.Join(outDir, "inline-edit-"+theme+".png"))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, r.ui.Image()); err != nil {
				_ = f.Close()
				t.Fatal(err)
			}
			_ = f.Close()
		}
		r.d.preferences.Theme = "light"
		r.ui.Frame()
		r.ui.Advance(250 * time.Millisecond)
		r.ui.Frame()
	}

	// Verify typing/backspace and Escape inside the focused inline editor work without UI handle panics.
	r.ui.Type("!")
	r.ui.Key(0, ui.KeyBackspace)
	if v.EditingDraft != "second prompt" {
		t.Fatalf("expected inline draft unchanged after type+backspace, got %q", v.EditingDraft)
	}

	// Removing attachment in inline edit must not mutate u2.Attachments if user cancels.
	click(t, r.ui, "移除附件 spec.pdf")
	if len(v.EditingAttachments) != 0 {
		t.Fatalf("expected EditingAttachments empty after removal, got %d", len(v.EditingAttachments))
	}
	r.ui.Key(0, ui.KeyEscape)
	if v.EditingItemID != "" || len(v.Items) != 4 || len(v.Items[2].Attachments) != 1 {
		t.Fatalf("Escape must restore prompt card without mutating items: editing=%q items=%d att=%d",
			v.EditingItemID, len(v.Items), len(v.Items[2].Attachments))
	}
	// Clicking 编辑 again then clicking 取消 must also restore cleanly.
	editBtns = collectEditButtons()
	u2Edit = editBtns[1]
	r.ui.ClickAt(u2Edit.X+u2Edit.W/2, u2Edit.Y+u2Edit.H/2)
	click(t, r.ui, "取消")
	if v.EditingItemID != "" {
		t.Fatalf("取消 button must exit inline edit, got %q", v.EditingItemID)
	}
	callsMu.Lock()
	if len(calls) != 0 {
		callsMu.Unlock()
		t.Fatalf("cancel must not invoke any RPCs, got %+v", calls)
	}
	callsMu.Unlock()

	// Re-open inline editor on u2, update text while preserving spec.pdf, and submit.
	editBtns = collectEditButtons()
	u2Edit = editBtns[1]
	r.ui.ClickAt(u2Edit.X+u2Edit.W/2, u2Edit.Y+u2Edit.H/2)
	v.EditingDraft = "edited second prompt"
	r.ui.Frame()
	click(t, r.ui, "发送")
	v.Draft = "queued draft"
	r.ui.Frame()
	if send, ok := r.ui.Access("发送任务"); !ok || !send.Disabled {
		t.Fatal("ordinary send must be disabled while the edit rewinds")
	}
	r.d.submit()
	if v.Busy || v.Draft != "queued draft" {
		t.Fatalf("normal send ran during rewind: busy=%v draft=%q", v.Busy, v.Draft)
	}
	finishNavigation()
	r.settle()
	if v.Draft != "queued draft" {
		t.Fatalf("edit resend overwrote the normal draft: %q", v.Draft)
	}

	callsMu.Lock()
	recorded := append([]rpcCall(nil), calls...)
	callsMu.Unlock()
	var sawNavigate, sawSend int
	for i, c := range recorded {
		if c.Method == "navigateTree" {
			sawNavigate = i + 1
			if c.Params["entryId"] != "e2" || c.Params["summarize"] != false {
				t.Fatalf("unexpected navigateTree params: %+v", c.Params)
			}
		}
		if c.Method == "sendPrompt" {
			sawSend = i + 1
			if c.Params["text"] != "edited second prompt" {
				t.Fatalf("expected edited text in sendPrompt, got %+v", c.Params)
			}
		}
	}
	if sawNavigate == 0 || sawSend == 0 || sawNavigate > sawSend {
		t.Fatalf("expected navigateTree before sendPrompt, got calls=%+v", recorded)
	}
	if v.EditingItemID != "" {
		t.Fatalf("expected inline editing cleared after submit, got %q", v.EditingItemID)
	}
	// v.Items must now be [u1, a1, edited user, thinking].
	if len(v.Items) < 3 || v.Items[0].Text != "first prompt" || v.Items[1].Text != "first reply" || v.Items[2].Text != "edited second prompt" {
		t.Fatalf("unexpected feed items after edit rewind & resend: %+v", v.Items)
	}
	for _, it := range v.Items {
		if it.Text == "second prompt" || it.Text == "second reply" {
			t.Fatalf("old turn 2 item still present after rewind: %+v", it)
		}
	}

	// Verify the live user_entry event populates EntryID on the resent Go user item.
	userEntryPayload, _ := json.Marshal(map[string]any{
		"seq":  1,
		"type": "user_entry",
		"data": map[string]any{
			"item_id":  v.Items[2].ID,
			"entry_id": "e2-new",
		},
	})
	r.d.handleEvent(bridge.Event{
		Event:     "agent_event",
		ClientKey: v.Key,
		Item:      userEntryPayload,
	})
	r.settle()
	if v.Items[0].EntryID != "e1" || v.Items[2].EntryID != "e2-new" {
		t.Fatalf("expected user_entry event to sync EntryID onto resent user item: item0=%q item2=%q",
			v.Items[0].EntryID, v.Items[2].EntryID)
	}
}

func TestTurnIntermediateProcessCollapsedByDefaultLikeChatGPT(t *testing.T) {
	r := newTestRig(t, "home")
	r.d.preferences.Theme = "light"
	r.d.preferences.RightCollapsed = true
	v := r.d.current()
	now := time.Now()
	start := now.Add(-8*time.Minute - 8*time.Second)

	v.Items = []*model.FeedItem{
		{ID: "u1", Kind: "user", EntryID: "e1", Text: "修复超限附件落盘与临时文件清理"},
		{ID: "a-mid-1", Kind: "assistant", Text: "我会用 `test-value` 的方式补两条回归测试，验证超限附件不落盘、截图导入成功后原始临时文件会清理。"},
		{ID: "t1", Kind: "tool", Name: "bash", Args: map[string]any{"command": "go test -run TestAttachmentLimits ./..."}, Output: "ok", Success: true},
		{ID: "a-mid-2", Kind: "assistant", Text: "我会让 `Sidecar` 在写副本前按当前草稿校验整批附件的数量和大小。"},
		{ID: "t2", Kind: "tool", Name: "edit", Args: map[string]any{"path": "desktop/pi-sidecar/src/router.ts", "old_text": "a", "new_text": "b"}, Output: "ok", Success: true},
		{ID: "t3", Kind: "tool", Name: "bash", Args: map[string]any{"command": "npm --prefix desktop/pi-sidecar run build"}, Output: "ok", Success: true},
		{ID: "a-final", Kind: "assistant", Text: "已完成修复：超限批次不再落盘，截图导入后也会自动清理临时文件。"},
		{ID: "sum-1", Kind: "summary", Text: "3", StartedAt: start, EndedAt: now, Success: true},
	}
	v.rebuildRows()
	r.ui.Frame()

	// Default collapsed state: duration header and final response are visible;
	// intermediate narration, tool calls, and redundant summary divider stay folded.
	if !r.ui.HasText("用时 8 分 8 秒") {
		t.Fatal("expected ChatGPT-style collapsed duration toggle '用时 8 分 8 秒'")
	}
	if !r.ui.HasText("已完成修复：超限批次不再落盘") {
		t.Fatal("final assistant reply must stay visible when intermediate process is collapsed")
	}
	if r.ui.HasText("我会用") || r.ui.HasText("编辑了文件、运行了命令") || r.ui.HasText("已完成 ·") {
		t.Fatal("intermediate process items or redundant summary bar must be hidden when collapsed")
	}

	if outDir := os.Getenv("CAPTURE_FEED_PREVIEW"); outDir != "" {
		_ = os.MkdirAll(outDir, 0755)
		save := func(name string) {
			r.ui.Frame()
			r.settle()
			f, err := os.Create(filepath.Join(outDir, name))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, r.ui.Image()); err != nil {
				_ = f.Close()
				t.Fatal(err)
			}
			_ = f.Close()
		}
		save("chatgpt-process-collapsed-light.png")
		click(t, r.ui, "用时 8 分 8 秒")
		save("chatgpt-process-expanded-light.png")
		r.d.preferences.Theme = "dark"
		r.ui.Advance(250 * time.Millisecond)
		save("chatgpt-process-expanded-dark.png")
		r.d.preferences.Theme = "light"
		r.ui.Advance(250 * time.Millisecond)
		r.ui.Frame()
	} else {
		click(t, r.ui, "用时 8 分 8 秒")
	}

	// Expanded state: intermediate narrations + grouped tool rows are visible.
	if !r.ui.HasText("我会用") || !r.ui.HasText("编辑了文件、运行了命令") {
		t.Fatal("expanded process did not reveal interim narration and merged tool group")
	}
	if !r.ui.HasText("已完成修复：超限批次不再落盘") {
		t.Fatal("final assistant reply disappeared after expanding process")
	}

	// Clicking toggle again collapses it cleanly.
	click(t, r.ui, "用时 8 分 8 秒")
	if r.ui.HasText("我会用") {
		t.Fatal("second click did not collapse intermediate process")
	}

	// Pending interactive approvals must NEVER be hidden inside a collapsed process row.
	v.Items = []*model.FeedItem{
		{ID: "u-live", Kind: "user", Text: "检查权限卡不被折叠"},
		{ID: "a-pre", Kind: "assistant", Text: "先执行检查脚本。"},
		{ID: "t-pending", Kind: "tool", Name: "bash", Pending: true, Args: map[string]any{"command": "rm -rf ./tmp"}},
		{ID: "app-1", Kind: "approval", Name: "bash", ApprovalID: "appr-1", Args: map[string]any{"command": "rm -rf ./tmp"}},
	}
	v.rebuildRows()
	r.ui.Frame()
	if !r.ui.HasText("正在运行命令") || !r.ui.HasText("允许 Pi 运行这条命令吗？") {
		t.Fatalf("pending approval must remain visible outside collapsed process: texts=%v", r.ui.Texts())
	}
}

func TestExpandedProcessFoldsLongThoughtsAndKeepsShortLines(t *testing.T) {
	r := newTestRig(t, "home")
	r.d.preferences.Theme = "light"
	r.d.preferences.RightCollapsed = true
	v := r.d.current()
	now := time.Now()

	v.Items = []*model.FeedItem{
		{ID: "u1", Kind: "user", Text: "查看项目结构并检查类型错误"},
		{ID: "r-long", Kind: "reasoning", Text: "需要先梳理仓库目录。\n1. 检查前后端依赖。\n2. 检查路由和构建脚本。\n3. 汇总潜在清理项。", StartedAt: now.Add(-20 * time.Second), EndedAt: now.Add(-15 * time.Second)},
		{ID: "a-short", Kind: "assistant", Text: "Let me run typecheck and tests."},
		{ID: "t1", Kind: "tool", Name: "bash", Args: map[string]any{"command": "npm run typecheck"}, Output: "ok", Success: true},
		{ID: "a-long", Kind: "assistant", Text: "Let me note observations:\n1. functions/api empty dir leftover.\n2. sub/ contains sample fixtures.\n3. AbortSignal.timeout(15000) check."},
		{ID: "a-final", Kind: "assistant", Text: "已完成代码库检查，详见总结。"},
		{ID: "sum-1", Kind: "summary", Text: "1", StartedAt: now.Add(-20 * time.Second), EndedAt: now, Success: true},
	}
	v.rebuildRows()
	r.ui.Frame()
	click(t, r.ui, "用时 20 秒")

	// Short single-line note must render inline; long multi-line reasoning and notes must fold to 1 line each.
	if !r.ui.HasText("Let me run typecheck and tests.") {
		t.Fatal("short single-line commentary was hidden")
	}
	if !r.ui.HasText("需要先梳理仓库目录。") || !r.ui.HasText("4 行") || r.ui.HasText("3. 汇总潜在清理项。") {
		t.Fatalf("long reasoning was not folded to a single preview line: texts=%v", r.ui.Texts())
	}
	if !r.ui.HasText("Let me note observations:") || r.ui.HasText("AbortSignal.timeout(15000) check.") {
		t.Fatalf("long intermediate note was not folded to a single preview line: texts=%v", r.ui.Texts())
	}

	if outDir := os.Getenv("CAPTURE_FEED_PREVIEW"); outDir != "" {
		_ = os.MkdirAll(outDir, 0755)
		r.ui.Frame()
		r.settle()
		if f, err := os.Create(filepath.Join(outDir, "process-folded-thoughts-light.png")); err == nil {
			_ = png.Encode(f, r.ui.Image())
			_ = f.Close()
		}
	}

	click(t, r.ui, "Let me note observations:")
	if !r.ui.HasText("AbortSignal.timeout(15000) check.") {
		t.Fatalf("clicking folded thought preview did not expand full note: texts=%v", r.ui.Texts())
	}
	click(t, r.ui, "Let me note observations:")
	if r.ui.HasText("AbortSignal.timeout(15000) check.") {
		t.Fatal("clicking folded thought preview again did not collapse note")
	}

	click(t, r.ui, "需要先梳理仓库目录。")
	if !r.ui.HasText("3. 汇总潜在清理项。") {
		t.Fatalf("clicking folded reasoning preview did not expand details: texts=%v", r.ui.Texts())
	}
}

func TestUserPromptCenteredAndCollapsedSidebarNoLeftMargin(t *testing.T) {
	r := newTestRig(t, "home")
	r.d.preferences.Theme = "light"
	r.d.preferences.LeftCollapsed = true
	r.d.preferences.RightCollapsed = true
	v := r.d.current()
	v.State.Branch = ""
	v.Items = []*model.FeedItem{
		{ID: "u1", Kind: "user", Text: "查看一下这个项目"},
		{ID: "a1", Kind: "assistant", Text: "已开始查看。"},
	}
	v.rebuildRows()
	r.ui.Frame()

	// When left sidebar is collapsed, workspace-shell must sit flush at x=0 without a left outer margin.
	for _, info := range r.ui.AccessAll() {
		if info.Name == "对话记录" {
			if info.Bounds.X > 4 {
				t.Fatalf("expected main feed flush on left when LeftCollapsed=true, got x=%v", info.Bounds.X)
			}
		}
	}

	// Verify user prompt card sits symmetrically (equal top/bottom whitespace around text box).
	textRect, ok := r.ui.Find("查看一下这个项目")
	if !ok {
		t.Fatal("user prompt text missing")
	}
	if outDir := os.Getenv("CAPTURE_FEED_PREVIEW"); outDir != "" {
		_ = os.MkdirAll(outDir, 0755)
		r.ui.Frame()
		r.settle()
		if f, err := os.Create(filepath.Join(outDir, "prompt-centered-collapsed-left.png")); err == nil {
			_ = png.Encode(f, r.ui.Image())
			_ = f.Close()
		}
	}
	// Ensure left outer pixel (x=2, y=mid-height) is Main surface (#ffffff), not Chrome gutter (#fafafa).
	img := r.ui.Image()
	shellEdge := color.RGBAModel.Convert(img.At(2, 400)).(color.RGBA)
	mainRGBA := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	if shellEdge != mainRGBA {
		t.Fatalf("expected workspace-shell flush on left at x=2 when LeftCollapsed=true, got %+v want=%+v", shellEdge, mainRGBA)
	}
	// Verify vertical symmetry of user prompt card padding around the text box.
	midX := int(textRect.X + textRect.W/2)
	isBorderPixel := func(y int) bool {
		c := color.RGBAModel.Convert(img.At(midX, y)).(color.RGBA)
		return c != mainRGBA && (c.R < 245 && c.G < 245 && c.B < 245)
	}
	topBorder, botBorder := -1, -1
	for y := int(textRect.Y) - 1; y >= int(textRect.Y)-30 && y >= 0; y-- {
		if isBorderPixel(y) {
			topBorder = y
			break
		}
	}
	for y := int(textRect.Y + textRect.H); y <= int(textRect.Y+textRect.H)+30 && y < img.Bounds().Max.Y; y++ {
		if isBorderPixel(y) {
			botBorder = y
			break
		}
	}
	if topBorder < 0 || botBorder < 0 {
		t.Fatalf("failed to detect prompt card borders above/below textRect=%+v: top=%d bot=%d", textRect, topBorder, botBorder)
	}
	topGap := int(textRect.Y) - topBorder
	botGap := botBorder - int(textRect.Y+textRect.H)
	if diff := topGap - botGap; diff < -2 || diff > 2 {
		t.Fatalf("user prompt card padding asymmetric vertically: topGap=%dpx botGap=%dpx", topGap, botGap)
	}

	// Expanding left sidebar must snap to full SidebarWidth immediately without animation.
	r.ui.SetPreferences(ui.Preferences{ReduceMotion: false})
	r.d.preferences.ReduceMotion = false
	r.d.preferences.LeftCollapsed = false
	r.ui.Frame()
	if sideRect, ok := r.ui.Find("新对话"); !ok || sideRect.X < 0 {
		t.Fatalf("sidebar did not expand immediately: ok=%v rect=%+v", ok, sideRect)
	}
	if feedInfo, ok := r.ui.Access("对话记录"); !ok || feedInfo.Bounds.X < r.d.preferences.SidebarWidth {
		t.Fatalf("sidebar expansion animated instead of opening immediately at full width %v: feed=%+v",
			r.d.preferences.SidebarWidth, feedInfo.Bounds)
	}
}

func TestSettingsProvidersAndExtensionsFlatGroupedRows(t *testing.T) {
	for _, tab := range []struct {
		name     string
		fixture  string
		wantText string
	}{
		{"providers", "settings-providers", "Anthropic"},
		{"extensions", "settings-extensions", "/skill:frontend-design"},
	} {
		t.Run(tab.name, func(t *testing.T) {
			r := newTestRig(t, tab.fixture)
			r.d.preferences.Theme = "light"
			if tab.name == "providers" && r.d.settings != nil {
				r.d.settings.EditProvider = "openai"
			}
			r.ui.Frame()
			r.settle()
			if !r.ui.HasText(tab.wantText) {
				t.Fatalf("expected %q on %s tab", tab.wantText, tab.name)
			}
			if outDir := os.Getenv("CAPTURE_FEED_PREVIEW"); outDir != "" {
				_ = os.MkdirAll(outDir, 0755)
				for _, theme := range []string{"light", "dark"} {
					r.d.preferences.Theme = theme
					r.ui.Frame()
					r.ui.Advance(250 * time.Millisecond)
					r.ui.Frame()
					if f, err := os.Create(filepath.Join(outDir, "settings-"+tab.name+"-"+theme+".png")); err == nil {
						_ = png.Encode(f, r.ui.Image())
						_ = f.Close()
					}
				}
			}
		})
	}
}

func TestContextPopoverMulticolorBarAndIcons(t *testing.T) {
	r := newTestRig(t, "conversation")
	r.d.preferences.RightCollapsed = true
	r.d.preferences.Theme = "light"
	v := r.d.current()
	v.State.ContextWindow = 128000
	v.State.ContextTokens = 48000
	v.State.ReserveTokens = 16000
	v.State.Breakdown = map[string]int{"system": 8000, "tools": 16000, "messages": 24000}
	r.d.client.(*fixtureClient).State = v.State
	r.ui.Frame()

	click(t, r.ui, "上下文窗口详情")
	r.settle()

	for _, text := range []string{"48K", "37.5%", "系统提示词", "对话消息", "工具定义", "回复预留", "剩余额度"} {
		if !r.ui.HasText(text) {
			t.Fatalf("context popover missing %q: texts=%v", text, r.ui.Texts())
		}
	}
	if outDir := os.Getenv("CAPTURE_FEED_PREVIEW"); outDir != "" {
		_ = os.MkdirAll(outDir, 0755)
		for _, theme := range []string{"light", "dark"} {
			r.d.preferences.Theme = theme
			r.ui.Frame()
			r.ui.Advance(250 * time.Millisecond)
			r.ui.Frame()
			if f, err := os.Create(filepath.Join(outDir, "context-popover-"+theme+".png")); err == nil {
				_ = png.Encode(f, r.ui.Image())
				_ = f.Close()
			}
		}
	}

	// Ensure diagonal stripes inside 回复预留 vary pixel colors rather than collapsing into a flat box.
	r.d.preferences.Theme = "light"
	r.ui.Frame()
	r.ui.Advance(250 * time.Millisecond)
	r.ui.Frame()
	bar, ok := r.ui.Access("上下文窗口")
	if !ok || bar.Bounds.W <= 0 {
		t.Fatal("missing accessible context progress bar")
	}
	img := r.ui.Image()
	left := int(bar.Bounds.X+bar.Bounds.W*0.375) + 3
	right := int(bar.Bounds.X+bar.Bounds.W*0.5) - 3
	barY := int(bar.Bounds.Y + bar.Bounds.H/2)
	seenStripeColors := map[color.RGBA]bool{}
	for x := left; x < right; x++ {
		seenStripeColors[color.RGBAModel.Convert(img.At(x, barY)).(color.RGBA)] = true
	}
	if len(seenStripeColors) < 2 {
		t.Fatalf("expected diagonal stripe variation in reserve bar at y=%d, got single color %+v", barY, seenStripeColors)
	}
}

func TestModelSelectorVideoSliderAndAccordion(t *testing.T) {
	r := newTestRig(t, "conversation")
	r.ui.SetPreferences(ui.Preferences{ReduceMotion: false})
	r.d.preferences.Theme = "dark"
	v := r.d.current()
	v.State.Effort = "medium"
	r.d.client.(*fixtureClient).State = v.State
	r.ui.Frame()

	click(t, r.ui, "切换模型")
	r.ui.Frame()
	r.ui.Advance(250 * time.Millisecond)
	r.ui.Frame()

	for _, text := range []string{"Faster", "Smarter", "中"} {
		if !r.ui.HasText(text) {
			t.Fatalf("folded model selector missing %q: texts=%v", text, r.ui.Texts())
		}
	}
	for _, txt := range r.ui.Texts() {
		if txt == "思考强度" {
			t.Fatal("standalone 思考强度 row should be removed; current effort lives inside the top model ghost button")
		}
	}
	headerFolded, ok := r.ui.Find("展开模型列表")
	if !ok {
		t.Fatal("centered model ghost toggle button missing")
	}
	sliderRect, ok := r.ui.Find("思考强度滑条")
	if !ok {
		t.Fatal("effort slider missing")
	}
	if r.ui.HasText("?") {
		t.Fatal("help question-mark row should be removed from effort panel")
	}
	// Verify current effort label ("中") sits centered inside the top ghost button below the model name.
	effortInBtn, ok := r.ui.Find("中")
	if !ok {
		t.Fatal("current effort label missing inside top ghost button")
	}
	if effortInBtn.Y < headerFolded.Y || effortInBtn.Y+effortInBtn.H > headerFolded.Y+headerFolded.H {
		t.Fatalf("expected current effort inside top ghost button: btn=%+v effort=%+v", headerFolded, effortInBtn)
	}
	// Verify centered ghost button sits horizontally centered above the slider track.
	headerCenter := headerFolded.X + headerFolded.W/2
	sliderCenter := sliderRect.X + sliderRect.W/2
	if d := headerCenter - sliderCenter; d < -3 || d > 3 {
		t.Fatalf("model ghost button not centered over slider: headerCenter=%.1f sliderCenter=%.1f", headerCenter, sliderCenter)
	}

	outDir := os.Getenv("CAPTURE_FEED_PREVIEW")
	capture := func(name string) {
		if outDir == "" {
			return
		}
		_ = os.MkdirAll(outDir, 0755)
		if f, err := os.Create(filepath.Join(outDir, name)); err == nil {
			_ = png.Encode(f, r.ui.Image())
			_ = f.Close()
		}
	}
	capture("model-selector-dark-medium.png")

	// Drag slider to max ("max" -> "Max") and verify monochrome black-and-white colors (no purple highlight).
	sy := sliderRect.Y + sliderRect.H/2
	r.ui.Press(sliderRect.X+12, sy)
	r.ui.Move(sliderRect.X+sliderRect.W-12, sy)
	r.ui.Release(sliderRect.X+sliderRect.W-12, sy)
	r.settle()
	r.ui.Advance(300 * time.Millisecond)
	r.ui.Frame()
	if v.State.Effort != "max" {
		t.Fatalf("expected max effort after dragging to far right, got %q", v.State.Effort)
	}
	if !r.ui.HasText("Max") {
		t.Fatalf("expected max effort to display as Max, texts=%v", r.ui.Texts())
	}
	capture("model-selector-dark-max.png")

	// Verify max slider track stays strictly neutral monochrome (no lavender/purple tint).
	img := r.ui.Image()
	for y := int(sliderRect.Y) + 3; y < int(sliderRect.Y+sliderRect.H)-3 && y < img.Bounds().Max.Y; y++ {
		for x := int(sliderRect.X) + 4; x < int(sliderRect.X+sliderRect.W)-4 && x < img.Bounds().Max.X; x++ {
			c := color.RGBAModel.Convert(img.At(x, y)).(color.RGBA)
			if int(c.B)-int(c.G) > 10 || int(c.R)-int(c.G) > 10 {
				t.Fatalf("expected neutral monochrome slider track at (%d,%d), got %+v", x, y, c)
			}
		}
	}

	// Add enough models so the expanded list scrolls and shows the scrollbar mounted on the popover edge.
	for i := 0; i < 8; i++ {
		r.d.models = append(r.d.models, model.Model{
			ID:        fmt.Sprintf("provider/extra-model-%d", i),
			Name:      fmt.Sprintf("Extra Model %d", i),
			Provider:  "anthropic",
			Available: true,
		})
	}
	// Click centered ghost button -> verify progressive upward accordion expansion at fixed width.
	click(t, r.ui, "展开模型列表")
	r.ui.Advance(300 * time.Millisecond)
	r.ui.Frame()
	headerExpanded, ok := r.ui.Find("收起模型列表")
	if !ok {
		t.Fatal("toggle button missing when expanded")
	}
	if headerExpanded.Y >= headerFolded.Y {
		t.Fatalf("expected expanded model list to grow upward: foldedY=%.1f expandedY=%.1f",
			headerFolded.Y, headerExpanded.Y)
	}
	if d := (headerExpanded.X + headerExpanded.W/2) - headerCenter; d < -3 || d > 3 {
		t.Fatalf("accordion width shifted horizontally: foldedCenter=%.1f expandedCenter=%.1f",
			headerCenter, headerExpanded.X+headerExpanded.W/2)
	}
	// Hover over the scroll area so the scrollbar renders in screenshots.
	if listItem, ok := r.ui.Find("切换至 fake"); ok {
		r.ui.Move(listItem.X+listItem.W/2, listItem.Y+listItem.H/2)
		r.ui.Frame()
	}
	capture("model-selector-dark-expanded.png")

	// Also capture light theme expanded + folded max for visual review.
	r.d.preferences.Theme = "light"
	r.ui.Frame()
	capture("model-selector-light-expanded.png")

	// Pick a model -> folds back down into effort selector automatically.
	click(t, r.ui, "切换至 anthropic/claude-sonnet-4-6")
	r.settle()
	r.ui.Advance(320 * time.Millisecond)
	r.ui.Frame()
	if !r.d.modelOpen || r.d.modelListOpen {
		t.Fatalf("expected accordion folded back after choosing model: open=%v listOpen=%v", r.d.modelOpen, r.d.modelListOpen)
	}
	capture("model-selector-light-max.png")
}
