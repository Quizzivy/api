package imagesafe

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"io"
)

// FitQuality is the JPEG quality Fit encodes at: a 640-pixel picture of a
// worksheet keeps its print legible at about 60 KB.
const FitQuality = 82

// Fit reads at most lim.MaxFileBytes from body and returns the whole image,
// never cropped, resampled with the exact box filter to fit within
// lim.OutSide pixels on its long side (an image already within it keeps its
// size), turned upright by its EXIF orientation, laid on white where it is
// transparent and encoded afresh as a JPEG, with the size of that JPEG. As
// with Square, nothing but pixels survives, and each check that costs
// nothing comes before the decode: it fails with ErrTooLarge,
// ErrUnsupported, ErrUnreadable or ErrDimensions, and with the context's
// error if the context ends while it waits for a slot. A failure to read
// body is returned wrapped.
func (p *Processor) Fit(ctx context.Context, body io.Reader, lim Limits) (data []byte, width, height int, err error) {
	upload, err := readBounded(body, lim.MaxFileBytes)
	if err != nil {
		return nil, 0, 0, err
	}
	kind, err := sniff(upload)
	if err != nil {
		return nil, 0, 0, err
	}
	head, err := inspect(upload, kind, lim)
	if err != nil {
		return nil, 0, 0, err
	}
	release, err := p.gate.Acquire(ctx)
	if err != nil {
		return nil, 0, 0, err
	}
	defer release()
	img, err := decode(upload, kind, head)
	if err != nil {
		return nil, 0, 0, err
	}
	outW, outH := fitWithin(head.width, head.height, lim.OutSide)
	upright := orient(boxResample(img, img.Bounds(), outW, outH), head.orientation)
	data, err = encodeJPEG(onWhite(upright))
	if err != nil {
		return nil, 0, 0, err
	}
	bounds := upright.Bounds()
	return data, bounds.Dx(), bounds.Dy(), nil
}

// fitWithin scales width × height down, keeping its proportions, until its
// long side is at most side, rounding each side to the nearest pixel and
// never below one; a size already within side is kept.
func fitWithin(width, height, side int) (int, int) {
	long := max(width, height)
	if long <= side {
		return width, height
	}
	scale := func(n int) int { return max(1, (n*side+long/2)/long) }
	return scale(width), scale(height)
}

// onWhite lays img on white: a JPEG holds no transparency, and a transparent
// PNG laid on black would turn its background black.
func onWhite(img *image.NRGBA) *image.RGBA {
	out := image.NewRGBA(img.Bounds())
	for i := 0; i < len(img.Pix); i += 4 {
		a := uint32(img.Pix[i+3])
		for c := range 3 {
			out.Pix[i+c] = uint8((uint32(img.Pix[i+c])*a + 255*(255-a) + 127) / 255)
		}
		out.Pix[i+3] = 255
	}
	return out
}

func encodeJPEG(img image.Image) ([]byte, error) {
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: FitQuality}); err != nil {
		return nil, fmt.Errorf("imagesafe: encode: %w", err)
	}
	return out.Bytes(), nil
}
