package chatimage

import (
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func writeTestImage(t *testing.T, width, height int) string {
	t.Helper()
	t.Setenv("CHAT_IMAGE_DIR", t.TempDir())
	id := uuid.NewString()
	path, err := imagePath("tester", id)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i] = 100
		img.Pix[i+1] = 150
		img.Pix[i+2] = 200
		img.Pix[i+3] = 255
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, img); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestDataURLCachesShrunkImage(t *testing.T) {
	id := writeTestImage(t, 1600, 1600)
	first, err := DataURL("tester", id)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(first, "data:image/jpeg;base64,") {
		t.Fatalf("large image must be shrunk to JPEG, got %.20q", first)
	}
	path, err := imagePath("tester", id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".model.jpg"); err != nil {
		t.Fatalf("shrunk copy not cached: %v", err)
	}
	second, err := DataURL("tester", id)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatal("cached copy must be byte-identical")
	}
}

func TestDataURLKeepsSmallImage(t *testing.T) {
	id := writeTestImage(t, 100, 100)
	got, err := DataURL("tester", id)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got, "data:image/png;base64,") {
		t.Fatalf("small image must keep its original format, got %.20q", got)
	}
	path, err := imagePath("tester", id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".model.jpg"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("small image must not create a shrunk copy, err=%v", err)
	}
}
