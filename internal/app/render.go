package app

import (
	"context"
	"fmt"
	"image"
	"math"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"golang.org/x/image/draw"

	"github.com/luceast/yearcollage/internal/aspect"
)

// maxJPEGSide is the largest width or height the JPEG format can store.
const maxJPEGSide = 65535

// Layout describes the collage grid at export resolution.
type Layout struct {
	Columns, Rows         int
	TileWidth, TileHeight int
	TileRatio             float64
}

// Size is the pixel size of the exported collage.
func (l Layout) Size() image.Point {
	return image.Pt(l.Columns*l.TileWidth, l.Rows*l.TileHeight)
}

// ComputeLayout derives the grid for numImages photos from the config.
func ComputeLayout(numImages int, cfg Config) (Layout, error) {
	if numImages <= 0 {
		return Layout{}, fmt.Errorf("no images to lay out")
	}

	l := Layout{Columns: cfg.Columns, TileWidth: cfg.TileWidth}
	if cfg.CollageAspect != "" {
		collageRatio, err := aspect.Parse(cfg.CollageAspect)
		if err != nil {
			return Layout{}, fmt.Errorf("invalid collage-aspect %q: %w", cfg.CollageAspect, err)
		}
		// When a collage aspect is provided we compute a column count that best
		// matches the overall shape and derive the tile aspect from it.
		l.Columns = pickColumnsForCollage(numImages, collageRatio)
		l.TileRatio = tileAspectFromGrid(numImages, l.Columns, collageRatio)
	} else {
		ratio, err := aspect.Parse(cfg.TileAspect)
		if err != nil {
			return Layout{}, fmt.Errorf("invalid tile-aspect %q: %w", cfg.TileAspect, err)
		}
		l.TileRatio = ratio
	}
	if l.Columns <= 0 || l.TileWidth <= 0 {
		return Layout{}, fmt.Errorf("columns and tile width must be greater than zero")
	}
	if !(l.TileRatio > 0) {
		return Layout{}, fmt.Errorf("aspect ratios must be greater than zero")
	}

	l.Rows = (numImages + l.Columns - 1) / l.Columns
	// Scale tile height from width so we always respect the intended ratio,
	// even when the tile ratio came from collage-aspect inference.
	l.TileHeight = int(math.Round(float64(l.TileWidth) / l.TileRatio))
	if l.TileHeight <= 0 {
		return Layout{}, fmt.Errorf("computed tile height is non-positive; check tile/collage aspect")
	}
	return l, nil
}

// RenderPreview draws the collage from thumbnails, at most maxSide pixels long.
// Grid and crops match the export. Empty slots are black, as in a JPEG export.
func RenderPreview(ctx context.Context, photos []Photo, l Layout, maxSide int) (image.Image, error) {
	canvas := image.NewRGBA(image.Rectangle{Max: fitInside(l.Size(), maxSide)})
	draw.Draw(canvas, canvas.Bounds(), image.Black, image.Point{}, draw.Src)
	err := render(ctx, canvas, photos, l, func(p Photo) (image.Image, error) { return p.Thumb, nil }, nil)
	if err != nil {
		return nil, err
	}
	return canvas, nil
}

// Export renders the collage from the original files and writes it to path.
// progress may be nil and is called from multiple goroutines.
func Export(ctx context.Context, photos []Photo, l Layout, path string, progress func(done, total int)) error {
	size := l.Size()
	// Fail before the expensive part instead of when encoding.
	if strings.ToLower(filepath.Ext(path)) != ".png" && max(size.X, size.Y) > maxJPEGSide {
		return fmt.Errorf("collage of %dx%d pixels is too large for JPEG (max %d per side); reduce the tile width or save as PNG", size.X, size.Y, maxJPEGSide)
	}

	canvas := image.NewRGBA(image.Rectangle{Max: size})
	if err := render(ctx, canvas, photos, l, loadOriginal, progress); err != nil {
		return err
	}
	return saveImage(path, canvas)
}

// render fills canvas with the photos. The grid is stretched over the canvas,
// so the same code serves the full-size export and the smaller preview.
func render(ctx context.Context, canvas *image.RGBA, photos []Photo, l Layout, load func(Photo) (image.Image, error), progress func(done, total int)) error {
	size := canvas.Bounds().Size()
	return forEach(ctx, len(photos), progress, func(i int) error {
		img, err := load(photos[i])
		if err != nil {
			return err
		}
		// Trim the photo so it fits the target aspect without stretching.
		cropped := cropToAspect(img, l.TileRatio)

		col, row := i%l.Columns, i/l.Columns
		// Tiles never overlap, so workers can draw concurrently.
		tile := image.Rect(
			col*size.X/l.Columns, row*size.Y/l.Rows,
			(col+1)*size.X/l.Columns, (row+1)*size.Y/l.Rows,
		)
		draw.ApproxBiLinear.Scale(canvas, tile, cropped, cropped.Bounds(), draw.Over, nil)
		return nil
	})
}

// forEach runs fn for 0..n-1 on all CPUs and stops at the first error or when
// ctx is cancelled.
func forEach(ctx context.Context, n int, progress func(done, total int), fn func(i int) error) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		next int
		done int
	)
	for range min(runtime.NumCPU(), n) {
		wg.Go(func() {
			for ctx.Err() == nil {
				mu.Lock()
				i := next
				next++
				mu.Unlock()
				if i >= n {
					return
				}
				if err := fn(i); err != nil {
					cancel(err)
					return
				}
				mu.Lock()
				done++
				d := done
				mu.Unlock()
				if progress != nil {
					progress(d, n)
				}
			}
		})
	}
	wg.Wait()
	return context.Cause(ctx)
}
