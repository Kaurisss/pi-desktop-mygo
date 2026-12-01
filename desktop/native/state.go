package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"path/filepath"
	"pi.desktop/internal/bridge"
	"pi.desktop/internal/model"
	"pi.desktop/internal/workspace"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type requester interface {
	Request(context.Context, string, any, any) error
}

type fileService interface {
	Changes(context.Context, string) ([]model.Change, error)
	Files(context.Context, string, string) ([]string, error)
	Diff(context.Context, string, string) (string, error)
	Stage(context.Context, string, string) error
	StageAll(context.Context, string) error
	Unstage(context.Context, string, string) error
}

type scopedDiffService interface {
	DiffMode(context.Context, string, string, string) (string, error)
}

type changeDiffEntry struct {
	Version   uint64
	Scope     string
	Loading   bool
	Loaded    bool
	Error     string
	Raw       string
	Lines     []modelDiffLine
	Styled    []codeLine
	Additions int
	Deletions int
}

type queuedPrompt struct {
	ID          string `json:"id"`
	Mode        string `json:"mode"`
	Literal     bool
	Text        string
	Attachments []model.Attachment
}

type conversation struct {
	approvalCallID                string
	sendGeneration                uint64
	queueRevision                 uint64
	AwaitingRun                   bool
	History                       *model.Detail
	HistoryCount                  int
	HistoryLoading                bool
	Key, SessionID, Workspace     string
	State                         model.State
	Items                         []*model.FeedItem
	Rows                          []model.FeedRow
	toolItems                     map[string]*model.FeedItem
	thinkingCount                 int
	Trace                         []model.Event
	Tasks                         []model.Task
	Changes                       []model.Change
	ChangesVersion                uint64
	ChangesScope                  string
	ChangesFilter                 string
	ChangesJumpOpen               bool
	ChangesJumpQuery              string
	ChangesTreeHidden             bool
	ChangesSelectedPath           string
	ChangesScrollToPath           string
	ChangesCollapsed              map[string]bool
	ChangesTreeCollapsed          map[string]bool
	ChangesDiffCache              map[string]*changeDiffEntry
	Files                         []string
	FilesVersion                  uint64
	Draft                         string
	Queue                         []queuedPrompt
	Attachments                   []model.Attachment
	Uploading                     bool
	Busy, Loading, Loaded, Unread bool
	CancelPending                 bool
	Error                         string
	StartedAt                     time.Time
	List                          ui.ListState
	Open                          map[string]bool
	Artifacts                     map[string]*artifact
	stream                        *model.FeedItem
	streamText                    strings.Builder
	reasoning                     *model.FeedItem
	reasoningText                 strings.Builder
	version                       uint64
	refreshVersion                uint64
	stateVersion                  uint64
	refreshPending                bool
	WorkTabs                      []*workTab
	ActiveWorkTab                 string
	LastRevealedWorkTab           string
	WorkTabIndex                  int
	ParentKey                     string
	SideModelOpen                 bool
	SideModelListOpen             bool
	SideContextOpen               bool
	SideFocusPrompt               bool
	SlashPending                  bool
	UnknownCommand                string
	EditingItemID                 string
	EditingEntryID                string
	EditingDraft                  string
	EditingAttachments            []model.Attachment
	EditingFocus                  bool
	EditingSubmitting             bool
}

func (v *conversation) clearEditing() {
	v.EditingItemID = ""
	v.EditingEntryID = ""
	v.EditingDraft = ""
	v.EditingAttachments = nil
	v.EditingFocus = false
	v.EditingSubmitting = false
}

func (v *conversation) resetCommandState() {
	v.SlashPending = false
	v.UnknownCommand = ""
}

func isSideChatKey(key string) bool {
	return strings.HasPrefix(key, "sidechat-") || strings.Contains(key, "-sidechat-")
}

func (v *conversation) isSideChat() bool {
	return v != nil && (v.ParentKey != "" || isSideChatKey(v.Key))
}

type artifact struct {
	Text    string
	Total   int
	HasMore bool
	Loading bool
	Error   string
}

