package main

import (
	"context"
	"fmt"
	"github.com/egoist/mygo/ui"
	"os"
	"pi.desktop/internal/model"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"
)

func (d *desktop) initialize() {
	v := d.current()
	wasFailed := d.bridgeFailed
	var result struct {
		ProtocolVersion   int             `json:"protocolVersion"`
		MinClientProtocol int             `json:"minClientProtocol"`
		Capabilities      []string        `json:"capabilities"`
		Sessions          []model.Session `json:"sessions"`
		Models            []model.Model   `json:"models"`
		Commands          []model.Command `json:"commands"`
		PiConfig          model.PiConfig  `json:"piConfig"`
		State             model.State     `json:"state"`
	}
	d.request(v, "initialize", nil, &result, func(err error) {
		if err != nil {
			d.error(v, err)
			return
		}
		if d.bridgeFailed && !wasFailed {
			return
		}
		d.bridgeFailed, d.bridgeError = false, ""
		version := result.ProtocolVersion
		if version == 0 {
			version = result.State.ProtocolVersion
		}
		if message, tone := protocolProblem(version, result.MinClientProtocol); message != "" {
			d.toast(tr("协议版本不匹配"), message, tone)
		}
		d.sessions, d.models, d.commands = result.Sessions, result.Models, result.Commands
		if result.PiConfig.AgentDir != "" || len(result.PiConfig.Providers) > 0 {
			d.piConfig = result.PiConfig
		}
		d.messageQueue = slices.Contains(result.Capabilities, "messageQueue")
		v.State = result.State
		v.Loaded = true
		if v.Workspace != "" {
			d.refresh(v, true)
		}
	})
}

func (d *desktop) refreshSessions(v *conversation) {
	d.sessionVersion++
	version := d.sessionVersion
	clear(d.workspaceChecked)
	var result []model.Session
	d.request(v, "listSessions", nil, &result, func(err error) {
		if version != d.sessionVersion {
			return
		}
		if err != nil {
			d.error(v, err)
		} else {
			d.sessions = result
		}
	})
}

func (d *desktop) workspaceAvailable(root string) bool {
	if root == "" {
		return true
	}
	key := workspaceKey(root)
	if d.workspaceExists == nil {
		d.workspaceExists = map[string]bool{}
	}
	if d.workspaceChecked == nil {
		d.workspaceChecked = map[string]bool{}
	}
	if exists, ok := d.workspaceExists[key]; ok {
		return exists
	}
	if !d.workspaceChecked[key] {
		d.workspaceChecked[key] = true
		path := root
		go func() {
			info, err := os.Stat(path)
			ok := err == nil && info.IsDir()
			d.schedule(func() {
				if d.workspaceExists == nil {
					d.workspaceExists = map[string]bool{}
				}
				d.workspaceExists[key] = ok
			})
		}()
	}
	return true
}

func (d *desktop) selectWorkspace(root string) {
	if root == "" {
		return
	}
	delete(d.collapsedProjects, workspaceKey(root))
	cur := d.current()
	if cur.SessionID == "" && samePath(cur.Workspace, root) {
		d.focusPrompt = true
		d.refresh(cur, true)
		return
	}
	d.newSession(root)
}

func (d *desktop) refresh(v *conversation, full bool) {
	if v.Workspace == "" || d.files == nil {
		return
	}
	v.refreshVersion++
	version := v.refreshVersion
	root := v.Workspace
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
		defer cancel()
		var changes []model.Change
		var files []string
		var changesErr, filesErr error
		var wg sync.WaitGroup
		wg.Add(1)
		go func() { defer wg.Done(); changes, changesErr = d.files.Changes(ctx, root) }()
		if full {
			wg.Add(1)
			go func() { defer wg.Done(); files, filesErr = d.files.Files(ctx, root, "") }()
		}
		wg.Wait()
		d.schedule(func() {
			if version != v.refreshVersion {
				return
			}
			if changesErr == nil {
				v.Changes = changes
				v.ChangesVersion++
			} else {
				d.error(v, changesErr)
			}
			if full {
				if filesErr == nil {
					v.Files = files
					v.FilesVersion++
				} else {
					d.error(v, filesErr)
				}
			}
		})
	}()
}

