package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"pi.desktop/internal/model"
)

type fixtureClient struct {
	mu       sync.Mutex
	State    model.State
	Sessions []model.Session
	Models   []model.Model
	PiConfig model.PiConfig
	Detail   model.Detail
}

func (f *fixtureClient) Request(_ context.Context, method string, params any, target any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	raw, _ := json.Marshal(params)
	var p map[string]any
	_ = json.Unmarshal(raw, &p)
	var result any = f.State
	switch method {
	case "initialize":
		result = map[string]any{
			"protocolVersion":   3,
			"minClientProtocol": 3,
			"sessions":          f.Sessions,
			"models":            f.Models,
			"piConfig":          f.PiConfig,
			"state":             f.State,
			"commands":          fixtureCommands(),
		}
	case "listSessions":
		result = f.Sessions
	case "listModels":
		result = f.Models
	case "getPiConfig":
		result = f.PiConfig
	case "getSession":
		detail := f.Detail
		id := model.String(p["sessionId"])
		for _, s := range f.Sessions {
			if s.ID == id {
				detail.Summary = s
				break
			}
		}
		result = detail
	case "selectSession":
		f.State.SessionID = model.String(p["sessionId"])
		result = f.State
	case "resetSession":
		f.State.SessionID = ""
		result = f.State
	case "setModel":
		setFixtureModel(&f.State, model.String(p["model"]))
		result = f.State
	case "setThinkingLevel", "setEffort":
		level := model.String(p["level"])
		if level == "" {
			level = model.String(p["effort"])
		}
		f.State.Effort = level
		if model.Bool(p["persist"]) {
			f.State.DefaultEffort = level
		}
		result = f.State
	case "setPermissionMode":
		f.State.PermissionMode = model.String(p["mode"])
		result = f.State
	case "setQueueModes":
		if sm := model.String(p["steeringMode"]); sm != "" {
			f.State.SteeringMode = sm
		}
		if fm := model.String(p["followUpMode"]); fm != "" {
			f.State.FollowUpMode = fm
		}
		result = f.State
	case "setAutoCompaction":
		f.State.AutoCompaction = model.Bool(p["enabled"])
		result = f.State
	case "setProviderApiKey":
		pid := model.String(p["providerId"])
		for i := range f.PiConfig.Providers {
			if f.PiConfig.Providers[i].ID == pid {
				f.PiConfig.Providers[i].Configured = true
				f.PiConfig.Providers[i].Source = "api_key"
			}
		}
		result = f.PiConfig
	case "logoutProvider":
		pid := model.String(p["providerId"])
		for i := range f.PiConfig.Providers {
			if f.PiConfig.Providers[i].ID == pid {
				f.PiConfig.Providers[i].Configured = false
				f.PiConfig.Providers[i].Source = ""
			}
		}
		result = f.PiConfig
	case "reloadResources":
		result = map[string]any{
			"piConfig": f.PiConfig,
			"commands": fixtureCommands(),
			"models":   f.Models,
			"state":    f.State,
		}
	case "listTasks":
		result = []model.Task{{ID: "t1", Title: "读取改动文件", Status: "done"}, {ID: "t2", Title: "运行构建", Status: "done"}, {ID: "t3", Title: "整理结论", Status: "running"}}
	case "sendPrompt":
		result = map[string]string{"sessionId": "test-run"}
	case "importAttachments":
		var args struct {
			Paths []string `json:"paths"`
		}
		_ = json.Unmarshal(raw, &args)
		var files []model.Attachment
		for i, path := range args.Paths {
			kind, mime := "image", "image/png"
			switch strings.ToLower(filepath.Ext(path)) {
			case ".pdf":
				kind, mime = "pdf", "application/pdf"
			case ".wav":
				kind, mime = "audio", "audio/wav"
			case ".mp4":
				kind, mime = "video", "video/mp4"
			}
			files = append(files, model.Attachment{AssetID: strings.Repeat(string(rune('1'+(i%9))), 64), Name: basename(path), Kind: kind, MIME: mime, Size: 512})
		}
		result = files
	case "cancelTurn", "resolveApproval", "clearAlwaysAllow", "respondExtensionUI":
		result = true
	case "navigateTree":
		result = map[string]any{
			"cancelled":  false,
			"leafId":     "",
			"editorText": "",
			"state":      f.State,
		}
	case "renameSession", "pinSession", "deleteSession":
		id := model.String(p["sessionId"])
		for i := range f.Sessions {
			if f.Sessions[i].ID == id {
				switch method {
				case "renameSession":
					f.Sessions[i].Title = model.String(p["title"])
				case "pinSession":
					f.Sessions[i].Pinned = model.Bool(p["pinned"])
				case "deleteSession":
					f.Sessions = append(f.Sessions[:i], f.Sessions[i+1:]...)
				}
				break
			}
		}
		result = f.Sessions
	case "readArtifact":
		result = map[string]any{"text": "完整归档输出\n", "total": 7, "hasMore": false}
	case "runSlash":
		result = map[string]any{"message": "命令已执行", "state": f.State}
	}
	if target == nil {
		return nil
	}
	data, _ := json.Marshal(result)
	return json.Unmarshal(data, target)
}

