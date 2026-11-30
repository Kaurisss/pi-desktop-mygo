package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"minicode.desktop/internal/model"
)

func TestMarkdownImagesLoadAndStayWithinWorkspace(t *testing.T) {
	root := t.TempDir()
	picture := image.NewRGBA(image.Rect(0, 0, 2, 3))
	picture.Set(0, 0, color.RGBA{R: 255, A: 255})
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, picture); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "example.png"), encoded.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(encoded.Bytes()) }))
	defer server.Close()
	for _, address := range []string{"example.png", server.URL} {
		if _, err := loadMessageImage(root, address); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := loadMessageImage(root, "../outside.png"); err == nil {
		t.Fatal("image escaped workspace")
	}
	doc := parseMarkdown("Before ![example](example.png) after")
	if len(doc.Blocks) != 3 || doc.Blocks[1].Kind != "image" || doc.Blocks[1].Text != "example" {
		t.Fatal("inline image order or alt text lost")
	}
}

func TestReadImageThumbnailBoundedAndAspectPreserved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "read.png")
	picture := image.NewRGBA(image.Rect(0, 0, 1600, 800))
	for y := 0; y < 800; y++ {
		for x := 0; x < 1600; x++ {
			picture.SetRGBA(x, y, color.RGBA{R: 200, A: 255})
		}
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, picture); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, encoded.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	bitmap, err := loadReadImage(path)
	if err != nil {
		t.Fatal(err)
	}
	w, h := bitmap.Size()
	if w != 320 || h != 160 {
		t.Fatalf("thumbnail dimensions %dx%d", w, h)
	}
	if w, h = thumbnailSize(200, 1200); w != 40 || h != 240 {
		t.Fatalf("portrait aspect ratio %dx%d", w, h)
	}
	if err := os.WriteFile(path, []byte("not an image"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadReadImage(path); err == nil {
		t.Fatal("invalid bytes produced preview")
	}
}

func TestReadImageToolVisibleWhenOperationGroupCollapsed(t *testing.T) {
	d := newDesktop(func(fn func()) { fn() })
	asset := strings.Repeat("a", 64)
	picture := image.NewRGBA(image.Rect(0, 0, 120, 80))
	for y := 0; y < 80; y++ {
		for x := 0; x < 120; x++ {
			picture.SetRGBA(x, y, color.RGBA{R: 250, A: 255})
		}
	}
	d.images = map[string]*messageImage{"read:" + asset: {source: ui.NewBitmap(picture)}}
	item := &model.FeedItem{ID: "image-read", Kind: "tool", Name: "read", Success: true, Args: map[string]any{"path": "image.png"}, Attachments: []model.Attachment{{AssetID: asset, Kind: "image", Name: "image.png", MIME: "image/png", Size: 100}}}
	d.current().Open["group-image-read"] = false
	rendered := ui.Render(func(c *ui.Context) {
		c.Root().Background(ui.RGB(255, 255, 255))
		d.toolGroup(c, colors(false), model.FeedRow{ID: item.ID, Tools: []*model.FeedItem{item}})
	}, 400, 300, 1)
	red := 0
	for y := 0; y < 300; y++ {
		for x := 0; x < 400; x++ {
			r, g, b, _ := rendered.At(x, y).RGBA()
			if r > 50000 && g < 1000 && b < 1000 {
				red++
			}
		}
	}
	if red < 5000 {
		t.Fatalf("collapsed read-image preview absent: %d red pixels", red)
	}
	dir := filepath.Join("..", "..", "output", "native")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(dir, "read-image-preview-light.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, rendered); err != nil {
		t.Fatal(err)
	}
}

func TestLiveImageResultAssociatesOnlySuccessfulTool(t *testing.T) {
	d := newDesktop(func(fn func()) { fn() })
	v := d.current()
	v.refreshPending = true // This test owns the event state; no asynchronous RPC.
	for _, id := range []string{"image-read", "failed-read"} {
		d.runtimeEvent(v, model.Event{Type: "tool_call_start", Data: map[string]any{"call_id": id, "name": "read", "arguments": map[string]any{"path": "image.png"}}})
	}
	image := map[string]any{"asset_id": strings.Repeat("b", 64), "kind": "image", "name": "image.png", "mime_type": "image/png", "size": 123}
	for i, id := range []string{"image-read", "failed-read"} {
		d.runtimeEvent(v, model.Event{Type: "tool_call_result", Data: map[string]any{"call_id": id, "success": i == 0, "images": []any{image}}})
	}
	if len(v.Items) != 2 || len(v.Items[0].Attachments) != 1 || len(v.Items[1].Attachments) != 0 {
		t.Fatal("live read references detached or displayed for failed tool")
	}
}

func writeTestPNG(t *testing.T, dir, name string, w, h int, c color.RGBA) (string, []byte) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return path, buf.Bytes()
}

