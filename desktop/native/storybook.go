package main

import (
	"fmt"
	"image"
	"image/color"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"pi.desktop/internal/model"
)

const storybookSampleAssetID = "1111111111111111111111111111111111111111111111111111111111111111"

type storyEntry struct {
	ID       string
	GroupZH  string
	GroupEN  string
	TitleZH  string
	TitleEN  string
	DescZH   string
	DescEN   string
	Icon     string
}

var storybookEntries = []storyEntry{
	{ID: "overview", GroupZH: "总览", GroupEN: "Overview", TitleZH: "组件总览", TitleEN: "Component Overview", DescZH: "快速浏览 Pi Desktop 设计系统、核心组件与交互状态。", DescEN: "Quick tour of Pi Desktop design tokens, primitives, and live widgets.", Icon: "Layers"},
	{ID: "palette", GroupZH: "基础规范", GroupEN: "Foundations", TitleZH: "调色板", TitleEN: "Color Palette", DescZH: "浅色与深色模式下的语义化表面、文字、边框、状态与代码色值。", DescEN: "Semantic surfaces, text ramps, borders, status, diff, and shell tones.", Icon: "Palette"},
	{ID: "typography", GroupZH: "基础规范", GroupEN: "Foundations", TitleZH: "字体与字阶", TitleEN: "Typography & Theme Cards", DescZH: "10 级字阶体系、Sans/Serif/Mono 字体样本、外观卡片与字体卡片。", DescEN: "Ten-step type scale, font specimens, appearance cards, and font cards.", Icon: "Type"},
	{ID: "icons", GroupZH: "基础规范", GroupEN: "Foundations", TitleZH: "图标库", TitleEN: "Icon Library", DescZH: "内置全部 Lucide SVG 图标与 Pi Logo 标识，点击任意图标可复制名称。", DescEN: "All embedded Lucide SVG icons plus the Pi mark. Click any icon to copy its name.", Icon: "Sparkles"},
	{ID: "motion", GroupZH: "基础规范", GroupEN: "Foundations", TitleZH: "动效与指示器", TitleEN: "Motion & Indicators", DescZH: "Logo 呼吸灯、旋转加载环、文字扫光、折叠箭头、上下文环与状态标签。", DescEN: "Breathing mark, spinner ring, shimmer text, disclosure chevron, context ring, and badges.", Icon: "Activity"},
	{ID: "controls", GroupZH: "通用控件", GroupEN: "Controls", TitleZH: "按钮与表单", TitleEN: "Buttons & Form Controls", DescZH: "主次按钮、图标按钮、开关、分段控制器、输入框与分组设置行。", DescEN: "Primary/secondary buttons, icon buttons, toggles, segmented controls, inputs, and grouped rows.", Icon: "SlidersHorizontal"},
	{ID: "overlays", GroupZH: "通用控件", GroupEN: "Controls", TitleZH: "浮层与弹窗", TitleEN: "Overlays & Modals", DescZH: "现场触发自绘右键菜单、重命名/删除模态框、扩展交互弹窗、图片灯箱与轻提示。", DescEN: "Interactive triggers for custom context menus, modals, extension dialogs, image lightbox, and toasts.", Icon: "Blocks"},
	{ID: "messages", GroupZH: "对话与操作", GroupEN: "Conversation", TitleZH: "消息与 Markdown", TitleEN: "Messages & Markdown", DescZH: "用户消息卡片（@提及高亮）、完整 GFM Markdown 排版、提示条与回合总结。", DescEN: "User prompt cards with @mentions, rich GFM markdown, notice rows, and turn summaries.", Icon: "MessageSquare"},
	{ID: "operations", GroupZH: "对话与操作", GroupEN: "Conversation", TitleZH: "思考与操作时间线", TitleEN: "Thinking & Tool Timeline", DescZH: "Codex 风格思考用时行、无边框操作分组竖线时间线、多状态 Shell 卡片与 Diff 视图。", DescEN: "Codex-style reasoning row, borderless vertical-rail tool timeline, Shell cards, and diff views.", Icon: "SquareTerminal"},
	{ID: "approvals", GroupZH: "对话与操作", GroupEN: "Conversation", TitleZH: "审批与任务进度", TitleEN: "Approvals & Task Strip", DescZH: "权限审批卡片（命令/编辑/已批准/已拒绝）与会话顶部任务进度条。", DescEN: "Permission harness approval cards (bash, edit, resolved) and top task progress strip.", Icon: "ShieldCheck"},
	{ID: "composer", GroupZH: "输入与工作区", GroupEN: "Workspace", TitleZH: "提示词输入框", TitleEN: "Composer & Attachments", DescZH: "完整可交互输入框、附件缩略图、模型与思考深度浮层及底部工作区状态栏。", DescEN: "Live interactive composer with image/file attachment chips, model/effort popover, and status bar.", Icon: "CornerDownLeft"},
	{ID: "workbench", GroupZH: "输入与工作区", GroupEN: "Workspace", TitleZH: "工作台与侧栏", TitleEN: "Workbench & Sidebar", DescZH: "项目树侧栏示例与右侧工作台（改动、文件树、终端、用量统计）实时切换。", DescEN: "Workspace project tree preview and right-hand workbench tabs (changes, files, terminal, usage).", Icon: "PanelRight"},
}

type storybookState struct {
	Selected      string
	Search        string
	IconQuery     string
	ToggleA       bool
	ToggleB       bool
	SegmentChoice string
	ThemeCard     string
	FontCard      string
	InputText     string
	PasswordText  string
	DisclosureOn  bool
	ContextPct    int
	ShellStatus   string
	WorkbenchTab  int
	OpsItems      []*model.FeedItem
	OpsRow        model.FeedRow
	ApprovalBash  *model.FeedItem
	ApprovalEdit  *model.FeedItem
	ApprovalDone  *model.FeedItem
	ApprovalDeny  *model.FeedItem
	SampleImage   *ui.Bitmap
}

func sb(zh, en string) string {
	if uiEnglish.Load() {
		return en
	}
	return zh
}

