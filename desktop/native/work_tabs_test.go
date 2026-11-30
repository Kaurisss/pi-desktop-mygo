package main

import (
	"context"
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"pi.desktop/internal/bridge"
	"pi.desktop/internal/model"
)

func TestLooksLikeURLAndNormalize(t *testing.T) {
	for _, input := range []string{"localhost:3000", "127.0.0.1:5173/app", "https://example.com", "github.com/egoist/mygo"} {
		if !looksLikeURL(input) {
			t.Errorf("expected looksLikeURL(%q) = true", input)
		}
	}
	for _, input := range []string{"shell.go", "desktop/native/work.go", "router.ts", "hello world", ""} {
		if looksLikeURL(input) {
			t.Errorf("expected looksLikeURL(%q) = false", input)
		}
	}
	if got := normalizeBrowserURL("localhost:3000"); got != "http://localhost:3000" {
		t.Fatalf("unexpected normalized localhost URL: %q", got)
	}
	if got := normalizeBrowserURL("example.com"); got != "https://example.com" {
		t.Fatalf("unexpected normalized domain URL: %q", got)
	}
}

func TestWorkPanelMultiTabNewTabSideChatAndBrowser(t *testing.T) {
	r := newTestRig(t, "home")
	r.d.preferences.RightCollapsed = false
	r.d.preferences.WorkWidth = 420
	r.ui.Frame()

	// Default tab is New Tab hub with omnibox and 2x2 action tiles.
	tab := r.d.activeWorkTabPtr()
	if tab == nil || tab.Kind != "newtab" {
		t.Fatalf("expected initial newtab, got %+v", tab)
	}
	for _, text := range []string{"新标签页", "搜索文件或输入 URL", "打开", "侧边聊天", "变更", "终端", "文件"} {
		if !r.ui.HasText(text) {
			t.Fatalf("new tab hub missing %q", text)
		}
	}

	outDir := os.Getenv("CAPTURE_WORKBENCH_PREVIEW")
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

	capture("workbench-newtab", "light")
	capture("workbench-newtab", "dark")

	// Click "侧边聊天" tile to transform into an ephemeral side chat tab.
	click(t, r.ui, "侧边聊天")
	tab = r.d.activeWorkTabPtr()
	if tab == nil || tab.Kind != "chat" || tab.ChatKey == "" {
		t.Fatalf("expected chat tab after clicking 侧边聊天, got %+v", tab)
	}
	chat := r.d.sideChats[tab.ChatKey]
	if chat == nil {
		t.Fatal("expected ephemeral side chat conversation in d.sideChats")
	}
	if _, inMain := r.d.views[tab.ChatKey]; inMain {
		t.Fatal("side chat must stay isolated from main d.views")
	}

	// Send a prompt and route all events strictly through handleEvent (no direct runtimeEvent injection).
	mainConv := r.d.mainConversation()
	mainConv.Draft = "主对话未发送草稿"
	mainItemsBefore := len(mainConv.Items)
	sessionsBefore := len(r.d.sessions)
	r.d.sendSideChatPrompt(tab, chat, "帮我总结一下工作区改动")
	r.d.handleEvent(bridge.Event{Event: "run_started", ClientKey: chat.Key, SessionID: "ephemeral-1", RunID: "run-side-1"})
	r.d.handleEvent(bridge.Event{Event: "text_delta", ClientKey: chat.Key, SessionID: "ephemeral-1", RunID: "run-side-1", Text: "当前有 3 处改动，主要在 shell.go 与 router.ts。"})
	msgPayload, _ := json.Marshal(model.Event{Seq: 1, Type: "assistant_message", Data: map[string]any{"text": "当前有 3 处改动，主要在 shell.go 与 router.ts。"}})
	r.d.handleEvent(bridge.Event{Event: "agent_event", ClientKey: chat.Key, SessionID: "ephemeral-1", RunID: "run-side-1", Item: msgPayload})
	r.d.handleEvent(bridge.Event{Event: "run_done", ClientKey: chat.Key, SessionID: "ephemeral-1", RunID: "run-side-1", Result: json.RawMessage(`{"exit_reason":"completed"}`)})
	r.ui.Frame()

	if len(r.d.sessions) != sessionsBefore {
		t.Fatal("ephemeral side chat must not add entries to persisted sessions")
	}
	if len(mainConv.Items) != mainItemsBefore || mainConv.Draft != "主对话未发送草稿" {
		t.Fatalf("main conversation was mutated by side chat events: items=%d->%d draft=%q", mainItemsBefore, len(mainConv.Items), mainConv.Draft)
	}
	gotSideReply := false
	for _, it := range chat.Items {
		if it.Kind == "assistant" && strings.Contains(it.Text, "当前有 3 处改动") {
			gotSideReply = true
			break
		}
	}
	if !gotSideReply {
		t.Fatalf("side chat did not receive assistant reply via handleEvent: %+v", chat.Items)
	}
	if !r.ui.HasText("当前有 3 处改动") {
		t.Fatal("side chat reply did not render")
	}
	if r.ui.HasText("不保存到历史") {
		t.Fatal("redundant side chat sub-header bar should be removed")
	}
	capture("workbench-sidechat", "light")
	capture("workbench-sidechat", "dark")

	// Open a second tab via "+" and switch it to a browser URL.
	convA := r.d.mainConversation()
	click(t, r.ui, "新建标签页")
	if len(convA.WorkTabs) != 2 || r.d.activeWorkTabPtr().Kind != "newtab" {
		t.Fatalf("expected 2nd newtab on convA, got %d tabs", len(convA.WorkTabs))
	}
	r.d.openTabBrowser(r.d.activeWorkTabPtr(), "localhost:5173")
	r.ui.Frame()
	if r.d.activeWorkTabPtr().Kind != "browser" || r.d.activeWorkTabPtr().URL != "http://localhost:5173" {
		t.Fatalf("expected browser tab at http://localhost:5173, got %+v", r.d.activeWorkTabPtr())
	}

	// Switching to another conversation must NOT inherit convA's tabs.
	convB := newConversation("conv-b", convA.Workspace, initialState())
	r.d.views[convB.Key] = convB
	r.d.activate(convB.Key)
	r.ui.Frame()
	if len(convB.WorkTabs) != 1 || r.d.activeWorkTabPtr().Kind != "newtab" {
		t.Fatalf("convB should start with its own fresh newtab, got %+v", convB.WorkTabs)
	}

	// Switching back to convA restores convA's own tabs intact.
	r.d.activate(convA.Key)
	r.ui.Frame()
	if len(convA.WorkTabs) != 2 || r.d.activeWorkTabPtr().Kind != "browser" {
		t.Fatalf("convA tabs were not preserved across conversation switch: %+v", convA.WorkTabs)
	}

	// Close the side chat tab and ensure its ephemeral conversation is disposed.
	sideChatKey := chat.Key
	r.d.closeWorkTab(convA.WorkTabs[0].ID)
	if _, exists := r.d.sideChats[sideChatKey]; exists {
		t.Fatal("closing side chat tab did not clean up d.sideChats")
	}
}

