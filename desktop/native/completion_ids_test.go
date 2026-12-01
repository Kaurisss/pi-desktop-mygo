package main

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"pi.desktop/internal/model"
)

func TestSlashCompletionUsesSidecarCommandNames(t *testing.T) {
	r := newTestRig(t, "home")
	v := r.d.current()
	v.State.AvailableEfforts = []string{"low", "high", "max"}
	r.d.client.(*fixtureClient).State = v.State
	clickInput(t, r.ui, "任务输入")
	r.ui.Type("/")
	if !r.ui.HasText("/tree") || !r.ui.HasText("/thinking") {
		t.Fatal("bare slash did not open the command menu")
	}
	r.ui.Type("thi")
	if r.ui.HasText("/tree") || !r.ui.HasText("/thinking") {
		t.Fatal("slash prefix did not filter the command menu")
	}
	r.ui.Key(ui.Shift, ui.KeyTab)
	if v.State.Effort != "high" || r.ui.HasText("/tree") {
		t.Fatalf("Shift+Tab accepted a completion instead of cycling thinking: %q, effort=%s", v.Draft, v.State.Effort)
	}
	if v.Draft != "/thi" {
		t.Fatalf("cycling thinking changed the draft: %q", v.Draft)
	}
	r.ui.Key(0, ui.KeyTab)
	if v.Draft != "/thinking " || !r.ui.HasText("max") || r.ui.HasText("medium") {
		t.Fatalf("thinking completion did not replace the command and show supported arguments: %q", v.Draft)
	}
	r.ui.Key(0, ui.KeyEscape)
	if r.ui.HasText("max") || v.Draft != "/thinking " {
		t.Fatal("Escape did not dismiss the menu and preserve the draft")
	}
}

func TestUnknownSlashRequiresExplicitTextSend(t *testing.T) {
	r := newTestRig(t, "home")
	v := r.d.current()
	var sent any
	var mu sync.Mutex
	r.d.client = auditRequester(func(_ context.Context, method string, params, target any) error {
		switch method {
		case "runSlash":
			return json.Unmarshal([]byte(`{"action":"unknown"}`), target)
		case "sendPrompt":
			mu.Lock()
			sent = params
			mu.Unlock()
			return json.Unmarshal([]byte(`{"sessionId":"text-session","runId":"text-run","disposition":"started"}`), target)
		}
		return nil
	})
	v.Draft = "/some/path what is this"
	r.d.submit()
	r.settle()
	mu.Lock()
	autoSent := sent != nil
	mu.Unlock()
	if autoSent || v.Busy || v.Draft != "/some/path what is this" {
		t.Fatalf("unknown command lost the draft or started a run: %q, busy=%v", v.Draft, v.Busy)
	}
	attachment := model.Attachment{AssetID: "image-probe", Name: "probe.png", Kind: "image"}
	v.Attachments = []model.Attachment{attachment}
	v.Uploading = true
	r.ui.Frame()
	if item, ok := r.ui.Access("按文字发送"); !ok || !item.Disabled {
		t.Fatal("send as text must wait for attachment uploads")
	}
	v.Uploading = false
	r.ui.Frame()
	click(t, r.ui, "按文字发送")
	r.settle()
	mu.Lock()
	defer mu.Unlock()
	params, ok := sent.(map[string]any)
	if !ok || params["literal"] != true || params["text"] != "/some/path what is this" {
		t.Fatalf("explicit text send did not preserve the original input: %v", sent)
	}
	attachments, _ := params["attachments"].([]model.Attachment)
	if len(attachments) != 1 || attachments[0].AssetID != attachment.AssetID || len(v.Attachments) != 0 {
		t.Fatalf("attachment did not move from the composer to the request: sent=%+v, draft=%+v", attachments, v.Attachments)
	}
}

