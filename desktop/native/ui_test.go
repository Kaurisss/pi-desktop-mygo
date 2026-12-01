package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"pi.desktop/internal/bridge"
	"pi.desktop/internal/model"
)

type testRig struct {
	d     *desktop
	ui    *ui.Tester
	queue chan func()
}

func newTestRig(t *testing.T, page string) *testRig {
	t.Helper()
	r := &testRig{queue: make(chan func(), 1024)}
	r.d = newDesktop(func(fn func()) { r.queue <- fn })
	loadFixture(r.d, page)
	r.d.preferences.Theme = "dark"
	r.ui = ui.NewTester(r.d.view, 1500, 940)
	r.ui.SetPreferences(ui.Preferences{ReduceMotion: true})
	t.Cleanup(func() { r.d.closed.Store(true) })
	return r
}

func (r *testRig) settle() {
	deadline := time.NewTimer(60 * time.Millisecond)
	defer deadline.Stop()
	for {
		select {
		case fn := <-r.queue:
			fn()
			r.ui.Frame()
		case <-deadline.C:
			r.ui.Frame()
			return
		}
	}
}

func click(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("click %q: %v", label, err)
	}
}

func clickInput(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	click(t, tt, label)
	if !tt.Focused(label) {
		rect, ok := tt.Find(label)
		if !ok {
			t.Fatalf("input label %q missing", label)
		}
		tt.ClickAt(rect.X+8, rect.Y+rect.H+18)
	}
	if !tt.Focused(label) {
		t.Fatalf("input %q did not receive focus", label)
	}
}

func TestThemePresetsResolutionAndCycle(t *testing.T) {
	if proseFont("") != sansFont || proseFont("sans") != sansFont {
		t.Fatal("default prose font must be sansFont")
	}
	if proseFont("serif") != serifFont {
		t.Fatal("serif option must resolve to serifFont")
	}
	if proseFont("system") != systemFont {
		t.Fatal("system option must resolve to systemFont")
	}
	if got := resolveThemePreset("system", "", true); got != "dark" {
		t.Fatalf("system dark resolved to %q", got)
	}
	if got := resolveThemePreset("system", "", false); got != "light" {
		t.Fatalf("system light resolved to %q", got)
	}
	if got := resolveThemePreset("light", "", true); got != "light" {
		t.Fatalf("light resolved to %q", got)
	}
	if got := resolveThemePreset("dark", "", false); got != "dark" {
		t.Fatalf("dark resolved to %q", got)
	}
	r := newTestRig(t, "home")
	r.d.preferences.Theme = "dark"
	r.ui.Frame()
	r.d.toggleTheme()
	if r.d.preferences.Theme != "light" {
		t.Fatalf("toggleTheme from dark gave %q", r.d.preferences.Theme)
	}
	r.d.toggleTheme()
	if r.d.preferences.Theme != "dark" {
		t.Fatalf("toggleTheme from light gave %q", r.d.preferences.Theme)
	}
}

func TestPanelControlsAndWorkToolbar(t *testing.T) {
	r := newTestRig(t, "home")
	rect, ok := r.ui.Find("收拢左侧面板")
	if !ok || rect.Y > 40 || rect.X > 48 {
		t.Fatalf("collapse control outside the title bar start: %+v", rect)
	}
	click(t, r.ui, "收拢左侧面板")
	rect, ok = r.ui.Find("展开左侧面板")
	if !ok || rect.X > 44 || rect.Y > 48 {
		t.Fatalf("collapsed control not at titlebar start: %+v", rect)
	}
	click(t, r.ui, "展开左侧面板")
	if r.d.preferences.LeftCollapsed {
		t.Fatal("sidebar did not reopen")
	}
	r.d.preferences.RightCollapsed = true
	r.ui.Frame()
	rect, ok = r.ui.Find("显示标签页")
	if !ok || rect.X < 1400 {
		t.Fatalf("work toggle missing on right: %+v", rect)
	}
	click(t, r.ui, "显示标签页")
	if r.d.preferences.RightCollapsed {
		t.Fatal("work panel did not reopen")
	}
}