type desktop struct {
	messageQueue                           bool
	requestActive                          int
	requestPending                         []func()
	requestControlActive                   int
	requestControlPending                  []func()
	bridgeFailed                           bool
	bridgeError                            string
	navigationVersion                      uint64
	views                                  map[string]*conversation
	active                                 string
	sessions                               []model.Session
	models                                 []model.Model
	piConfig                               model.PiConfig
	client                                 requester
	files                                  fileService
	window                                 *mygo.Window
	update                                 func(func())
	notify                                 func(string, string, string)
	preferences                            preferences
	store                                  *preferenceStore
	root                                   string
	recent                                 []string
	next                                   atomic.Uint64
	eventsMu                               sync.Mutex
	events                                 []bridge.Event
	eventsScheduled                        bool
	closed                                 atomic.Bool
	sessionVersion                         uint64
	settings                               *settingsState
	extDialog                              *extensionDialogState
	extDialogQueue                         []model.ExtensionUIRequest
	queueMode                              string
	menuOpen                               string
	ctxMenu                                *contextMenuState
	winPrefix                              string
	openNewWindow                          func(string)
	modal                                  string
	tree                                   *sessionTreePicker
	paletteQuery                           string
	paletteIndex                           int
	renameID, renameText, deleteID         string
	search                                 string
	collapsedProjects                      map[string]bool
	expandedProjects                       map[string]bool
	hiddenWorkspaces                       map[string]bool
	justOpenedWorkspace                    string
	workspaceExists                        map[string]bool
	workspaceChecked                       map[string]bool
	tab                                    int
	lastLegacyTab                          int
	workMaximized                          bool
	sideChats                              map[string]*conversation
	renderConv                             *conversation
	fileQuery                              string
	folders                                map[string]bool
	preview                                *previewState
	contextOpen, modelOpen, permissionOpen bool
	modelListOpen                          bool
	modelQuery                             string
	completion                             *completionState
	completionKey                          string
	historyIndex                           int
	historyDraft                           string
	history                                []string
	focusPrompt                            bool
	pendingCaret                           int
	caretPending                           bool
	dockHeight                             float32
	sessionListBounds                      ui.Rect
	activeRowY                             float32
	activeRowSeen                          bool
	completionUndo                         *completionUndo
	focusSearch                            bool
	toasts                                 []toast
	lastDark                               bool
	renderCache                            *renderCache
	treeCache                              *treeCache
	folderRevision                         uint64
	frameObserved                          func()
	framePainted                           func()
	frameStarted                           float64
	images                                 map[string]*messageImage
	imagePreview                           *imagePreviewState
	clipboardFiles                         func() ([]string, error)
	clipboardImage                         func() []byte
	updates                                updateService
	storybook                              *storybookState
}

type toast struct {
	ID                             uint64
	Title, Detail, Tone, SessionID string
	At                             time.Time
}
type previewState struct {
	Kind, Path, Status, Text, Error string
	Loading, Busy                   bool
	Version                         uint64
	Lines                           []codeLine
	Diff                            []modelDiffLine
	Expanded                        map[int]bool
	List                            ui.ListState
}

func newDesktop(update func(func())) *desktop {
	d := &desktop{views: map[string]*conversation{}, active: "draft-0", update: update,
		preferences: defaultPreferences(), collapsedProjects: map[string]bool{},
		expandedProjects: map[string]bool{}, hiddenWorkspaces: map[string]bool{},
		workspaceExists: map[string]bool{}, workspaceChecked: map[string]bool{},
		folders: map[string]bool{}, historyIndex: -1, lastLegacyTab: 0,
		sideChats: map[string]*conversation{}, renderCache: newRenderCache()}
	d.views[d.active] = newConversation(d.active, "", initialState())
	return d
}

func initialState() model.State {
	return model.State{Effort: "off", PermissionMode: "default", ContextWindow: 200000,
		Breakdown: map[string]int{"system": 0, "tools": 0, "messages": 0}}
}

func newConversation(key, root string, state model.State) *conversation {
	state.SessionID = ""
	state.Usage = nil
	state.Statistics = nil
	state.Rounds = 0
	state.ContextTokens = 0
	state.Breakdown = map[string]int{"system": 0, "tools": 0, "messages": 0}
	state.TaskPending = false
	state.AlwaysAllow = nil
	return &conversation{Key: key, Workspace: root, State: state, Open: map[string]bool{}, Artifacts: map[string]*artifact{}}
}

func (d *desktop) mainConversation() *conversation { return d.views[d.active] }

func (d *desktop) current() *conversation {
	if d.renderConv != nil {
		return d.renderConv
	}
	return d.views[d.active]
}

