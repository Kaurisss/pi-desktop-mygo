package main

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"pi.desktop/internal/model"
)

var mediaLabels = map[string]string{"image": "图片", "pdf": "PDF", "audio": "音频", "video": "视频"}

func isMediaPath(path string) bool {
	return slices.Contains([]string{".png", ".jpg", ".jpeg", ".gif", ".webp", ".pdf", ".wav", ".mp3", ".mp4", ".mov", ".webm"}, strings.ToLower(filepath.Ext(path)))
}

func normalizePastedPath(line string) string {
	s := strings.TrimSpace(line)
	s = strings.Trim(s, `"'`)
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(s), "file://") {
		if u, err := url.Parse(s); err == nil && u.Scheme == "file" {
			p := u.Path
			if len(p) >= 3 && p[0] == '/' && p[2] == ':' {
				p = p[1:]
			}
			s = filepath.FromSlash(p)
		}
	}
	return s
}

// extractPastedMediaPaths parses clipboard text that consists solely of one or
// more existing local media file paths (e.g. from Explorer Copy-as-Path or
// PasteIntoFile) and returns those paths.
func extractPastedMediaPaths(text string) []string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil
	}
	var paths []string
	for _, rawLine := range strings.Split(trimmed, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		candidate := normalizePastedPath(line)
		if candidate == "" || !isMediaPath(candidate) {
			return nil
		}
		info, err := os.Stat(candidate)
		if err != nil || info.IsDir() {
			return nil
		}
		paths = append(paths, candidate)
	}
	return paths
}

func (d *desktop) readClipboardFiles() []string {
	var (
		files []string
		err   error
	)
	if d.clipboardFiles != nil {
		files, err = d.clipboardFiles()
	} else if d.window != nil {
		files, err = mygo.Clipboard.ReadFiles()
	}
	if err != nil || len(files) == 0 {
		return nil
	}
	var media []string
	for _, p := range files {
		if !isMediaPath(p) {
			continue
		}
		if info, statErr := os.Stat(p); statErr == nil && !info.IsDir() {
			media = append(media, p)
		}
	}
	return media
}

func (d *desktop) readClipboardImage() []byte {
	if d.clipboardImage != nil {
		return d.clipboardImage()
	}
	if d.window != nil {
		return mygo.Clipboard.ReadImage()
	}
	return nil
}

func saveClipboardImage(pngBytes []byte) (string, error) {
	dir := filepath.Join(os.TempDir(), "pi-desktop-clipboard")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	name := fmt.Sprintf("clipboard-%s-%d.png", time.Now().Format("20060102-150405"), time.Now().UnixNano()%1_000_000)
	target := filepath.Join(dir, name)
	if err := os.WriteFile(target, pngBytes, 0600); err != nil {
		return "", err
	}
	return target, nil
}

func (d *desktop) handlePromptPaste(v *conversation, text string) bool {
	if media := d.readClipboardFiles(); len(media) > 0 {
		d.addAttachments(v, media)
		return true
	}
	if paths := extractPastedMediaPaths(text); len(paths) > 0 {
		d.addAttachments(v, paths)
		return true
	}
	if strings.TrimSpace(text) == "" {
		if imgBytes := d.readClipboardImage(); len(imgBytes) > 0 {
			saved, err := saveClipboardImage(imgBytes)
			if err != nil {
				d.toast(tr("粘贴图片失败"), err.Error(), "error")
				return true
			}
			d.addAttachments(v, []string{saved})
			return true
		}
	}
	return false
}

func capabilityLabel(c model.ModelCapabilities) string {
	var labels []string
	for _, kind := range []string{"image", "pdf", "audio", "video"} {
		if c.Supports(kind) {
			labels = append(labels, tr(mediaLabels[kind]))
		}
	}
	if len(labels) == 0 {
		return tr("文本")
	}
	return tr("文本 / ") + strings.Join(labels, " / ")
}

