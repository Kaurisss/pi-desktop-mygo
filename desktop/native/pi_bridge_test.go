package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pi.desktop/internal/bridge"
	"pi.desktop/internal/model"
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

func TestPiSidecarAttachmentLimitsLeaveNoManagedCopies(t *testing.T) {
	root := projectRoot()
	t.Setenv("PI_CODING_AGENT_DIR", t.TempDir())
	workspace := t.TempDir()
	cmd := bridge.Launch(root, filepath.Join(root, "desktop", "native", "resources"), t.TempDir())
	client, err := bridge.Start(cmd, func(bridge.Event) {})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	makeImage := func(name string, size int64) string {
		t.Helper()
		path := filepath.Join(workspace, name+".png")
		if err := os.WriteFile(path, []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(path, size); err != nil {
			t.Fatal(err)
		}
		return path
	}
	first := makeImage("first", 12_000_000)
	second := makeImage("second", 12_000_000)
	var imported []model.Attachment
	if err := client.Request(ctx, "importAttachments", map[string]any{"paths": []string{first}}, &imported); err != nil || len(imported) != 1 {
		t.Fatalf("initial import failed: attachments=%+v err=%v", imported, err)
	}
	var managed struct{ Path string }
	if err := client.Request(ctx, "attachmentPath", map[string]any{"assetId": imported[0].AssetID}, &managed); err != nil {
		t.Fatal(err)
	}
	var tooMany []string
	for index := range 11 {
		tooMany = append(tooMany, makeImage(fmt.Sprintf("small-%d", index), 32))
	}
	for _, test := range []struct {
		name     string
		paths    []string
		existing []string
	}{
		{"oversized file", []string{makeImage("oversized", 24_000_001)}, nil},
		{"combined size", []string{tooMany[0], second}, []string{imported[0].AssetID}},
		{"too many files", tooMany, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := client.Request(ctx, "importAttachments", map[string]any{"paths": test.paths, "existingAssetIds": test.existing}, nil)
			if err == nil || !strings.Contains(err.Error(), "24 MB") {
				t.Errorf("expected attachment limit error, got %v", err)
			}
			entries, err := os.ReadDir(filepath.Dir(managed.Path))
			if err != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(managed.Path) {
				t.Fatalf("rejected batch changed the managed files: entries=%v err=%v", entries, err)
			}
		})
	}
	var atLimit []model.Attachment
	if err := client.Request(ctx, "importAttachments", map[string]any{
		"paths": []string{first, second, second}, "existingAssetIds": []string{imported[0].AssetID},
	}, &atLimit); err != nil || len(atLimit) != 2 {
		t.Fatalf("expected a 24 MB draft with duplicates to fit: attachments=%+v err=%v", atLimit, err)
	}
}

