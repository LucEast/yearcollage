package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/luceast/yearcollage/internal/app"
)

const (
	previewSide = 1600
	maxColumns  = 100
	// maxExportPixels keeps the uncompressed canvas (4 bytes per pixel) below
	// about 1.6 GB.
	maxExportPixels = 400_000_000
)

// aspects are the slider stops, from narrow to wide.
var aspects = []string{"9:16", "2:3", "210:297", "3:4", "4:5", "1:1", "5:4", "4:3", "297:210", "3:2", "16:9", "2:1", "21:9"}

var sortOptions = []struct{ label, mode string }{
	{"Date taken, oldest first", "exif"},
	{"Date taken, newest first", "exif-desc"},
	{"File date, oldest first", "time"},
	{"File date, newest first", "time-desc"},
	{"Path, A to Z", "name"},
	{"Path, Z to A", "name-desc"},
}

// ui holds the widgets and state. All fields are only touched on Fyne's UI
// goroutine; background work reports back through fyne.Do.
type ui struct {
	win fyne.Window

	folder, status *widget.Label
	preview        *canvas.Image
	progress       *widget.ProgressBar
	open, export   *widget.Button

	sort                                *widget.Select
	tileAspect, columns, tileWidth      *widget.Slider
	collageAspect                       *widget.Slider
	useCollageAspect                    *widget.Check
	tileAspectVal, columnsVal, widthVal *widget.Label
	collageAspectVal                    *widget.Label

	photos  []app.Photo // in display order
	skipped int
	layout  app.Layout

	cancelLoad, cancelPreview context.CancelFunc
}

func newUI(w fyne.Window) *ui {
	u := &ui{
		win:              w,
		folder:           widget.NewLabel("No folder selected"),
		status:           widget.NewLabel("Choose a folder with photos to get started."),
		preview:          &canvas.Image{FillMode: canvas.ImageFillContain},
		progress:         widget.NewProgressBar(),
		tileAspect:       newSlider(0, float64(len(aspects)-1), 1, aspectIndex("1:1")),
		columns:          newSlider(1, maxColumns, 1, 20),
		tileWidth:        newSlider(50, 1000, 10, 400),
		collageAspect:    newSlider(0, float64(len(aspects)-1), 1, aspectIndex("3:2")),
		tileAspectVal:    widget.NewLabel(""),
		columnsVal:       widget.NewLabel(""),
		widthVal:         widget.NewLabel(""),
		collageAspectVal: widget.NewLabel(""),
		cancelLoad:       func() {},
		cancelPreview:    func() {},
	}
	u.folder.Truncation = fyne.TextTruncateEllipsis
	u.status.Wrapping = fyne.TextWrapWord
	u.progress.Hide()

	u.open = widget.NewButtonWithIcon("Choose folder…", theme.FolderOpenIcon(), u.chooseFolder)
	u.export = widget.NewButtonWithIcon("Export…", theme.DocumentSaveIcon(), u.chooseExport)
	u.export.Importance = widget.HighImportance

	labels := make([]string, len(sortOptions))
	for i, o := range sortOptions {
		labels[i] = o.label
	}
	u.sort = widget.NewSelect(labels, nil)
	u.sort.SetSelectedIndex(0)
	u.useCollageAspect = widget.NewCheck("Fixed collage aspect", nil)

	// Attach the callbacks last so the initial values do not trigger them.
	u.sort.OnChanged = func(string) {
		u.photos = app.SortPhotos(u.photos, u.sortMode())
		u.refresh()
	}
	u.useCollageAspect.OnChanged = func(bool) { u.refresh() }
	for _, s := range []*widget.Slider{u.tileAspect, u.columns, u.tileWidth, u.collageAspect} {
		s.OnChanged = func(float64) { u.refresh() }
	}

	controls := container.NewVBox(
		u.open,
		u.folder,
		widget.NewSeparator(),
		widget.NewLabel("Sort"), u.sort,
		row("Tile aspect", u.tileAspectVal), u.tileAspect,
		row("Columns", u.columnsVal), u.columns,
		row("Tile width (export)", u.widthVal), u.tileWidth,
		widget.NewSeparator(),
		container.NewBorder(nil, nil, u.useCollageAspect, u.collageAspectVal), u.collageAspect,
		widget.NewSeparator(),
		u.status,
	)
	side := container.NewBorder(nil, container.NewVBox(u.progress, u.export), nil, nil, container.NewVScroll(controls))
	split := container.NewHSplit(container.NewPadded(side), container.NewPadded(u.preview))
	split.Offset = 0.3
	w.SetContent(split)

	u.refresh()
	return u
}