func TestExpandWorkbenchButtonConsistentAcrossViewsAndSideChatModelIconCompact(t *testing.T) {
	// 1. Expand-workbench ("显示标签页") button stays at the exact same (X, Y) across welcome & conversation views.
	rHome := newTestRig(t, "home")
	rHome.d.preferences.RightCollapsed = true
	rHome.ui.Frame()
	homeBtn, ok := rHome.ui.Find("显示标签页")
	if !ok {
		t.Fatal("expand workbench button missing on welcome page")
	}

	rConv := newTestRig(t, "conversation")
	rConv.d.preferences.RightCollapsed = true
	rConv.ui.Frame()
	convBtn, ok := rConv.ui.Find("显示标签页")
	if !ok {
		t.Fatal("expand workbench button missing on conversation page")
	}
	if homeBtn.X != convBtn.X || homeBtn.Y != convBtn.Y || homeBtn.W != convBtn.W || homeBtn.H != convBtn.H {
		t.Fatalf("expand workbench button moved between welcome and conversation: home=%+v conv=%+v", homeBtn, convBtn)
	}

	// Opening the tabs panel puts "隐藏标签页" at the exact same X and Y.
	click(t, rConv.ui, "显示标签页")
	rConv.ui.Frame()
	collapseBtn, ok := rConv.ui.Find("隐藏标签页")
	if !ok {
		t.Fatal("hide tabs button missing after expand")
	}
	if collapseBtn.X != convBtn.X || collapseBtn.Y != convBtn.Y {
		t.Fatalf("hide tabs button misaligned with show tabs button: show=%+v hide=%+v", convBtn, collapseBtn)
	}

	// Entering full view ("进入完整视图") expands the tabs panel to replace main inside workspace-shell,
	// and clicking "退出完整视图" restores split view; clicking "隐藏标签页" exits full view & shows main.
	click(t, rConv.ui, "进入完整视图")
	rConv.ui.Frame()
	if !rConv.d.workMaximized {
		t.Fatal("expected workMaximized=true after clicking 进入完整视图")
	}
	if _, exitOK := rConv.ui.Find("退出完整视图"); !exitOK {
		t.Fatal("expected button label/tooltip to update to 退出完整视图 in full view")
	}
	if rConv.ui.HasText("提交与改动") || rConv.ui.HasText("回复 Pi…") {
		t.Fatal("main conversation pane should be hidden in full view")
	}
	track, trackOK := rConv.ui.Find("工作区")
	if !trackOK || track.W < 700 {
		t.Fatalf("expected workbench tab strip to expand across full workspace width in full view, got %+v", track)
	}

	click(t, rConv.ui, "退出完整视图")
	rConv.ui.Frame()
	if rConv.d.workMaximized {
		t.Fatal("expected workMaximized=false after clicking 退出完整视图")
	}
	if !rConv.ui.HasText("提交与改动") {
		t.Fatal("main conversation pane should reappear after exiting full view")
	}

	// Collapsing tabs from full view resets workMaximized so reopening returns to split view.
	click(t, rConv.ui, "进入完整视图")
	rConv.ui.Frame()
	click(t, rConv.ui, "隐藏标签页")
	rConv.ui.Frame()
	if !rConv.d.preferences.RightCollapsed || rConv.d.workMaximized {
		t.Fatalf("hide tabs should collapse workbench and exit full view: collapsed=%v max=%v", rConv.d.preferences.RightCollapsed, rConv.d.workMaximized)
	}
	click(t, rConv.ui, "显示标签页")
	rConv.ui.Frame()
	if rConv.d.workMaximized || !rConv.ui.HasText("提交与改动") {
		t.Fatal("reopening tabs after hide should open in split view with main conversation visible")
	}

	// 2. Side chat model button stays a compact 30x30 icon button even with a very long model name.
	rConv.d.preferences.WorkWidth = 300
	rConv.d.models = append(rConv.d.models, model.Model{
		ID: "deepseek/deepseek-v4.1-flash-max-preview", Name: "DeepSeek-V4.1-Flash (Max) Reasoning Preview",
		Provider: "deepseek", Available: true, SupportsEffort: true,
	})
	tab := rConv.d.openWorkKind("chat")
	chat := rConv.d.sideChats[tab.ChatKey]
	chat.State.Model = "deepseek/deepseek-v4.1-flash-max-preview"
	chat.State.Effort = "high"
	rConv.ui.Frame()
	if rConv.ui.HasText("DeepSeek-V4.1-Flash") {
		t.Fatal("side chat model button should be icon-only and not render wide model text inline")
	}

	// 3. Side chat inherits parent conversation context metadata and forwards parent ref on RPC params.
	mainConv := rConv.d.mainConversation()
	if chat.ParentKey != mainConv.Key {
		t.Fatalf("expected side chat ParentKey=%q, got %q", mainConv.Key, chat.ParentKey)
	}
	if chat.State.ContextTokens != mainConv.State.ContextTokens {
		t.Fatalf("expected side chat to inherit ContextTokens=%d, got %d", mainConv.State.ContextTokens, chat.State.ContextTokens)
	}
	params := rConv.d.params(chat, nil)
	if params["ephemeral"] != true || params["parentClientKey"] != mainConv.Key || params["parentSessionId"] != mainConv.SessionID {
		t.Fatalf("expected side chat RPC params to forward parent context ref, got %+v", params)
	}
}

