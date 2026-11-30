package main

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestStorybookAllStoriesRenderLightAndDark(t *testing.T) {
	t.Cleanup(func() { setUILanguage("zh") })
	d := newDesktop(func(fn func()) { fn() })
	initStorybook(d, "overview")
	d.preferences.ReduceMotion = true

	tt := ui.NewTester(func(c *ui.Context) { d.storybookView(c) }, 1440, 900)
	outDir := os.Getenv("CAPTURE_STORYBOOK_PREVIEW")
	if outDir != "" {
		_ = os.MkdirAll(outDir, 0755)
	}

	captureStories := map[string]bool{"overview": true, "operations": true, "controls": true, "composer": true}

	for _, entry := range storybookEntries {
		if !storybookHasID(entry.ID) {
			t.Fatalf("storybookHasID(%q) = false", entry.ID)
		}
		d.storybook.Selected = entry.ID
		for _, theme := range []string{"light", "dark"} {
			d.preferences.Theme = theme
			tt.Frame()
			tt.Frame()
			if !tt.HasText(entry.TitleZH) {
				t.Fatalf("story %q (%s) did not render its title %q", entry.ID, theme, entry.TitleZH)
			}
			if outDir != "" && captureStories[entry.ID] {
				f, err := os.Create(filepath.Join(outDir, "storybook-"+entry.ID+"-"+theme+".png"))
				if err != nil {
					t.Fatal(err)
				}
				if err := png.Encode(f, tt.Image()); err != nil {
					_ = f.Close()
					t.Fatal(err)
				}
				_ = f.Close()
			}
		}
	}

	// Verify interactive navigation, language switch, and overlay launch.
	d.preferences.Theme = "light"
	d.storybook.Selected = "overlays"
	tt.Frame()
	click(t, tt, "打开图片灯箱预览")
	if d.imagePreview == nil {
		t.Fatal("expected image lightbox preview to open from overlays story")
	}
	d.imagePreview = nil
	tt.Frame()

	d.preferences.Language = "en"
	tt.Frame()
	if !tt.HasText("Overlays & Modals") {
		t.Fatal("expected English story title after switching language")
	}
}