func (d *desktop) refreshServerQueue(v *conversation) {
	if !d.messageQueue || v.SessionID == "" {
		return
	}
	v.queueRevision++
	revision, session := v.queueRevision, v.SessionID
	var queued []queuedPrompt
	d.request(v, "listQueue", nil, &queued, func(err error) {
		if err == nil && revision == v.queueRevision && session == v.SessionID {
			v.Queue = queued
		}
	})
}
func (d *desktop) enqueuePrompt(v *conversation, text, mode string, attachments []model.Attachment) {
	d.request(v, "enqueuePrompt", map[string]any{"text": text, "mode": mode, "attachments": attachments}, nil, func(err error) {
		if err != nil {
			d.error(v, err)
			if v.Draft == "" {
				v.Draft = text
				v.Attachments = attachments
			}
			return
		}
		d.refreshServerQueue(v)
	})
}
func (d *desktop) deleteQueuedPrompt(v *conversation, index int) {
	if index < 0 || index >= len(v.Queue) {
		return
	}
	if !d.messageQueue {
		v.Queue = append(v.Queue[:index], v.Queue[index+1:]...)
		return
	}
	d.request(v, "clearQueue", nil, nil, func(err error) { d.error(v, err); d.refreshServerQueue(v) })
}

func (d *desktop) forkFromEntry(v *conversation, entryID string) {
	if v.Busy || v.SessionID == "" {
		return
	}
	var result struct {
		Session      model.Session   `json:"session"`
		State        model.State     `json:"state"`
		Detail       model.Detail    `json:"detail"`
		Sessions     []model.Session `json:"sessions"`
		SelectedText string          `json:"selectedText"`
	}
	d.request(v, "forkSession", map[string]any{"entryId": entryID}, &result, func(err error) {
		if err != nil {
			d.error(v, err)
			return
		}
		if len(result.Sessions) > 0 {
			d.sessions = result.Sessions
		}
		forked := newConversation(result.Session.ID, result.Session.Workspace, result.State)
		forked.SessionID = result.Session.ID
		forked.History = &result.Detail
		forked.Items = model.History(result.Detail)
		forked.HistoryCount = len(forked.Items)
		forked.rebuildRows()
		forked.Trace = recentTrace(result.Detail.Events)
		forked.Loaded = true
		forked.Draft = result.SelectedText
		d.views[forked.Key] = forked
		d.activate(forked.Key)
		d.toast(tr("已创建分叉会话"), result.Session.Title, "success")
		d.refresh(forked, true)
	})
}

func (d *desktop) submitEditPrompt(v *conversation) {
	if v == nil || v.EditingItemID == "" || v.EditingSubmitting {
		return
	}
	if v.Busy || v.Loading {
		v.Error = tr("当前会话正在运行，结束后才能编辑")
		return
	}
	text := strings.TrimSpace(v.EditingDraft)
	attachments := slices.Clone(v.EditingAttachments)
	if text == "" && len(attachments) == 0 {
		v.Error = tr("请输入消息内容或保留至少一个附件")
		return
	}
	if strings.HasPrefix(text, "/") && len(attachments) > 0 {
		v.Error = "附件不能随斜杠命令发送"
		return
	}
	if v.Workspace == "" && !strings.HasPrefix(text, "/") {
		v.Error = "请先选择本地工作区"
		return
	}
	if problem := d.attachmentProblem(v, attachments); problem != "" {
		v.Error = problem
		return
	}
	editingID := v.EditingItemID
	var entryID string
	for _, item := range v.Items {
		if item.ID == editingID && item.Kind == "user" {
			entryID = item.EntryID
			break
		}
	}
	if entryID == "" {
		v.Error = tr("当前消息暂不支持上下文回退")
		return
	}
	v.EditingSubmitting = true
	v.Error = ""
	params := map[string]any{"entryId": entryID, "summarize": false}
	var result struct {
		Cancelled  bool        `json:"cancelled"`
		LeafID     string      `json:"leafId"`
		EditorText string      `json:"editorText"`
		State      model.State `json:"state"`
	}
	d.request(v, "navigateTree", params, &result, func(err error) {
		v.EditingSubmitting = false
		if err != nil {
			d.error(v, err)
			return
		}
		if result.Cancelled {
			v.clearEditing()
			return
		}
		if result.State.SessionID != "" {
			v.State = result.State
			v.SessionID = result.State.SessionID
		}
		idx := -1
		for i, item := range v.Items {
			if item.ID == editingID {
				idx = i
				break
			}
		}
		if idx < 0 {
			v.clearEditing()
			return
		}
		v.Items = slices.Clone(v.Items[:idx])
		if v.HistoryCount > len(v.Items) {
			v.HistoryCount = len(v.Items)
		}
		if len(v.Items) == 0 && v.History != nil && v.History.MessageOffset == 0 {
			v.History = nil
		}
		v.clearEditing()
		v.Error = ""
		v.rebuildRows()
		d.sendAttached(text, v, attachments)
	})
}