func makeStorybookSampleBitmap() *ui.Bitmap {
	const w, h = 640, 380
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			fx := float64(x) / float64(w)
			fy := float64(y) / float64(h)
			r := uint8(24 + 34*fx + 18*fy)
			g := uint8(28 + 56*fx + 42*(1-fy))
			b := uint8(42 + 92*(1-fx) + 64*fy)
			// Subtle grid lines
			if x%40 == 0 || y%40 == 0 {
				r = uint8(min(255, int(r)+10))
				g = uint8(min(255, int(g)+10))
				b = uint8(min(255, int(b)+12))
			}
			// Inner card mock
			if x >= 72 && x < w-72 && y >= 56 && y < h-56 {
				r = uint8(min(255, int(r)/4+232))
				g = uint8(min(255, int(g)/4+233))
				b = uint8(min(255, int(b)/4+236))
				if y < 96 {
					r, g, b = 246, 246, 248
				}
				if x == 72 || x == w-73 || y == 56 || y == h-57 || y == 96 {
					r, g, b = 216, 218, 224
				}
				// Accent bar inside mock window
				if x >= 104 && x < 240 && y >= 128 && y < 142 {
					r, g, b = 24, 24, 27
				}
				if x >= 104 && x < 420 && y >= 162 && y < 172 {
					r, g, b = 113, 113, 122
				}
				if x >= 104 && x < 360 && y >= 186 && y < 196 {
					r, g, b = 161, 161, 170
				}
				if x >= 104 && x < 536 && y >= 220 && y < 292 {
					r, g, b = 244, 244, 245
					if x == 104 || x == 535 || y == 220 || y == 291 {
						r, g, b = 222, 222, 226
					}
					if x >= 122 && x < 300 && y >= 242 && y < 252 {
						r, g, b = 21, 128, 61
					}
					if x >= 122 && x < 380 && y >= 262 && y < 272 {
						r, g, b = 82, 82, 91
					}
				}
			}
			img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
		}
	}
	return ui.NewBitmap(img)
}

func initStorybook(d *desktop, initialStory string) {
	loadFixture(d, "conversation")
	d.preferences.Theme = "light"
	d.preferences.FontScale = 1
	d.preferences.Language = "zh"
	d.preferences.RightCollapsed = false
	d.preferences.SidebarWidth = 236

	sampleBmp := makeStorybookSampleBitmap()
	if d.images == nil {
		d.images = map[string]*messageImage{}
	}
	d.images["read:"+storybookSampleAssetID] = &messageImage{source: sampleBmp}

	v := d.current()
	v.Draft = "帮我审查 @desktop/native/feed.go 中的时间线与 Shell 卡片样式"
	v.Attachments = []model.Attachment{
		{AssetID: storybookSampleAssetID, Kind: "image", Name: "preview-ui.png", MIME: "image/png", Size: 42800},
		{AssetID: strings.Repeat("2", 64), Kind: "pdf", Name: "design-spec.pdf", MIME: "application/pdf", Size: 184320},
	}

	now := time.Now()
	opsTools := []*model.FeedItem{
		{ID: "sb-t1", Kind: "tool", Name: "bash", Args: map[string]any{"command": "git status --short --branch; go test ./internal/model"}, Output: "## main\n M desktop/native/feed.go\n M desktop/native/theme.go\nok\tpi.desktop/internal/model\t0.42s", Success: true},
		{ID: "sb-t2", Kind: "tool", Name: "bash", Args: map[string]any{"command": "Get-Content -LiteralPath desktop/native/feed.go | Select-Object -First 120"}, Output: "package main\n\nimport (\n\t\"encoding/json\"\n)", Success: true},
		{ID: "sb-t3", Kind: "tool", Name: "grep", Args: map[string]any{"pattern": "clipboard image paste", "path": "desktop/native"}, Output: "desktop/native/composer.go:180: OnPaste", Success: true},
		{ID: "sb-t4", Kind: "tool", Name: "read", Args: map[string]any{"path": "desktop/native/composer.go"}, Output: "package main\n// composer implementation\nfunc (d *desktop) composer() {}\n", Success: true},
		{ID: "sb-t5", Kind: "tool", Name: "write", Args: map[string]any{"path": "paste-probe.ps1", "content": "Write-Host 'probe'\nGet-Clipboard -Format Image\n"}, Output: "Applied change to paste-probe.ps1", Success: true},
		{ID: "sb-t6", Kind: "tool", Name: "edit", Args: map[string]any{"path": "desktop/native/shell.go", "old_text": "dark := true", "new_text": "mode := \"system\"\n// Follow system theme"}, Output: "edited desktop/native/shell.go", Success: true},
	}
	v.Open["group-sb-ops"] = true
	v.Open["tool-sb-t1"] = true

	selected := "overview"
	if initialStory != "" {
		for _, entry := range storybookEntries {
			if entry.ID == initialStory {
				selected = entry.ID
				break
			}
		}
	}

	d.storybook = &storybookState{
		Selected:      selected,
		ToggleA:       true,
		ToggleB:       false,
		SegmentChoice: "standard",
		ThemeCard:     "light",
		FontCard:      "sans",
		InputText:     "Pi Desktop Native UI",
		PasswordText:  "sk-ant-api03-example-key",
		DisclosureOn:  true,
		ContextPct:    42,
		ShellStatus:   "success",
		WorkbenchTab:  0,
		OpsItems: []*model.FeedItem{
			{ID: "sb-r-done", Kind: "reasoning", Text: "1. 检查现有主题变量与边框层级。\n2. 将操作分组改为无边框左侧竖线时间线。\n3. 统一 Shell 卡片在浅色与深色模式下的表面色和状态角标。", StartedAt: now.Add(-13*time.Minute - 5*time.Second), EndedAt: now},
			{ID: "sb-r-live", Kind: "reasoning", Pending: true, Text: "正在分析组件树中的焦点切换与溢出边界…", StartedAt: now.Add(-4 * time.Second)},
		},
		OpsRow: model.FeedRow{ID: "sb-ops", Tools: opsTools},
		ApprovalBash: &model.FeedItem{
			ID: "sb-app-bash", Kind: "approval", Name: "bash", ApprovalID: "sb-approval-bash",
			Args: map[string]any{"command": "go test -count=1 ./..."}, GrantRule: "bash(go test:*)",
		},
		ApprovalEdit: &model.FeedItem{
			ID: "sb-app-edit", Kind: "approval", Name: "edit", ApprovalID: "sb-approval-edit",
			Args: map[string]any{"path": "desktop/native/theme.go", "old_text": "t.Radius = 10", "new_text": "t.Radius = 8"}, GrantRule: "edit(desktop/native/**)",
		},
		ApprovalDone: &model.FeedItem{
			ID: "sb-app-done", Kind: "approval", Name: "bash", Granted: true,
			Args: map[string]any{"command": "git status --short"},
		},
		ApprovalDeny: &model.FeedItem{
			ID: "sb-app-deny", Kind: "approval", Name: "write", Granted: false,
			Args: map[string]any{"path": ".env.production"},
		},
		SampleImage: sampleBmp,
	}
}

func (d *desktop) storybookEntry() storyEntry {
	if d.storybook != nil {
		for _, entry := range storybookEntries {
			if entry.ID == d.storybook.Selected {
				return entry
			}
		}
	}
	return storybookEntries[0]
}