func TestUnknownSlashReplyPreservesNewDraft(t *testing.T) {
	r := newTestRig(t, "home")
	v := r.d.current()
	reply := make(chan struct{})
	r.d.client = auditRequester(func(ctx context.Context, method string, _ any, target any) error {
		if method != "runSlash" {
			return nil
		}
		select {
		case <-reply:
			return json.Unmarshal([]byte(`{"action":"unknown"}`), target)
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	v.Draft = "/missing"
	r.d.submit()
	v.Draft = "New paragraph"
	close(reply)
	deadline := time.After(time.Second)
	for v.SlashPending {
		select {
		case fn := <-r.queue:
			fn()
		case <-deadline:
			t.Fatal("missing slash reply")
		}
	}
	if v.Draft != "New paragraph" || v.UnknownCommand != "" {
		t.Fatalf("unknown command replaced the new draft: %q, command %q", v.Draft, v.UnknownCommand)
	}
}

func TestNewSideChatUsesItsOwnSlashCatalog(t *testing.T) {
	r := newTestRig(t, "conversation")
	main := r.d.current()
	r.d.client = auditRequester(func(_ context.Context, method string, params, target any) error {
		if method == "getState" && isSideChatKey(model.String(params.(map[string]any)["clientKey"])) {
			return json.Unmarshal([]byte(`{"commands":[{"name":"side-probe","source":"extension"}]}`), target)
		}
		return nil
	})
	tab := r.d.openWorkKind("chat")
	chat := r.d.sideChats[tab.ChatKey]
	chat.Draft = "/"
	first := r.d.suggestions(chat, 1)
	if first == nil || !slices.ContainsFunc(first.Items, func(item suggestion) bool { return item.Value == "/tree" }) {
		t.Fatal("slash completion was missing before the side chat sent its first message")
	}
	deadline := time.After(time.Second)
	for len(chat.State.Commands) != 1 || chat.State.Commands[0].Name != "side-probe" {
		select {
		case fn := <-r.queue:
			fn()
		case <-deadline:
			t.Fatal("side chat did not load its own command catalog")
		}
	}
	loaded := r.d.suggestions(chat, 1)
	if loaded == nil || len(loaded.Items) != 1 || loaded.Items[0].Value != "/side-probe" || len(main.State.Commands) < 2 {
		t.Fatal("the side chat's command catalog must update independently of the main conversation")
	}
}

func TestPromptAndSkillCommandsUseSlashRoute(t *testing.T) {
	r := newTestRig(t, "home")
	v := r.d.current()
	v.State.Commands = []model.Command{
		{Name: "review", Source: "prompt"},
		{Name: "skill:test", Source: "skill"},
	}
	slash := 0
	r.d.client = auditRequester(func(_ context.Context, method string, params, target any) error {
		switch method {
		case "runSlash":
			slash++
			return json.Unmarshal([]byte(`{"action":"handled"}`), target)
		}
		return nil
	})
	for _, text := range []string{"/review", "/skill:test"} {
		v.Draft = text
		r.d.submit()
		r.settle()
	}
	if slash != 2 {
		t.Fatalf("expected two slash command requests, got %d", slash)
	}
}

func TestSettingsSlashOpensSettings(t *testing.T) {
	r := newTestRig(t, "home")
	v := r.d.current()
	r.d.slash("/settings", v)
	if r.d.settings == nil || r.d.settings.Tab != "general" {
		t.Fatal("/settings did not open settings")
	}
}

func TestTreeSlashOpensPickerAndSwitchesBranch(t *testing.T) {
	r := newTestRig(t, "conversation")
	v := r.d.current()
	r.d.client = auditRequester(func(_ context.Context, method string, params, target any) error {
		switch method {
		case "getSessionTree":
			return json.Unmarshal([]byte(`{"leafId":"leaf","nodes":[{"id":"other","role":"user","label":"Other branch"},{"id":"leaf","role":"user","label":"Current branch","active":true}]}`), target)
		case "switchTree":
			if params.(map[string]any)["entryId"] != "other" {
				panic("selected tree node ID was lost")
			}
			return json.Unmarshal([]byte(`{"state":{"sessionId":"audit"},"detail":{"messages":[{"role":"user","content":[{"type":"text","text":"Chosen history"}]}]}}`), target)
		default:
			panic("tree navigation sent an unexpected request: " + method)
		}
	})
	v.Draft = "/tree"
	r.d.submit()
	for deadline := time.Now().Add(time.Second); !r.ui.HasText("Current branch"); {
		if time.Now().After(deadline) {
			t.Fatalf("/tree did not load the active branch: modal=%q, error=%s", r.d.modal, v.Error)
		}
		r.settle()
	}
	if v.Busy || !r.ui.HasText("会话树") || !r.ui.HasText("Current branch") {
		t.Fatalf("/tree did not open a local picker for the active branch: modal=%q, error=%s, texts=%q", r.d.modal, v.Error, r.ui.Texts())
	}
	r.ui.Key(0, ui.KeyEscape)
	if r.d.modal != "" || len(v.Items) < 2 {
		t.Fatal("escaping the picker changed the conversation")
	}
	v.Draft = "/tree"
	r.d.submit()
	for deadline := time.Now().Add(time.Second); !r.ui.HasText("Other branch"); {
		if time.Now().After(deadline) {
			t.Fatalf("/tree did not load the branch list: modal=%q, error=%s", r.d.modal, v.Error)
		}
		r.settle()
	}
	click(t, r.ui, "Other branch")
	click(t, r.ui, "切换分支")
	r.settle()
	if v.Busy || r.d.modal != "" || len(v.Items) != 1 || v.Items[0].Text != "Chosen history" {
		t.Fatalf("branch switch did not install the new history: %+v", v.Items)
	}
}
