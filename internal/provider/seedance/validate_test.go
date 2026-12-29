package seedance

import (
	"bytes"
	"image"
	"image/jpeg"
	"testing"
)

func TestValidateRequestActualImageDimensions(t *testing.T) {
	for _, size := range []int{100, 300} {
		var b bytes.Buffer
		if e := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, size, size)), nil); e != nil {
			t.Fatal(e)
		}
		raw := b.Bytes()
		req := Request{Model: "ep-x", Operation: ImageToVideo, Prompt: "p", Duration: 5, References: []Reference{{Kind: "first_frame", Image: raw}}}
		e := ValidateRequest(req)
		if (e != nil) != (size == 100) {
			t.Fatalf("image size=%d error=%v", size, e)
		}
	}
}