func (d *desktop) storybookView(c *ui.Context) {
	if d.storybook == nil {
		initStorybook(d, "overview")
	}
	setUILanguage(d.preferences.Language)
	p := d.theme(c)
	sbState := d.storybook

	root := ui.Column(c).Fill().Background(p.Chrome)
	root.Children(func() {
		d.storybookTitlebar(c, p)
		ui.Row(c).Grow(1).AlignItems(ui.Stretch).Background(p.Chrome).Children(func() {
			// Left Story Navigator
			ui.Column(c.Key("sb-nav")).Width(236).FillHeight().Background(p.Chrome).Padding(4, 10, 12, 10).Gap(6).Children(func() {
				d.storybookSidebar(c, p, sbState)
			})
			// Floating Main Canvas Sheet
			sheet := ui.Column(c.Key("sb-sheet")).Grow(1).Basis(0).MinWidth(420).FillHeight().
				Margin(0, 8, 8, 0).Clip().Radius(12).Border(1, p.Border).Background(p.Main)
			if !p.Dark {
				sheet.Shadow(0, 2, 10, -2, ui.RGBA(0, 0, 0, 0.055))
			}
			sheet.Children(func() {
				entry := d.storybookEntry()
				d.storybookToolbar(c, p, entry)
				ui.Scroll(c.Key("sb-scroll-"+entry.ID)).Grow(1).Basis(0).MinHeight(0).FillWidth().Padding(24, 32, 48, 32).Children(func() {
					ui.Column(c).FillWidth().MaxWidth(920).Margin(0, ui.Auto).Gap(22).Children(func() {
						d.storybookStoryBody(c, p, sbState, entry)
					})
				})
			})
		})
	})

	d.overlays(c, p)
	d.toastView(c, p)
}

func (d *desktop) storybookTitlebar(c *ui.Context, p palette) {
	bar := c.TitleBar()
	ui.Row(c).Height(40).Shrink(0).Padding(0, bar.Right+14, 0, bar.Left+18).Gap(10).AlignItems(ui.Center).Background(p.Chrome).DragWindow().Children(func() {
		spark(c, 16, p.Text, false)
		ui.Text(c, "Pi Desktop").FontSize(p.font(fontBody)).FontWeight(600).TextColor(p.Text).NoWrap()
		ui.Text(c, "Storybook").Font(monoFont).FontSize(p.font(fontMicro)).FontWeight(600).
			Padding(2, 6).Radius(5).Background(p.AccentSoft).TextColor(p.Text2).NoWrap()
		ui.Spacer(c)
		ui.Text(c, fmt.Sprintf("%d %s", len(storybookEntries), sb("组组件", "stories"))).
			Font(monoFont).FontSize(p.font(fontCaption)).TextColor(p.Text4).NoWrap()
	})
}

func (d *desktop) storybookSidebar(c *ui.Context, p palette, s *storybookState) {
	// Search box
	ui.Row(c).FillWidth().Height(32).Padding(0, 10).Gap(7).Radius(8).Background(p.Hover).Border(1, p.BorderSubtle).Children(func() {
		icon(c, "Search", 13, p.Text3)
		ui.TextInput(c, &s.Search).Placeholder(sb("筛选组件…", "Filter stories…")).Label(sb("筛选组件", "Filter stories")).
			Grow(1).Basis(0).MinWidth(0).Border(0, ui.Transparent).Background(ui.Transparent).FontSize(p.font(fontSmall))
		if s.Search != "" {
			if iconButton(c, p, "X", sb("清除", "Clear")).Size(20, 20).Clicked() {
				s.Search = ""
			}
		}
	})

	query := strings.ToLower(strings.TrimSpace(s.Search))
	ui.Scroll(c).Grow(1).Basis(0).MinHeight(0).FillWidth().Padding(4, 0, 8, 0).Children(func() {
		lastGroup := ""
		for _, entry := range storybookEntries {
			if query != "" {
				hay := strings.ToLower(entry.ID + " " + entry.TitleZH + " " + entry.TitleEN + " " + entry.GroupZH + " " + entry.GroupEN + " " + entry.DescZH + " " + entry.DescEN)
				if !strings.Contains(hay, query) {
					continue
				}
			}
			grp := sb(entry.GroupZH, entry.GroupEN)
			if grp != lastGroup {
				top := float32(10)
				if lastGroup == "" {
					top = 2
				}
				ui.Text(c, grp).Margin(top, 0, 4, 8).FontSize(p.font(fontCaption)).FontWeight(600).TextColor(p.Text4)
				lastGroup = grp
			}
			selected := s.Selected == entry.ID
			title := sb(entry.TitleZH, entry.TitleEN)
			row := ui.ButtonBase(c.Key("sb-nav-"+entry.ID)).Label(title).FillWidth().Height(31).Padding(0, 10).Gap(8).Radius(7).Justify(ui.Start).Transition(fastMotion)
			iconColor, textColor := p.Text3, p.Text2
			if selected {
				row.Background(p.Selected)
				iconColor, textColor = p.Text, p.Text
			} else if row.Hovered() {
				row.Background(p.Hover)
				iconColor, textColor = p.Text2, p.Text
			}
			row.Children(func() {
				icon(c, entry.Icon, 14, iconColor)
				label := ui.Text(c, title).SingleLine().Grow(1).Basis(0).MinWidth(0).FontSize(p.font(fontBody)).TextColor(textColor)
				if selected {
					label.FontWeight(550)
				}
			})
			if row.Clicked() {
				s.Selected = entry.ID
			}
		}
	})

	// Footer metadata
	ui.Row(c).FillWidth().Padding(8, 8, 2, 8).BorderWidth(1, 0, 0, 0).BorderColor(p.BorderSubtle).Gap(6).Children(func() {
		ui.Text(c, "MyGo 0.10.0").Font(monoFont).FontSize(p.font(fontMicro)).TextColor(p.Text4)
		ui.Spacer(c)
		ui.Text(c, "Direct3D 11").Font(monoFont).FontSize(p.font(fontMicro)).TextColor(p.Text4)
	})
}