func (d *desktop) withConversation(v *conversation, fn func()) {
	prev := d.renderConv
	d.renderConv = v
	defer func() { d.renderConv = prev }()
	fn()
}
func (d *desktop) schedule(fn func()) {
	if !d.closed.Load() {
		d.update(func() {
			if !d.closed.Load() {
				fn()
			}
		})
	}
}

func (d *desktop) params(v *conversation, extra map[string]any) map[string]any {
	params := map[string]any{"workspace": v.Workspace, "sessionId": nil, "clientKey": v.Key}
	if v.SessionID != "" {
		params["sessionId"] = v.SessionID
	}
	if v.isSideChat() {
		params["ephemeral"] = true
		if v.ParentKey != "" {
			params["parentClientKey"] = v.ParentKey
			if parent := d.views[v.ParentKey]; parent != nil && parent.SessionID != "" {
				params["parentSessionId"] = parent.SessionID
			}
		}
	}
	for key, value := range extra {
		params[key] = value
	}
	return params
}

func (d *desktop) request(v *conversation, method string, extra map[string]any, target any, done func(error)) {
	if d.client == nil {
		done(fmt.Errorf("Agent bridge 不可用"))
		return
	}
	params := d.params(v, extra)
	deadline := time.Now().Add(35 * time.Second)
	active, pending, limit := &d.requestActive, &d.requestPending, 16
	if method == "cancelTurn" || method == "resolveApproval" || method == "respondExtensionUI" {
		active, pending, limit = &d.requestControlActive, &d.requestControlPending, 4
	}
	if method == "loginProviderOAuth" || method == "compactSession" {
		deadline = time.Now().Add(5 * time.Minute)
	}
	start := func() {
		*active += 1
		go func() {
			ctx, cancel := context.WithDeadline(context.Background(), deadline)
			defer cancel()
			err := ctx.Err()
			if err == nil {
				err = d.client.Request(ctx, method, params, target)
			}
			d.schedule(func() {
				*active -= 1
				if len(*pending) > 0 {
					next := (*pending)[0]
					*pending = (*pending)[1:]
					next()
				}
				done(err)
			})
		}()
	}
	if *active >= limit {
		if len(*pending) >= 128 {
			done(fmt.Errorf("Bridge request queue is full"))
			return
		}
		*pending = append(*pending, start)
	} else {
		start()
	}
}

func (d *desktop) error(v *conversation, err error) {
	if err != nil && !d.bridgeFailed {
		v.Error = err.Error()
	}
}

func (d *desktop) toast(title, detail, tone string) {
	d.toasts = append(d.toasts, toast{ID: d.next.Add(1), Title: title, Detail: detail, Tone: tone, At: time.Now()})
}

// Bridge protocol versions this desktop understands (2=legacy fixture, 3=Pi Native).
const protocolMin, protocolMax = 2, 3

// protocolProblem compares the agent's handshake with the supported range and
// returns an upgrade hint (and toast tone), or "" when they are compatible.
// A missing version is an older agent that only reports it in its state.
func protocolProblem(version, minClient int) (string, string) {
	switch {
	case version == 0:
		return "", ""
	case version < protocolMin:
		return trf("Agent 协议版本 %d 低于桌面端需要的 %d，请升级 Pi Sidecar。", version, protocolMin), "error"
	case minClient > protocolMax:
		return trf("Agent 需要协议版本 %d 以上的客户端，请升级桌面端。", minClient), "error"
	case version > protocolMax:
		return trf("Agent 协议版本 %d 比桌面端支持的 %d 新，部分新功能不可用；请升级桌面端。", version, protocolMax), "warning"
	}
	return "", ""
}

func (v *conversation) rebuildRows() {
	v.version++
	v.Rows = model.GroupFeed(v.Items)
	clear(v.toolItems)
	v.thinkingCount = 0
	for _, item := range v.Items {
		v.indexItem(item)
	}
}

func (v *conversation) indexItem(item *model.FeedItem) {
	if item.Kind == "tool" {
		if v.toolItems == nil {
			v.toolItems = map[string]*model.FeedItem{}
		}
		v.toolItems[item.ID] = item
	} else if item.Kind == "thinking" {
		v.thinkingCount++
	}
}