func TestWorkPanelCollapseControlStaysInsideToolbar(t *testing.T) {
	for _, page := range []string{"home", "conversation"} {
		for _, width := range []float32{280, 400, 680} {
			for _, fontScale := range []float32{1, 1.4} {
				t.Run(fmt.Sprintf("%s/%g/%g", page, width, fontScale), func(t *testing.T) {
					r := newTestRig(t, page)
					if page == "conversation" {
						r.d.current().Items = r.d.current().Items[:1]
						r.d.current().rebuildRows()
					}
					r.d.preferences.WorkWidth = width
					r.d.preferences.FontScale = fontScale
					r.ui.Frame()
					r.ui.Advance(time.Second)
					collapse, ok := r.ui.Find("隐藏标签页")
					expand, expandOK := r.ui.Find("进入完整视图")
					if !ok || !expandOK || collapse.X < 1500-width || collapse.X+collapse.W > 1492 || collapse.W < 28 || expand.X+expand.W > 1492 || expand.W < 26 {
						t.Fatalf("toolbar controls clipped or duplicated: collapse=%+v expand=%+v", collapse, expand)
					}
					track, trackOK := r.ui.Find("工作区")
					if !trackOK || expand.X < track.X+track.W+2 || collapse.X < expand.X+expand.W+2 {
						t.Fatalf("expand and collapse must stay outside tabs on the right: track=%+v expand=%+v collapse=%+v", track, expand, collapse)
					}
					// Verify New Tab hub cards & shortcuts open respective tabs cleanly.
					if r.d.activeWorkTabPtr().Kind == "newtab" {
						if !r.ui.HasText("搜索文件或输入 URL") || !r.ui.HasText("侧边聊天") || !r.ui.HasText("变更") {
							t.Fatal("new tab hub missing omnibox or action tiles")
						}
					}
					r.ui.Key(ui.Cmd, ui.Key2)
					if r.d.tab != 1 || r.d.activeWorkTabPtr().Kind != "files" {
						t.Fatal("tab 文件 shortcut failed")
					}
					r.ui.Key(ui.Cmd, ui.Key1)
					if r.d.tab != 0 || r.d.activeWorkTabPtr().Kind != "changes" {
						t.Fatal("tab 变更 shortcut failed")
					}
					click(t, r.ui, "隐藏标签页")
					if !r.d.preferences.RightCollapsed {
						t.Fatal("work panel collapse control is not clickable")
					}
					click(t, r.ui, "显示标签页")
					if r.d.preferences.RightCollapsed {
						t.Fatal("work panel cannot be reopened")
					}
				})
			}
		}
	}
}

func TestSidebarNewConversationPreservesRunningConversation(t *testing.T) {
	for _, collapsed := range []bool{false, true} {
		r := newTestRig(t, "conversation")
		r.d.preferences.LeftCollapsed = collapsed
		previous := r.d.current()
		previous.Busy = true
		previous.Draft = "保留追加指令"
		r.ui.Frame()
		create, ok := r.ui.Find("新对话")
		search, _ := r.ui.Find("搜索对话")
		if !ok || create.W <= 0 || !collapsed && create.Y+create.H > search.Y || collapsed && create.Y > 40 {
			t.Fatalf("new conversation control not above search or in titlebar: %+v", create)
		}
		click(t, r.ui, "新对话")
		r.settle()
		current := r.d.current()
		if current == previous || current.SessionID != "" || len(current.Items) != 0 || current.Draft != "" || current.Workspace != previous.Workspace {
			t.Fatal("new conversation did not open a blank view in the current workspace")
		}
		if !previous.Busy || previous.Draft != "保留追加指令" || previous.SessionID != "audit" {
			t.Fatal("creating a conversation modified the running conversation")
		}
	}
}

