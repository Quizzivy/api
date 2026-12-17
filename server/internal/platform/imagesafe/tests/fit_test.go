package imagesafe_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"quizzivy/internal/platform/imagesafe"
	"testing"
)

// previewLimits are a message picture's (DG-234): up to 20 MiB and 10000 a
// side, fitted within 640.
var previewLimits = imagesafe.Limits{
	MaxFileBytes:    20 << 20,
	MinSide:         1,
	MaxSide:         10000,
	OutSide:         640,
	MaxDecodedBytes: imagesafe.MaxDecodedBytes,
	MaxScans:        imagesafe.MaxScans,
}

func fit(t *testing.T, data []byte, lim imagesafe.Limits) ([]byte, int, int, error) {
	t.Helper()
	return imagesafe.New(imagesafe.NewGate(2)).Fit(context.Background(), bytes.NewReader(data), lim)
}

// mustFit fits data and decodes the JPEG it makes, checking that the size
// Fit answers is the JPEG's.
func mustFit(t *testing.T, data []byte) *image.NRGBA {
	t.Helper()
	out, w, h, err := fit(t, data, previewLimits)
	if err != nil {
		t.Fatalf("Fit: %v", err)
	}
	if !bytes.HasPrefix(out, []byte{0xff, 0xd8, 0xff}) {
		t.Fatal("the output is not a jpeg")
	}
	img, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("the output does not decode: %v", err)
	}
	if b := img.Bounds(); b.Dx() != w || b.Dy() != h {
		t.Fatalf("Fit answers %d x %d, the jpeg is %v", w, h, b)
	}
	nrgba := image.NewNRGBA(img.Bounds())
	for y := range h {
		for x := range w {
			nrgba.Set(x, y, img.At(x, y))
		}
	}
	return nrgba
}

func TestFitKeepsTheWholePictureWithinItsLongSide(t *testing.T) {
	wide := image.NewNRGBA(image.Rect(0, 0, 2000, 1000))
	fill(wide, image.Rect(0, 0, 100, 1000), red)
	fill(wide, image.Rect(100, 0, 1900, 1000), green)
	fill(wide, image.Rect(1900, 0, 2000, 1000), blue)

	out := mustFit(t, encodePNG(t, wide))

	if b := out.Bounds(); b.Dx() != 640 || b.Dy() != 320 {
		t.Fatalf("the preview is %v, want 640 x 320", b)
	}
	// Nothing is cropped: the thin red and blue edges are still there.
	if !near(at(out, 10, 160), red) || !near(at(out, 629, 160), blue) || !near(at(out, 320, 160), green) {
		t.Errorf("left %v, middle %v, right %v: want red, green, blue", at(out, 10, 160), at(out, 320, 160), at(out, 629, 160))
	}
}

func TestFitNeverEnlargesAPictureAlreadyWithinIt(t *testing.T) {
	for _, size := range [][2]int{{300, 200}, {640, 640}, {1, 1}, {12, 640}} {
		out := mustFit(t, encodeJPEG(t, solid(size[0], size[1], red)))
		if b := out.Bounds(); b.Dx() != size[0] || b.Dy() != size[1] {
			t.Errorf("a %d x %d picture became %v", size[0], size[1], b)
		}
	}
}

func TestFitRoundsEachSideAndKeepsAtLeastOnePixel(t *testing.T) {
	for _, c := range []struct{ w, h, wantW, wantH int }{
		{4000, 3000, 640, 480},
		{3024, 4032, 480, 640},
		{1000, 333, 640, 213},
		{9000, 3, 640, 1},
		{641, 641, 640, 640},
	} {
		_, w, h, err := fit(t, encodePNG(t, solid(c.w, c.h, blue)), previewLimits)
		if err != nil {
			t.Fatalf("%d x %d: %v", c.w, c.h, err)
		}
		if w != c.wantW || h != c.wantH {
			t.Errorf("%d x %d fits to %d x %d, want %d x %d", c.w, c.h, w, h, c.wantW, c.wantH)
		}
	}
}