func TestClipboardImageAndPathPasteAndInAppLightboxPreview(t *testing.T) {
	r := newTestRig(t, "home")
	dir := t.TempDir()
	imgPath, imgBytes := writeTestPNG(t, dir, "2026-11-30 13-28-37.png", 320, 180, color.RGBA{R: 52, G: 132, B: 244, A: 255})
	v := r.d.current()
	v.Workspace = dir

	// 1. Pasting normal text is NOT consumed.
	if r.d.handlePromptPaste(v, "hello world") {
		t.Fatal("normal text paste should not be consumed as attachment")
	}

	// 2. Pasting a local image path (e.g. PasteIntoFile / Copy-as-Path) attaches it cleanly.
	if !r.d.handlePromptPaste(v, `"`+imgPath+`"`) {
		t.Fatal("pasted local image path should be consumed and attached")
	}
	r.settle()
	if len(v.Attachments) != 1 || v.Attachments[0].Name != "2026-11-30 13-28-37.png" {
		t.Fatalf("expected pasted path attachment, got %+v", v.Attachments)
	}

	// 3. Pasting raw PNG bytes from clipboard saves and attaches them.
	v.Attachments = nil
	r.d.clipboardImage = func() []byte { return imgBytes }
	if !r.d.handlePromptPaste(v, "") {
		t.Fatal("raw clipboard image paste should be consumed and attached")
	}
	r.settle()
	if len(v.Attachments) != 1 || v.Attachments[0].Kind != "image" {
		t.Fatalf("expected raw clipboard PNG attachment, got %+v", v.Attachments)
	}
	r.d.clipboardImage = nil

	// 4. Pasting copied file list from clipboard attaches media files.
	v.Attachments = nil
	r.d.clipboardFiles = func() ([]string, error) { return []string{imgPath}, nil }
	if !r.d.handlePromptPaste(v, "") {
		t.Fatal("clipboard file list paste should be consumed and attached")
	}
	r.settle()
	if len(v.Attachments) != 1 {
		t.Fatalf("expected clipboard file attachment, got %+v", v.Attachments)
	}
	r.d.clipboardFiles = nil

	// 5. Render thumbnail inside composer and open in-app lightbox on click.
	assetID := v.Attachments[0].AssetID
	bm, err := loadReadImage(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	r.d.images = map[string]*messageImage{"read:" + assetID: {source: bm}}
	r.d.preferences.RightCollapsed = true
	r.d.preferences.Theme = "light"
	r.d.preferences.ReduceMotion = true
	r.ui.Frame()

	if outDir := os.Getenv("CAPTURE_IMAGE_PREVIEW"); outDir != "" {
		_ = os.MkdirAll(outDir, 0755)
		f, err := os.Create(filepath.Join(outDir, "composer-thumb-light.png"))
		if err != nil {
			t.Fatal(err)
		}
		_ = png.Encode(f, r.ui.Image())
		_ = f.Close()
	}

	// Click thumbnail -> opens in-app lightbox overlay!
	click(t, r.ui, "预览图片 "+v.Attachments[0].Name)
	r.ui.Frame()
	if r.d.imagePreview == nil {
		t.Fatal("expected clicking image thumbnail to open in-app imagePreview lightbox")
	}
	r.d.imagePreview.Source = bm
	r.d.imagePreview.Width = 320
	r.d.imagePreview.Height = 180
	r.d.imagePreview.Path = imgPath
	r.d.imagePreview.Loading = false
	r.ui.Frame()

	if !r.ui.HasText("320 × 180") {
		t.Fatal("expected image dimensions in lightbox header")
	}
	if outDir := os.Getenv("CAPTURE_IMAGE_PREVIEW"); outDir != "" {
		f, err := os.Create(filepath.Join(outDir, "image-lightbox-light.png"))
		if err != nil {
			t.Fatal(err)
		}
		_ = png.Encode(f, r.ui.Image())
		_ = f.Close()
	}

	// Close lightbox via close button.
	click(t, r.ui, "关闭预览")
	r.ui.Frame()
	if r.d.imagePreview != nil {
		t.Fatal("expected lightbox to close after clicking close button")
	}
}