func TestReasoningStreamDisplayCompletionCancellationAndIsolation(t *testing.T) {
	r := newTestRig(t, "home")
	v := r.d.current()
	r.d.runtimeEvent(v, model.Event{Seq: 1, Type: "round_start"})
	for _, text := range []string{"核对输入。", "选择方案。"} {
		r.d.handleEvent(bridge.Event{Event: "reasoning_delta", ClientKey: v.Key, SessionID: "audit", Text: text})
	}
	r.ui.Frame()
	if !r.ui.HasText("正在思考…") || r.ui.HasText("核对输入。选择方案。") || len(v.Items) != 1 || v.Items[0].Text != "核对输入。选择方案。" {
		t.Fatal("reasoning did not stream collapsed into its own card")
	}
	click(t, r.ui, "思考过程")
	if !r.ui.HasText("核对输入。选择方案。") {
		t.Fatal("streaming reasoning cannot be expanded")
	}
	reasoning := v.reasoning
	r.d.handleEvent(bridge.Event{Event: "text_delta", ClientKey: v.Key, SessionID: "audit", Text: "最终回答"})
	r.d.runtimeEvent(v, model.Event{Seq: 2, Type: "assistant_message", Data: map[string]any{"text": "最终回答", "reasoning": "核对输入。选择方案。"}})
	r.ui.Frame()
	if reasoning.Pending || v.reasoning != nil || len(v.Items) != 2 || v.Items[1].Text != "最终回答" {
		t.Fatal("reasoning was duplicated or merged into the answer")
	}
	if !r.ui.HasText("核对输入。选择方案。") {
		t.Fatal("expanded reasoning collapsed unexpectedly on completion")
	}
	click(t, r.ui, "思考过程")
	if r.ui.HasText("核对输入。选择方案。") {
		t.Fatal("completed reasoning cannot be collapsed")
	}
	click(t, r.ui, "思考过程")
	if !r.ui.HasText("核对输入。选择方案。") {
		t.Fatal("completed reasoning cannot be expanded")
	}
	r.d.runtimeEvent(v, model.Event{Seq: 3, Type: "round_start"})
	r.d.handleEvent(bridge.Event{Event: "reasoning_delta", ClientKey: v.Key, SessionID: "audit", Text: "继续检查。"})
	partial := v.reasoning
	r.d.handleEvent(bridge.Event{Event: "run_done", ClientKey: v.Key, SessionID: "audit", Result: json.RawMessage(`{"exit_reason":"cancelled"}`)})
	if partial.Pending || !partial.Interrupted || partial.Text != "继续检查。" {
		t.Fatal("cancelled reasoning was lost or stayed pending")
	}
	other := newConversation("other-reasoning", v.Workspace, initialState())
	r.d.views[other.Key] = other
	count := len(v.Items)
	r.d.handleEvent(bridge.Event{Event: "reasoning_delta", ClientKey: other.Key, SessionID: "other-session", Text: "另一会话。"})
	if len(v.Items) != count || other.reasoning == nil || other.reasoning.Text != "另一会话。" {
		t.Fatal("reasoning crossed conversations")
	}
	r.d.handleEvent(bridge.Event{Event: "bridge_error", Fatal: true, Error: "Agent bridge exited"})
	if other.reasoning != nil || other.Items[0].Pending || !other.Items[0].Interrupted {
		t.Fatal("bridge exit left reasoning pending")
	}
}

