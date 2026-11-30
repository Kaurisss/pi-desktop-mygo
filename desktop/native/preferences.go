package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

type preferences struct {
	Language       string  `json:"language"`
	Theme          string  `json:"theme"`
	SendKey        string  `json:"sendKey"`
	Notifications  bool    `json:"notifications"`
	FontScale      float32 `json:"fontScale"`
	LeftCollapsed  bool    `json:"leftCollapsed"`
	RightCollapsed bool    `json:"rightCollapsed"`
	SidebarWidth   float32 `json:"sidebarWidth"`
	WorkWidth      float32 `json:"workWidth"`
	ExpandTools    bool    `json:"expandTools"`
	// ChatFont is the font of replies: "sans" (the default, also when
	// empty), "serif" or "system".
	ChatFont string `json:"chatFont,omitempty"`
	// DarkPreset remembers the preferred dark theme preset ("mono-carbon",
	// "t3-noir" or "warm-ink") when Theme is "dark" or "system".
	DarkPreset string `json:"darkPreset,omitempty"`
	// SidebarMode selects "inbox" (default) or "tree" for the left sidebar.
	SidebarMode string `json:"sidebarMode,omitempty"`
	// SolidSidebar turns off the translucent window material (Mica) behind
	// the sidebar.
	SolidSidebar bool `json:"solidSidebar,omitempty"`
	// ReduceMotion keeps the interface still, whatever the system says.
	ReduceMotion bool `json:"reduceMotion,omitempty"`
}

func defaultPreferences() preferences {
	return preferences{Language: "zh", Theme: "system", SendKey: "enter", Notifications: true, FontScale: 1, SidebarWidth: 268, WorkWidth: 400, DarkPreset: "dark", SidebarMode: "inbox"}
}

type savedPreferences struct {
	Preferences      preferences `json:"preferences"`
	Workspace        string      `json:"workspace"`
	Recent           []string    `json:"recent"`
	HiddenWorkspaces []string    `json:"hiddenWorkspaces,omitempty"`
	History          []string    `json:"history"`
}

// The updater plugin chooses its own dialog language at startup, before the
// desktop loads. Read only our saved preference here, with the same fallback.
func storedUILanguage(dir string) string {
	var saved savedPreferences
	data, err := os.ReadFile(filepath.Join(dir, "native-preferences.json"))
	if err != nil || json.Unmarshal(data, &saved) != nil {
		return "zh"
	}
	return normalizeLanguage(saved.Preferences.Language)
}

type preferenceStore struct {
	path    string
	mu      sync.Mutex
	timer   *time.Timer
	pending []byte
}

func (d *desktop) loadPreferences(dir string) {
	d.store = &preferenceStore{path: filepath.Join(dir, "native-preferences.json")}
	saved := savedPreferences{Preferences: defaultPreferences()}
	data, err := os.ReadFile(d.store.path)
	if err == nil {
		_ = json.Unmarshal(data, &saved)
	} else {
		// The old host's workspace file is plain JSON and survives migration.
		config, _ := os.UserConfigDir()
		for _, name := range []string{"MiniCode", "minicode", "minicode-desktop"} {
			profile := filepath.Join(config, name)
			old, err := os.ReadFile(filepath.Join(profile, "workspace.json"))
			if err != nil {
				continue
			}
			_ = json.Unmarshal(old, &saved)
			_ = importLegacyPreferences(profile, &saved)
			if saved.Workspace != "" {
				break
			}
		}
	}
	if saved.Preferences.FontScale < 0.8 || saved.Preferences.FontScale > 1.4 {
		saved.Preferences.FontScale = 1
	}
	saved.Preferences.SidebarWidth = max(200, min(400, saved.Preferences.SidebarWidth))
	saved.Preferences.WorkWidth = max(280, min(680, saved.Preferences.WorkWidth))
	saved.Preferences.Language = normalizeLanguage(saved.Preferences.Language)
	d.preferences = saved.Preferences
	setUILanguage(d.preferences.Language)
	d.root = saved.Workspace
	d.recent = saved.Recent
	d.hiddenWorkspaces = map[string]bool{}
	for _, hidden := range saved.HiddenWorkspaces {
		if k := workspaceKey(hidden); k != "" {
			d.hiddenWorkspaces[k] = true
		}
	}
	d.history = saved.History
	d.current().Workspace = d.root
	if err != nil {
		d.persist()
	}
}

