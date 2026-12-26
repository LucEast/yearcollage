package app

import (
	"context"
	"fmt"
	"image"
	"io"
	"log"
	"os"
	"slices"
	"strings"
	"time"

	"golang.org/x/image/draw"

	"github.com/luceast/yearcollage/internal/collect"
)

// Photo is one source image plus the metadata needed to sort and preview it.
type Photo struct {
	Path    string
	ModTime time.Time
	TakenAt time.Time   // EXIF timestamp, falls back to ModTime
	Thumb   image.Image // upright, downscaled copy; only set by LoadPhotos
}

// findImages validates the input directory and lists the images inside it.
func findImages(dir string) ([]string, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("stat input dir %q: %w", dir, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("input path %q is not a directory", dir)
	}
	paths, err := collect.Images(dir)
	if err != nil {
		return nil, fmt.Errorf("collect images: %w", err)
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no images found in %q", dir)
	}
	return paths, nil
}

// LoadPhotos reads every image below dir once and keeps a thumbnail, so previews
// can be rendered without touching the originals again. Unreadable images are
// left out and counted in skipped. progress may be nil and is called from
// multiple goroutines.
func LoadPhotos(ctx context.Context, dir string, progress func(done, total int)) (photos []Photo, skipped int, err error) {
	paths, err := findImages(dir)
	if err != nil {
		return nil, 0, err
	}

	maxSide := thumbSize(len(paths))
	loaded := make([]Photo, len(paths))
	err = forEach(ctx, len(paths), progress, func(i int) error {
		thumb, err := loadThumb(paths[i], maxSide)
		if err != nil {
			log.Printf("warn: skipping: %v", err)
			return nil
		}
		loaded[i] = Photo{
			Path:    paths[i],
			ModTime: modTimeOrZero(paths[i]),
			TakenAt: exifTime(paths[i]),
			Thumb:   thumb,
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}

	photos = slices.DeleteFunc(loaded, func(p Photo) bool { return p.Thumb == nil })
	skipped = len(paths) - len(photos)
	if len(photos) == 0 {
		return nil, skipped, fmt.Errorf("none of the %d images in %q could be read", skipped, dir)
	}
	return photos, skipped, nil
}

// thumbSize trades thumbnail detail for memory: few photos are shown large in
// the preview, many photos only get a handful of pixels each.
func thumbSize(numImages int) int {
	switch {
	case numImages <= 100:
		return 640
	case numImages <= 500:
		return 320
	default:
		return 192
	}
}

// decodeImage returns the pixels as stored together with the EXIF orientation.
func decodeImage(path string) (image.Image, int, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, fmt.Errorf("open image %q: %w", path, err)
	}
	defer f.Close()

	// Read the orientation before decoding so we can rewind and reuse the
	// same file handle for the actual pixel data.
	orientation := imageOrientation(f)
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, 0, fmt.Errorf("rewind image %q: %w", path, err)
	}
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, 0, fmt.Errorf("decode image %q: %w", path, err)
	}
	return img, orientation, nil
}

// loadOriginal returns the upright image in full resolution.
func loadOriginal(p Photo) (image.Image, error) {
	img, orientation, err := decodeImage(p.Path)
	if err != nil {
		return nil, err
	}
	return normalizeOrientation(img, orientation), nil
}

// loadThumb scales before rotating, which is much cheaper than the reverse.
func loadThumb(path string, maxSide int) (image.Image, error) {
	img, orientation, err := decodeImage(path)
	if err != nil {
		return nil, err
	}
	size := fitInside(img.Bounds().Size(), maxSide)
	dst := image.NewRGBA(image.Rectangle{Max: size})
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Src, nil)
	return normalizeOrientation(dst, orientation), nil
}

// fitInside shrinks size so its longer side is at most maxSide. It never enlarges.
func fitInside(size image.Point, maxSide int) image.Point {
	longest := max(size.X, size.Y)
	if longest <= maxSide {
		return size
	}
	return image.Pt(max(1, size.X*maxSide/longest), max(1, size.Y*maxSide/longest))
}

// SortModes lists the accepted sort modes. A "-desc" suffix reverses the order.
var SortModes = []string{"time", "time-desc", "name", "name-desc", "exif", "exif-desc"}

// SortPhotos returns a copy of photos ordered by mode; empty means "time".
// Ties are broken by path so the order is reproducible.
func SortPhotos(photos []Photo, mode string) []Photo {
	key, desc := strings.CutSuffix(mode, "-desc")
	sorted := slices.Clone(photos)
	slices.SortFunc(sorted, func(a, b Photo) int {
		c := 0
		switch key {
		case "name":
		case "exif":
			c = a.TakenAt.Compare(b.TakenAt)
		default:
			c = a.ModTime.Compare(b.ModTime)
		}
		if c == 0 {
			c = strings.Compare(a.Path, b.Path)
		}
		return c
	})
	if desc {
		slices.Reverse(sorted)
	}
	return sorted
}