func TestAttachmentsImportRemoveQueueAndCapabilityGate(t *testing.T) {
	r := newTestRig(t, "home")
	v := r.d.current()
	r.d.addAttachments(v, []string{"截图.png", "文档.pdf", "录音.wav", "演示.mp4"})
	r.settle()
	if v.Uploading || len(v.Attachments) != 4 {
		t.Fatal("attachment import did not complete")
	}
	click(t, r.ui, "移除附件 截图.png")
	if len(v.Attachments) != 3 {
		t.Fatal("attachment removal failed")
	}
	v.Busy = true
	v.Draft = "分析附件"
	r.ui.Frame()
	click(t, r.ui, "加入队列")
	if len(v.Queue) != 1 || len(v.Queue[0].Attachments) != 3 || len(v.Attachments) != 0 {
		t.Fatal("queued message lost its attachments")
	}
	r.d.finish(v, bridge.Event{Event: "run_done", Result: json.RawMessage(`{"exit_reason":"completed"}`)})
	r.settle()
	var sent *model.FeedItem
	for _, item := range v.Items {
		if item.Kind == "user" {
			sent = item
		}
	}
	if sent == nil || len(sent.Attachments) != 3 {
		t.Fatal("dequeued message did not retain attachments")
	}
	v.Busy = false
	v.Draft = "继续"
	v.Attachments = []model.Attachment{{AssetID: strings.Repeat("1", 64), Kind: "audio", Name: "录音.wav", Size: 512}}
	r.d.models[0].InputCapabilities.Audio = false
	r.d.submit()
	if v.Busy || len(v.Attachments) != 1 || v.Draft != "继续" || !strings.Contains(v.Error, "音频") {
		t.Fatal("unsupported attachment was sent or draft was lost")
	}
}

func TestEffortSliderPointerKeyboardAndDisabled(t *testing.T) {
	value, commits := "off", 0
	available := []string{"off", "minimal", "low", "medium", "high", "xhigh"}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(320).Padding(8).Children(func() {
			effortSlider(c, colors(false), value, available, func(next string) { value = next; commits++ })
		})
	}, 360, 150)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	if !tt.HasText("Faster") || !tt.HasText("Smarter") {
		t.Fatal("Faster/Smarter labels missing above effort slider")
	}
	rect, ok := tt.Find("思考强度滑条")
	if !ok {
		t.Fatal("slider missing")
	}
	y := rect.Y + rect.H/2
	tt.Press(rect.X+11, y)
	tt.Move(rect.X+rect.W-11, y)
	if commits != 0 {
		t.Fatal("drag sent intermediate bridge updates")
	}
	tt.Release(rect.X+rect.W-11, y)
	if value != "xhigh" || commits != 1 {
		t.Fatalf("drag result %s, commits %d", value, commits)
	}
	tt.Key(0, ui.KeyLeft)
	if value != "high" {
		t.Fatalf("arrow key stepped to %s, want high", value)
	}
	// Click directly on stop index 3 ("medium") along the padded track span.
	midX := rect.X + 12 + (rect.W-24)*3/5
	tt.Press(midX, y)
	tt.Release(midX, y)
	if value != "medium" {
		t.Fatalf("track click resulted in %s, want medium", value)
	}
	available = []string{"off"}
	tt.Frame()
	if !tt.HasText("选择支持思考强度的模型后可调整") {
		t.Fatal("disabled slider did not show unsupported hint")
	}
	tt.Press(rect.X+rect.W-12, y)
	tt.Release(rect.X+rect.W-12, y)
	if value != "medium" {
		t.Fatal("disabled slider changed effort")
	}
}