func (v *conversation) append(items ...*model.FeedItem) {
	position := len(v.Items)
	v.Items = append(v.Items, items...)
	for i, item := range items {
		v.Rows = model.AppendFeed(v.Rows, item, position+i)
		v.indexItem(item)
	}
	v.version++
}
func (v *conversation) removeThinking() {
	if v.thinkingCount == 0 {
		return
	}
	v.Items = slices.DeleteFunc(v.Items, func(item *model.FeedItem) bool {
		return item.Kind == "thinking"
	})
	v.rebuildRows()
}

func (d *desktop) send(text string, v *conversation) {
	d.sendAttached(text, v, nil)
}

func (d *desktop) sendAttached(text string, v *conversation, attachments []model.Attachment) {
	d.sendAttachedWithLiteral(text, v, attachments, false)
}

func (d *desktop) sendAttachedWithLiteral(text string, v *conversation, attachments []model.Attachment, literal bool) {
	text = strings.TrimSpace(text)
	if text == "" && len(attachments) > 0 {
		text = "请分析这些附件"
	}
	if text == "" {
		return
	}
	if v.Loading {
		if v.Draft == "" && len(v.Attachments) == 0 {
			v.Draft, v.Attachments = text, attachments
		}
		return
	}
	if strings.HasPrefix(text, "/") && !literal {
		if len(attachments) > 0 {
			v.Error = "附件不能随斜杠命令发送"
			v.Draft = text
			v.Attachments = attachments
			return
		}
		d.slash(text, v)
		return
	}
	if d.bridgeFailed {
		v.Draft, v.Attachments = text, attachments
		return
	}
	if v.Workspace == "" {
		v.Error = "请先选择本地工作区"
		v.Draft, v.Attachments = text, attachments
		return
	}
	if problem := d.attachmentProblem(v, attachments); problem != "" {
		v.Error = problem
		v.Draft = text
		v.Attachments = attachments
		return
	}
	if v.Busy {
		if d.messageQueue {
			mode := d.queueMode
			if mode != "followUp" {
				mode = "steer"
			}
			d.enqueuePrompt(v, text, mode, attachments, literal)
			return
		}
		v.Queue = append(v.Queue, queuedPrompt{Text: text, Attachments: attachments, Literal: literal})
		return
	}
	isSideChat := v.isSideChat()
	if isSideChat {
		d.setSideChatTabTitle(v.Key, text)
	}
	v.sendGeneration++
	generation := v.sendGeneration
	previousRun := v.State.RunID
	v.stateVersion++
	v.Error = ""
	v.Busy = true
	v.AwaitingRun = true
	v.CancelPending = false
	v.Loaded = true
	v.StartedAt = time.Now()
	if !isSideChat {
		d.rememberPrompt(text)
	}
	user := &model.FeedItem{ID: fmt.Sprint("user-", d.next.Add(1)), Kind: "user", Text: text, Attachments: attachments, StartedAt: v.StartedAt}
	v.append(user,
		&model.FeedItem{ID: fmt.Sprint("thinking-", d.next.Add(1)), Kind: "thinking", Text: "正在思考", StartedAt: v.StartedAt})
	var result struct {
		SessionID   string `json:"sessionId"`
		RunID       string `json:"runId"`
		Disposition string `json:"disposition"`
	}
	sendParams := map[string]any{"text": text, "model": v.State.Model, "attachments": attachments, "asyncStart": true, "userItemId": user.ID}
	if literal {
		sendParams["literal"] = true
	}
	if isSideChat {
		sendParams["ephemeral"] = true
	}
	d.request(v, "sendPrompt", sendParams, &result, func(err error) {
		if generation != v.sendGeneration {
			return
		}
		removePendingUser := func() {
			v.Items = slices.DeleteFunc(v.Items, func(item *model.FeedItem) bool { return item == user })
			v.rebuildRows()
		}
		resetPendingRun := func() {
			v.Busy, v.AwaitingRun, v.CancelPending = false, false, false
			v.StartedAt = time.Time{}
			v.removeThinking()
		}
		rollback := func(err error) {
			resetPendingRun()
			removePendingUser()
			if v.Draft == "" && len(v.Attachments) == 0 {
				v.Draft = text
				v.Attachments = attachments
				if literal {
					v.UnknownCommand = text
				}
			} else {
				v.Queue = append([]queuedPrompt{{Text: text, Attachments: attachments, Literal: literal}}, v.Queue...)
			}
			d.error(v, err)
		}
		if err != nil {
			if !errors.Is(err, context.DeadlineExceeded) {
				rollback(err)
				return
			}
			// A timeout does not revoke a request already accepted by the agent.
			// A run_started/terminal may have settled it before this callback.
			if !v.AwaitingRun && v.State.RunID != previousRun {
				return
			}
			var state model.State
			d.request(v, "getState", nil, &state, func(stateErr error) {
				if generation != v.sendGeneration || (!v.AwaitingRun && v.State.RunID != previousRun) {
					return
				}
				if stateErr != nil {
					v.Error = "发送状态尚未确认：" + stateErr.Error()
					return
				}
				if state.Running || (state.RunID != "" && state.RunID != previousRun) {
					v.State = state
					v.SessionID = state.SessionID
					v.Busy = state.Running
					v.AwaitingRun = false
					if !state.Running {
						v.removeThinking()
						v.StartedAt = time.Time{}
					}
					return
				}
				rollback(err)
			})
			return
		}
		v.SessionID = result.SessionID
		if result.Disposition == "handled" {
			// An input hook can start its own run before replying.
			if v.AwaitingRun {
				resetPendingRun()
			}
			removePendingUser()
			return
		}
		v.State.RunID = result.RunID
		v.AwaitingRun = false
		if !isSideChat {
			d.refreshSessions(v)
		}
	})
}