func newSlider(lo, hi, step, value float64) *widget.Slider {
	s := widget.NewSlider(lo, hi)
	s.Step = step
	s.Value = value
	return s
}

func row(name string, value *widget.Label) fyne.CanvasObject {
	return container.NewBorder(nil, nil, widget.NewLabel(name), value)
}

func aspectIndex(name string) float64 {
	for i, a := range aspects {
		if a == name {
			return float64(i)
		}
	}
	return 0
}

func aspectLabel(s *widget.Slider) string {
	switch a := aspects[int(s.Value)]; a {
	case "210:297":
		return "A4 portrait"
	case "297:210":
		return "A4 landscape"
	default:
		return a
	}
}

func (u *ui) sortMode() string {
	return sortOptions[u.sort.SelectedIndex()].mode
}

// config translates the controls into the same config the CLI uses.
func (u *ui) config() app.Config {
	cfg := app.Config{
		TileAspect: aspects[int(u.tileAspect.Value)],
		TileWidth:  int(u.tileWidth.Value),
		Columns:    int(u.columns.Value),
		SortMode:   u.sortMode(),
	}
	if u.useCollageAspect.Checked {
		cfg.CollageAspect = aspects[int(u.collageAspect.Value)]
	}
	return cfg
}

// refresh updates labels and enabled state and redraws the preview.
func (u *ui) refresh() {
	u.tileAspectVal.SetText(aspectLabel(u.tileAspect))
	u.columnsVal.SetText(fmt.Sprint(int(u.columns.Value)))
	u.widthVal.SetText(fmt.Sprintf("%d px", int(u.tileWidth.Value)))
	u.collageAspectVal.SetText(aspectLabel(u.collageAspect))

	// A fixed collage aspect determines the grid, so the manual controls would
	// have no effect.
	if u.useCollageAspect.Checked {
		u.tileAspect.Disable()
		u.columns.Disable()
		u.collageAspect.Enable()
	} else {
		u.tileAspect.Enable()
		u.columns.Enable()
		u.collageAspect.Disable()
	}

	u.export.Disable()
	u.cancelPreview()
	if len(u.photos) == 0 {
		return
	}

	layout, err := app.ComputeLayout(len(u.photos), u.config())
	if err != nil {
		u.status.SetText(err.Error())
		return
	}
	u.layout = layout
	if u.useCollageAspect.Checked {
		u.columnsVal.SetText(fmt.Sprintf("%d (auto)", layout.Columns))
		u.tileAspectVal.SetText(fmt.Sprintf("%.2f:1 (auto)", layout.TileRatio))
	}

	size := layout.Size()
	text := fmt.Sprintf("%d photos, %d × %d grid\nExport size: %d × %d px", len(u.photos), layout.Columns, layout.Rows, size.X, size.Y)
	if empty := layout.Columns*layout.Rows - len(u.photos); empty > 0 {
		text += fmt.Sprintf("\nEmpty slots at the end: %d", empty)
	}
	if u.skipped > 0 {
		text += fmt.Sprintf("\nUnreadable files left out: %d", u.skipped)
	}
	if size.X*size.Y > maxExportPixels {
		text += "\nToo large to export. Reduce the tile width."
	} else {
		u.export.Enable()
	}
	u.status.SetText(text)

	ctx, cancel := context.WithCancel(context.Background())
	u.cancelPreview = cancel
	photos := u.photos
	go func() {
		img, err := app.RenderPreview(ctx, photos, layout, previewSide)
		if err != nil {
			return // superseded by a newer preview
		}
		fyne.Do(func() {
			if ctx.Err() == nil {
				u.preview.Image = img
				u.preview.Refresh()
			}
		})
	}()
}