func TestModelMenuKeepsEffortAvailableAfterSwitch(t *testing.T) {
	r := newTestRig(t, "model-menu")
	if !r.ui.HasText("Faster") || !r.ui.HasText("Smarter") {
		t.Fatal("model menu should open folded on the effort panel with Faster/Smarter labels")
	}
	if _, ok := r.ui.Find("思考强度滑条"); !ok {
		t.Fatal("effort slider missing on folded model menu")
	}
	// Click the centered model name ghost button to expand the model list upward.
	click(t, r.ui, "展开模型列表")
	r.ui.Frame()
	click(t, r.ui, "切换至 fake")
	r.settle()
	if r.d.current().State.Model != "fake" {
		t.Fatal("model switch to fake failed")
	}
	// Selecting a model folds the popover back to the effort panel rather than closing it.
	if !r.d.modelOpen || r.d.modelListOpen {
		t.Fatalf("expected popover open & folded after selecting model, got open=%v listOpen=%v", r.d.modelOpen, r.d.modelListOpen)
	}
	r.ui.Frame()
	if !r.ui.HasText("不可用") {
		t.Fatal("unsupported model effort not disabled after folding back")
	}
	click(t, r.ui, "展开模型列表")
	r.ui.Frame()
	click(t, r.ui, "切换至 anthropic/claude-sonnet-4-6")
	r.settle()
	r.ui.Frame()
	if !r.d.modelOpen || r.d.modelListOpen {
		t.Fatalf("expected popover open & folded after switching back, got open=%v listOpen=%v", r.d.modelOpen, r.d.modelListOpen)
	}
	sliderRect, ok := r.ui.Find("思考强度滑条")
	if !ok {
		t.Fatal("effort slider did not reappear after selecting supported model")
	}
	// Click stop index 3 ("medium") on the 6-stop track.
	mx, my := sliderRect.X+11+(sliderRect.W-22)*3/5, sliderRect.Y+sliderRect.H/2
	r.ui.Press(mx, my)
	r.ui.Release(mx, my)
	r.settle()
	if r.d.current().State.Effort != "medium" {
		t.Fatalf("menu effort did not reach bridge: got %q", r.d.current().State.Effort)
	}
}

func TestModelMenuManyModelsFitsWindow(t *testing.T) {
	for _, size := range [][2]float32{{1030, 680}, {1500, 940}} {
		r := newTestRig(t, "home")
		r.ui.SetSize(int(size[0]), int(size[1]))
		r.ui.SetPreferences(ui.Preferences{ReduceMotion: true, TextScale: 1.2})
		for i := 0; i < 20; i++ {
			r.d.models = append(r.d.models, model.Model{ID: fmt.Sprintf("model-%d", i), Name: fmt.Sprintf("Model %d", i), Available: true})
		}
		click(t, r.ui, "切换模型")
		r.ui.Frame()
		sliderRect, ok := r.ui.Find("思考强度滑条")
		if !ok || sliderRect.W <= 0 || sliderRect.H <= 0 || sliderRect.Y < 0 || sliderRect.Y+sliderRect.H > size[1] {
			t.Fatalf("effort slider outside window %+v at %v", sliderRect, size)
		}
		headerFolded, ok := r.ui.Find("展开模型列表")
		if !ok {
			t.Fatal("centered model ghost toggle button missing")
		}
		click(t, r.ui, "展开模型列表")
		r.ui.Frame()
		headerExpanded, ok := r.ui.Find("收起模型列表")
		if !ok {
			t.Fatal("expanded model list toggle button missing")
		}
		// Header moves upward as the accordion expands upward at fixed width.
		if headerExpanded.Y >= headerFolded.Y {
			t.Fatalf("model list did not expand upward: foldedY=%.1f expandedY=%.1f at %v", headerFolded.Y, headerExpanded.Y, size)
		}
		manageRect, ok := r.ui.Find("配置 Provider 鉴权与模型")
		if !ok || manageRect.W <= 0 || manageRect.H <= 0 || manageRect.Y < 0 || manageRect.Y+manageRect.H > size[1] {
			t.Fatalf("manage button outside window %+v at %v", manageRect, size)
		}
		list, _ := r.ui.Find("切换至 fake")
		r.ui.Scroll(list.X+20, list.Y+10, 0, 1500)
		click(t, r.ui, "切换至 model-19")
		r.settle()
		r.ui.Frame()
		if r.d.current().State.Model != "model-19" {
			t.Fatal("last model cannot be selected")
		}
		if !r.d.modelOpen || r.d.modelListOpen {
			t.Fatalf("selecting model should fold back into effort panel: open=%v listOpen=%v", r.d.modelOpen, r.d.modelListOpen)
		}
		if _, ok := r.ui.Find("思考强度滑条"); !ok {
			t.Fatal("effort slider missing after folding back from model list")
		}
	}
}