func (d *desktop) persist() {
	if d.store == nil {
		return
	}
	hidden := make([]string, 0, len(d.hiddenWorkspaces))
	for k, ok := range d.hiddenWorkspaces {
		if ok && k != "" {
			hidden = append(hidden, k)
		}
	}
	slices.Sort(hidden)
	data, err := json.Marshal(savedPreferences{d.preferences, d.root, d.recent, hidden, d.history})
	if err != nil {
		return
	}
	s := d.store
	s.mu.Lock()
	s.pending = data
	if s.timer != nil {
		s.timer.Stop()
	}
	s.timer = time.AfterFunc(120*time.Millisecond, s.flush)
	s.mu.Unlock()
}

func (s *preferenceStore) flush() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.pending) == 0 {
		return
	}
	if os.MkdirAll(filepath.Dir(s.path), 0700) != nil {
		return
	}
	temp := s.path + ".tmp"
	if os.WriteFile(temp, s.pending, 0600) == nil {
		_ = os.Rename(temp, s.path)
	}
	s.pending = nil
}

func samePath(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func (d *desktop) rememberWorkspace(root string) {
	if root == "" {
		return
	}
	d.root = root
	d.recent = slices.DeleteFunc(d.recent, func(item string) bool { return samePath(item, root) })
	d.recent = append([]string{root}, d.recent...)
	if len(d.recent) > 24 {
		d.recent = d.recent[:24]
	}
	d.persist()
}

// trackWorkspace saves the active root and adds it to recent only if absent,
// keeping the sidebar project list order stable when switching between projects.
func (d *desktop) trackWorkspace(root string) {
	if root == "" {
		return
	}
	d.root = root
	if !slices.ContainsFunc(d.recent, func(item string) bool { return samePath(item, root) }) {
		d.recent = append(d.recent, root)
		if len(d.recent) > 24 {
			d.recent = d.recent[:24]
		}
	}
	d.persist()
}

func (d *desktop) unhideWorkspace(root string) {
	if k := workspaceKey(root); k != "" && d.hiddenWorkspaces != nil {
		delete(d.hiddenWorkspaces, k)
	}
}

func (d *desktop) removeWorkspace(root string) {
	key := workspaceKey(root)
	if key == "" {
		return
	}
	if d.hiddenWorkspaces == nil {
		d.hiddenWorkspaces = map[string]bool{}
	}
	d.hiddenWorkspaces[key] = true
	d.recent = slices.DeleteFunc(d.recent, func(item string) bool { return samePath(item, root) })
	if samePath(d.justOpenedWorkspace, root) {
		d.justOpenedWorkspace = ""
	}
	delete(d.collapsedProjects, key)
	delete(d.expandedProjects, key)
	// If the removed workspace was active, switch cleanly to the next visible workspace (or clear it).
	if cur := d.current(); cur != nil && samePath(cur.Workspace, root) {
		tree := buildWorkspaceTree(d.sessions, "", d.recent, d.justOpenedWorkspace, d.hiddenWorkspaces, "", nil)
		nextRoot := ""
		if len(tree.Projects) > 0 {
			nextRoot = tree.Projects[0].Root
		}
		d.root = nextRoot
		if cur.SessionID == "" && len(cur.Items) == 0 && !cur.Busy {
			cur.Workspace = nextRoot
			if nextRoot != "" {
				d.refresh(cur, true)
			} else {
				cur.Files = nil
				cur.Changes = nil
			}
		} else if nextRoot != "" {
			d.selectWorkspace(nextRoot)
		} else {
			d.newSession("")
		}
	}
	d.persist()
	d.toast(tr("已移除工作区"), basename(root), "info")
}

func (d *desktop) rememberPrompt(text string) {
	d.history = slices.DeleteFunc(d.history, func(item string) bool { return item == text })
	d.history = append([]string{text}, d.history...)
	if len(d.history) > 50 {
		d.history = d.history[:50]
	}
	d.persist()
}