func (d *desktop) attachmentProblem(v *conversation, files []model.Attachment) string {
	if len(files) == 0 {
		return ""
	}
	var caps model.ModelCapabilities
	for _, m := range d.models {
		if m.ID == v.State.Model {
			caps = m.InputCapabilities
		}
	}
	var unsupported []string
	total := 0
	for _, file := range files {
		total += file.Size
		if !caps.Supports(file.Kind) && !slices.Contains(unsupported, mediaLabels[file.Kind]) {
			unsupported = append(unsupported, mediaLabels[file.Kind])
		}
	}
	if len(files) > 10 || total > 24000000 {
		return tr("最多 10 个附件，总大小不能超过 24 MB")
	}
	if len(unsupported) > 0 {
		return tr("当前模型未启用 ") + strings.Join(localizeLabels(unsupported), tr("、")) + tr(" 输入能力，请确认模型配置或切换模型。")
	}
	return ""
}

func (d *desktop) chooseAttachments(v *conversation) {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: d.window, Title: tr("添加附件"), Multiple: true, Filters: []mygo.FileFilter{{Name: tr("图片、PDF、音频、视频"), Extensions: []string{"png", "jpg", "jpeg", "gif", "webp", "pdf", "wav", "mp3", "mp4", "mov", "webm"}}}})
		d.schedule(func() {
			if err != nil {
				d.error(v, err)
			} else if len(paths) > 0 {
				d.addAttachments(v, paths)
			}
		})
	}()
}

func (d *desktop) addAttachments(v *conversation, paths []string) {
	d.addAttachmentsWithCallback(v, paths, nil)
}

func (d *desktop) addAttachmentsWithCallback(v *conversation, paths []string, onDone func(ok bool, reason string, toasted bool)) {
	finish := func(ok bool, reason string, toasted bool) {
		if onDone != nil {
			onDone(ok, reason, toasted)
		}
	}
	if v.Workspace == "" {
		reason := tr("请先选择工作区")
		v.Error = reason
		d.toast(tr("无法添加附件"), reason, "warning")
		finish(false, reason, true)
		return
	}
	if v.Uploading {
		reason := tr("附件正在添加，请稍候")
		v.Error = reason
		finish(false, reason, false)
		return
	}
	existingAssetIDs := make([]string, 0, len(v.Attachments))
	for _, file := range v.Attachments {
		existingAssetIDs = append(existingAssetIDs, file.AssetID)
	}
	v.Uploading = true
	var added []model.Attachment
	d.request(v, "importAttachments", map[string]any{"paths": paths, "existingAssetIds": existingAssetIDs}, &added, func(err error) {
		v.Uploading = false
		if err != nil {
			d.error(v, err)
			finish(false, tr(err.Error()), false)
			return
		}
		if len(added) == 0 {
			reason := tr("未能导入附件")
			v.Error = reason
			finish(false, reason, false)
			return
		}
		files := slices.Clone(v.Attachments)
		for _, file := range added {
			if !slices.ContainsFunc(files, func(existing model.Attachment) bool { return existing.AssetID == file.AssetID }) {
				files = append(files, file)
			}
		}
		total := 0
		for _, file := range files {
			total += file.Size
		}
		if len(files) > 10 || total > 24000000 {
			reason := tr("最多 10 个附件，总大小不能超过 24 MB")
			v.Error = reason
			finish(false, reason, false)
			return
		}
		v.Attachments = files
		v.Error = ""
		d.focusPrompt = d.active == v.Key
		finish(true, "", false)
	})
}

func (d *desktop) openAttachment(file model.Attachment) {
	v := d.current()
	var result struct {
		Path string `json:"path"`
	}
	d.request(v, "attachmentPath", map[string]any{"assetId": file.AssetID}, &result, func(err error) {
		if err != nil {
			d.error(v, err)
			return
		}
		go func() {
			if err := mygo.Shell.OpenPath(result.Path); err != nil {
				d.schedule(func() { d.error(v, err) })
			}
		}()
	})
}