func TestContextShowsBothSpeedMeasurements(t *testing.T) {
	r := newTestRig(t, "home")
	r.ui.SetSize(1030, 680)
	generation, request, wait := 300.0, 30.0, 5.0
	stats := &model.Statistics{TPS: &generation, LastTPS: &generation, RequestTPS: &request, Samples: []model.UsageSample{{FirstTokenSeconds: &wait}}}
	r.d.current().State.Statistics = stats
	r.d.client.(*fixtureClient).State.Statistics = stats
	click(t, r.ui, "上下文窗口详情")
	r.settle()
	for _, label := range []string{"请求整体速度", "最近首字等待", "300.0 tok/s", "30.0 tok/s", "5.00 秒"} {
		rect, ok := r.ui.Find(label)
		if !ok || rect.W <= 0 || rect.H <= 0 || rect.Y < 0 || rect.Y+rect.H > 680 {
			t.Fatalf("speed metric hidden: %s %+v", label, rect)
		}
	}
}

func TestBusyStatusDoesNotWrap(t *testing.T) {
	r := newTestRig(t, "conversation")
	r.ui.SetSize(1030, 680)
	r.ui.SetPreferences(ui.Preferences{ReduceMotion: true, TextScale: 1.2})
	v := r.d.current()
	v.Busy = true
	v.StartedAt = time.Now().Add(-65 * time.Second)
	r.ui.Frame()
	for _, label := range []string{"任务处理中", "1 分 5 秒"} {
		rect, ok := r.ui.Find(label)
		if !ok || rect.H > 24 || rect.W <= 0 {
			t.Fatalf("busy status wraps or vanishes: %s %+v", label, rect)
		}
	}
}

func TestComposerCompletionAndUndo(t *testing.T) {
	r := newTestRig(t, "home")
	click(t, r.ui, "任务输入")
	r.ui.Type("请看 @shell")
	if r.d.completion == nil || len(r.d.completion.Items) == 0 {
		t.Fatal("file completion not shown")
	}
	r.ui.Key(0, ui.KeyTab)
	if got := r.d.current().Draft; got != "请看 @desktop/native/shell.go " {
		t.Fatalf("completed %q", got)
	}
	r.ui.Key(ui.Cmd, ui.KeyZ)
	if got := r.d.current().Draft; got != "请看 @shell" {
		t.Fatalf("undo completion: %q", got)
	}
	r.ui.Command("selectAll")
	r.ui.Type("/mo")
	r.ui.Key(0, ui.KeyEnter)
	if got := r.d.current().Draft; got != "/model " {
		t.Fatalf("submenu draft: %q", got)
	}
	if r.d.completion == nil {
		t.Fatal("model submenu missing")
	}
	r.ui.Key(0, ui.KeyEscape)
	if got := r.d.current().Draft; got != "/model " {
		t.Fatalf("Escape erased draft: %q", got)
	}
}

func TestComposerIMEAndSendKeys(t *testing.T) {
	r := newTestRig(t, "home")
	click(t, r.ui, "任务输入")
	r.ui.Compose("zhong", 5)
	r.ui.Key(0, ui.KeyEnter)
	if r.d.current().Busy || len(r.d.current().Items) > 0 {
		t.Fatal("IME Enter submitted a task")
	}
	r.ui.Type("中文任务")
	r.ui.Compose("", 0)
	r.ui.Key(ui.Shift, ui.KeyEnter)
	if got := r.d.current().Draft; got != "中文任务\n" {
		t.Fatalf("Shift Enter: %q", got)
	}
	r.ui.Key(0, ui.KeyEnter)
	if !r.d.current().Busy || r.d.current().Items[0].Text != "中文任务" {
		t.Fatal("Enter did not submit")
	}
	r.settle()
}

func TestQueueRemoveAndCancel(t *testing.T) {
	r := newTestRig(t, "home")
	v := r.d.current()
	v.Busy = true
	v.Queue = []queuedPrompt{{Text: "first"}, {Text: "second"}}
	r.ui.Frame()
	click(t, r.ui, "取消排队消息 1")
	if len(v.Queue) != 1 || v.Queue[0].Text != "second" {
		t.Fatalf("queue %v", v.Queue)
	}
	r.d.handleEvent(bridge.Event{Event: "run_done", ClientKey: v.Key, Result: []byte(`{"exit_reason":"cancelled"}`)})
	if v.Busy || len(v.Queue) != 1 {
		t.Fatal("cancel executed a queued task")
	}
	r.settle()
}