func (d *desktop) storybookToolbar(c *ui.Context, p palette, entry storyEntry) {
	ui.Row(c).Height(52).Shrink(0).Padding(0, 20).Gap(12).BorderWidth(0, 0, 1, 0).BorderColor(p.BorderSubtle).Background(p.Main).Children(func() {
		ui.Row(c).Gap(8).Shrink(1).MinWidth(0).Children(func() {
			icon(c, entry.Icon, 16, p.Text2)
			ui.Text(c, sb(entry.TitleZH, entry.TitleEN)).FontSize(p.font(fontProse)).FontWeight(600).TextColor(p.Text).NoWrap()
			ui.Text(c, "·").TextColor(p.Text4).NoWrap()
			ui.Text(c, sb(entry.DescZH, entry.DescEN)).SingleLine().Shrink(1).MinWidth(0).FontSize(p.font(fontSmall)).TextColor(p.Text3)
		})
		ui.Spacer(c)
		// Theme switcher
		segmented(c, p, "Theme", d.preferences.Theme, [][2]string{
			{"light", sb("浅色", "Light")},
			{"dark", sb("深色", "Dark")},
		}, func(v string) {
			d.preferences.Theme = v
			if d.window != nil {
				mygo.Theme.SetSource(themeSourceFor(v))
			}
		})
		// Language switcher
		segmented(c, p, "Language", d.preferences.Language, [][2]string{
			{"zh", "中文"},
			{"en", "EN"},
		}, func(v string) {
			d.preferences.Language = v
			setUILanguage(v)
		})
		// Font scale
		scaleKey := "standard"
		if d.preferences.FontScale < 0.96 {
			scaleKey = "compact"
		} else if d.preferences.FontScale > 1.04 {
			scaleKey = "large"
		}
		segmented(c, p, "Scale", scaleKey, [][2]string{
			{"compact", sb("紧凑", "Sm")},
			{"standard", sb("标准", "Md")},
			{"large", sb("宽松", "Lg")},
		}, func(v string) {
			switch v {
			case "compact":
				d.preferences.FontScale = 0.92
			case "large":
				d.preferences.FontScale = 1.08
			default:
				d.preferences.FontScale = 1.0
			}
		})
		// Reduce motion toggle pill
		motionBtn := styleButton(ui.ButtonBase(c).Label(sb("减少动态", "Reduce motion")), p, d.preferences.ReduceMotion).Height(28).Padding(0, 9).FontSize(p.font(fontCaption))
		motionBtn.Children(func() {
			icon(c, "Zap", 12, eText(p, d.preferences.ReduceMotion))
			ui.Text(c, sb("静音动效", "Still")).NoWrap()
		})
		if motionBtn.Clicked() {
			d.preferences.ReduceMotion = !d.preferences.ReduceMotion
		}
	})
}

func storyCard(c *ui.Context, p palette, title, desc string, fn func()) {
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.Column(c).Gap(2).Padding(0, 2).Children(func() {
			ui.Text(c, title).FontSize(p.font(fontBody)).FontWeight(600).TextColor(p.Text)
			if desc != "" {
				ui.Text(c, desc).FontSize(p.font(fontCaption)).TextColor(p.Text3)
			}
		})
		card := ui.Column(c).FillWidth().Padding(18, 20).Gap(14).Radius(12).Background(p.Main).Border(1, p.Border)
		if !p.Dark {
			card.Shadow(0, 1, 4, 0, ui.RGBA(0, 0, 0, 0.035))
		}
		card.Children(fn)
	})
}

func (d *desktop) storybookStoryBody(c *ui.Context, p palette, s *storybookState, entry storyEntry) {
	switch entry.ID {
	case "overview":
		d.storyOverview(c, p, s)
	case "palette":
		d.storyPalette(c, p)
	case "typography":
		d.storyTypography(c, p, s)
	case "icons":
		d.storyIcons(c, p, s)
	case "motion":
		d.storyMotion(c, p, s)
	case "controls":
		d.storyControls(c, p, s)
	case "overlays":
		d.storyOverlays(c, p, s)
	case "messages":
		d.storyMessages(c, p)
	case "operations":
		d.storyOperations(c, p, s)
	case "approvals":
		d.storyApprovals(c, p, s)
	case "composer":
		d.storyComposer(c, p)
	case "workbench":
		d.storyWorkbench(c, p, s)
	}
}

func (d *desktop) storyOverview(c *ui.Context, p palette, s *storybookState) {
	// Hero header
	ui.Row(c).FillWidth().Padding(20, 24).Gap(16).Radius(12).Background(p.Subtle).Border(1, p.Border).Children(func() {
		ui.Box(c).Size(44, 44).Radius(11).Background(p.Elevated).Border(1, p.Border).Center().Shrink(0).Children(func() {
			spark(c, 22, p.Text, false)
		})
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(4).Children(func() {
			ui.Text(c, sb("Pi Desktop 原生组件库", "Pi Desktop Native UI Storybook")).FontSize(p.font(fontHeading)).FontWeight(650).TextColor(p.Text)
			ui.Text(c, sb("基于 Go + MyGo Direct3D 11 实时渲染真实生产组件。使用顶部工具栏可即时切换深浅色、语言、字号缩放与动效模式。", "Live-rendered directly with Pi Desktop's Go + MyGo Direct3D 11 primitives. Toggle theme, language, scale, and motion from the toolbar above.")).
				FontSize(p.font(fontSmall)).TextColor(p.Text2).LineHeight(1.55)
		})
	})

	// Quick navigation grid
	ui.Row(c).FillWidth().Wrap().Gap(12).Children(func() {
		for _, entry := range storybookEntries[1:] {
			entry := entry
			card := ui.ButtonBase(c.Key("sb-ov-"+entry.ID)).Label(sb(entry.TitleZH, entry.TitleEN)).
				Width(292).Padding(14, 16).Gap(6).Radius(11).Column().AlignItems(ui.Start).
				Background(p.Elevated).Border(1, p.Border).Transition(fastMotion)
			if card.Hovered() {
				card.Background(p.Subtle).BorderColor(p.BorderStrong)
			}
			card.Children(func() {
				ui.Row(c).FillWidth().Gap(8).Children(func() {
					ui.Box(c).Size(28, 28).Radius(7).Background(p.Subtle).Border(1, p.BorderSubtle).Center().Shrink(0).Children(func() {
						icon(c, entry.Icon, 14, p.Text2)
					})
					ui.Text(c, sb(entry.TitleZH, entry.TitleEN)).FontSize(p.font(fontBody)).FontWeight(600).TextColor(p.Text).SingleLine()
					ui.Spacer(c)
					ui.Text(c, sb(entry.GroupZH, entry.GroupEN)).FontSize(p.font(fontMicro)).TextColor(p.Text4).NoWrap()
				})
				ui.Text(c, sb(entry.DescZH, entry.DescEN)).FontSize(p.font(fontCaption)).TextColor(p.Text3).LineHeight(1.45)
			})
			if card.Clicked() {
				s.Selected = entry.ID
			}
		}
	})
}

