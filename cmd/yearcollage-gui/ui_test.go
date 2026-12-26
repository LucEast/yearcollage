package main

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"github.com/luceast/yearcollage/internal/app"
)

func testUI(t *testing.T, n int) *ui {
	t.Helper()
	test.NewTempApp(t)
	w := test.NewTempWindow(t, nil)
	u := newUI(w)
	w.Resize(fyne.NewSize(1100, 720))

	photos := make([]app.Photo, n)
	for i := range photos {
		img := image.NewRGBA(image.Rect(0, 0, 60, 40))
		c := color.RGBA{uint8(i * 255 / n), 120, uint8(255 - i*255/n), 255}
		draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
		photos[i] = app.Photo{Path: string(rune('a' + i)), Thumb: img}
	}
	u.setPhotos(photos, 0)
	return u
}

func TestExportNeedsPhotos(t *testing.T) {
	test.NewTempApp(t)
	u := newUI(test.NewTempWindow(t, nil))
	if !u.export.Disabled() {
		t.Error("export should be disabled without photos")
	}
	u.setPhotos([]app.Photo{{Path: "a", Thumb: image.NewRGBA(image.Rect(0, 0, 1, 1))}}, 0)
	if u.export.Disabled() {
		t.Error("export should be enabled with photos")
	}
}

func TestSlidersChangeLayout(t *testing.T) {
	u := testUI(t, 20)
	u.columns.SetValue(10)
	u.tileWidth.SetValue(300)
	u.tileAspect.SetValue(aspectIndex("3:2"))
	if got, want := u.layout.Size(), image.Pt(3000, 400); got != want {
		t.Errorf("size = %v, want %v", got, want)
	}
}

func TestCollageAspectDisablesGridControls(t *testing.T) {
	u := testUI(t, 20)
	u.useCollageAspect.SetChecked(true)
	if !u.columns.Disabled() || !u.tileAspect.Disabled() || u.collageAspect.Disabled() {
		t.Error("collage aspect should replace the columns and tile aspect controls")
	}
	u.useCollageAspect.SetChecked(false)
	if u.columns.Disabled() || u.tileAspect.Disabled() || !u.collageAspect.Disabled() {
		t.Error("controls should be restored")
	}
}

func TestSortDropdownReordersPhotos(t *testing.T) {
	u := testUI(t, 5)
	u.sort.SetSelected("Path, Z to A")
	if u.photos[0].Path != "e" {
		t.Errorf("first photo = %q, want e", u.photos[0].Path)
	}
}

func TestOversizedExportIsBlocked(t *testing.T) {
	u := testUI(t, 250)
	u.tileAspect.SetValue(aspectIndex("9:16"))
	u.tileWidth.SetValue(1000) // 250 tiles of 1000x1778 are about 444 MP
	if !u.export.Disabled() {
		t.Error("export should be blocked above the pixel limit")
	}
	u.tileWidth.SetValue(400)
	if u.export.Disabled() {
		t.Error("export should be possible again")
	}
}

// TestScreenshot writes the rendered window to $YEARCOLLAGE_SCREENSHOT.
func TestScreenshot(t *testing.T) {
	path := os.Getenv("YEARCOLLAGE_SCREENSHOT")
	if path == "" {
		t.Skip("YEARCOLLAGE_SCREENSHOT not set")
	}
	u := testUI(t, 24)
	img, err := app.RenderPreview(t.Context(), u.photos, u.layout, previewSide)
	if err != nil {
		t.Fatal(err)
	}
	u.cancelPreview()
	u.preview.Image = img
	u.preview.Refresh()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, u.win.Canvas().Capture()); err != nil {
		t.Fatal(err)
	}
}
