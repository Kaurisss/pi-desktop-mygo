package main

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"pi.desktop/internal/model"
)

func TestPowerShellUsesCommandPresentation(t *testing.T) {
	meta, ok := toolNames["powershell"]
	if !ok || meta.Icon != "SquareTerminal" {
		t.Fatalf("PowerShell must use the terminal presentation: %+v", meta)
	}
}

func TestFeedToolOperationsTimelineAndShellCard(t *testing.T) {
	r := newTestRig(t, "home")
	v := r.d.current()
	now := time.Now()
	v.SessionID = "feed-ops"
	v.State.SessionID = "feed-ops"
	v.Items = []*model.FeedItem{
		{ID: "r1", Kind: "reasoning", Text: "检查粘贴路径并定位剪切板处理逻辑。", StartedAt: now.Add(-13*time.Minute - 5*time.Second), EndedAt: now},
		{ID: "a0", Kind: "assistant", Text: "我会沿着 AI 输入框的图片粘贴流程查，先用本地剪贴板图片复现。"},
		{ID: "t1", Kind: "tool", Name: "bash", Args: map[string]any{"command": "git status --short --branch; go test ./internal/model"}, Output: "## main\n M desktop/native/feed.go\n M desktop/native/theme.go\nok\tpi.desktop/internal/model\t0.42s", Success: true},
		{ID: "t2", Kind: "tool", Name: "bash", Args: map[string]any{"command": "Get-Content -LiteralPath desktop/native/feed.go | Select-Object -First 120"}, Output: "package main", Success: true},
		{ID: "t3", Kind: "tool", Name: "grep", Args: map[string]any{"pattern": "clipboard image paste", "path": "desktop/native"}, Output: "desktop/native/composer.go:180: OnPaste", Success: true},
		{ID: "t4", Kind: "tool", Name: "read", Args: map[string]any{"path": "desktop/native/composer.go"}, Output: "line1\nline2\nline3\nline4", Success: true},
		{ID: "t5", Kind: "tool", Name: "write", Args: map[string]any{"path": "paste-probe.ps1", "content": "Write-Host 'probe'\nGet-Clipboard -Format Image\n"}, Output: "Applied change to paste-probe.ps1", Success: true},
	}
	v.rebuildRows()
	v.Open["group-"+v.Rows[2].ID] = true
	v.Open["tool-t1"] = true
	r.d.preferences.RightCollapsed = true
	r.ui.Frame()

	if !r.ui.HasText("用时 13m 5s") {
		t.Fatal("compact reasoning duration missing")
	}
	if !r.ui.HasText("编辑了文件、查看了文件、运行了命令、搜索了代码") {
		t.Fatal("tool group summary missing")
	}
	if !r.ui.HasText("Shell") || !r.ui.HasText("成功") {
		t.Fatal("expanded shell card missing header or status")
	}
	if !r.ui.HasText("已创建 paste-probe.ps1") {
		t.Fatal("write tool row missing")
	}

	if outDir := os.Getenv("CAPTURE_FEED_PREVIEW"); outDir != "" {
		_ = os.MkdirAll(outDir, 0755)
		r.d.preferences.ReduceMotion = true
		for _, theme := range []string{"light", "dark"} {
			r.d.preferences.Theme = theme
			r.ui.Frame()
			r.settle()
			f, err := os.Create(filepath.Join(outDir, "feed-ops-"+theme+".png"))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, r.ui.Image()); err != nil {
				_ = f.Close()
				t.Fatal(err)
			}
			_ = f.Close()
		}
		r.d.preferences.ReduceMotion = false
		r.d.preferences.Theme = "light"
		r.ui.Frame()
	}
}