func (d *desktop) storyPalette(c *ui.Context, p palette) {
	type swatch struct {
		Name, Role string
		Color      ui.Color
	}
	groups := []struct {
		Title   string
		Swatches []swatch
	}{
		{
			Title: sb("表面层级", "Surfaces"),
			Swatches: []swatch{
				{"App / Chrome", "Window shell", p.Chrome},
				{"Main", "Primary canvas", p.Main},
				{"Elevated", "Popovers & cards", p.Elevated},
				{"Subtle", "Soft containers", p.Subtle},
				{"Input", "Composer surface", p.Input},
				{"Hover", "Pointer hover", p.Hover},
				{"Active", "Pressed / track", p.Active},
				{"Selected", "Active row", p.Selected},
			},
		},
		{
			Title: sb("文字与描边", "Text & Borders"),
			Swatches: []swatch{
				{"Text", "Primary ink", p.Text},
				{"Text2", "Secondary ink", p.Text2},
				{"Text3", "Muted label", p.Text3},
				{"Text4", "Hint / metadata", p.Text4},
				{"BorderSubtle", "Hairline divider", p.BorderSubtle},
				{"Border", "Card outline", p.Border},
				{"BorderStrong", "Hover outline", p.BorderStrong},
				{"Ink", "Primary fill", p.Ink},
			},
		},
		{
			Title: sb("语义、代码与 Diff", "Semantic, Code & Diff"),
			Swatches: []swatch{
				{"Success", "Positive / add", p.Success},
				{"Warning", "Caution / approval", p.Warning},
				{"Danger", "Error / remove", p.Danger},
				{"Info", "Informational", p.Info},
				{"Terminal", "Shell surface", p.Terminal},
				{"Code", "Code block surface", p.Code},
				{"AddBG", "Diff addition", p.AddBG},
				{"RemoveBG", "Diff deletion", p.RemoveBG},
			},
		},
	}
	for _, grp := range groups {
		storyCard(c, p, grp.Title, "", func() {
			ui.Row(c).FillWidth().Wrap().Gap(10).Children(func() {
				for _, sw := range grp.Swatches {
					ui.Column(c).Width(204).Padding(10).Gap(8).Radius(9).Background(p.Main).Border(1, p.BorderSubtle).Children(func() {
						ui.Box(c).FillWidth().Height(36).Radius(6).Background(sw.Color).Border(1, p.Border)
						ui.Column(c).Gap(1).Children(func() {
							ui.Text(c, sw.Name).Font(monoFont).FontSize(p.font(fontSmall)).FontWeight(600).TextColor(p.Text)
							ui.Text(c, sw.Role).FontSize(p.font(fontMicro)).TextColor(p.Text3)
						})
					})
				}
			})
		})
	}
}

func (d *desktop) storyTypography(c *ui.Context, p palette, s *storybookState) {
	storyCard(c, p, sb("字阶体系", "Type Scale"), sb("所有字号按界面缩放系数动态计算。", "All sizes scale proportionally with user font scale."), func() {
		scales := []struct {
			Token  string
			Size   float32
			Sample string
		}{
			{"fontHero (32)", fontHero, sb("你想在 Pi Desktop 中构建什么？", "What do you want to build?")},
			{"fontTitle (20)", fontTitle, sb("设置 · 对话标题 H1", "Settings · Heading 1")},
			{"fontHeading (18)", fontHeading, sb("审查结果与改动说明 H2", "Review findings & summary H2")},
			{"fontSubhead (16)", fontSubhead, sb("命令面板与三级标题 H3", "Command palette & Heading 3")},
			{"fontProse (14)", fontProse, sb("正文对话与 Markdown 段落排版，保持舒适行距与对比度。", "Conversation prose and Markdown paragraphs with comfortable line height.")},
			{"fontBody (13)", fontBody, sb("侧边栏会话条目、按钮与工具时间线行文字", "Sidebar session items, buttons, and tool timeline rows")},
			{"fontSmall (12)", fontSmall, sb("代码块、Diff 行、表单输入与紧凑控件", "Code blocks, diff lines, form inputs, and compact controls")},
			{"fontCaption (11)", fontCaption, sb("辅助说明、时间戳、状态徽章与分区副标题", "Helper text, timestamps, status badges, and subtitles")},
			{"fontMicro (10)", fontMicro, "TASKS 2/3 · +57 -8 · CTRL+K"},
		}
		for i, sc := range scales {
			if i > 0 {
				ui.Box(c).FillWidth().Height(1).Background(p.BorderSubtle)
			}
			ui.Row(c).FillWidth().Gap(16).AlignItems(ui.Center).Children(func() {
				ui.Text(c, sc.Token).Width(132).Shrink(0).Font(monoFont).FontSize(p.font(fontCaption)).TextColor(p.Text3)
				ui.Text(c, sc.Sample).Grow(1).Basis(0).MinWidth(0).FontSize(p.font(sc.Size)).TextColor(p.Text)
			})
		}
	})

	storyCard(c, p, sb("主题外观卡片与字体卡片", "Appearance & Font Cards"), sb("复用于设置页的主题预设与回复字体选择器。", "Interactive cards used in Settings for theme and prose font selection."), func() {
		ui.Row(c).Wrap().Gap(16).Children(func() {
			for _, card := range []struct{ ID, Label string }{{"system", "跟随系统"}, {"light", "浅色"}, {"dark", "深色"}} {
				if appearanceCard(c, p, card.Label, card.ID, s.ThemeCard == card.ID).Clicked() {
					s.ThemeCard = card.ID
				}
			}
		})
		ui.Row(c).FillWidth().Gap(12).Children(func() {
			for _, f := range []struct{ ID, Label, Font string }{{"sans", "无衬线", sansFont}, {"serif", "默认衬线", serifFont}, {"system", "系统", systemFont}} {
				if fontCard(c, p, f.Label, f.Font, s.FontCard == f.ID).Clicked() {
					s.FontCard = f.ID
				}
			}
		})
	})
}

