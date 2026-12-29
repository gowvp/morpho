package wan

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"testing"
)

func TestValidateRequestActualImageDimensions(t *testing.T) {
	for _, size := range []int{100, 300} {
		var b bytes.Buffer
		if e := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, size, size)), nil); e != nil {
			t.Fatal(e)
		}
		raw := b.Bytes()
		req := Request{Operation: ImageToVideo, Prompt: "p", Duration: 5, References: []Reference{{Kind: "first_frame", Image: raw}}}
		e := ValidateRequest(req)
		if (e != nil) != (size == 100) {
			t.Fatalf("image size=%d error=%v", size, e)
		}
	}
}

func TestValidateRejectTransparentPNG(t *testing.T) {
	var b bytes.Buffer
	if e := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 300, 300))); e != nil {
		t.Fatal(e)
	}
	req := Request{Operation: ImageToVideo, Prompt: "p", Duration: 5, References: []Reference{{Kind: "first_frame", Image: b.Bytes()}}}
	if e := ValidateRequest(req); e == nil {
		t.Fatal("transparent PNG accepted")
	}
}
