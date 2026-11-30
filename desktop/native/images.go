package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	_ "golang.org/x/image/webp"
	"minicode.desktop/internal/model"
	"minicode.desktop/internal/workspace"
)

type messageImage struct {
	source  ui.ImageSource
	loading bool
	err     error
}

type imagePreviewState struct {
	Title   string
	Path    string
	AssetID string
	Source  ui.ImageSource
	Width   int
	Height  int
	Loading bool
	Error   string
}

func (d *desktop) ensureAttachmentThumb(file model.Attachment) *messageImage {
	key := "read:" + file.AssetID
	if d.images == nil {
		d.images = map[string]*messageImage{}
	}
	entry := d.images[key]
	if entry != nil {
		return entry
	}
	if len(d.images) >= 64 {
		for previous, img := range d.images {
			if !img.loading {
				delete(d.images, previous)
				break
			}
		}
	}
	entry = &messageImage{loading: true}
	if len(d.images) >= 64 {
		entry.loading = false
		return entry
	}
	d.images[key] = entry
	var result struct {
		Path string `json:"path"`
	}
	d.request(d.current(), "attachmentPath", map[string]any{"assetId": file.AssetID}, &result, func(err error) {
		if err != nil {
			entry.err, entry.loading = err, false
			return
		}
		go func() {
			bitmap, err := loadReadImage(result.Path)
			d.schedule(func() { entry.source, entry.err, entry.loading = bitmap, err, false })
		}()
	})
	return entry
}

func (d *desktop) openImagePreview(file model.Attachment) {
	preview := &imagePreviewState{
		Title:   file.Name,
		AssetID: file.AssetID,
		Loading: true,
	}
	if d.images != nil {
		if cached := d.images["read:"+file.AssetID]; cached != nil && cached.source != nil {
			preview.Source = cached.source
		}
	}
	d.imagePreview = preview
	var result struct {
		Path string `json:"path"`
	}
	d.request(d.current(), "attachmentPath", map[string]any{"assetId": file.AssetID}, &result, func(err error) {
		if d.imagePreview != preview {
			return
		}
		if err != nil {
			preview.Loading = false
			preview.Error = err.Error()
			return
		}
		preview.Path = result.Path
		go func() {
			src, w, h, loadErr := loadFullImage(result.Path)
			d.schedule(func() {
				if d.imagePreview != preview {
					return
				}
				preview.Loading = false
				if loadErr != nil {
					preview.Error = loadErr.Error()
					return
				}
				preview.Source = src
				preview.Width = w
				preview.Height = h
			})
		}()
	})
}

func (d *desktop) openImagePreviewSource(title, path string, src ui.ImageSource) {
	w, h := 0, 0
	if bm, ok := src.(*ui.Bitmap); ok {
		w, h = bm.Size()
	}
	d.imagePreview = &imagePreviewState{
		Title:  title,
		Path:   path,
		Source: src,
		Width:  w,
		Height: h,
	}
}

func loadFullImage(path string) (ui.ImageSource, int, int, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, 0, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 20_000_001))
	if err != nil {
		return nil, 0, 0, err
	}
	if len(data) > 20_000_000 {
		return nil, 0, 0, fmt.Errorf("image exceeds 20 MB")
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, err
	}
	if config.Width <= 0 || config.Height <= 0 || config.Width > 8192 || config.Height > 8192 || config.Width*config.Height > 24_000_000 {
		return nil, 0, 0, fmt.Errorf("image dimensions exceed preview limit")
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, err
	}
	// Downscale very large images to <= 2048px max side for snappy lightbox rendering.
	w, h := config.Width, config.Height
	if w > 2048 || h > 2048 {
		scale := min(2048.0/float64(w), 2048.0/float64(h))
		tw, th := max(1, int(float64(w)*scale)), max(1, int(float64(h)*scale))
		scaled := image.NewRGBA(image.Rect(0, 0, tw, th))
		for y := 0; y < th; y++ {
			for x := 0; x < tw; x++ {
				scaled.SetRGBA(x, y, thumbnailPixel(decoded, x, y, tw, th))
			}
		}
		return ui.NewBitmap(scaled), config.Width, config.Height, nil
	}
	bounds := decoded.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	for y := 0; y < bounds.Dy(); y++ {
		for x := 0; x < bounds.Dx(); x++ {
			r, g, b, a := imageChannels(decoded, bounds.Min.X+x, bounds.Min.Y+y)
			rgba.SetRGBA(x, y, color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), uint8(a >> 8)})
		}
	}
	return ui.NewBitmap(rgba), config.Width, config.Height, nil
}