func TestPiSidecarEphemeralSideChatInheritsParentContext(t *testing.T) {
	root := projectRoot()
	sidecarDist := filepath.Join(root, "desktop", "pi-sidecar", "dist", "index.js")
	if _, err := os.Stat(sidecarDist); err != nil {
		t.Skipf("pi-sidecar dist not built (%s); run `npm --prefix desktop/pi-sidecar run build`", sidecarDist)
	}

	agentDir := t.TempDir()
	ws := t.TempDir()
	sessDir := filepath.Join(agentDir, "sessions", "test-ws")
	if err := os.MkdirAll(sessDir, 0755); err != nil {
		t.Fatal(err)
	}
	parentID := "parent-context-session-1"
	sessFile := filepath.Join(sessDir, "2026-11-30T00-00-00-000Z_"+parentID+".jsonl")
	header, _ := json.Marshal(map[string]any{
		"type":      "session",
		"version":   3,
		"id":        parentID,
		"timestamp": "2026-11-30T00:00:00.000Z",
		"cwd":       ws,
	})
	userEntry, _ := json.Marshal(map[string]any{
		"type":      "message",
		"id":        "entry-u1",
		"parentId":  nil,
		"timestamp": "2026-11-30T00:00:01.000Z",
		"message":   map[string]any{"role": "user", "content": "正在排查 WebView2 嵌入边框问题"},
	})
	assistantEntry, _ := json.Marshal(map[string]any{
		"type":      "message",
		"id":        "entry-a1",
		"parentId":  "entry-u1",
		"timestamp": "2026-11-30T00:00:02.000Z",
		"message": map[string]any{
			"role":       "assistant",
			"content":    []any{map[string]any{"type": "text", "text": "已定位到 glass.Glass 叠加描边的问题。"}},
			"api":        "anthropic-messages",
			"provider":   "anthropic",
			"model":      "claude-sonnet-4-6",
			"stopReason": "stop",
			"usage": map[string]any{
				"input":       1200,
				"output":      180,
				"cacheRead":   0,
				"cacheWrite":  0,
				"totalTokens": 1380,
				"cost":        map[string]any{"input": 0, "output": 0, "cacheRead": 0, "cacheWrite": 0, "total": 0},
			},
			"timestamp": 1732924802000,
		},
	})
	content := append(append(header, '\n'), append(userEntry, '\n')...)
	content = append(content, append(assistantEntry, '\n')...)
	if err := os.WriteFile(sessFile, content, 0644); err != nil {
		t.Fatal(err)
	}

	// Provision a deterministic offline provider + 2 models so setModel/sendPrompt pass auth
	// checks without touching the network.
	stubBodies := make(chan string, 32)
	stubLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		select {
		case stubBodies <- string(body):
		default:
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"offline stub"}}`))
	}))
	defer stubLLM.Close()
	modelsJSON, _ := json.Marshal(map[string]any{
		"providers": map[string]any{
			"offline-test": map[string]any{
				"name":    "Offline Test",
				"baseUrl": stubLLM.URL + "/v1",
				"apiKey":  "offline-test-key",
				"api":     "openai-completions",
				"models": []map[string]any{
					{"id": "model-a", "name": "Offline Model A", "input": []string{"text", "image"}},
					{"id": "model-b", "name": "Offline Model B", "input": []string{"text", "image"}},
				},
			},
		},
	})
	if err := os.WriteFile(filepath.Join(agentDir, "models.json"), modelsJSON, 0644); err != nil {
		t.Fatal(err)
	}
	settingsJSON, _ := json.Marshal(map[string]any{
		"defaultProvider": "offline-test",
		"defaultModel":    "model-a",
	})
	if err := os.WriteFile(filepath.Join(agentDir, "settings.json"), settingsJSON, 0644); err != nil {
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

	// Request state for an ephemeral side chat linked to the parent session.
	var state struct {
		SessionID   string       `json:"sessionId"`
		SessionFile string       `json:"sessionFile"`
		Usage       *model.Usage `json:"usage"`
	}
	if err := client.Request(ctx, "getState", map[string]any{
		"clientKey":       "sidechat-1",
		"workspace":       ws,
		"ephemeral":       true,
		"parentClientKey": "main-draft-1",
		"parentSessionId": parentID,
	}, &state); err != nil {
		t.Fatalf("sidechat getState failed: %v", err)
	}
	if state.SessionFile != "" {
		t.Fatalf("ephemeral side chat must stay in-memory (empty sessionFile), got %q", state.SessionFile)
	}
	if state.SessionID == parentID {
		t.Fatalf("ephemeral side chat must get its own isolated sessionId, got parent %q", state.SessionID)
	}
	if state.Usage == nil || state.Usage.Input < 1200 {
		t.Fatalf("expected side chat to inherit parent token usage (>=1200 input), got %+v", state.Usage)
	}

	// Verify the side chat's in-memory session actually contains the parent conversation messages.
	var detail model.Detail
	if err := client.Request(ctx, "getSession", map[string]any{
		"clientKey": "sidechat-1",
		"workspace": ws,
		"sessionId": state.SessionID,
	}, &detail); err != nil {
		t.Fatalf("sidechat getSession failed: %v", err)
	}
	items := model.History(detail)
	joined := ""
	for _, it := range items {
		joined += it.Text + "\n"
	}
	if !strings.Contains(joined, "正在排查 WebView2 嵌入边框问题") || !strings.Contains(joined, "已定位到 glass.Glass 叠加描边的问题。") {
		t.Fatalf("side chat did not inherit parent messages: %q", joined)
	}

	// Persisted session list must remain untouched (only parent session, no sidechat files).
	var sessions []model.Session
	if err := client.Request(ctx, "listSessions", map[string]any{"workspace": ws}, &sessions); err != nil {
		t.Fatalf("listSessions failed: %v", err)
	}
	if len(sessions) != 1 || sessions[0].ID != parentID {
		t.Fatalf("expected only parent session persisted, got %+v", sessions)
	}

	// Verify LRU protection (#3): opening 9 other sessions (> MAX_ACTIVE_SLOTS=8) must NOT evict an open ephemeral side chat.
	var winSide struct {
		SessionID   string `json:"sessionId"`
		SessionFile string `json:"sessionFile"`
	}
	if err := client.Request(ctx, "getState", map[string]any{
		"clientKey": "w1-sidechat-lru",
		"workspace": ws,
		"ephemeral": true,
	}, &winSide); err != nil {
		t.Fatalf("w1-sidechat-lru getState failed: %v", err)
	}
	if winSide.SessionFile != "" {
		t.Fatalf("window-prefixed sidechat must be ephemeral, got sessionFile=%q", winSide.SessionFile)
	}
	for i := 0; i < 9; i++ {
		var tmpState struct {
			SessionID string `json:"sessionId"`
		}
		if err := client.Request(ctx, "getState", map[string]any{
			"clientKey": fmt.Sprintf("w1-main-lru-%d", i),
			"workspace": ws,
		}, &tmpState); err != nil {
			t.Fatalf("main-lru-%d getState failed: %v", i, err)
		}
	}
	var winSideAfter struct {
		SessionID string `json:"sessionId"`
	}
	if err := client.Request(ctx, "getState", map[string]any{
		"clientKey": "w1-sidechat-lru",
		"workspace": ws,
		"ephemeral": true,
	}, &winSideAfter); err != nil {
		t.Fatalf("w1-sidechat-lru getState after LRU pressure failed: %v", err)
	}
	if winSideAfter.SessionID != winSide.SessionID {
		t.Fatalf("open ephemeral side chat was evicted by LRU: before=%q after=%q", winSide.SessionID, winSideAfter.SessionID)
	}
	if err := client.Request(ctx, "closeSlot", map[string]any{"clientKey": "w1-sidechat-lru"}, nil); err != nil {
		t.Fatalf("closeSlot failed: %v", err)
	}
	// Resetting a live side chat must still work via resetSession.
	var resetState struct {
		SessionID   string `json:"sessionId"`
		SessionFile string `json:"sessionFile"`
	}
	if err := client.Request(ctx, "resetSession", map[string]any{
		"clientKey": "w1-sidechat-reset",
		"workspace": ws,
		"ephemeral": true,
	}, &resetState); err != nil {
		t.Fatalf("resetSession on side chat failed: %v", err)
	}
	if resetState.SessionID == "" || resetState.SessionFile != "" {
		t.Fatalf("unexpected resetSession side chat state: %+v", resetState)
	}

	// Verify cold-start closeSlot race (#4): sendPrompt + immediate closeSlot in one atomic write
	// ensures sendPrompt enters ensureSlot first and closeSlot cancels it mid-flight without starting a run.
	coldCmd := bridge.Launch(root, filepath.Join(root, "desktop", "native", "resources"), t.TempDir())
	req1, _ := json.Marshal(map[string]any{
		"id":     1,
		"method": "sendPrompt",
		"params": map[string]any{
			"clientKey": "w1-sidechat-cold",
			"workspace": ws,
			"ephemeral": true,
			"text":      "should be cancelled during cold start",
		},
	})
	req2, _ := json.Marshal(map[string]any{
		"id":     2,
		"method": "closeSlot",
		"params": map[string]any{
			"clientKey": "w1-sidechat-cold",
		},
	})
	coldCmd.Stdin = strings.NewReader(string(req1) + "\n" + string(req2) + "\n")
	coldOut, err := coldCmd.Output()
	if err != nil {
		t.Fatalf("cold-start closeSlot sidecar run failed: %v", err)
	}
	var gotCloseOK, gotPromptClosedErr, gotRunStarted bool
	for _, line := range strings.Split(strings.TrimSpace(string(coldOut)), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var msg map[string]any
		if json.Unmarshal([]byte(line), &msg) != nil {
			continue
		}
		if msg["event"] == "run_started" && msg["clientKey"] == "w1-sidechat-cold" {
			gotRunStarted = true
		}
		if id, ok := msg["id"].(float64); ok {
			if id == 2 && msg["error"] == nil {
				gotCloseOK = true
			}
			if id == 1 && msg["error"] != nil {
				gotPromptClosedErr = true
			}
		}
	}
	if !gotCloseOK || !gotPromptClosedErr || gotRunStarted {
		t.Fatalf("cold-start closeSlot did not cancel in-flight sendPrompt: closeOK=%v promptErr=%v runStarted=%v raw=%s",
			gotCloseOK, gotPromptClosedErr, gotRunStarted, string(coldOut))
	}

	// Verify concurrent cold-start sendPrompt + getState share one initialization without "会话已关闭"
	// AND resetSession + immediate sendPrompt execute in order on one single sessionId.
	raceCmd := bridge.Launch(root, filepath.Join(root, "desktop", "native", "resources"), t.TempDir())
	cReq1, _ := json.Marshal(map[string]any{
		"id":     1,
		"method": "sendPrompt",
		"params": map[string]any{
			"clientKey": "w1-sidechat-concurrent",
			"workspace": ws,
			"ephemeral": true,
			"text":      "first concurrent prompt",
			"model":     "offline-test/model-a",
		},
	})
	cReq2, _ := json.Marshal(map[string]any{
		"id":     2,
		"method": "getState",
		"params": map[string]any{
			"clientKey": "w1-sidechat-concurrent",
			"workspace": ws,
			"ephemeral": true,
		},
	})
	rReq1, _ := json.Marshal(map[string]any{
		"id":     3,
		"method": "resetSession",
		"params": map[string]any{
			"clientKey": "w1-sidechat-reset-race",
			"workspace": ws,
			"ephemeral": true,
		},
	})
	rReq2, _ := json.Marshal(map[string]any{
		"id":     4,
		"method": "sendPrompt",
		"params": map[string]any{
			"clientKey": "w1-sidechat-reset-race",
			"workspace": ws,
			"ephemeral": true,
			"text":      "prompt right after reset",
			"model":     "offline-test/model-a",
		},
	})
	raceCmd.Stdin = strings.NewReader(
		string(cReq1) + "\n" + string(cReq2) + "\n" + string(rReq1) + "\n" + string(rReq2) + "\n",
	)
	raceOut, err := raceCmd.Output()
	if err != nil {
		t.Fatalf("concurrent sidechat sidecar run failed: %v", err)
	}
	respByID := map[int]map[string]any{}
	for _, line := range strings.Split(strings.TrimSpace(string(raceOut)), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var msg map[string]any
		if json.Unmarshal([]byte(line), &msg) != nil {
			continue
		}
		if id, ok := msg["id"].(float64); ok {
			respByID[int(id)] = msg
		}
	}
	for _, id := range []int{1, 2, 3, 4} {
		msg := respByID[id]
		if msg == nil || msg["error"] != nil {
			t.Fatalf("concurrent request id=%d failed: %+v raw=%s", id, msg, string(raceOut))
		}
	}
	resSessionID := func(id int) string {
		res, _ := respByID[id]["result"].(map[string]any)
		sid, _ := res["sessionId"].(string)
		return sid
	}
	if s1, s2 := resSessionID(1), resSessionID(2); s1 == "" || s1 != s2 {
		t.Fatalf("concurrent sendPrompt + getState did not share one sidechat session: send=%q state=%q", s1, s2)
	}
	if s3, s4 := resSessionID(3), resSessionID(4); s3 == "" || s3 != s4 {
		t.Fatalf("resetSession + immediate sendPrompt created two distinct sessionIds: reset=%q send=%q", s3, s4)
	}

	// Verify main sendPrompt with an authenticated offline model switches the session model
	// without overwriting Pi CLI global default model (#6), while explicit persist:true does save it.
	var beforeCfg model.PiConfig
	if err := client.Request(ctx, "getPiConfig", map[string]any{"clientKey": "w1-main-model", "workspace": ws}, &beforeCfg); err != nil {
		t.Fatalf("getPiConfig before failed: %v", err)
	}
	if beforeCfg.DefaultProvider != "offline-test" || beforeCfg.DefaultModel != "model-a" {
		t.Fatalf("expected initial offline default model offline-test/model-a, got %s/%s", beforeCfg.DefaultProvider, beforeCfg.DefaultModel)
	}
	if err := client.Request(ctx, "sendPrompt", map[string]any{
		"clientKey": "w1-main-model",
		"workspace": ws,
		"text":      "ping",
		"model":     "offline-test/model-b",
	}, nil); err != nil {
		t.Fatalf("sendPrompt with offline-test/model-b failed: %v", err)
	}
	_ = client.Request(ctx, "cancelTurn", map[string]any{"clientKey": "w1-main-model"}, nil)

	var mainState model.State
	if err := client.Request(ctx, "getState", map[string]any{"clientKey": "w1-main-model", "workspace": ws}, &mainState); err != nil {
		t.Fatalf("getState after sendPrompt failed: %v", err)
	}
	if mainState.Model != "offline-test/model-b" {
		t.Fatalf("expected sendPrompt to switch session model to offline-test/model-b, got %q", mainState.Model)
	}

	var afterCfg model.PiConfig
	if err := client.Request(ctx, "getPiConfig", map[string]any{"clientKey": "w1-main-model", "workspace": ws}, &afterCfg); err != nil {
		t.Fatalf("getPiConfig after sendPrompt failed: %v", err)
	}
	if afterCfg.DefaultProvider != "offline-test" || afterCfg.DefaultModel != "model-a" {
		t.Fatalf("sendPrompt overwrote global Pi CLI default model: before=%s/%s after=%s/%s",
			beforeCfg.DefaultProvider, beforeCfg.DefaultModel, afterCfg.DefaultProvider, afterCfg.DefaultModel)
	}

	// Explicit persist:true via setModel must persist to global settings.
	if err := client.Request(ctx, "setModel", map[string]any{
		"clientKey": "w1-main-model",
		"workspace": ws,
		"model":     "offline-test/model-b",
		"persist":   true,
	}, nil); err != nil {
		t.Fatalf("explicit persistent setModel failed: %v", err)
	}
	var persistedCfg model.PiConfig
	if err := client.Request(ctx, "getPiConfig", map[string]any{"clientKey": "w1-main-model", "workspace": ws}, &persistedCfg); err != nil {
		t.Fatalf("getPiConfig after persistent setModel failed: %v", err)
	}
	if persistedCfg.DefaultProvider != "offline-test" || persistedCfg.DefaultModel != "model-b" {
		t.Fatalf("explicit setModel(persist:true) did not save global default: got %s/%s",
			persistedCfg.DefaultProvider, persistedCfg.DefaultModel)
	}

	// Verify duplicate attachment import preserves the original readable file path:
	// deleting a rejected second identical temp screenshot must NOT break the first attachment.
	shot1 := filepath.Join(t.TempDir(), "pi-browser-1.png")
	shot2 := filepath.Join(t.TempDir(), "pi-browser-2.png")
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0}
	if err := os.WriteFile(shot1, pngBytes, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shot2, pngBytes, 0600); err != nil {
		t.Fatal(err)
	}
	var firstImport, secondImport []model.Attachment
	if err := client.Request(ctx, "importAttachments", map[string]any{"paths": []string{shot1}}, &firstImport); err != nil {
		t.Fatalf("first importAttachments failed: %v", err)
	}
	if len(firstImport) != 1 {
		t.Fatalf("expected 1 attachment from first import, got %+v", firstImport)
	}
	if err := client.Request(ctx, "importAttachments", map[string]any{"paths": []string{shot2}}, &secondImport); err != nil {
		t.Fatalf("second duplicate importAttachments failed: %v", err)
	}
	if len(secondImport) != 1 || secondImport[0].AssetID != firstImport[0].AssetID {
		t.Fatalf("expected identical content to share asset_id: first=%+v second=%+v", firstImport, secondImport)
	}
	// Simulate second capture rejected (e.g. attachments full) and its temp file removed.
	if err := os.Remove(shot2); err != nil {
		t.Fatal(err)
	}
	var resolved struct {
		Path string `json:"path"`
	}
	if err := client.Request(ctx, "attachmentPath", map[string]any{"assetId": firstImport[0].AssetID}, &resolved); err != nil {
		t.Fatalf("attachmentPath failed after deleting rejected duplicate: %v", err)
	}
	gotBytes, err := os.ReadFile(resolved.Path)
	if err != nil {
		t.Fatalf("resolved managed attachment path is not readable: %v", err)
	}
	if !bytes.Equal(gotBytes, pngBytes) {
		t.Fatalf("managed attachment bytes mismatch: got %x want %x", gotBytes, pngBytes)
	}

	// Verify overwritten old path does NOT get reused on re-import:
	// overwrite red1.png with blueBytes, then re-import redBytes from red2.png, and assert the model receives redBytes (NOT blueBytes).
	encodeSolidPNG := func(col color.RGBA) []byte {
		img := image.NewRGBA(image.Rect(0, 0, 1, 1))
		img.SetRGBA(0, 0, col)
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	redBytes := encodeSolidPNG(color.RGBA{R: 255, A: 255})
	blueBytes := encodeSolidPNG(color.RGBA{B: 255, A: 255})
	red1 := filepath.Join(t.TempDir(), "red-1.png")
	red2 := filepath.Join(t.TempDir(), "red-2.png")
	if err := os.WriteFile(red1, redBytes, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(red2, redBytes, 0600); err != nil {
		t.Fatal(err)
	}
	var redImport1, redImport2 []model.Attachment
	if err := client.Request(ctx, "importAttachments", map[string]any{"paths": []string{red1}}, &redImport1); err != nil {
		t.Fatalf("red1 importAttachments failed: %v", err)
	}
	// Overwrite red1 on disk with blueBytes so its content no longer matches the red asset_id.
	if err := os.WriteFile(red1, blueBytes, 0600); err != nil {
		t.Fatal(err)
	}
	if err := client.Request(ctx, "importAttachments", map[string]any{"paths": []string{red2}}, &redImport2); err != nil {
		t.Fatalf("red2 importAttachments failed: %v", err)
	}
	if len(redImport2) != 1 || redImport2[0].AssetID != redImport1[0].AssetID {
		t.Fatalf("expected red2 to produce same asset_id as red1: %+v vs %+v", redImport2, redImport1)
	}
	// Drain any earlier stub requests before sending the image prompt.
	for len(stubBodies) > 0 {
		<-stubBodies
	}
	if err := client.Request(ctx, "sendPrompt", map[string]any{
		"clientKey":   "w1-image-verify",
		"workspace":   ws,
		"text":        "inspect red image",
		"model":       "offline-test/model-a",
		"attachments": redImport2,
	}, nil); err != nil {
		t.Fatalf("sendPrompt with re-imported red image failed: %v", err)
	}
	redB64 := base64.StdEncoding.EncodeToString(redBytes)
	blueB64 := base64.StdEncoding.EncodeToString(blueBytes)
	deadline := time.After(5 * time.Second)
	gotRedPayload := false
	for !gotRedPayload {
		select {
		case body := <-stubBodies:
			if strings.Contains(body, "inspect red image") {
				if strings.Contains(body, blueB64) {
					t.Fatalf("model received overwritten blue image instead of red image: %s", body)
				}
				if !strings.Contains(body, redB64) {
					t.Fatalf("model request missing expected red image base64 %q: %s", redB64, body)
				}
				gotRedPayload = true
			}
		case <-deadline:
			t.Fatal("timed out waiting for model stub to receive red image prompt")
		}
	}
	_ = client.Request(ctx, "cancelTurn", map[string]any{"clientKey": "w1-image-verify"}, nil)

	// Verify old file overwritten AFTER duplicate import and BEFORE sendPrompt still sends the original green image.
	greenBytes := encodeSolidPNG(color.RGBA{G: 255, A: 255})
	green1 := filepath.Join(t.TempDir(), "green-1.png")
	green2 := filepath.Join(t.TempDir(), "green-2.png")
	if err := os.WriteFile(green1, greenBytes, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(green2, greenBytes, 0600); err != nil {
		t.Fatal(err)
	}
	var greenImport1, greenImport2 []model.Attachment
	if err := client.Request(ctx, "importAttachments", map[string]any{"paths": []string{green1}}, &greenImport1); err != nil {
		t.Fatalf("green1 importAttachments failed: %v", err)
	}
	if err := client.Request(ctx, "importAttachments", map[string]any{"paths": []string{green2}}, &greenImport2); err != nil {
		t.Fatalf("green2 importAttachments failed: %v", err)
	}
	// Overwrite green1 with blueBytes AFTER both green1 and green2 were imported, BEFORE sendPrompt.
	if err := os.WriteFile(green1, blueBytes, 0600); err != nil {
		t.Fatal(err)
	}
	for len(stubBodies) > 0 {
		<-stubBodies
	}
	if err := client.Request(ctx, "sendPrompt", map[string]any{
		"clientKey":   "w1-image-verify-green",
		"workspace":   ws,
		"text":        "inspect green image",
		"model":       "offline-test/model-a",
		"attachments": greenImport2,
	}, nil); err != nil {
		t.Fatalf("sendPrompt with green image failed: %v", err)
	}
	greenB64 := base64.StdEncoding.EncodeToString(greenBytes)
	greenDeadline := time.After(5 * time.Second)
	gotGreenPayload := false
	for !gotGreenPayload {
		select {
		case body := <-stubBodies:
			if strings.Contains(body, "inspect green image") {
				if strings.Contains(body, blueB64) {
					t.Fatalf("model received overwritten blue image instead of green image: %s", body)
				}
				if !strings.Contains(body, greenB64) {
					t.Fatalf("model request missing expected green image base64 %q: %s", greenB64, body)
				}
				gotGreenPayload = true
			}
		case <-greenDeadline:
			t.Fatal("timed out waiting for model stub to receive green image prompt")
		}
	}
	_ = client.Request(ctx, "cancelTurn", map[string]any{"clientKey": "w1-image-verify-green"}, nil)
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
