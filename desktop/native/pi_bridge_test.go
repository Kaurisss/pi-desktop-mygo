package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"minicode.desktop/internal/bridge"
	"minicode.desktop/internal/model"
)

func TestPiSidecarBridgeRoundTrip(t *testing.T) {
	root := projectRoot()
	cmd := bridge.Launch(root, filepath.Join(root, "desktop", "native", "resources"), t.TempDir())
	client, err := bridge.Start(cmd, func(bridge.Event) {})
	if err != nil {
		t.Fatalf("failed to start pi sidecar: %v", err)
	}
	defer func() { _ = client.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var initRes struct {
		ProtocolVersion   int             `json:"protocolVersion"`
		MinClientProtocol int             `json:"minClientProtocol"`
		Capabilities      []string        `json:"capabilities"`
		Sessions          []model.Session `json:"sessions"`
		Models            []model.Model   `json:"models"`
		Commands          []model.Command `json:"commands"`
		PiConfig          model.PiConfig  `json:"piConfig"`
		State             model.State     `json:"state"`
	}
	if err := client.Request(ctx, "initialize", map[string]any{
		"clientKey": "test-client",
		"workspace": root,
	}, &initRes); err != nil {
		t.Fatalf("initialize failed: %v", err)
	}
	if initRes.ProtocolVersion != 3 {
		t.Fatalf("expected protocolVersion 3, got %d", initRes.ProtocolVersion)
	}
	if len(initRes.Models) == 0 {
		t.Fatal("expected non-empty Pi model catalog")
	}
	if len(initRes.PiConfig.Providers) == 0 {
		t.Fatal("expected non-empty Pi providers list")
	}
	if initRes.PiConfig.AgentDir == "" {
		t.Fatal("expected Pi agentDir to be reported")
	}
	if initRes.State.SessionID == "" {
		t.Fatal("expected initial Pi sessionId")
	}

	var state model.State
	if err := client.Request(ctx, "getState", map[string]any{
		"clientKey": "test-client",
		"workspace": root,
		"sessionId": initRes.State.SessionID,
	}, &state); err != nil {
		t.Fatalf("getState failed: %v", err)
	}
	if state.SessionID != initRes.State.SessionID {
		t.Fatalf("sessionId mismatch: got %q want %q", state.SessionID, initRes.State.SessionID)
	}
}

func TestPiSidecarRenameSessionRoundTrip(t *testing.T) {
	root := projectRoot()
	agentDir := t.TempDir()
	ws := t.TempDir()
	sessDir := filepath.Join(agentDir, "sessions", "test-ws")
	if err := os.MkdirAll(sessDir, 0755); err != nil {
		t.Fatal(err)
	}
	sessID := "rename-test-session-1"
	sessFile := filepath.Join(sessDir, "2026-11-30T00-00-00-000Z_"+sessID+".jsonl")
	header, _ := json.Marshal(map[string]any{
		"type":      "session",
		"version":   3,
		"id":        sessID,
		"timestamp": "2026-11-30T00:00:00.000Z",
		"cwd":       ws,
	})
	userEntry, _ := json.Marshal(map[string]any{
		"type":      "message",
		"id":        "entry-1",
		"parentId":  nil,
		"timestamp": "2026-11-30T00:00:01.000Z",
		"message":   map[string]any{"role": "user", "content": "初始消息内容"},
	})
	if err := os.WriteFile(sessFile, append(append(header, '\n'), append(userEntry, '\n')...), 0644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PI_CODING_AGENT_DIR", agentDir)
	cmd := bridge.Launch(root, filepath.Join(root, "desktop", "native", "resources"), t.TempDir())
	client, err := bridge.Start(cmd, func(bridge.Event) {})
	if err != nil {
		t.Fatalf("failed to start pi sidecar: %v", err)
	}
	defer func() { _ = client.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var sessions []model.Session
	if err := client.Request(ctx, "renameSession", map[string]any{
		"clientKey": "test-rename",
		"workspace": ws,
		"sessionId": sessID,
		"title":     "重命名后的会话标题",
	}, &sessions); err != nil {
		t.Fatalf("renameSession failed: %v", err)
	}
	found := false
	for _, s := range sessions {
		if s.ID == sessID {
			found = true
			if s.Title != "重命名后的会话标题" {
				t.Fatalf("expected renamed title %q, got %q", "重命名后的会话标题", s.Title)
			}
		}
	}
	if !found {
		t.Fatalf("renamed session %q not found in listSessions: %+v", sessID, sessions)
	}
}

func TestExtensionUIRequestFlow(t *testing.T) {
	d := newDesktop(func(fn func()) { fn() })
	called := make(chan struct {
		method string
		params map[string]any
	}, 1)
	d.client = fakeRequester(func(_ context.Context, method string, params any, _ any) error {
		m, _ := params.(map[string]any)
		called <- struct {
			method string
			params map[string]any
		}{method: method, params: m}
		return nil
	})

	reqRaw, _ := json.Marshal(model.ExtensionUIRequest{
		ID:      "dlg-1",
		Method:  "confirm",
		Title:   "Confirm action",
		Message: "Proceed?",
	})
	d.handleEvent(bridge.Event{
		Event:     "extension_ui_request",
		ClientKey: d.active,
		Request:   reqRaw,
	})
	if d.extDialog == nil || d.extDialog.Request.ID != "dlg-1" {
		t.Fatalf("expected active extension dialog dlg-1, got %+v", d.extDialog)
	}

	d.resolveExtensionDialog("", true, false)
	if d.extDialog != nil {
		t.Fatal("expected dialog to clear after resolution")
	}
	select {
	case req := <-called:
		if req.method != "respondExtensionUI" {
			t.Fatalf("expected respondExtensionUI call, got %q", req.method)
		}
		if req.params["id"] != "dlg-1" || req.params["confirmed"] != true {
			t.Fatalf("unexpected respondExtensionUI params: %+v", req.params)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for respondExtensionUI call")
	}

	// Verify status & widget updates
	statusRaw, _ := json.Marshal(model.ExtensionUIRequest{
		ID:         "st-1",
		Method:     "setStatus",
		StatusKey:  "lint",
		StatusText: "lint: ok",
	})
	d.handleEvent(bridge.Event{Event: "extension_ui_request", ClientKey: d.active, Request: statusRaw})
	if len(d.current().State.StatusItems) != 1 || d.current().State.StatusItems[0].Text != "lint: ok" {
		t.Fatalf("expected status item to be recorded, got %+v", d.current().State.StatusItems)
	}
}

type fakeRequester func(context.Context, string, any, any) error

func (f fakeRequester) Request(ctx context.Context, method string, params any, target any) error {
	return f(ctx, method, params, target)
}