func TestSettingsNavigationAndPiTabs(t *testing.T) {
	r := newTestRig(t, "home")
	click(t, r.ui, "设置")
	r.settle()
	if r.d.settings == nil {
		t.Fatal("settings not opened")
	}
	click(t, r.ui, "浅色")
	if r.d.preferences.Theme != "light" {
		t.Fatal("theme not changed")
	}
	click(t, r.ui, "模型与思考")
	r.settle()
	if !r.ui.HasText("Claude Sonnet 4.6") {
		t.Fatal("Pi model list missing in model settings")
	}
	click(t, r.ui, "Claude Sonnet 4.6")
	r.settle()
	if r.d.current().State.Model != "anthropic/claude-sonnet-4-6" {
		t.Fatal("settings did not switch to the reasoning model")
	}
	slider, ok := r.ui.Find("思考强度滑条")
	if !ok {
		t.Fatal("model settings missing effort slider")
	}
	before := r.d.current().State.DefaultEffort
	x, y := slider.X+11+(slider.W-22)*4/5, slider.Y+slider.H/2
	r.ui.Press(x, y)
	r.ui.Release(x, y)
	r.settle()
	if r.d.current().State.DefaultEffort != "high" {
		t.Fatalf("settings effort did not persist the supported level: before=%s after=%s", before, r.d.current().State.DefaultEffort)
	}
	click(t, r.ui, "Provider 鉴权")
	r.settle()
	if !r.ui.HasText("Anthropic") || !r.ui.HasText("OpenAI") {
		t.Fatal("Pi providers missing in provider settings")
	}
	click(t, r.ui, "扩展与技能")
	r.settle()
	if !r.ui.HasText("pi-git") || !r.ui.HasText("frontend-design") {
		t.Fatal("Pi extensions/skills missing in resources tab")
	}
	r.ui.Key(0, ui.KeyEscape)
	if r.d.settings != nil {
		t.Fatal("Escape did not close settings")
	}
}

func TestSessionRoutingAndStreaming(t *testing.T) {
	r := newTestRig(t, "home")
	first := r.d.current()
	second := newConversation("other", first.Workspace, initialState())
	second.SessionID = "other-session"
	r.d.views[second.Key] = second
	r.d.handleEvent(bridge.Event{Event: "text_delta", ClientKey: "other", SessionID: "other-session", Text: "Other result"})
	if len(first.Items) != 0 || len(second.Items) != 1 || second.Items[0].Text != "Other result" {
		t.Fatal("stream crossed conversation boundary")
	}
	r.d.handleEvent(bridge.Event{Event: "text_delta", ClientKey: "draft-0", SessionID: "other-session", Text: " more"})
	if len(first.Items) != 0 || second.Items[0].Text != "Other result more" {
		t.Fatal("session fallback routing failed")
	}
	r.d.handleEvent(bridge.Event{Event: "run_done", ClientKey: "other", SessionID: "other-session", Result: []byte(`{"exit_reason":"completed"}`)})
	if !second.Unread {
		t.Fatal("background result unread state missing")
	}
	r.settle()
}

func TestHistoryToolGroupingAndPreview(t *testing.T) {
	r := newTestRig(t, "conversation")
	if !r.ui.HasText("编辑了文件、查看了文件、运行了命令、搜索了代码") {
		t.Fatal("tool group summary missing")
	}
	if !r.ui.HasText(`mode := "system"`) {
		t.Fatal("edit diff missing")
	}
	click(t, r.ui, "编辑 desktop/native/shell.go")
	if r.ui.HasText(`mode := "system"`) {
		t.Fatal("edit details did not collapse")
	}
	click(t, r.ui, "编辑 desktop/native/shell.go")
	click(t, r.ui, "运行 go test ./...")
	if !r.ui.HasText("Shell") || !r.ui.HasText("成功") {
		t.Fatal("expanded shell card missing header or success status")
	}
	r.d.tab = 3
	r.d.current().Tasks = []model.Task{{ID: "one", Title: "Read changes", Status: "done"}}
	r.ui.Frame()
	if !r.ui.HasText("会话统计") {
		t.Fatal("usage panel missing")
	}
}