func (d *desktop) imagePreviewOverlay(c *ui.Context, p palette) {
	preview := d.imagePreview
	if preview == nil {
		return
	}
	open := true
	winW, winH := c.Size()
	maxImgW := max(320, winW*0.84)
	maxImgH := max(240, winH*0.76)

	ui.DialogBase(c, &open, func(back, panel ui.Element) {
		back.Material(modalBackdrop{ui.RGBA(0, 0, 0, 0.72)})
		panel.MaxWidthPercent(92).MaxHeightPercent(92).Padding(0).Radius(14).Clip().
			Background(p.Elevated).Border(1, p.Border).
			Shadow(0, 30, 80, -12, ui.RGBA(0, 0, 0, 0.45)).
			Transition(ui.ElementTransition{
				Duration: 180 * time.Millisecond,
				Ease:     ui.CubicBezier(0.2, 0.9, 0.25, 1),
				Enter:    &ui.Motion{Scale: 0.96, Opacity: 0},
				Exit:     &ui.Motion{Scale: 0.98, Opacity: 0},
			}).Label(tr("图片预览"))
		ui.Row(c).FillWidth().Height(46).Padding(0, 12, 0, 16).Gap(8).BorderWidth(0, 0, 1, 0).BorderColor(p.BorderSubtle).Children(func() {
			title := preview.Title
			if title == "" {
				title = tr("图片预览")
			}
			ui.Text(c, title).SingleLine().Grow(1).MinWidth(0).FontSize(p.font(fontBody)).FontWeight(600).TextColor(p.Text)
			if preview.Width > 0 && preview.Height > 0 {
				ui.Text(c, fmt.Sprintf("%d × %d", preview.Width, preview.Height)).NoWrap().Shrink(0).
					Font(monoFont).FontSize(p.font(fontCaption)).TextColor(p.Text3)
			}
			if preview.Path != "" {
				if iconButton(c, p, "ExternalLink", tr("用默认应用打开")).Size(28, 28).Clicked() {
					path := preview.Path
					go func() { _ = mygo.Shell.OpenPath(path) }()
				}
			}
			if iconButton(c, p, "X", tr("关闭预览")).Size(28, 28).Clicked() {
				open = false
			}
		})
		ui.Box(c).Padding(16).Center().MinWidth(320).MinHeight(220).Background(p.Code).Children(func() {
			switch {
			case preview.Source != nil:
				img := ui.Image(c, preview.Source).Fit(ui.Contain).MaxWidth(maxImgW).MaxHeight(maxImgH).Label(preview.Title)
				if bm, ok := preview.Source.(*ui.Bitmap); ok {
					bw, bh := bm.Size()
					if bw > 0 && bh > 0 {
						scale := min(1.0, float64(maxImgW)/float64(bw), float64(maxImgH)/float64(bh))
						img.Size(float32(float64(bw)*scale), float32(float64(bh)*scale))
					}
				}
			case preview.Loading:
				ui.Row(c).Gap(8).Padding(24).Children(func() {
					spinner(c, p)
					muted(c, p, tr("加载图片…"))
				})
			default:
				ui.Column(c).Center().Gap(10).Padding(24).Children(func() {
					muted(c, p, tr("图片无法预览")).Tooltip(preview.Error)
					if preview.Path != "" && button(c, p, "用默认应用打开", "ExternalLink", false).Clicked() {
						path := preview.Path
						go func() { _ = mygo.Shell.OpenPath(path) }()
					}
				})
			}
		})
	})
	if !open {
		d.imagePreview = nil
	}
}