func TestFitTurnsARectangleUprightAndSwapsItsSides(t *testing.T) {
	// A 512 x 256 picture in four quadrants; each orientation shows them in
	// the order a viewer that honours EXIF would.
	palette := []color.NRGBA{red, green, blue, yellow}
	raw := image.NewNRGBA(image.Rect(0, 0, 512, 256))
	fill(raw, image.Rect(0, 0, 256, 128), red)
	fill(raw, image.Rect(256, 0, 512, 128), green)
	fill(raw, image.Rect(0, 128, 256, 256), blue)
	fill(raw, image.Rect(256, 128, 512, 256), yellow)
	photo := encodeJPEG(t, raw)
	shown := map[uint16][4]int{
		1: {0, 1, 2, 3},
		2: {1, 0, 3, 2},
		3: {3, 2, 1, 0},
		4: {2, 3, 0, 1},
		5: {0, 2, 1, 3},
		6: {2, 0, 3, 1},
		7: {3, 1, 2, 0},
		8: {1, 3, 0, 2},
	}
	for orientation, want := range shown {
		out := mustFit(t, withExif(t, photo, tiff(orientation, false)))
		w, h := 512, 256
		if orientation >= 5 {
			w, h = 256, 512
		}
		if b := out.Bounds(); b.Dx() != w || b.Dy() != h {
			t.Fatalf("orientation %d: %v, want %d x %d", orientation, b, w, h)
		}
		spots := [4][2]int{{w / 4, h / 4}, {3 * w / 4, h / 4}, {w / 4, 3 * h / 4}, {3 * w / 4, 3 * h / 4}}
		for i, spot := range spots {
			if got := at(out, spot[0], spot[1]); !near(got, palette[want[i]]) {
				t.Errorf("orientation %d: quadrant %d is %v, want %v", orientation, i, got, palette[want[i]])
			}
		}
	}
}

func TestFitLaysATransparentPictureOnWhite(t *testing.T) {
	logo := solid(200, 100, color.NRGBA{})
	fill(logo, image.Rect(0, 0, 100, 100), red)

	out := mustFit(t, encodePNG(t, logo))

	if got := at(out, 150, 50); !near(got, color.NRGBA{R: 255, G: 255, B: 255, A: 255}) {
		t.Errorf("the transparent half is %v, want white", got)
	}
	if got := at(out, 50, 50); !near(got, red) {
		t.Errorf("the opaque half is %v, want red", got)
	}
}

func TestFitKeepsNothingButPixels(t *testing.T) {
	secret := []byte("SECRET-GPS-POSITION-10.762622,106.660172")
	photo := encodeJPEG(t, solid(800, 600, red))
	photo = withExif(t, photo, append(tiff(6, false), secret...))
	photo = withSegment(t, photo, 0xfe, []byte("SECRET-COMMENT"))
	photo = append(photo, []byte("SECRET-TRAILING-BYTES")...)

	out, _, _, err := fit(t, photo, previewLimits)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, []byte("SECRET")) || bytes.Contains(out, []byte("Exif")) {
		t.Error("the preview still carries metadata")
	}
}

func TestFitRefusesWhatSquareRefuses(t *testing.T) {
	for name, c := range map[string]struct {
		data []byte
		lim  imagesafe.Limits
		want error
	}{
		"not an image": {[]byte("%PDF-1.7 not a picture"), previewLimits, imagesafe.ErrUnsupported},
		"over the file limit": {encodePNG(t, solid(64, 64, red)), func() imagesafe.Limits {
			l := previewLimits
			l.MaxFileBytes = 10
			return l
		}(), imagesafe.ErrTooLarge},
		"too much memory to decode": {encodePNG(t, solid(2000, 2000, red)), func() imagesafe.Limits {
			l := previewLimits
			l.MaxDecodedBytes = 1 << 20
			return l
		}(), imagesafe.ErrDimensions},
		"a side over the limit": {encodePNG(t, solid(300, 20, red)), func() imagesafe.Limits {
			l := previewLimits
			l.MaxSide = 200
			return l
		}(), imagesafe.ErrDimensions},
	} {
		if _, _, _, err := fit(t, c.data, c.lim); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}