func (d *desktop) attachmentChips(c *ui.Context, p palette, files []model.Attachment, editable bool) {
	if editable {
		v := d.current()
		d.attachmentChipsList(c, p, &v.Attachments, true)
		return
	}
	d.attachmentChipsList(c, p, &files, false)
}

func (d *desktop) attachmentChipsList(c *ui.Context, p palette, files *[]model.Attachment, editable bool) {
	if files == nil || len(*files) == 0 {
		return
	}
	row := ui.Row(c).FillWidth().Wrap().Gap(8)
	if !editable {
		row.MaxWidthPercent(85).Justify(ui.End)
	}
	outlineColor := ui.RGBA(0, 0, 0, 0.10)
	if p.Dark {
		outlineColor = ui.RGBA(255, 255, 255, 0.12)
	}
	removeID := ""
	row.Children(func() {
		for _, file := range *files {
			file := file
			if file.Kind == "image" {
				entry := d.ensureAttachmentThumb(file)
				tile := ui.Box(c.Key(file.AssetID)).Size(58, 58).Radius(10).Clip().Border(1, outlineColor).Background(p.Subtle).Transition(enterMotion)
				tile.Children(func() {
					btn := ui.ButtonBase(c).Label(tr("预览图片 ")+file.Name).Tooltip(file.Name).Fill().Center().Cursor(ui.CursorPointer)
					btn.Children(func() {
						if bitmap, ok := entry.source.(*ui.Bitmap); ok {
							ui.Image(c, bitmap).Fill().Fit(ui.Cover).Label(file.Name)
						} else if entry.loading {
							spinner(c, p)
						} else {
							icon(c, "Image", 18, p.Text3)
						}
					})
					if btn.Clicked() {
						d.openImagePreview(file)
					}
					if editable {
						rm := ui.ButtonBase(c).Label(tr("移除附件 ")+file.Name).Tooltip(tr("移除附件")).
							Absolute().Top(3).Right(3).Size(18, 18).Radius(99).Center().
							Background(ui.RGBA(0, 0, 0, 0.62)).Transition(fastMotion)
						if rm.Hovered() {
							rm.Background(ui.RGBA(0, 0, 0, 0.84))
						}
						rm.Children(func() {
							icon(c, "X", 10, ui.Hex("#ffffff"))
						})
						if rm.Clicked() {
							removeID = file.AssetID
						}
					}
				})
				continue
			}
			card := ui.Row(c.Key(file.AssetID)).Height(48).Gap(2).Padding(0, 4, 0, 0).Radius(10).Border(1, p.Border).Background(p.Elevated).Transition(enterMotion)
			card.Children(func() {
				b := ui.ButtonBase(c).Label(tr("打开附件 ")+file.Name).Description(tr(mediaLabels[file.Kind])).Height(46).Padding(0, 10, 0, 7).Gap(9)
				b.Children(func() {
					name := "FileText"
					switch file.Kind {
					case "audio", "video":
						name = "Files"
					}
					ui.Box(c).Size(32, 32).Radius(7).Background(p.Subtle).Center().Children(func() { icon(c, name, 15, p.Text3) })
					ui.Column(c).Gap(0).Children(func() {
						ui.Text(c, file.Name).SingleLine().MaxWidth(170).FontSize(p.font(fontSmall)).FontWeight(550).TextColor(p.Text)
						ui.Text(c, tr(mediaLabels[file.Kind])).SingleLine().FontSize(p.font(fontCaption)).TextColor(p.Text3)
					})
				})
				b.Tooltip(file.Name + " · " + tr(mediaLabels[file.Kind]))
				if b.Clicked() {
					d.openAttachment(file)
				}
				if editable && iconButton(c, p, "X", tr("移除附件 ")+file.Name).Size(24, 24).Clicked() {
					removeID = file.AssetID
				}
			})
		}
	})
	if removeID != "" {
		*files = slices.DeleteFunc(*files, func(item model.Attachment) bool { return item.AssetID == removeID })
	}
}
