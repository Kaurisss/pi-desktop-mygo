package main

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"pi.desktop/internal/model"
)

type sessionTreeNode struct {
	ID, Role, Label string
	Depth           int
	Active          bool
}

type sessionTreePicker struct {
	conv                           *conversation
	Loading, Switching             bool
	Nodes                          []sessionTreeNode
	LeafID, Selected, Query, Error string
	List                           ui.ListState
}

func (d *desktop) openSessionTree(v *conversation) {
	if v.Busy || v.Loading || v.EditingSubmitting || v.SlashPending || v.State.Compacting {
		v.Error = tr("当前操作结束后才能切换会话分支")
		return
	}
	tree := &sessionTreePicker{conv: v, Loading: true}
	d.tree, d.modal = tree, "session-tree"
	var result struct {
		Nodes  []sessionTreeNode
		LeafID string
	}
	d.request(v, "getSessionTree", nil, &result, func(err error) {
		tree.Loading = false
		if err != nil {
			tree.Error = err.Error()
			return
		}
		tree.Nodes, tree.LeafID, tree.Selected = result.Nodes, result.LeafID, result.LeafID
	})
}

func (d *desktop) switchSessionTree(tree *sessionTreePicker) {
	v := tree.conv
	if tree.Switching || tree.Selected == "" || tree.Selected == tree.LeafID {
		return
	}
	if v.Busy || v.Loading || v.EditingSubmitting || v.SlashPending || v.State.Compacting {
		tree.Error = tr("当前操作结束后才能切换会话分支")
		return
	}
	tree.Switching, v.SlashPending = true, true
	tree.Error = ""
	var result struct {
		Cancelled  bool
		EditorText string
		Detail     model.Detail
		State      model.State
	}
	d.request(v, "switchTree", map[string]any{"entryId": tree.Selected}, &result, func(err error) {
		tree.Switching, v.SlashPending = false, false
		if err != nil {
			tree.Error = err.Error()
			if d.tree != tree {
				d.error(v, err)
			}
			return
		}
		if !result.Cancelled {
			v.stateVersion++
			v.State, v.SessionID = result.State, result.State.SessionID
			v.finishStream()
			v.clearEditing()
			v.History = &result.Detail
			v.Items = model.History(result.Detail)
			v.HistoryCount = len(v.Items)
			v.Trace = recentTrace(result.Detail.Events)
			v.rebuildRows()
			v.List.ScrollToEnd()
			if v.Draft == "" && len(v.Attachments) == 0 {
				v.Draft = result.EditorText
			}
		}
		if d.tree == tree {
			d.closeSessionTree()
		}
	})
}

func (d *desktop) closeSessionTree() {
	if d.tree != nil {
		if v := d.tree.conv; v.isSideChat() {
			v.SideFocusPrompt = true
		} else if d.active == v.Key {
			d.focusPrompt = true
		}
	}
	d.tree, d.modal = nil, ""
}

func (d *desktop) sessionTreeView(c *ui.Context, p palette, panel ui.Element, open *bool) {
	tree := d.tree
	panel.Label(tr("会话树")).Padding(16).Gap(8)
	ui.Text(c, tr("会话树")).FontSize(p.font(fontHeading)).FontWeight(600)
	search := ui.TextInputBase(c, &tree.Query).Label(tr("搜索会话节点")).Placeholder(tr("搜索会话节点")).FillWidth().AutoFocus()
	if search.Changed() {
		tree.List.ScrollTo(0, ui.Start)
	}
	nodes := tree.Nodes
	if query := strings.ToLower(strings.TrimSpace(tree.Query)); query != "" {
		nodes = nil
		for _, node := range tree.Nodes {
			if strings.Contains(strings.ToLower(node.Label+" "+node.Role), query) {
				nodes = append(nodes, node)
			}
		}
	}
	if tree.Loading {
		spinner(c, p)
	} else if len(nodes) == 0 {
		muted(c, p, tr("没有会话节点"))
	} else {
		tree.List.Key = func(i int) any { return nodes[i].ID }
		ui.List(c, &tree.List, len(nodes), func(i int) {
			node := nodes[i]
			label := node.Label
			if label == "" {
				label = node.Role
			}
			row := ui.ButtonBase(c).Label(label).Role(ui.RoleTreeItem).Checked(tree.Selected == node.ID).FillWidth().Height(32).
				Padding(0, 10, 0, 10+float32(min(node.Depth, 12))*14).Gap(8).Justify(ui.Start).Radius(7).Disabled(tree.Switching)
			if tree.Selected == node.ID || row.Hovered() || row.FocusVisible() {
				row.Background(p.Hover)
			}
			row.Children(func() {
				if node.Active {
					ui.Text(c, "•").FontSize(p.font(fontSmall)).TextColor(p.Accent).Shrink(0)
				} else {
					ui.Box(c).Width(p.font(fontSmall) * 2)
				}
				ui.Text(c, roleLabel(node.Role)).FontSize(p.font(fontSmall)).FontWeight(600).TextColor(roleColor(p, node.Role)).Shrink(0)
				ui.Text(c, label).SingleLine().Grow(1).MinWidth(0).TextColor(p.Text)
			})
			if row.Clicked() {
				tree.Selected = node.ID
			}
		}).FillWidth().Height(float32(min(len(nodes), 9)) * 34).Gap(2).Role(ui.RoleTree).Label(tr("会话节点"))
	}
	if tree.Error != "" {
		ui.Text(c, localizeNotice(tree.Error)).TextColor(p.Danger).FontSize(p.font(fontSmall))
	}
	ui.Row(c).FillWidth().Gap(8).Justify(ui.End).Children(func() {
		if tree.Switching {
			spinner(c, p)
		}
		if button(c, p, tr("取消"), "", false).Disabled(tree.Switching).Clicked() {
			*open = false
		}
		if button(c, p, tr("切换分支"), "", true).Disabled(tree.Switching || tree.Loading || tree.Selected == "" || tree.Selected == tree.LeafID).Clicked() {
			d.switchSessionTree(tree)
		}
	})
}

func roleLabel(role string) string {
	return map[string]string{"user": "user:", "assistant": "assistant:", "system": "[system]", "toolResult": "tool:", "bashExecution": "bash:"}[role]
}

func roleColor(p palette, role string) ui.Color {
	if role == "assistant" {
		return p.Success
	}
	if role == "system" {
		return p.Text3
	}
	return p.Accent
}