type fixtureFiles struct{}

func (fixtureFiles) Files(_ context.Context, _ string, _ string) ([]string, error) {
	return fixturePaths(), nil
}
func (fixtureFiles) Changes(_ context.Context, _ string) ([]model.Change, error) {
	return fixtureChanges(), nil
}
func (fixtureFiles) Diff(_ context.Context, _ string, _ string) (string, error) {
	return fixtureDiff(), nil
}
func (fixtureFiles) Stage(context.Context, string, string) error   { return nil }
func (fixtureFiles) StageAll(context.Context, string) error        { return nil }
func (fixtureFiles) Unstage(context.Context, string, string) error { return nil }

func fixturePaths() []string {
	return []string{"desktop/native/shell.go", "desktop/native/composer.go", "desktop/native/theme.go", "desktop/pi-sidecar/src/router.ts", "README.md"}
}
func fixtureChanges() []model.Change {
	return []model.Change{{Path: "desktop/native/shell.go", Status: " M", Additions: 12, Deletions: 3}, {Path: "desktop/native/composer.go", Status: "??", Additions: 40}, {Path: "desktop/pi-sidecar/src/router.ts", Status: "M ", Additions: 5, Deletions: 5}}
}
func setFixtureModel(state *model.State, id string) {
	state.Model = id
	state.AvailableEfforts = []string{"off"}
	if id == "anthropic/claude-sonnet-4-6" {
		state.AvailableEfforts = []string{"off", "minimal", "low", "medium", "high", "max"}
	}
	if !slices.Contains(state.AvailableEfforts, state.Effort) {
		state.Effort = state.AvailableEfforts[0]
	}
}

func fixtureCommands() []model.Command {
	return []model.Command{
		{Name: "new", Usage: "/new", Summary: "新建任务", Source: "builtin"},
		{Name: "tree", Usage: "/tree", Summary: "浏览会话树", Source: "builtin"},
		{Name: "thinking", Usage: "/thinking <level>", Summary: "思考强度", Source: "builtin"},
		{Name: "model", Usage: "/model <模型>", Summary: "切换模型", Source: "builtin"},
	}
}
func fixtureDiff() string {
	return "diff --git a/desktop/native/shell.go b/desktop/native/shell.go\n--- a/desktop/native/shell.go\n+++ b/desktop/native/shell.go\n@@ -12,3 +12,4 @@\n func theme() {\n-\tdark := true\n+\tmode := \"system\"\n+\t// Follow the system appearance\n }"
}

func fixturePiConfig() model.PiConfig {
	return model.PiConfig{
		AgentDir:        `C:\Users\you\.pi\agent`,
		DefaultProvider: "anthropic",
		DefaultModel:    "claude-sonnet-4-6",
		AutoCompaction:  true,
		SteeringMode:    "one-at-a-time",
		FollowUpMode:    "one-at-a-time",
		Providers: []model.ProviderAuthInfo{
			{ID: "anthropic", Name: "Anthropic", Configured: true, Source: "api_key", HasApiKeyAuth: true, HasOAuthAuth: true, ModelCount: 6},
			{ID: "openai", Name: "OpenAI", Configured: false, HasApiKeyAuth: true, ModelCount: 8},
		},
		Resources: model.PiResources{
			Extensions:   []model.PiExtension{{Name: "pi-git", Path: `C:\Users\you\.pi\agent\extensions\pi-git`, Source: "global", Tools: []string{"git_status"}, Commands: []string{"/git"}}},
			Skills:       []model.PiSkill{{Name: "frontend-design", Description: "Build polished interfaces.", Path: `C:\Users\you\.pi\agent\skills\frontend-design\SKILL.md`, Source: "global"}},
			Prompts:      []model.PiPromptTemplate{{Name: "review", Description: "Review uncommitted changes.", Path: `C:\Users\you\.pi\agent\prompts\review.md`}},
			ContextFiles: []string{`C:\Users\you\.pi\agent\AGENTS.md`},
		},
	}
}