func (d *desktop) submit() {
	d.submitDraft(false)
}

func (d *desktop) submitDraft(literal bool) {
	v := d.current()
	if v.Uploading || v.Loading || v.EditingSubmitting {
		return
	}
	// An empty Enter while a task runs (a stray key, an IME commit) does
	// nothing; cancelling is bound to the stop button and Cmd+. only.
	if v.Busy && strings.TrimSpace(v.Draft) == "" && len(v.Attachments) == 0 {
		return
	}
	text := v.Draft
	attachments := slices.Clone(v.Attachments)
	if !literal && strings.TrimSpace(text) == "" && len(attachments) == 0 && len(v.Queue) > 0 && !v.Busy {
		if d.messageQueue {
			d.request(v, "resumeQueue", nil, nil, func(err error) { d.error(v, err); d.refreshServerQueue(v) })
			return
		}
		text = v.Queue[0].Text
		attachments = v.Queue[0].Attachments
		literal = v.Queue[0].Literal
		v.Queue = v.Queue[1:]
	}
	if strings.TrimSpace(text) == "" && len(attachments) == 0 {
		return
	}
	if !literal {
		v.UnknownCommand = ""
	}
	v.Draft = ""
	v.Attachments = nil
	d.completion = nil
	d.historyIndex = -1
	d.sendAttachedWithLiteral(text, v, attachments, literal)
}

func (d *desktop) cancel(v *conversation) {
	if !v.Busy || v.CancelPending {
		return
	}
	v.CancelPending = true
	d.request(v, "cancelTurn", nil, nil, func(err error) {
		if err != nil {
			v.CancelPending = false
			d.error(v, err)
		}
	})
}

func (d *desktop) decide(item *model.FeedItem, granted, remember bool) {
	scope := ""
	if remember {
		scope = "session"
	}
	d.decideScope(item, granted, scope)
}
func (d *desktop) decideScope(item *model.FeedItem, granted bool, scope string) {
	v := d.current()
	id := item.ApprovalID
	if id == "" || item.Deciding {
		return
	}
	item.Deciding = true
	params := map[string]any{"approvalId": id, "granted": granted}
	if granted && scope != "" {
		params["remember"] = scope
	}
	var handled bool
	d.request(v, "resolveApproval", params, &handled, func(err error) {
		item.Deciding = false
		if err != nil {
			d.error(v, err)
			return
		}
		if !handled {
			d.refreshState(v)
			return
		}
		item.ApprovalID = ""
		item.Granted = granted
		item.Version++
		d.refreshState(v)
	})
}