func TestSideChatMultiWindowKeysExtensionIsolationAndActions(t *testing.T) {
	// 1. Two windows sharing one sidecar must generate distinct window-scoped side chat keys.
	d1 := newDesktop(func(fn func()) { fn() })
	d1.winPrefix = "w1-"
	d2 := newDesktop(func(fn func()) { fn() })
	d2.winPrefix = "w2-"

	t1 := d1.openWorkKind("chat")
	t2 := d2.openWorkKind("chat")
	if t1.ChatKey == t2.ChatKey {
		t.Fatalf("two windows collided on identical side chat key %q", t1.ChatKey)
	}
	if !strings.HasPrefix(t1.ChatKey, "w1-sidechat-") || !strings.HasPrefix(t2.ChatKey, "w2-sidechat-") {
		t.Fatalf("expected window-prefixed side chat keys, got %q and %q", t1.ChatKey, t2.ChatKey)
	}
	c1 := d1.sideChats[t1.ChatKey]
	if !c1.isSideChat() || d1.params(c1, nil)["ephemeral"] != true {
		t.Fatalf("window-prefixed side chat must still be recognized as ephemeral: key=%q params=%+v", c1.Key, d1.params(c1, nil))
	}

	// 2. Side chat extension UI events must update only the side chat, and closed/foreign side chat events must be dropped.
	main1 := d1.mainConversation()
	main1.Draft = "主对话重要草稿"
	setEditorRaw, _ := json.Marshal(model.ExtensionUIRequest{ID: "ed-1", Method: "set_editor_text", Text: "来自侧聊扩展的模板"})
	d1.handleEvent(bridge.Event{Event: "extension_ui_request", ClientKey: c1.Key, Request: setEditorRaw})
	if c1.Draft != "来自侧聊扩展的模板" {
		t.Fatalf("expected side chat draft to be updated by set_editor_text, got %q", c1.Draft)
	}
	if main1.Draft != "主对话重要草稿" {
		t.Fatalf("main conversation draft was overwritten by side chat extension: %q", main1.Draft)
	}
	if d1.focusPrompt {
		t.Fatal("side chat set_editor_text must not steal focus to main composer")
	}

	// Foreign window's side chat event must be dropped without touching main1 or c1.
	foreignRaw, _ := json.Marshal(model.ExtensionUIRequest{ID: "ed-2", Method: "set_editor_text", Text: "跨窗口污染"})
	d1.handleEvent(bridge.Event{Event: "extension_ui_request", ClientKey: t2.ChatKey, Request: foreignRaw})
	if main1.Draft != "主对话重要草稿" || c1.Draft != "来自侧聊扩展的模板" {
		t.Fatalf("foreign window side chat event leaked: main=%q side=%q", main1.Draft, c1.Draft)
	}

	// Close c1's tab; subsequent extension UI events for c1 must be dropped.
	closedKey := c1.Key
	d1.closeWorkTab(t1.ID)
	closedRaw, _ := json.Marshal(model.ExtensionUIRequest{ID: "ed-3", Method: "set_editor_text", Text: "已关闭侧聊污染"})
	d1.handleEvent(bridge.Event{Event: "extension_ui_request", ClientKey: closedKey, Request: closedRaw})
	if main1.Draft != "主对话重要草稿" {
		t.Fatalf("closed side chat event overwrote main draft: %q", main1.Draft)
	}

	// 3. Side chat /clear and /model must stay scoped to the side chat without switching away the main conversation.
	r := newTestRig(t, "conversation")
	r.d.preferences.RightCollapsed = false
	r.ui.Frame()
	origMain := r.d.mainConversation()
	origMainKey := origMain.Key
	origMainItems := len(origMain.Items)

	sideTab := r.d.openWorkKind("chat")
	sideChat := r.d.sideChats[sideTab.ChatKey]
	sideChat.append(&model.FeedItem{ID: "u-side", Kind: "user", Text: "侧聊问题"})
	sideTab.Title = "侧聊问题"

	r.d.slash("/model", sideChat)
	if !sideChat.SideModelOpen || r.d.modelOpen {
		t.Fatalf("/model in side chat must open side model menu only: side=%v main=%v", sideChat.SideModelOpen, r.d.modelOpen)
	}
	sideChat.SideModelOpen = false

	r.d.slash("/clear", sideChat)
	if r.d.active != origMainKey || len(origMain.Items) != origMainItems {
		t.Fatalf("/clear in side chat mutated main conversation: active=%q (want %q) items=%d (want %d)", r.d.active, origMainKey, len(origMain.Items), origMainItems)
	}
	if len(sideChat.Items) != 0 || sideTab.Title != "" {
		t.Fatalf("/clear in side chat did not reset side chat state: items=%d title=%q", len(sideChat.Items), sideTab.Title)
	}

	// 4. Ctrl+Shift+M opens side chat without toggling theme; Ctrl+Shift+L toggles theme without opening side chat.
	r.d.preferences.RightCollapsed = true
	r.d.preferences.Theme = "light"
	r.d.closeWorkTab(sideTab.ID)
	r.ui.Frame()
	r.ui.Key(ui.Cmd|ui.Shift, ui.KeyM)
	if r.d.preferences.RightCollapsed {
		t.Fatal("Ctrl+Shift+M should expand workbench")
	}
	if got := r.d.activeWorkTabPtr(); got == nil || got.Kind != "chat" {
		t.Fatalf("Ctrl+Shift+M should open side chat tab, got %+v", got)
	}
	if r.d.preferences.Theme != "light" {
		t.Fatalf("Ctrl+Shift+M should not toggle theme, got %q", r.d.preferences.Theme)
	}
	r.ui.Key(ui.Cmd|ui.Shift, ui.KeyL)
	if r.d.preferences.Theme != "dark" {
		t.Fatalf("Ctrl+Shift+L should still toggle theme, got %q", r.d.preferences.Theme)
	}
}