func loadFixture(d *desktop, page string) {
	d.updates = &fixtureUpdates{checks: true}
	now := time.Now()
	root := `D:\pi-workspace`
	sessions := []model.Session{
		{ID: "audit", Title: "审查工作区的未提交改动", Workspace: root, Status: "completed", CreatedAt: now.Add(-time.Hour).Format(time.RFC3339), UpdatedAt: now.Add(-10 * time.Minute).Format(time.RFC3339)},
		{ID: "bridge", Title: "完善 Agent 事件流与任务进度", Workspace: root, Status: "completed", CreatedAt: now.Add(-24 * time.Hour).Format(time.RFC3339), UpdatedAt: now.Add(-24 * time.Hour).Format(time.RFC3339), Pinned: true},
		{ID: "terminal", Title: "排查终端输出的刷新问题", Workspace: root, Status: "paused", CreatedAt: now.Add(-48 * time.Hour).Format(time.RFC3339), UpdatedAt: now.Add(-48 * time.Hour).Format(time.RFC3339)},
	}
	models := []model.Model{
		{ID: "fake", Name: "fake", Provider: "offline", Available: true, InputCapabilities: model.ModelCapabilities{Images: true, PDF: true, Audio: true, Video: true}},
		{ID: "anthropic/claude-sonnet-4-6", Name: "Claude Sonnet 4.6", Provider: "anthropic", Available: true, SupportsEffort: true, InputCapabilities: model.ModelCapabilities{Images: true, PDF: true}},
		{ID: "openai/gpt-5", Name: "GPT-5", Provider: "openai", Available: false, SupportsEffort: true},
	}
	state := initialState()
	setFixtureModel(&state, "fake")
	state.DefaultEffort = "off"
	state.Commands = fixtureCommands()
	state.Branch = "main"
	state.ContextTokens = 18400
	state.Breakdown = map[string]int{"system": 6200, "tools": 9800, "messages": 2400}
	state.Usage = &model.Usage{Input: 42000, Output: 3100, CacheRead: 38600, Available: true}
	ptr := func(val float64) *float64 { return &val }
	state.Statistics = &model.Statistics{
		Requests: 4, ToolCalls: 4, ModelSeconds: 7.2,
		TPS: ptr(84.2), LastTPS: ptr(84.2), RequestTPS: ptr(61.5), Cost: ptr(0.042),
		Samples: []model.UsageSample{
			{Round: 1, Input: 18000, Output: 1400, Cached: 16200, Available: true, Seconds: ptr(2.1), FirstTokenSeconds: ptr(0.38), GenerationSeconds: ptr(1.72), TPS: ptr(81.4)},
			{Round: 2, Input: 24000, Output: 1700, Cached: 22400, Available: true, Seconds: ptr(1.8), FirstTokenSeconds: ptr(0.34), GenerationSeconds: ptr(1.46), TPS: ptr(84.2)},
		},
	}
	assistant := "### 审查结果\n\n已检查事件流与界面更新，主要涉及以下文件：\n\n- `shell.go`：流式消息按批更新，降低渲染频率。\n- `work.go`：切换文件时丢弃过期的读取结果。\n\n```go\nversion := v.refreshVersion\nv.Changes = changes\n```\n\n| 文件 | 结论 |\n| --- | --- |\n| shell.go | 通过 |\n\n建议继续检查**连续切换工作区**时的任务状态。"
	items := []*model.FeedItem{
		{ID: "user-1", Kind: "user", Text: "帮我审查 @desktop/native/shell.go 的改动，重点关注事件流与界面交互。", StartedAt: now.Add(-12 * time.Minute)},
		{ID: "c1", Kind: "tool", Name: "read", Args: map[string]any{"path": "desktop/native/shell.go"}, Output: "1\tpackage main", Success: true},
		{ID: "c2", Kind: "tool", Name: "grep", Args: map[string]any{"pattern": "sidebar", "path": "desktop/native"}, Output: "desktop/native/shell.go:612: sidebar", Success: true},
		{ID: "c3", Kind: "tool", Name: "edit", Args: map[string]any{"path": "desktop/native/shell.go", "old_text": `dark := true`, "new_text": "mode := \"system\"\n// Follow the system appearance"}, Output: "edited desktop/native/shell.go", Success: true},
		{ID: "c4", Kind: "tool", Name: "bash", Args: map[string]any{"command": "go test ./..."}, Output: "PASS\nok\tpi.desktop\t1.8s", Success: true},
		{ID: "assistant-1", Kind: "assistant", Text: assistant},
	}
	piCfg := fixturePiConfig()
	d.client = &fixtureClient{
		State: state, Sessions: sessions, Models: models, PiConfig: piCfg,
		Detail: model.Detail{
			Summary: sessions[0],
			Messages: []model.Message{
				{Role: "user", Content: []map[string]any{{"type": "text", "text": items[0].Text}}},
				{Role: "assistant", Content: []map[string]any{{"type": "text", "text": assistant}}},
			},
		},
	}
	d.files = fixtureFiles{}
	d.root = root
	d.recent = []string{root}
	d.sessions = sessions
	d.models = models

	d.piConfig = piCfg
	v := d.current()
	v.Workspace = root
	v.State = state
	v.Loaded = true
	v.Files = fixturePaths()
	v.Changes = fixtureChanges()
	switch {
	case page == "attachments":
		v.Attachments = []model.Attachment{{AssetID: strings.Repeat("1", 64), Kind: "image", Name: "界面截图.png", MIME: "image/png", Size: 2048}, {AssetID: strings.Repeat("2", 64), Kind: "pdf", Name: "需求说明.pdf", MIME: "application/pdf", Size: 2048}, {AssetID: strings.Repeat("3", 64), Kind: "audio", Name: "访谈录音.wav", MIME: "audio/wav", Size: 2048}, {AssetID: strings.Repeat("4", 64), Kind: "video", Name: "操作演示.mp4", MIME: "video/mp4", Size: 2048}}
	case page == "reasoning":
		v.SessionID = "audit"
		v.Busy = true
		v.StartedAt = now.Add(-5 * time.Second)
		v.Items = []*model.FeedItem{items[0], {ID: "reasoning-example", Kind: "reasoning", Pending: true, StartedAt: v.StartedAt, Text: "先检查事件流从接口到界面的路径，确认每个片段都进入对应会话。\n\n将思考内容与最终回答分开展示，完成后保留折叠入口，避免长文本挤占对话区域。"}}
		v.rebuildRows()
	case page == "model-menu":
		setFixtureModel(&v.State, models[1].ID)
		v.State.Effort = "high"
		d.modelOpen = true
	case page == "collapsed":
		d.preferences.LeftCollapsed = true
		d.preferences.RightCollapsed = true
	case page == "conversation" || page == "approval" || page == "handoff":
		v.SessionID = "audit"
		v.State.SessionID = "audit"
		v.Items = items
		v.rebuildRows()
		if page == "conversation" || page == "handoff" {
			d.tab = 0
			v.Tasks = []model.Task{{ID: "t1", Title: "读取改动文件", Status: "done"}, {ID: "t2", Title: "运行构建", Status: "done"}, {ID: "t3", Title: "整理结论", Status: "running"}}
			v.Open["group-"+v.Rows[1].ID] = true
			v.Open["tool-c3"] = true
			setFixtureModel(&v.State, models[1].ID)
			v.State.Effort = "high"
			bg := newConversation("bridge", root, initialState())
			bg.SessionID = "bridge"
			bg.Busy = true
			bg.State.Branch = "wt/bridge-bench"
			bg.Changes = []model.Change{{Path: "desktop/pi-sidecar/src/router.ts", Status: " M", Additions: 64, Deletions: 11}}
			d.views["bridge"] = bg
			if page == "handoff" {
				v.append(&model.FeedItem{
					ID: "delegate-1", Kind: "tool", Name: "delegate", Success: true,
					Args:           map[string]any{"kind": "UI-Token-Auditor", "task": "校验主题对比度"},
					ChildSessionID: "bridge",
					ChildStatus:    "completed",
					ChildProgress:  []model.ChildStep{{ID: "s1", Name: "read", Status: "completed"}},
				})
			}
		}
		if page == "approval" {
			v.Busy = true
			v.StartedAt = now.Add(-5 * time.Second)
			v.append(&model.FeedItem{ID: "approval-1", Kind: "approval", Name: "edit", Args: map[string]any{"path": "desktop/native/theme.go", "old_text": `t.Radius = 10`, "new_text": `t.Radius = 8`}, ApprovalID: "approval-1", GrantRule: "edit(desktop/native/**)"})
		}
	case page == "files":
		d.tab = 1
		d.folders["desktop"] = true
		d.folders["desktop/native"] = true
	case page == "diff":
		d.preview = &previewState{Kind: "diff", Path: "desktop/native/shell.go", Status: " M", Text: fixtureDiff(), Diff: convertDiff(fixtureDiff()), Expanded: map[int]bool{}}
	case strings.HasPrefix(page, "settings"):
		tab := "general"
		if suffix := strings.TrimPrefix(page, "settings-"); suffix != page {
			tab = suffix
		}
		d.settings = &settingsState{Tab: tab}
	}
}

type fixtureUpdates struct {
	checks, downloads bool
	count             int
}

func (*fixtureUpdates) Enabled() bool                   { return true }
func (u *fixtureUpdates) AutomaticChecks() bool         { return u.checks }
func (u *fixtureUpdates) AutomaticDownloads() bool      { return u.downloads }
func (u *fixtureUpdates) SetAutomaticChecks(on bool)    { u.checks = on }
func (u *fixtureUpdates) SetAutomaticDownloads(on bool) { u.downloads = on }
func (*fixtureUpdates) LastCheck() time.Time            { return time.Time{} }
func (u *fixtureUpdates) Check()                        { u.count++ }