func (d *desktop) refreshState(v *conversation) {
	v.stateVersion++
	version := v.stateVersion
	var state model.State
	d.request(v, "getState", nil, &state, func(err error) {
		if version != v.stateVersion {
			return
		}
		if err != nil {
			d.error(v, err)
		} else {
			v.State = state
		}
	})
}

func (d *desktop) changeState(method string, params map[string]any) {
	v := d.current()
	v.stateVersion++
	version := v.stateVersion
	var state model.State
	d.request(v, method, params, &state, func(err error) {
		if version != v.stateVersion {
			return
		}
		if err != nil {
			d.error(v, err)
		} else {
			v.State = state
		}
	})
}

func (d *desktop) activate(key string) {
	if d.views[key] == nil {
		return
	}
	if key != d.active {
		d.workMaximized = false
	}
	d.navigationVersion++
	d.active = key
	v := d.views[key]
	v.Unread = false
	d.tab = v.WorkTabIndex
	d.lastLegacyTab = d.tab
	d.preview = nil
	d.fileQuery = ""
	d.completion = nil
	d.completionKey = ""
	d.focusPrompt = true
}

func (d *desktop) newSession(root string) {
	if root != "" {
		delete(d.collapsedProjects, workspaceKey(root))
	}
	source := d.current()
	key := fmt.Sprintf("%sdraft-%d", d.winPrefix, d.next.Add(1))
	for k, v := range d.views {
		if k != source.Key && v.SessionID == "" && !v.Busy && len(v.Items) == 0 && v.Draft == "" && len(v.Attachments) == 0 && !v.Uploading && samePath(v.Workspace, root) {
			key = k
			break
		}
	}
	v := d.views[key]
	if v == nil {
		v = newConversation(key, root, source.State)
		d.views[key] = v
	}
	d.activate(key)
	d.trackWorkspace(root)
	var state model.State
	d.request(v, "resetSession", map[string]any{"sourceClientKey": source.Key}, &state, func(err error) {
		if err != nil {
			d.error(v, err)
			return
		}
		v.State = state
		v.Loaded = true
		d.trackWorkspace(root)
		d.refresh(v, true)
		d.refreshSessions(v)
	})
}

func (d *desktop) resumeSession(v *conversation, id string, navigation uint64) {
	open := func(sessions []model.Session) bool {
		for _, session := range sessions {
			if session.ID == id {
				d.openSession(session)
				return true
			}
		}
		return false
	}
	if open(d.sessions) {
		return
	}
	d.sessionVersion++
	version := d.sessionVersion
	var sessions []model.Session
	d.request(v, "listSessions", nil, &sessions, func(err error) {
		if navigation != d.navigationVersion || d.active != v.Key {
			return
		}
		if err != nil {
			d.error(v, err)
			return
		}
		if version == d.sessionVersion {
			d.sessions = sessions
		}
		if !open(sessions) {
			d.error(v, fmt.Errorf("无法找到会话：%s", id))
		}
	})
}

