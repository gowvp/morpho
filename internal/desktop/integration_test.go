package desktop

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/ixugo/aigc-studio/internal/core/studio"
	"github.com/ixugo/aigc-studio/internal/core/studio/stores/studiodb"
	"github.com/ixugo/aigc-studio/internal/media"
)

func openTestCore(t *testing.T, dataDir string) (*studio.Core, func()) {
	t.Helper()
	db, closeDB, err := studiodb.Open(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	blobs, closeBlobs, err := media.Open(dataDir)
	if err != nil {
		closeDB()
		t.Fatal(err)
	}
	return studio.New(db, blobs, nil, nil), func() { closeBlobs(); closeDB() }
}

// The system dialogue is replaced by a fixed chooser in this test only.
// Import/export then run through the actual Core, SQLite, and media store,
// including a restart. There is no supplier request or paid model operation.
func TestDesktopSelectedMediaPersistsAndExportsAfterRestart(t *testing.T) {
	dir := t.TempDir()
	dataDir := t.TempDir()
	img := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for y := range 32 {
		for x := range 32 {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x * 7), G: uint8(y * 7), B: 90, A: 255})
		}
	}
	var original bytes.Buffer
	if err := png.Encode(&original, img); err != nil {
		t.Fatal(err)
	}
	// The user-visible filename deliberately doesn't match the content.
	// Real storage must use MIME detection, not an extension guess.
	input := filepath.Join(dir, "synthetic.jpg")
	if err := os.WriteFile(input, original.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(dir, "fake.png")
	if err := os.WriteFile(fake, []byte("not an image"), 0600); err != nil {
		t.Fatal(err)
	}
	core, cleanup := openTestCore(t, dataDir)
	chooser := &pickerFixture{paths: []string{input, fake}}
	s := NewService(core, chooser, dataDir)
	assets, err := s.ImportFiles()
	if err == nil || len(assets) != 1 || assets[0].MIME != "image/png" || assets[0].Bytes != int64(original.Len()) {
		t.Fatalf("unexpected import: %+v %v", assets, err)
	}
	id := assets[0].ID
	stored, err := core.ListAssets(t.Context())
	if err != nil || len(stored) != 1 || stored[0].ID != id {
		t.Fatalf("SQLite metadata mismatch: %+v %v", stored, err)
	}
	_ = s.ServiceShutdown()
	cleanup()

	core, cleanup = openTestCore(t, dataDir)
	defer cleanup()
	dest := filepath.Join(dir, "restored.png")
	chooser = &pickerFixture{savePath: dest}
	s = NewService(core, chooser, dataDir)
	defer s.ServiceShutdown()
	if err = s.SaveAsset(id); err != nil {
		t.Fatal(err)
	}
	if chooser.requested != "synthetic.png" {
		t.Fatalf("MIME-based save name mismatch: %q", chooser.requested)
	}
	actual, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(actual, original.Bytes()) {
		t.Fatal("restored export differs")
	}
}