func (u *ui) chooseFolder() {
	d := dialog.NewFolderOpen(func(dir fyne.ListableURI, err error) {
		if err != nil {
			dialog.ShowError(err, u.win)
			return
		}
		if dir != nil {
			u.openFolder(dir.Path())
		}
	}, u.win)
	d.Resize(fyne.NewSize(900, 620))
	d.Show()
}

// openFolder loads the photos in the background, replacing any load in progress.
func (u *ui) openFolder(dir string) {
	u.cancelLoad()
	ctx, cancel := context.WithCancel(context.Background())
	u.cancelLoad = cancel

	u.photos = nil
	u.preview.Image = nil
	u.preview.Refresh()
	u.refresh()
	u.folder.SetText(filepath.Base(dir))
	u.status.SetText("Loading photos…")
	u.progress.SetValue(0)
	u.progress.Show()

	go func() {
		photos, skipped, err := app.LoadPhotos(ctx, dir, func(done, total int) {
			fyne.Do(func() {
				if ctx.Err() == nil {
					u.progress.SetValue(float64(done) / float64(total))
				}
			})
		})
		fyne.Do(func() {
			if ctx.Err() != nil {
				return // another folder was chosen meanwhile
			}
			u.progress.Hide()
			if err != nil {
				u.status.SetText("Choose a folder with photos to get started.")
				dialog.ShowError(err, u.win)
				return
			}
			u.setPhotos(photos, skipped)
		})
	}()
}

func (u *ui) setPhotos(photos []app.Photo, skipped int) {
	u.photos = app.SortPhotos(photos, u.sortMode())
	u.skipped = skipped

	// Start with a roughly square grid; more columns than photos make no sense.
	n := len(photos)
	u.columns.Max = float64(min(maxColumns, max(2, n)))
	u.columns.Value = min(u.columns.Max, math.Ceil(math.Sqrt(float64(n))))
	u.columns.Refresh()
	u.refresh()
}

func (u *ui) chooseExport() {
	d := dialog.NewFileSave(func(f fyne.URIWriteCloser, err error) {
		if err != nil {
			dialog.ShowError(err, u.win)
			return
		}
		if f == nil {
			return
		}
		path := f.URI().Path()
		_ = f.Close()
		u.exportTo(path)
	}, u.win)
	d.SetFileName("collage.jpg")
	d.SetFilter(storage.NewExtensionFileFilter([]string{".jpg", ".jpeg", ".png"}))
	d.Resize(fyne.NewSize(900, 620))
	d.Show()
}

func (u *ui) exportTo(path string) {
	ctx, cancel := context.WithCancel(context.Background())
	bar := widget.NewProgressBar()
	d := dialog.NewCustom("Exporting collage", "Cancel", bar, u.win)
	d.SetOnClosed(cancel)
	d.Resize(fyne.NewSize(400, 150))
	d.Show()

	photos, layout := u.photos, u.layout
	go func() {
		err := app.Export(ctx, photos, layout, path, func(done, total int) {
			fyne.Do(func() { bar.SetValue(float64(done) / float64(total)) })
		})
		if err != nil {
			removeIfEmpty(path)
		}
		fyne.Do(func() {
			d.Hide()
			switch {
			case errors.Is(err, context.Canceled):
			case err != nil:
				dialog.ShowError(err, u.win)
			default:
				dialog.ShowInformation("Collage saved", path, u.win)
			}
		})
	}()
}

// removeIfEmpty cleans up the empty file the save dialog creates up front when
// the export was cancelled or failed.
func removeIfEmpty(path string) {
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Size() == 0 {
		_ = os.Remove(path)
	}
}