func (d *desktop) slash(text string, v *conversation) {
	command := strings.Fields(text)
	if len(command) == 0 {
		return
	}
	if slices.Contains([]string{"/clear", "/new", "/cls"}, strings.ToLower(command[0])) && len(command) != 1 {
		v.Error = command[0] + " 不接受参数"
		return
	}
	switch command[0] {
	case "/steer", "/follow":
		if !d.messageQueue {
			v.Error = "Agent does not support message queues"
			return
		}
		mode := "steer"
		if command[0] == "/follow" {
			mode = "followUp"
		}
		d.enqueuePrompt(v, strings.TrimSpace(strings.TrimPrefix(text, command[0])), mode, nil, false)
		return
	case "/queue":
		if len(command) == 2 && (command[1] == "clear" || command[1] == "cancel") {
			d.request(v, "clearQueue", nil, nil, func(err error) { d.error(v, err); d.refreshServerQueue(v) })
		} else {
			d.refreshServerQueue(v)
		}
		return
	case "/cls":
		v.Items = nil
		v.History = nil
		v.HistoryCount = 0
		v.UnknownCommand = ""
		v.rebuildRows()
		return
	case "/new", "/clear":
		if v.Busy {
			v.Error = "当前回合结束后才能执行命令"
			return
		}
		if v.isSideChat() {
			d.resetSideChat(v)
			return
		}
		v.UnknownCommand = ""
		d.newSession(v.Workspace)
		return
	case "/sessions":
		d.modal = "palette"
		d.paletteQuery = ""
		return
	case "/settings":
		d.openSettings("general")
		return
	case "/resume":
		v.Error = tr("请从侧边栏打开历史会话")
		return
	case "/tree":
		if len(command) != 1 {
			v.Error = command[0] + " 不接受参数"
			return
		}
		d.openSessionTree(v)
		return
	case "/model":
		if len(command) == 1 {
			if v.isSideChat() {
				v.SideModelOpen = true
				v.SideModelListOpen = true
			} else {
				d.modelOpen = true
				d.modelListOpen = true
			}
			return
		}
	case "/effort", "/thinking":
		if len(command) == 1 {
			if v.isSideChat() {
				v.SideModelOpen = true
				v.SideModelListOpen = false
			} else {
				d.modelOpen = true
				d.modelListOpen = false
			}
			return
		}
	case "/help":
		var text strings.Builder
		for _, cmd := range v.State.Commands {
			fmt.Fprintf(&text, "%s  %s\n", cmd.Usage, cmd.Summary)
		}
		v.append(&model.FeedItem{ID: fmt.Sprint("help-", d.next.Add(1)), Kind: "notice", Text: text.String()})
		return
	}
	if d.bridgeFailed {
		if v.Draft == "" {
			v.Draft = text
		}
		return
	}
	var result struct {
		Action    string       `json:"action"`
		Message   string       `json:"message"`
		SessionID string       `json:"sessionId"`
		State     *model.State `json:"state"`
	}
	continuing := command[0] == "/continue" && !v.Busy
	if continuing {
		v.AwaitingRun = true
		v.Busy = true
		v.CancelPending = false
		v.StartedAt = time.Now()
	}
	v.stateVersion++
	version := v.stateVersion
	v.SlashPending = true
	d.request(v, "runSlash", map[string]any{"text": text}, &result, func(err error) {
		v.SlashPending = false
		stale := version != v.stateVersion
		if err != nil {
			if continuing {
				v.Busy = false
				v.StartedAt = time.Time{}
			}
			if v.Draft == "" && len(v.Attachments) == 0 {
				v.Draft = text
			}
			d.error(v, err)
			return
		}
		if result.State != nil && !stale {
			v.State = *result.State
		}
		if result.Message != "" {
			v.append(&model.FeedItem{ID: fmt.Sprint("slash-", d.next.Add(1)), Kind: "notice", Text: result.Message})
		}
		switch result.Action {
		case "unknown":
			if !stale && v.Draft == "" && len(v.Attachments) == 0 {
				v.Draft = text
				v.UnknownCommand = text
			}
		case "new":
			if v.isSideChat() {
				d.resetSideChat(v)
			} else {
				d.newSession(v.Workspace)
			}
		case "clear":
			v.Items = nil
			v.History = nil
			v.HistoryCount = 0
			v.rebuildRows()
		case "continue", "started":
			if result.SessionID != "" {
				v.SessionID = result.SessionID
			}
			if result.Action == "started" && !stale {
				v.Busy = true
				v.AwaitingRun = true
				v.StartedAt = time.Now()
			}
		case "open_model":
			if v.isSideChat() {
				v.SideModelOpen = true
				v.SideModelListOpen = true
			} else {
				d.modelOpen = true
				d.modelListOpen = true
			}
		case "renamed":
			if !v.isSideChat() {
				d.refreshSessions(v)
			}
		case "reloaded":
			d.reloadPiResources(nil)
		case "skills":
			d.openSettings("extensions")
		case "exit":
			if d.window != nil {
				mygo.App.Quit()
			}
		}
	})
}

