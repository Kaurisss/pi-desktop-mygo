package main

import (
	"path/filepath"
	"runtime"
	"strings"

	"minicode.desktop/internal/model"
)

type sessionGroups struct {
	Roots    []string
	Pinned   []model.Session
	Projects map[string][]model.Session
}

type workspaceGroup struct {
	Key      string
	Root     string
	Sessions []model.Session
}

type workspaceTree struct {
	Pinned     []model.Session
	Projects   []workspaceGroup
	Unassigned []model.Session
}

// workspaceKey normalizes a workspace path into a stable map/grouping key so
// casing or trailing slash differences on Windows do not split one project.
func workspaceKey(root string) string {
	cleaned := strings.TrimSpace(root)
	if cleaned == "" {
		return ""
	}
	if strings.ContainsAny(cleaned, `/\`) {
		cleaned = filepath.Clean(cleaned)
	}
	if runtime.GOOS == "windows" {
		cleaned = strings.ToLower(cleaned)
	}
	return cleaned
}

// Preserve first-seen workspace and session order in one pass, including empty
// recent workspaces and roots whose only sessions are pinned or filtered out.
func groupSessions(sessions []model.Session, current string, recent []string, query string) sessionGroups {
	groups := sessionGroups{Projects: map[string][]model.Session{}}
	seen := map[string]bool{}
	addRoot := func(root string) {
		if !seen[root] {
			seen[root] = true
			groups.Roots = append(groups.Roots, root)
		}
	}
	if current != "" {
		addRoot(current)
	}
	query = strings.ToLower(strings.TrimSpace(query))
	for _, session := range sessions {
		addRoot(session.Workspace)
		if query != "" && !strings.Contains(strings.ToLower(session.Title+" "+session.Workspace), query) {
			continue
		}
		if session.Pinned {
			groups.Pinned = append(groups.Pinned, session)
		} else {
			groups.Projects[session.Workspace] = append(groups.Projects[session.Workspace], session)
		}
	}
	for _, root := range recent {
		addRoot(root)
	}
	return groups
}

// buildWorkspaceTree groups sessions under their workspace project folders in
// stable recency order (active sessions first, then saved recent workspaces),
// skipping hidden workspaces and placing a newly opened empty workspace at the
// top without reordering when clicking between existing projects.
func buildWorkspaceTree(
	sessions []model.Session,
	current string,
	recent []string,
	justOpened string,
	hidden map[string]bool,
	query string,
	branchOf func(model.Session) string,
) workspaceTree {
	tree := workspaceTree{}
	q := strings.ToLower(strings.TrimSpace(query))

	indexByKey := map[string]int{}
	isHidden := func(key string) bool {
		return key != "" && hidden != nil && hidden[key]
	}
	addProject := func(root string) int {
		key := workspaceKey(root)
		if key == "" || isHidden(key) {
			return -1
		}
		if idx, ok := indexByKey[key]; ok {
			return idx
		}
		idx := len(tree.Projects)
		indexByKey[key] = idx
		tree.Projects = append(tree.Projects, workspaceGroup{
			Key:  key,
			Root: root,
		})
		return idx
	}

	// Only elevate a brand-new empty workspace explicitly chosen by the user.
	if justOpened != "" && !isHidden(workspaceKey(justOpened)) {
		hasSessions := false
		jk := workspaceKey(justOpened)
		for _, s := range sessions {
			if workspaceKey(s.Workspace) == jk {
				hasSessions = true
				break
			}
		}
		if !hasSessions {
			addProject(justOpened)
		}
	}

	matchesSession := func(s model.Session) bool {
		if q == "" {
			return true
		}
		branch := ""
		if branchOf != nil {
			branch = branchOf(s)
		}
		haystack := strings.ToLower(s.Title + " " + s.Workspace + " " + branch)
		return strings.Contains(haystack, q)
	}

	for _, session := range sessions {
		wsKey := workspaceKey(session.Workspace)
		if isHidden(wsKey) {
			continue
		}
		idx := addProject(session.Workspace)
		if !matchesSession(session) {
			continue
		}
		if session.Pinned {
			tree.Pinned = append(tree.Pinned, session)
			continue
		}
		if idx < 0 {
			tree.Unassigned = append(tree.Unassigned, session)
			continue
		}
		tree.Projects[idx].Sessions = append(tree.Projects[idx].Sessions, session)
	}

	for _, root := range recent {
		addProject(root)
	}
	if current != "" {
		addProject(current)
	}

	if q != "" {
		filtered := tree.Projects[:0]
		for _, proj := range tree.Projects {
			if len(proj.Sessions) > 0 || strings.Contains(strings.ToLower(basename(proj.Root)+" "+proj.Root), q) {
				filtered = append(filtered, proj)
			}
		}
		tree.Projects = filtered
	}

	return tree
}