func (d *desktop) storyIcons(c *ui.Context, p palette, s *storybookState) {
	names := make([]string, 0, len(icons))
	for name := range icons {
		names = append(names, name)
	}
	sort.Strings(names)

	storyCard(c, p, sb("品牌标识", "Brand Mark"), sb("assets/logo.svg 自动适配浅色/深色前景色。", "assets/logo.svg adapts automatically to light and dark foreground colors."), func() {
		ui.Row(c).Gap(20).AlignItems(ui.Center).Children(func() {
			for _, sz := range []float32{16, 22, 32, 44} {
				ui.Column(c).AlignItems(ui.Center).Gap(6).Children(func() {
					ui.Box(c).Size(56, 56).Radius(12).Background(p.Subtle).Border(1, p.BorderSubtle).Center().Children(func() {
						spark(c, sz, p.Text, false)
					})
					ui.Text(c, fmt.Sprintf("%.0fpx", sz)).Font(monoFont).FontSize(p.font(fontMicro)).TextColor(p.Text3)
				})
			}
		})
	})

	storyCard(c, p, fmt.Sprintf("%s (%d)", sb("嵌入式 Lucide 图标", "Embedded Lucide Icons"), len(names)), sb("点击任意图标卡片即可复制图标名称到剪贴板。", "Click any icon tile to copy its exact icon name."), func() {
		ui.Row(c).Width(280).Height(32).Padding(0, 10).Gap(7).Radius(8).Background(p.Subtle).Border(1, p.Border).Children(func() {
			icon(c, "Search", 13, p.Text3)
			ui.TextInput(c, &s.IconQuery).Placeholder(sb("搜索图标名称…", "Search icon name…")).Label(sb("搜索图标", "Search icons")).
				Grow(1).Basis(0).MinWidth(0).Border(0, ui.Transparent).Background(ui.Transparent).FontSize(p.font(fontSmall))
		})
		q := strings.ToLower(strings.TrimSpace(s.IconQuery))
		ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
			for _, name := range names {
				if q != "" && !strings.Contains(strings.ToLower(name), q) {
					continue
				}
				name := name
				tile := ui.ButtonBase(c.Key("sb-ic-"+name)).Label(name).Width(100).Height(74).Padding(8, 6).Gap(7).
					Radius(9).Column().Center().Background(p.Main).Border(1, p.BorderSubtle).Transition(fastMotion)
				if tile.Hovered() {
					tile.Background(p.Subtle).BorderColor(p.BorderStrong)
				}
				tile.Children(func() {
					icon(c, name, 18, p.Text)
					ui.Text(c, name).SingleLine().MaxWidth(88).Font(monoFont).FontSize(p.font(fontMicro)).TextColor(p.Text3)
				})
				if tile.Clicked() {
					c.WriteClipboard(name)
					d.toast(sb("已复制图标名", "Copied icon name"), name, "info")
				}
			}
		})
	})
}

func (d *desktop) storyMotion(c *ui.Context, p palette, s *storybookState) {
	storyCard(c, p, sb("加载、扫光与微动效", "Loading, Shimmer & Micro-motion"), sb("支持顶部「静音动效」开关，实时验证无障碍降级表现。", "Toggle 'Still' in the toolbar to preview reduced-motion fallbacks."), func() {
		ui.Row(c).FillWidth().Wrap().Gap(24).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(44, 44).Radius(10).Background(p.Subtle).Center().Children(func() { spark(c, 20, p.Accent, true) })
				ui.Text(c, "spark (live)").Font(monoFont).FontSize(p.font(fontMicro)).TextColor(p.Text3)
			})
			ui.Column(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(44, 44).Radius(10).Background(p.Subtle).Center().Children(func() { ring(c, 18, p.Accent) })
				ui.Text(c, "ring spinner").Font(monoFont).FontSize(p.font(fontMicro)).TextColor(p.Text3)
			})
			ui.Column(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(44, 44).Radius(10).Background(p.Subtle).Center().Children(func() { pulse(c, 8, 18, 3, p.Text2, time.Second, 0.2, 1) })
				ui.Text(c, "pulse caret").Font(monoFont).FontSize(p.font(fontMicro)).TextColor(p.Text3)
			})
			ui.Column(c).Gap(6).Children(func() {
				ui.Row(c).Height(44).Padding(0, 14).Radius(10).Background(p.Subtle).Gap(8).AlignItems(ui.Center).Children(func() {
					spark(c, 15, p.Accent, true)
					shimmer(c, p, sb("正在思考并检查代码路径…", "Thinking and inspecting code paths…"))
				})
				ui.Text(c, "shimmer text").Font(monoFont).FontSize(p.font(fontMicro)).TextColor(p.Text3)
			})
			ui.Column(c).Gap(6).AlignItems(ui.Center).Children(func() {
				btn := ui.ButtonBase(c).Label(sb("切换折叠箭头", "Toggle disclosure")).Height(44).Padding(0, 14).Gap(6).Radius(10).Background(p.Subtle).Children(func() {
					ui.Text(c, sb("点击旋转", "Click")).FontSize(p.font(fontSmall)).TextColor(p.Text2)
					disclosure(c, p, s.DisclosureOn)
				})
				if btn.Clicked() {
					s.DisclosureOn = !s.DisclosureOn
				}
				ui.Text(c, "disclosure").Font(monoFont).FontSize(p.font(fontMicro)).TextColor(p.Text3)
			})
		})
	})

	storyCard(c, p, sb("上下文环形进度与语义标签", "Context Ring & Status Badges"), "", func() {
		ui.Row(c).Wrap().Gap(20).AlignItems(ui.Center).Children(func() {
			for _, pct := range []int{0, 28, 68, 92} {
				ui.Row(c).Gap(8).Padding(6, 12).Radius(8).Background(p.Subtle).AlignItems(ui.Center).Children(func() {
					contextRing(c, p, pct)
					ui.Text(c, fmt.Sprintf("%d%%", pct)).Font(monoFont).FontSize(p.font(fontSmall)).TextColor(p.Text2)
				})
			}
		})
		ui.Row(c).Wrap().Gap(8).Children(func() {
			badge(c, p, sb("默认标签", "Neutral"), p.Text2, p.Hover)
			badge(c, p, sb("已完成", "Completed"), p.Success, p.SuccessSoft)
			badge(c, p, sb("等待批准", "Awaiting approval"), p.Warning, p.WarningSoft)
			badge(c, p, sb("执行失败", "Failed"), p.Danger, p.DangerSoft)
			badge(c, p, sb("信息提示", "Info"), p.Info, p.InfoSoft)
		})
	})
}

func (d *desktop) storyControls(c *ui.Context, p palette, s *storybookState) {
	storyCard(c, p, sb("按钮体系", "Buttons"), sb("包含主操作、次操作、禁用态、图标按钮与轻提示反馈。", "Primary, secondary, disabled, and icon buttons with press spring animations."), func() {
		ui.Row(c).Wrap().Gap(10).AlignItems(ui.Center).Children(func() {
			if button(c, p, sb("主按钮", "Primary"), "Sparkles", true).Clicked() {
				d.toast(sb("主按钮已触发", "Primary button clicked"), sb("带有按压缩放弹簧动效", "With spring press feedback"), "info")
			}
			if button(c, p, sb("次按钮", "Secondary"), "RefreshCw", false).Clicked() {
				d.toast(sb("次按钮已触发", "Secondary button clicked"), "", "info")
			}
			button(c, p, sb("禁用态", "Disabled"), "Shield", false).Disabled(true)
			iconButton(c, p, "Copy", sb("复制", "Copy"))
			iconButton(c, p, "Pin", sb("置顶", "Pin"))
			iconButton(c, p, "Trash2", sb("删除", "Delete"))
			iconButton(c, p, "Settings2", sb("设置", "Settings"))
		})
	})

	storyCard(c, p, sb("开关、分段选择与分组设置行", "Switches, Segmented Control & Settings Rows"), "", func() {
		section(c, p, sb("示例设置分组", "Sample Settings Group"), sb("复刻设置页的圆角分组容器与 1px 发丝分隔线。", "Grouped list container with hairline dividers used across Settings."), func() {
			settingsRow(c, p, sb("自动压缩上下文", "Auto-compact context"), sb("接近窗口上限时自动归档历史回合。", "Automatically summarize older turns near the context limit."), func() {
				toggle(c, p, &s.ToggleA, sb("自动压缩上下文", "Auto-compact context"))
			})
			settingsRow(c, p, sb("后台桌面通知", "Desktop notifications"), sb("任务完成或需要审批时发送系统通知。", "Notify when a background task finishes or needs approval."), func() {
				toggle(c, p, &s.ToggleB, sb("后台桌面通知", "Desktop notifications"))
			})
			settingsRow(c, p, sb("投递策略", "Delivery mode"), sb("滑动胶囊带弹簧过渡动画。", "Sliding thumb segmented control with spring animation."), func() {
				segmented(c, p, "Delivery", s.SegmentChoice, [][2]string{
					{"compact", sb("逐条", "One-by-one")},
					{"standard", sb("标准", "Standard")},
					{"all", sb("合并", "Batch")},
				}, func(v string) { s.SegmentChoice = v })
			})
		})
	})

	storyCard(c, p, sb("表单输入字段", "Form Fields"), "", func() {
		ui.Row(c).FillWidth().Gap(16).Children(func() {
			ui.Box(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
				field(c, p, sb("项目名称", "Project name"), &s.InputText, false)
			})
			ui.Box(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
				field(c, p, "API Key", &s.PasswordText, true)
			})
		})
	})
}

