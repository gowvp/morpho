package media

import (
	"bytes"
	"context"
	"os"
	"testing"
	"uuid"
)

func TestRejectTruncatedImageAndFakeMP4(t *testing.T) {
	s, close, e := Open(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer close()
	b, e := os.ReadFile("../provider/fixtures/demo.png")
	if e != nil {
		t.Fatal(e)
	}
	for _, data := range [][]byte{b[:64], []byte{0, 0, 0, 16, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm', 0, 0, 0, 0}} {
		if _, e = s.Save(context.Background(), uuid.New().String(), "invalid", bytes.NewReader(data), false, false, ""); e == nil {
			t.Fatal("invalid media accepted")
		}
	}
	if a, e := s.Save(context.Background(), uuid.New().String(), "ok", bytes.NewReader(b), false, false, ""); e != nil || a.MIME != "image/png" {
		t.Fatal(a, e)
	}
}