func TestMarkdownGFMAndHighlight(t *testing.T) {
	source := "## Heading\n\n**bold** and *italic* and ~~gone~~ and [link](https://example.test)\n\n- [x] done\n- [ ] todo\n\n| A | B |\n| - | - |\n| one | two |\n\n```go\nfunc main() {}\n```\n"
	doc := parseMarkdown(source)
	kinds := map[string]bool{}
	for _, block := range doc.Blocks {
		kinds[block.Kind] = true
	}
	for _, kind := range []string{"heading", "paragraph", "list", "table", "code"} {
		if !kinds[kind] {
			t.Fatalf("%s block absent", kind)
		}
	}
	lines := highlight("const value = 1", "typescript")
	found := false
	for _, line := range lines {
		for _, span := range line {
			if span.Text == "const" {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("code lexer not used")
	}
}

func TestCodeBlockLineLayout(t *testing.T) {
	r := newTestRig(t, "conversation")
	first, ok := r.ui.Find("version := v.refreshVersion")
	if !ok {
		t.Fatal("first code line missing")
	}
	second, ok := r.ui.Find("v.Changes = changes")
	if !ok || second.Y <= first.Y {
		t.Fatalf("code lines must be vertically stacked: ok=%v first=%+v second=%+v", ok, first, second)
	}
}

func TestNativeKeyboardAndCustomContextMenus(t *testing.T) {
	r := newTestRig(t, "home")
	r.ui.Key(ui.Cmd, ui.KeyB)
	if !r.d.preferences.LeftCollapsed {
		t.Fatal("sidebar shortcut failed")
	}
	r.ui.Key(ui.Cmd|ui.Shift, ui.KeyB)
	if !r.d.preferences.RightCollapsed {
		t.Fatal("work panel shortcut failed")
	}
	r.ui.Key(ui.Cmd, ui.Key2)
	if r.d.tab != 1 || r.d.preferences.RightCollapsed {
		t.Fatal("work tab shortcut failed")
	}
	r.ui.Key(ui.Cmd, ui.KeyB)
	if err := r.ui.RightClick("审查工作区的未提交改动"); err != nil {
		t.Fatal(err)
	}
	r.ui.Frame()
	click(t, r.ui, "重命名")
	r.ui.Frame()
	if r.d.renameID != "audit" || r.d.modal != "rename" {
		t.Fatalf("rename context menu failed: id=%q modal=%q", r.d.renameID, r.d.modal)
	}
	r.ui.Key(0, ui.KeyEscape)
	r.ui.Key(ui.Cmd, ui.KeyK)
	if r.d.modal != "palette" {
		t.Fatal("palette shortcut failed")
	}
	r.ui.Key(0, ui.KeyEscape)
	if r.d.modal != "" {
		t.Fatal("palette escape failed")
	}
}

func TestNativeUpdateControls(t *testing.T) {
	r := newTestRig(t, "home")
	u := r.d.updates.(*fixtureUpdates)
	click(t, r.ui, "设置")
	r.settle()
	r.ui.Scroll(900, 650, 0, 600)
	click(t, r.ui, "启用自动检查更新")
	if u.checks {
		t.Fatal("automatic checks preference not changed")
	}
	click(t, r.ui, "启用自动下载并安装")
	if !u.downloads {
		t.Fatal("automatic downloads preference not changed")
	}
	click(t, r.ui, "关于")
	click(t, r.ui, "检查更新")
	if u.count != 1 {
		t.Fatal("manual update check not dispatched")
	}
}