func (d *desktop) storyOverlays(c *ui.Context, p palette, s *storybookState) {
	storyCard(c, p, sb("实时浮层交互演示", "Interactive Overlay Triggers"), sb("点击下方按钮可直接唤起 Pi Desktop 真实自绘浮层、模态框与灯箱。", "Click any button below to launch the real self-drawn overlays inside Storybook."), func() {
		ui.Row(c).Wrap().Gap(10).Children(func() {
			ctxBtn := button(c, p, sb("打开自绘右键菜单", "Open Context Menu"), "Ellipsis", false)
			if ctxBtn.Clicked() {
				d.openDropdownBelow(ctxBtn, []contextMenuItem{
					{Icon: "PencilLine", Label: "重命名", Shortcut: "F2", Run: func() { d.toast(sb("选择了重命名", "Selected Rename"), "", "info") }},
					{Icon: "Pin", Label: "置顶对话", Run: func() { d.toast(sb("选择了置顶", "Selected Pin"), "", "info") }},
					{Divider: true},
					{Icon: "Trash2", Label: "删除对话", Danger: true, Run: func() { d.toast(sb("选择了删除", "Selected Delete"), "", "error") }},
				})
			}
			if button(c, p, sb("打开重命名模态框", "Open Rename Modal"), "Pencil", false).Clicked() {
				d.renameID = "audit"
				d.renameText = "审查工作区的未提交改动"
				d.modal = "rename"
			}
			if button(c, p, sb("打开命令面板", "Open Command Palette"), "Command", false).Clicked() {
				d.paletteQuery = ""
				d.paletteIndex = 0
				d.modal = "palette"
			}
			if button(c, p, sb("打开图片灯箱预览", "Open Image Lightbox"), "Image", false).Clicked() {
				d.imagePreview = &imagePreviewState{
					Title:   "preview-ui.png",
					AssetID: storybookSampleAssetID,
					Source:  s.SampleImage,
					Width:   640,
					Height:  380,
				}
			}
			if button(c, p, sb("打开扩展交互弹窗", "Open Extension Dialog"), "Blocks", false).Clicked() {
				d.extDialog = &extensionDialogState{
					Request: model.ExtensionUIRequest{
						ID:      "sb-ext-1",
						Method:  "select",
						Title:   sb("选择发布目标环境", "Choose deployment target"),
						Message: sb("这是 Pi 扩展通过 Extension UI 协议唤起的原生对话框。", "Native dialog rendered via the Pi Extension UI protocol."),
						Options: []model.ExtensionUIOption{
							{Value: "staging", Label: "staging (us-west)", Description: sb("预发布验证环境", "Pre-release verification cluster")},
							{Value: "canary", Label: "canary (ap-east)", Description: sb("10% 灰度流量", "10% canary rollout")},
							{Value: "production", Label: "production (global)", Description: sb("全量生产集群", "Global production cluster")},
						},
					},
				}
			}
			if button(c, p, sb("弹出轻提示 Toast", "Show Toast"), "Info", true).Clicked() {
				d.toast(sb("配置已同步", "Configuration synced"), sb("~/.pi/agent/settings.json 已更新", "~/.pi/agent/settings.json updated"), "info")
			}
		})
	})
}

func (d *desktop) storyMessages(c *ui.Context, p palette) {
	now := time.Now()
	storyCard(c, p, sb("用户消息卡片", "User Prompt Card"), sb("支持 @文件 胶囊高亮、分支与时间戳展示及悬停快捷操作。", "Highlights @mentions as mono chips with branch/time metadata and hover actions."), func() {
		d.message(c, p, &model.FeedItem{
			ID:        "sb-user-1",
			Kind:      "user",
			EntryID:   "entry-1",
			Text:      "请帮我检查 @desktop/native/feed.go 和 @desktop/native/composer.go 的边框与微阴影实现，确保浅色和深色主题视觉一致。",
			StartedAt: now.Add(-3 * time.Minute),
		}, false)
	})

	storyCard(c, p, sb("助手 Markdown 渲染", "Assistant Markdown"), sb("涵盖标题、列表、任务清单、表格、代码高亮与行内代码。", "Headings, lists, GFM tables, task lists, inline code, and Chroma syntax highlighting."), func() {
		md := "### 审查结论\n\n已核对核心渲染路径，主要优化如下：\n\n- `feed.go`：操作分组改为无边框左侧竖线时间线。\n- `theme.go`：统一浅色与深色模式下的 `Shell` 表面色。\n\n- [x] 完成组件视觉重构\n- [ ] 补充端到端截图基线\n\n```go\nfunc terminalStatus(item *model.FeedItem) string {\n\tif item.Pending {\n\t\treturn \"running\"\n\t}\n\treturn \"success\"\n}\n```\n\n| 模块 | 状态 | 说明 |\n| --- | --- | --- |\n| feed.go | 通过 | 时间线与 Shell 卡片对齐 |\n| theme.go | 通过 | 对比度与边框一致 |\n\n> 提示：切换顶部深浅色按钮即可实时查看语法高亮配色变化。"
		d.message(c, p, &model.FeedItem{ID: "sb-asst-1", Kind: "assistant", Text: md}, true)
	})

	storyCard(c, p, sb("系统提示条与回合总结", "Notices & Turn Summary"), "", func() {
		d.message(c, p, &model.FeedItem{ID: "sb-n1", Kind: "notice", Tone: "info", Text: "上下文已自动压缩，保留最近 8 轮核心消息。"}, false)
		d.message(c, p, &model.FeedItem{ID: "sb-n2", Kind: "notice", Tone: "warning", Text: "模型请求暂时失败，2 秒后重试（第 1 次）。"}, false)
		d.message(c, p, &model.FeedItem{ID: "sb-n3", Kind: "notice", Tone: "error", Text: "连接失败，请检查地址、网络和接口格式"}, false)
		d.message(c, p, &model.FeedItem{ID: "sb-sum", Kind: "summary", Success: true, Text: "6", StartedAt: now.Add(-42 * time.Second), EndedAt: now}, false)
	})
}