func (d *desktop) openSession(session model.Session) {
	if session.Workspace != "" {
		wsKey := workspaceKey(session.Workspace)
		delete(d.collapsedProjects, wsKey)
		// If the opened session sits past the default preview limit, expand its project.
		pos := 0
		for _, s := range d.sessions {
			if s.Pinned || workspaceKey(s.Workspace) != wsKey {
				continue
			}
			if s.ID == session.ID {
				if pos >= defaultVisibleProjectSessions {
					if d.expandedProjects == nil {
						d.expandedProjects = map[string]bool{}
					}
					d.expandedProjects[wsKey] = true
				}
				break
			}
			pos++
		}
	}
	source := d.active
	key := session.ID
	for k, v := range d.views {
		if v.SessionID == session.ID {
			key = k
			break
		}
	}
	v := d.views[key]
	if v == nil {
		v = newConversation(key, session.Workspace, initialState())
		v.SessionID = session.ID
		d.views[key] = v
	}
	d.activate(key)
	if v.Loaded || v.Busy {
		d.refresh(v, true)
		return
	}
	v.Loading = true
	var state model.State
	d.request(v, "selectSession", map[string]any{"sourceClientKey": source, "deferRuntime": true}, &state, func(err error) {
		if err != nil {
			v.Loading = false
			d.error(v, err)
			return
		}
		v.State = state
		v.Busy = state.Running
		var detail model.Detail
		d.request(v, "getSession", nil, &detail, func(err error) {
			v.Loading = false
			if err != nil {
				d.error(v, err)
				return
			}
			v.History = &detail
			v.Items = model.History(detail)
			v.HistoryCount = len(v.Items)
			v.rebuildRows()
			v.Trace = recentTrace(detail.Events)
			v.Loaded = true
			v.Error = ""
			d.trackWorkspace(v.Workspace)
			d.refresh(v, true)
		})
	})
}

func (d *desktop) loadEarlierHistory(v *conversation) {
	if v.HistoryLoading || v.History == nil || !v.History.Cursor.HasMore() {
		return
	}
	history := v.History
	v.HistoryLoading = true
	var page model.Detail
	d.request(v, "getSessionPage", map[string]any{"cursor": history.Cursor}, &page, func(err error) {
		v.HistoryLoading = false
		if err != nil {
			d.error(v, err)
			return
		}
		if v.History != history {
			return
		}
		merged := *history
		merged.Messages = append(page.Messages, history.Messages...)
		merged.Events = append(page.Events, history.Events...)
		if len(page.Messages) > 0 {
			merged.MessageOffset = page.MessageOffset
		}
		merged.Cursor = page.Cursor
		items := model.History(merged)
		baseline := map[string]*model.FeedItem{}
		for _, item := range model.History(*history) {
			baseline[item.ID] = item
		}
		changed := map[string]*model.FeedItem{}
		for _, item := range v.Items[:v.HistoryCount] {
			if !reflect.DeepEqual(item, baseline[item.ID]) {
				changed[item.ID] = item
			}
		}
		for i, item := range items {
			if live := changed[item.ID]; live != nil {
				items[i] = live
			}
		}
		v.Items = append(items, v.Items[v.HistoryCount:]...)
		v.HistoryCount = len(items)
		v.History = &merged
		v.rebuildRows()
		v.List.ScrollTo(0, ui.Start)
	})
}

func (d *desktop) sessionAction(method, id string, params map[string]any) {
	v := d.current()
	if params == nil {
		params = map[string]any{}
	}
	params["sessionId"] = id
	var sessions []model.Session
	d.request(v, method, params, &sessions, func(err error) {
		if err != nil {
			d.error(v, err)
			d.toast(tr("操作失败"), err.Error(), "error")
			return
		}
		d.sessions = sessions
		if method == "deleteSession" {
			activeDeleted := false
			for key, view := range d.views {
				if view.SessionID == id {
					if d.active == key {
						activeDeleted = true
					}
					d.disposeConversationWorkTabs(view)
					delete(d.views, key)
				}
			}
			if activeDeleted || len(d.views) == 0 {
				key := fmt.Sprintf("%sdraft-%d", d.winPrefix, d.next.Add(1))
				d.views[key] = newConversation(key, v.Workspace, v.State)
				d.activate(key)
			}
		}
	})
}