func (v *conversation) title(sessions []model.Session) string {
	for _, session := range sessions {
		if session.ID == v.SessionID {
			return session.Title
		}
	}
	for _, item := range v.Items {
		if item.Kind == "user" {
			title := strings.Split(item.Text, "\n")[0]
			runes := []rune(title)
			if len(runes) > 72 {
				title = string(runes[:72])
			}
			return title
		}
	}
	return tr("新建任务")
}

func (d *desktop) loadConfiguration() {
	v := d.current()
	var cfg model.PiConfig
	d.request(v, "getPiConfig", nil, &cfg, func(err error) {
		if err != nil {
			d.error(v, err)
		} else {
			d.piConfig = cfg
		}
	})
}

func (d *desktop) refreshConfiguration() {
	v := d.current()
	var models []model.Model
	d.request(v, "listModels", nil, &models, func(err error) {
		if err != nil {
			d.error(v, err)
		} else {
			d.models = models
			d.refreshState(v)
			d.refresh(v, true)
		}
	})
	d.loadConfiguration()
}

func (d *desktop) reloadPiResources(done func(error)) {
	v := d.current()
	var result struct {
		PiConfig model.PiConfig `json:"piConfig"`
		Models   []model.Model  `json:"models"`
		State    model.State    `json:"state"`
	}
	d.request(v, "reloadResources", nil, &result, func(err error) {
		if err == nil {
			d.piConfig = result.PiConfig
			d.models = result.Models
			v.State = result.State
		} else {
			d.error(v, err)
		}
		if done != nil {
			done(err)
		}
	})
}

func (d *desktop) loadArtifact(item *model.FeedItem) {
	v := d.current()
	a := v.Artifacts[item.ID]
	if a == nil {
		a = &artifact{}
		v.Artifacts[item.ID] = a
	}
	if a.Loading {
		return
	}
	a.Loading = true
	var result struct {
		Text    string `json:"text"`
		Total   int    `json:"total"`
		HasMore bool   `json:"hasMore"`
	}
	offset := len([]rune(a.Text))
	d.request(v, "readArtifact", map[string]any{"artifactId": item.ArtifactID, "offset": offset}, &result, func(err error) {
		a.Loading = false
		if err != nil {
			a.Error = err.Error()
			return
		}
		a.Text += result.Text
		a.Total = result.Total
		a.HasMore = result.HasMore
	})
}

func (d *desktop) openPreview(kind, path, status string) {
	p := &previewState{Kind: kind, Path: path, Status: status, Loading: true, Expanded: map[int]bool{}}
	d.preview = p
	root := d.current().Workspace
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var text string
		var err error
		if kind == "diff" {
			text, err = d.files.Diff(ctx, root, path)
		} else {
			var truncated bool
			text, truncated, err = workspace.Read(root, path)
			if truncated {
				text += "\n...[文件预览已截断，使用 Agent 的 read 工具分页查看]"
			}
		}
		d.schedule(func() {
			if d.preview != p {
				return
			}
			p.Loading = false
			if err != nil {
				p.Error = err.Error()
				return
			}
			p.Text = text
			p.Version++
			if kind == "diff" {
				p.Diff = convertDiff(text)
			} else {
				p.Lines = highlight(text, filepath.Ext(path))
			}
		})
	}()
}

func (d *desktop) stage(path string, all, unstage bool) {
	v := d.current()
	root := v.Workspace
	p := d.preview
	if p != nil {
		p.Busy = true
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var err error
		if all {
			err = d.files.StageAll(ctx, root)
		} else if unstage {
			err = d.files.Unstage(ctx, root, path)
		} else {
			err = d.files.Stage(ctx, root, path)
		}
		d.schedule(func() {
			if p != nil {
				p.Busy = false
			}
			if err != nil {
				d.error(v, err)
				return
			}
			title := "已暂存"
			if unstage {
				title = "已取消暂存"
			}
			d.toast(title, path, "success")
			d.refresh(v, false)
			if p != nil {
				if unstage {
					p.Status = " M"
				} else {
					p.Status = "M "
				}
			}
		})
	}()
}
