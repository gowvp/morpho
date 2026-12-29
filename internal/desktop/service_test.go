package desktop

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ixugo/aigc-studio/internal/core/studio"
)

const syntheticID = "e849c69d-74be-48ef-aaa7-4fed7a663dd1"

type pickerFixture struct {
	paths     []string
	savePath  string
	requested string
	calls     int
}

func (p *pickerFixture) ChooseFiles() ([]string, error) { p.calls++; return p.paths, nil }
func (p *pickerFixture) ChooseSave(name, _ string) (string, error) {
	p.calls++
	p.requested = name
	return p.savePath, nil
}

type readerFixture struct{ *bytes.Reader }

func (readerFixture) Close() error { return nil }

type libraryFixture struct {
	asset   studio.Asset
	data    []byte
	imports [][]byte
	opened  string
}

func (l *libraryFixture) Import(_ context.Context, name string, reader io.Reader) (studio.Asset, error) {
	b, err := io.ReadAll(reader)
	if err != nil {
		return studio.Asset{}, err
	}
	l.imports = append(l.imports, b)
	return studio.Asset{ID: syntheticID, Name: name, Bytes: int64(len(b)), MIME: "image/png"}, nil
}
func (l *libraryFixture) OpenAsset(_ context.Context, id string) (studio.Asset, io.ReadSeekCloser, error) {
	l.opened = id
	return l.asset, readerFixture{bytes.NewReader(l.data)}, nil
}
func newLibraryFixture(data []byte) *libraryFixture {
	h := sha256.Sum256(data)
	return &libraryFixture{asset: studio.Asset{ID: syntheticID, Name: "synthetic.png", Bytes: int64(len(data)), MIME: "image/png", SHA256: hex.EncodeToString(h[:])}, data: data}
}

func TestImportOnlyExplicitSelectedRegularFiles(t *testing.T) {
	dir := t.TempDir()
	data := []byte("generated test material")
	selected := filepath.Join(dir, "test.png")
	if err := os.WriteFile(selected, data, 0600); err != nil {
		t.Fatal(err)
	}
	symlink := filepath.Join(dir, "test-link.png")
	if err := os.Symlink(selected, symlink); err != nil {
		t.Skip(err)
	}
	picker := &pickerFixture{paths: []string{selected, symlink}}
	library := newLibraryFixture(data)
	service := NewService(library, picker, t.TempDir())
	defer service.ServiceShutdown()
	assets, err := service.ImportFiles()
	if err == nil || !strings.Contains(err.Error(), "已导入 1 个素材") {
		t.Fatalf("expected partial error, got %v", err)
	}
	if len(assets) != 1 || assets[0].Name != "test.png" || len(library.imports) != 1 || !bytes.Equal(library.imports[0], data) {
		t.Fatalf("unexpected imports %+v", assets)
	}
}

func TestCancellationDoesNotPretendToImportOrSave(t *testing.T) {
	picker := &pickerFixture{}
	library := newLibraryFixture([]byte("synthetic"))
	s := NewService(library, picker, t.TempDir())
	defer s.ServiceShutdown()
	assets, err := s.ImportFiles()
	if err != nil || len(assets) != 0 {
		t.Fatalf("cancel import returned %+v %v", assets, err)
	}
	if err = s.SaveAsset(syntheticID); !errors.Is(err, ErrCancelled) {
		t.Fatalf("cancel save returned %v", err)
	}
}

func TestSaveIDOnlyAndHashVerification(t *testing.T) {
	data := []byte("new synthetic material")
	destination := filepath.Join(t.TempDir(), "result.png")
	picker := &pickerFixture{savePath: destination}
	library := newLibraryFixture(data)
	s := NewService(library, picker, t.TempDir())
	defer s.ServiceShutdown()
	if err := s.SaveAsset("../../secrets"); err == nil || picker.calls != 0 || library.opened != "" {
		t.Fatal("accepted arbitrary path as asset ID")
	}
	if err := s.SaveAsset(syntheticID); err != nil {
		t.Fatal(err)
	}
	if picker.requested != "synthetic.png" || library.opened != syntheticID {
		t.Fatal("unexpected dialog binding")
	}
	actual, err := os.ReadFile(destination)
	if err != nil || !bytes.Equal(actual, data) {
		t.Fatalf("save mismatch %q %v", actual, err)
	}
	// The destination has previously saved valid bytes. Corrupt with
	// same-size data and verify the confirmed file is never destroyed.
	library.data = bytes.Repeat([]byte("!"), len(data))
	if err = s.SaveAsset(syntheticID); err == nil {
		t.Fatal("corrupt asset exported")
	}
	actual, err = os.ReadFile(destination)
	if err != nil || !bytes.Equal(actual, data) {
		t.Fatal("existing destination was damaged")
	}
}

func TestSaveRejectsManagedDirectoryAndSymlink(t *testing.T) {
	managed := t.TempDir()
	data := []byte("synthetic")
	library := newLibraryFixture(data)
	picker := &pickerFixture{savePath: filepath.Join(managed, "private.db")}
	s := NewService(library, picker, managed)
	defer s.ServiceShutdown()
	if err := s.SaveAsset(syntheticID); err == nil {
		t.Fatal("managed directory target accepted")
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "original.png")
	if err := os.WriteFile(target, []byte("untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.png")
	if err := os.Symlink(target, link); err != nil {
		t.Skip(err)
	}
	picker.savePath = link
	if err := s.SaveAsset(syntheticID); err == nil {
		t.Fatal("symlink destination accepted")
	}
	old, err := os.ReadFile(target)
	if err != nil || string(old) != "untouched" {
		t.Fatalf("changed original %q %v", old, err)
	}
	alias := filepath.Join(dir, "managed-alias")
	if err := os.Symlink(managed, alias); err != nil {
		t.Fatal(err)
	}
	picker.savePath = filepath.Join(alias, "private.db")
	if err := s.SaveAsset(syntheticID); err == nil {
		t.Fatal("managed directory through alias accepted")
	}
}

func TestExportNoRendererPathMethod(t *testing.T) {
	s := NewService(newLibraryFixture([]byte("test")), &pickerFixture{}, t.TempDir())
	defer s.ServiceShutdown()
	methods := []string{}
	typ := reflect.TypeOf(s)
	for i := range typ.NumMethod() {
		methods = append(methods, typ.Method(i).Name)
	}
	want := []string{"ImportFiles", "SaveAsset", "ServiceShutdown"}
	if !reflect.DeepEqual(methods, want) {
		t.Fatalf("unexpected exported methods %v", methods)
	}
}