// Cached image references originate from an actual successful read tool call.
// Decode away from the UI thread, and cache only a bounded thumbnail.
func (d *desktop) readImages(c *ui.Context, p palette, files []model.Attachment) {
	ui.Row(c).Wrap().Gap(10).Children(func() {
		for _, file := range files {
			file := file
			if file.Kind != "image" {
				continue
			}
			entry := d.ensureAttachmentThumb(file)
			ui.Column(c.Key(file.AssetID)).MaxWidthPercent(100).Gap(4).Children(func() {
				b := ui.ButtonBase(c).Label(tr("打开图片 ")+file.Name).MaxWidthPercent(100).Radius(8).Clip().Border(1, p.Border).Background(p.Panel).Cursor(ui.CursorPointer)
				b.Children(func() {
					if bitmap, ok := entry.source.(*ui.Bitmap); ok {
						width, height := bitmap.Size()
						ui.Image(c, bitmap).Size(float32(width), float32(height)).MaxWidthPercent(100).AspectRatio(float32(width) / float32(height)).Fit(ui.Contain).Label(file.Name)
					} else if entry.loading {
						muted(c, p, tr("加载图片…")).Padding(12)
					} else {
						muted(c, p, tr("图片无法预览")).Padding(12).Tooltip(fmt.Sprint(entry.err))
					}
				})
				if b.Clicked() {
					d.openImagePreview(file)
				}
				muted(c, p, file.Name).SingleLine().MaxWidth(320).FontSize(p.font(fontCaption))
			})
		}
	})
}

func loadReadImage(path string) (*ui.Bitmap, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 20_000_001))
	if err != nil {
		return nil, err
	}
	if len(data) > 20_000_000 {
		return nil, fmt.Errorf("image exceeds 20 MB")
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if config.Width <= 0 || config.Height <= 0 || config.Width > 8192 || config.Height > 8192 || config.Width*config.Height > 16_000_000 {
		return nil, fmt.Errorf("image dimensions exceed preview limit")
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	w, h := thumbnailSize(config.Width, config.Height)
	thumbnail := image.NewRGBA(image.Rect(0, 0, w, h))
	// Bilinear resampling keeps the cached preview bounded without adding a
	// decoder dependency or retaining the large original bitmap in the feed.
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			thumbnail.SetRGBA(x, y, thumbnailPixel(decoded, x, y, w, h))
		}
	}
	return ui.NewBitmap(thumbnail), nil
}

func thumbnailPixel(source image.Image, x, y, width, height int) color.RGBA {
	bounds := source.Bounds()
	fx := float64(x) * float64(max(0, bounds.Dx()-1)) / float64(max(1, width-1))
	fy := float64(y) * float64(max(0, bounds.Dy()-1)) / float64(max(1, height-1))
	x0, y0 := int(fx), int(fy)
	x1, y1 := min(x0+1, bounds.Dx()-1), min(y0+1, bounds.Dy()-1)
	rx, ry := fx-float64(x0), fy-float64(y0)
	var channels [4]float64
	for _, sample := range []struct {
		x, y   int
		weight float64
	}{{x0, y0, (1 - rx) * (1 - ry)}, {x1, y0, rx * (1 - ry)}, {x0, y1, (1 - rx) * ry}, {x1, y1, rx * ry}} {
		r, g, b, a := imageChannels(source, bounds.Min.X+sample.x, bounds.Min.Y+sample.y)
		for i, value := range []uint32{r, g, b, a} {
			channels[i] += float64(value) * sample.weight / 257
		}
	}
	return color.RGBA{uint8(channels[0] + 0.5), uint8(channels[1] + 0.5), uint8(channels[2] + 0.5), uint8(channels[3] + 0.5)}
}