func TestBrowserCaptureBindsTargetConversationAtClickTime(t *testing.T) {
	uiQueue := make(chan func(), 16)
	d := newDesktop(func(fn func()) { uiQueue <- fn })
	drainUI := func(n int) {
		t.Helper()
		for i := 0; i < n; i++ {
			select {
			case fn := <-uiQueue:
				fn()
			case <-time.After(3 * time.Second):
				t.Fatalf("timed out waiting for scheduled UI callback %d/%d", i+1, n)
			}
		}
	}

	convA := d.mainConversation()
	convA.Workspace = t.TempDir()
	convB := newConversation("conv-b", convA.Workspace, initialState())
	d.views[convB.Key] = convB

	var importedKey string
	var importedPaths []string
	var importErr error
	var importResult []model.Attachment
	d.client = fakeRequester(func(_ context.Context, method string, params any, target any) error {
		if method == "importAttachments" {
			m, _ := params.(map[string]any)
			key, _ := m["clientKey"].(string)
			importedKey = key
			if paths, ok := m["paths"].([]string); ok {
				importedPaths = append([]string(nil), paths...)
			}
			if importErr != nil {
				return importErr
			}
			if out, ok := target.(*[]model.Attachment); ok {
				*out = importResult
			}
		}
		return nil
	})

	// 1. Capture succeeds while user switches to convB: must attach to convA and show success toast only after UI update.
	importResult = []model.Attachment{{AssetID: "shot-1", Kind: "image", Name: "shot.png"}}
	started := make(chan struct{})
	release := make(chan struct{})
	d.captureBrowserWith(func() ([]byte, error) {
		close(started)
		<-release
		return []byte("fake-png-bytes"), nil
	})

	<-started
	d.activate(convB.Key)
	close(release)

	// Callback 1: captureBrowserWith invokes addAttachmentsWithCallback on UI thread.
	// Callback 2: importAttachments RPC completes on UI thread and appends attachment + toast.
	drainUI(2)
	for _, p := range importedPaths {
		p := p
		t.Cleanup(func() { _ = os.Remove(p) })
	}
	if len(importedPaths) != 1 {
		t.Fatalf("expected one original screenshot path, got %v", importedPaths)
	}
	if _, err := os.Stat(importedPaths[0]); !os.IsNotExist(err) {
		t.Errorf("successful import left the original screenshot %q: %v", importedPaths[0], err)
	}

	if importedKey != convA.Key {
		t.Fatalf("screenshot attached to wrong conversation %q, want %q", importedKey, convA.Key)
	}
	if len(convA.Attachments) != 1 || len(convB.Attachments) != 0 {
		t.Fatalf("expected attachment on convA only, got convA=%d convB=%d", len(convA.Attachments), len(convB.Attachments))
	}
	hasToast := func(title string) bool {
		for _, toast := range d.toasts {
			if toast.Title == title {
				return true
			}
		}
		return false
	}
	if !hasToast(tr("已截取网页")) {
		t.Fatalf("expected success toast after attachment added, got %+v", d.toasts)
	}

	// 2. Capture rejected by importAttachments (empty result): must remove temp file, set error, and toast warning (not success).
	d.activate(convA.Key)
	convA.Attachments = nil
	convA.Error = ""
	d.toasts = nil
	importedPaths = nil
	importResult = nil
	d.captureBrowserWith(func() ([]byte, error) {
		return []byte("fake-png-bytes"), nil
	})
	drainUI(2)

	if len(convA.Attachments) != 0 {
		t.Fatalf("expected 0 attachments when import returns empty, got %d", len(convA.Attachments))
	}
	if hasToast(tr("已截取网页")) {
		t.Fatalf("must not show success toast when screenshot import adds no attachments: %+v", d.toasts)
	}
	if !hasToast(tr("网页截图未添加")) {
		t.Fatalf("expected failure toast when screenshot import returns empty, got %+v", d.toasts)
	}
	if convA.Error == "" {
		t.Fatal("expected conversation error to be set when screenshot import is rejected")
	}
	if len(importedPaths) != 1 {
		t.Fatalf("expected 1 temp screenshot path passed to importAttachments, got %v", importedPaths)
	}
	if _, err := os.Stat(importedPaths[0]); !os.IsNotExist(err) {
		t.Fatalf("expected rejected screenshot temp file %q to be deleted, stat err=%v", importedPaths[0], err)
	}
}