func (d *desktop) storyOperations(c *ui.Context, p palette, s *storybookState) {
	storyCard(c, p, sb("思考过程与无边框操作时间线", "Reasoning & Borderless Tool Timeline"), sb("可点击展开或收起推理过程、操作分组以及任意命令/编辑步骤。", "Click to toggle reasoning, the group summary, or any individual tool step."), func() {
		d.reasoningView(c, p, s.OpsItems[0])
		ui.Text(c, sb("我会沿着 AI 输入框的图片粘贴流程查，先用本地剪贴板图片复现。", "I'll trace the composer image paste pipeline and reproduce with a local clipboard image first.")).
			FontSize(p.font(fontProse)).LineHeight(1.6).TextColor(p.Text)
		d.toolGroup(c, p, s.OpsRow)
	})

	storyCard(c, p, sb("实时思考态（流式）", "Live Streaming Reasoning"), "", func() {
		d.reasoningView(c, p, s.OpsItems[1])
	})

	storyCard(c, p, sb("Shell 卡片多状态对比", "Shell Card States"), sb("切换下方状态查看运行中、成功、失败与已中断的底部状态角标。", "Switch states to inspect running, succeeded, failed, and interrupted footers."), func() {
		segmented(c, p, "ShellState", s.ShellStatus, [][2]string{
			{"success", sb("成功", "Succeeded")},
			{"running", sb("运行中", "Running")},
			{"failed", sb("失败", "Failed")},
			{"interrupted", sb("已中断", "Interrupted")},
		}, func(v string) { s.ShellStatus = v })
		out := "ok\tpi.desktop\t1.84s\nok\tpi.desktop/internal/model\t0.11s"
		if s.ShellStatus == "failed" {
			out = "FAIL\tpi.desktop [build failed]\n./feed.go:42: undefined: missingSymbol"
		}
		d.terminal(c, p, "go test -count=1 ./...", out, s.ShellStatus)
	})

	storyCard(c, p, sb("代码 Diff 与工具日志卡片", "Diff Viewer & Log Output"), "", func() {
		d.diffViewWithHeader(c, p, d.itemDiff(s.OpsRow.Tools[5]), "desktop/native/shell.go", "sb-diff-card", 40)
	})
}

func (d *desktop) storyApprovals(c *ui.Context, p palette, s *storybookState) {
	storyCard(c, p, sb("顶部任务进度条", "Feed Task Strip"), "", func() {
		d.feedTaskStrip(c, p, d.current())
	})
	storyCard(c, p, sb("终端命令审批卡片", "Command Approval Card"), sb("展示命令预览、授权规则与快捷键响应栏。", "Shows command preview, grant rule, and keyboard shortcut actions."), func() {
		d.approval(c, p, s.ApprovalBash)
	})
	storyCard(c, p, sb("文件编辑审批卡片", "File Edit Approval Card"), "", func() {
		d.approval(c, p, s.ApprovalEdit)
	})
	storyCard(c, p, sb("已处理审批记录", "Resolved Approval Rows"), "", func() {
		d.approval(c, p, s.ApprovalDone)
		d.approval(c, p, s.ApprovalDeny)
	})
}

func (d *desktop) storyComposer(c *ui.Context, p palette) {
	storyCard(c, p, sb("真实提示词输入框", "Live Interactive Composer"), sb("支持直接打字、点击 + 菜单、点击图片缩略图打开灯箱、点击模型按钮切换模型与思考深度。", "Fully interactive: type text, open the + menu, click image thumbnail for Lightbox, or open the model & thinking picker."), func() {
		d.composer(c, p, false)
	})
	storyCard(c, p, sb("欢迎页英雄标题与工作区切换", "Welcome Headline & Workspace Selector"), "", func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(12, 0).Gap(10).Children(func() {
			spark(c, 32, p.Text, false)
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, sb("你想在", "What do you want to build in")).FontSize(p.font(fontHero)).FontWeight(550).TextColor(p.Text)
				ws := ui.ButtonBase(c).Label("pi-workspace").Padding(0, 2, 3, 2).Cursor(ui.CursorPointer).Transition(fastMotion)
				wsColor := p.Text
				lineColor := p.Text3
				if ws.Hovered() {
					wsColor = p.Text2
					lineColor = p.Text4
				}
				ws.DrawOver(func(painter *ui.Painter, r ui.Rect) {
					y := r.Y + r.H - 2
					for x := r.X + 1; x < r.X+r.W-2; x += 6 {
						painter.Fill(ui.Rect{X: x, Y: y, W: 3, H: 1.5}, lineColor, 1)
					}
				})
				ws.Children(func() {
					ui.Text(c, "pi-workspace").FontSize(p.font(fontHero)).FontWeight(550).TextColor(wsColor)
				})
				ui.Text(c, sb("中构建什么？", "?")).FontSize(p.font(fontHero)).FontWeight(550).TextColor(p.Text)
			})
		})
	})
}

func (d *desktop) storyWorkbench(c *ui.Context, p palette, s *storybookState) {
	storyCard(c, p, sb("侧边栏项目树与右侧工作台", "Sidebar Project Tree & Right Workbench"), sb("左侧为真实侧栏组件，右侧为工作台 4 个标签页（改动 / 文件 / 终端 / 统计）。", "Real sidebar project tree on the left, and live 4-tab workbench panel on the right."), func() {
		ui.Row(c).FillWidth().Height(460).Gap(16).AlignItems(ui.Stretch).Children(func() {
			ui.Column(c).Width(250).FillHeight().Clip().Radius(10).Background(p.Chrome).Border(1, p.Border).Children(func() {
				d.sidebar(c, p)
			})
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).FillHeight().Clip().Radius(10).Background(p.Main).Border(1, p.Border).Children(func() {
				d.workPanel(c, p)
			})
		})
	})
}

// Keep slices import used for story lookup helper.
func storybookHasID(id string) bool {
	return slices.ContainsFunc(storybookEntries, func(e storyEntry) bool { return e.ID == id })
}