// Concrete color values avoid boxing four samples per thumbnail pixel. Keep
// their RGBA conversion so alpha premultiplication and rounding stay identical.
func imageChannels(source image.Image, x, y int) (r, g, b, a uint32) {
	switch source := source.(type) {
	case *image.NRGBA:
		return source.NRGBAAt(x, y).RGBA()
	case *image.RGBA:
		return source.RGBAAt(x, y).RGBA()
	case *image.YCbCr:
		return source.YCbCrAt(x, y).RGBA()
	default:
		return source.At(x, y).RGBA()
	}
}

func thumbnailSize(width, height int) (int, int) {
	scale := min(1.0, 320.0/float64(width), 240.0/float64(height))
	return max(1, int(float64(width)*scale)), max(1, int(float64(height)*scale))
}

func (d *desktop) markdownImage(c *ui.Context, p palette, address, alt string) {
	root := d.current().Workspace
	key := root + ":" + address
	if d.images == nil {
		d.images = map[string]*messageImage{}
	}
	entry := d.images[key]
	if entry == nil {
		if len(d.images) >= 64 {
			if allowedExternal(address) {
				ui.Link(c, alt, address).TextColor(p.AccentText)
			} else {
				muted(c, p, alt)
			}
			return
		}
		entry = &messageImage{loading: true}
		d.images[key] = entry
		go func() {
			source, err := loadMessageImage(root, address)
			d.schedule(func() { entry.source, entry.err, entry.loading = source, err, false })
		}()
	}
	if entry.source != nil {
		b := ui.ButtonBase(c).Label(tr("预览图片 ")+alt).MaxWidthPercent(100).Radius(8).Clip().Cursor(ui.CursorPointer)
		b.Children(func() {
			ui.Image(c, entry.source).MaxWidthPercent(100).MaxHeight(640).Label(alt)
		})
		if b.Clicked() {
			localPath := ""
			if resolved, err := workspace.Resolve(root, address); err == nil {
				localPath = resolved
			}
			d.openImagePreviewSource(alt, localPath, entry.source)
		}
		return
	}
	if entry.loading {
		muted(c, p, "正在加载图片："+alt).Padding(10)
		return
	}
	ui.Text(c, alt).TextColor(p.Text3).Tooltip(fmt.Sprint(entry.err))
}

func loadMessageImage(root, address string) (ui.ImageSource, error) {
	u, err := url.Parse(address)
	if err != nil {
		return nil, err
	}
	var data []byte
	if u.Scheme == "http" || u.Scheme == "https" {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if err != nil {
			return nil, err
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			return nil, err
		}
		defer response.Body.Close()
		if response.StatusCode != 200 {
			return nil, fmt.Errorf("image HTTP %d", response.StatusCode)
		}
		data, err = io.ReadAll(io.LimitReader(response.Body, 16<<20+1))
		if err != nil {
			return nil, err
		}
	} else if u.Scheme == "" {
		path, err := workspace.Resolve(root, address)
		if err != nil {
			return nil, err
		}
		file, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		data, err = io.ReadAll(io.LimitReader(file, 16<<20+1))
		if err != nil {
			return nil, err
		}
	} else {
		return nil, fmt.Errorf("unsupported image scheme")
	}
	if len(data) > 16<<20 {
		return nil, fmt.Errorf("image exceeds 16 MiB")
	}
	if strings.Contains(string(data[:min(len(data), 512)]), "<svg") {
		return ui.ParseSVG(data)
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if config.Width > 8192 || config.Height > 8192 || config.Width*config.Height > 16_000_000 {
		return nil, fmt.Errorf("image dimensions exceed preview limit")
	}
	return ui.DecodeBitmap(data)
}