func TestSideChatResetBlocksSendAndPreservesDraftUntilDone(t *testing.T) {
	uiQueue := make(chan func(), 16)
	d := newDesktop(func(fn func()) { uiQueue <- fn })
	drainUI := func(n int) {
		t.Helper()
		for i := 0; i < n; i++ {
			select {
			case fn := <-uiQueue:
				fn()
			case <-time.After(3 * time.Second):
				t.Fatalf("timed out waiting for UI callback %d/%d", i+1, n)
			}
		}
	}

	d.mainConversation().Workspace = t.TempDir()
	tab := d.openWorkKind("chat")
	chat := d.sideChats[tab.ChatKey]
	chat.SessionID = "old-ephemeral-1"

	resetStarted := make(chan struct{})
	releaseReset := make(chan struct{})
	sendCalls := make(chan map[string]any, 4)
	d.client = fakeRequester(func(_ context.Context, method string, params any, target any) error {
		m, _ := params.(map[string]any)
		switch method {
		case "resetSession":
			close(resetStarted)
			<-releaseReset
			if out, ok := target.(*model.State); ok {
				*out = model.State{SessionID: "fresh-ephemeral-2"}
			}
		case "sendPrompt":
			sendCalls <- m
		}
		return nil
	})

	d.resetSideChat(chat)
	<-resetStarted
	if !chat.Loading {
		t.Fatal("expected chat.Loading=true while resetSession is in flight")
	}

	// Attempt to submit while resetSession is still running: draft must stay intact and no sendPrompt may fire.
	chat.Draft = "清空后要问的问题"
	d.withConversation(chat, d.submit)
	if chat.Draft != "清空后要问的问题" {
		t.Fatalf("draft should be preserved while resetSession is pending, got %q", chat.Draft)
	}
	select {
	case m := <-sendCalls:
		t.Fatalf("sendPrompt must not fire before resetSession completes: %+v", m)
	default:
	}

	// Complete resetSession; now submitting must send strictly against the new reset session.
	close(releaseReset)
	drainUI(1)
	if chat.Loading {
		t.Fatal("expected chat.Loading=false after resetSession completes")
	}
	if chat.SessionID != "fresh-ephemeral-2" {
		t.Fatalf("expected fresh sessionId after reset, got %q", chat.SessionID)
	}

	d.withConversation(chat, d.submit)
	select {
	case m := <-sendCalls:
		if m["sessionId"] != "fresh-ephemeral-2" {
			t.Fatalf("expected sendPrompt to target new session fresh-ephemeral-2, got %+v", m)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for sendPrompt after reset completed")
	}
	drainUI(1)
}

func TestNarrowWorkbenchTabBarOverflowMenuSwitchesAllTabs(t *testing.T) {
	r := newTestRig(t, "home")
	r.d.preferences.RightCollapsed = false
	r.d.preferences.WorkWidth = 280
	r.ui.Frame()

	// Open 5 distinct tabs in a 280px narrow workbench.
	tab1 := r.d.openWorkKind("changes")
	r.d.openWorkKind("files")
	r.d.openWorkKind("terminal")
	r.d.openWorkKind("tasks")
	tab5 := r.d.openWorkKind("chat")
	r.ui.Frame()

	conv := r.d.mainConversation()
	if len(conv.WorkTabs) != 5 {
		t.Fatalf("expected 5 tabs, got %d", len(conv.WorkTabs))
	}
	if conv.ActiveWorkTab != tab5.ID {
		t.Fatalf("expected tab5 active, got %q", conv.ActiveWorkTab)
	}

	// Overflow menu button ("全部标签页") must be reachable at 280px width and switch back to tab1, then tab5.
	click(t, r.ui, "全部标签页")
	r.ui.Frame()
	if r.d.ctxMenu == nil || len(r.d.ctxMenu.Items) != 5 {
		t.Fatalf("expected overflow dropdown listing all 5 tabs, got %+v", r.d.ctxMenu)
	}
	r.d.ctxMenu.Items[0].Run()
	r.d.ctxMenu = nil
	r.ui.Frame()
	if conv.ActiveWorkTab != tab1.ID {
		t.Fatalf("expected overflow menu to switch to tab1 (%q), got %q", tab1.ID, conv.ActiveWorkTab)
	}

	click(t, r.ui, "全部标签页")
	r.ui.Frame()
	r.d.ctxMenu.Items[4].Run()
	r.d.ctxMenu = nil
	r.ui.Frame()
	if conv.ActiveWorkTab != tab5.ID {
		t.Fatalf("expected overflow menu to switch back to tab5 (%q), got %q", tab5.ID, conv.ActiveWorkTab)
	}
}
