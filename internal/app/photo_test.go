package app

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSortPhotos(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2025, 1, d, 0, 0, 0, 0, time.UTC) }
	photos := []Photo{
		{Path: "b", ModTime: day(1), TakenAt: day(3)},
		{Path: "c", ModTime: day(2), TakenAt: day(1)},
		{Path: "a", ModTime: day(3), TakenAt: day(2)},
	}
	cases := map[string]string{
		"": "bca", "time": "bca", "time-desc": "acb",
		"name": "abc", "name-desc": "cba",
		"exif": "cab", "exif-desc": "bac",
	}
	for mode, want := range cases {
		got := ""
		for _, p := range SortPhotos(photos, mode) {
			got += p.Path
		}
		if got != want {
			t.Errorf("SortPhotos(%q) = %s, want %s", mode, got, want)
		}
	}
	if photos[0].Path != "b" {
		t.Error("SortPhotos modified its input")
	}
}

func TestComputeLayout(t *testing.T) {
	cases := []struct {
		name    string
		n       int
		cfg     Config
		want    image.Point
		wantErr bool
	}{
		{"fixed grid", 7, Config{TileAspect: "2:1", TileWidth: 100, Columns: 3}, image.Pt(300, 150), false},
		{"collage aspect", 9, Config{CollageAspect: "1:1", TileWidth: 100}, image.Pt(300, 300), false},
		{"no images", 0, Config{TileAspect: "1:1", TileWidth: 100, Columns: 3}, image.Point{}, true},
		{"zero aspect", 3, Config{TileAspect: "0:1", TileWidth: 100, Columns: 3}, image.Point{}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			l, err := ComputeLayout(tc.n, tc.cfg)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if err == nil && l.Size() != tc.want {
				t.Fatalf("size = %v, want %v", l.Size(), tc.want)
			}
		})
	}
}

func TestLoadPhotosAndPreview(t *testing.T) {
	dir := t.TempDir()
	colors := []color.RGBA{{255, 0, 0, 255}, {0, 255, 0, 255}, {0, 0, 255, 255}}
	for i, c := range colors {
		if err := writeSolidPNG(filepath.Join(dir, fmt.Sprintf("%d.png", i)), 800, 600, c); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "broken.jpg"), []byte("nope"), 0o644); err != nil {
		t.Fatal(err)
	}

	photos, skipped, err := LoadPhotos(context.Background(), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(photos) != 3 || skipped != 1 {
		t.Fatalf("got %d photos, %d skipped; want 3 and 1", len(photos), skipped)
	}
	if got := photos[0].Thumb.Bounds().Size(); got != image.Pt(640, 480) {
		t.Fatalf("thumb size = %v", got)
	}

	photos = SortPhotos(photos, "name")
	l, err := ComputeLayout(3, Config{TileAspect: "1:1", TileWidth: 400, Columns: 2})
	if err != nil {
		t.Fatal(err)
	}
	img, err := RenderPreview(context.Background(), photos, l, 200)
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Size() != image.Pt(200, 200) {
		t.Fatalf("preview size = %v", img.Bounds().Size())
	}
	// Three photos fill the first three slots, the last one stays black.
	want := append(colors, color.RGBA{0, 0, 0, 255})
	for i, c := range want {
		if got := img.At(50+100*(i%2), 50+100*(i/2)); got != c {
			t.Errorf("slot %d = %v, want %v", i, got, c)
		}
	}
}

func TestLoadPhotosCancelled(t *testing.T) {
	dir := t.TempDir()
	if err := writeSolidPNG(filepath.Join(dir, "a.png"), 10, 10, color.White); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := LoadPhotos(ctx, dir, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestExportRejectsOversizedJPEG(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.jpg")
	l := Layout{Columns: 100, Rows: 1, TileWidth: 1000, TileHeight: 1, TileRatio: 1000}
	err := Export(context.Background(), nil, l, path, nil)
	if err == nil || !strings.Contains(err.Error(), "too large for JPEG") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("output file should not have been created")
	}
}
