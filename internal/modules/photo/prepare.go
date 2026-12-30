package photo

import (
	"bytes"
	"errors"
	"image"
	imgdraw "image/draw"
	"image/jpeg"
	_ "image/png" // registers the PNG decoder
	"io"
	"math"
	"net/http"

	"github.com/gin-gonic/gin"
)

const (
	MaxBytes       = 5 << 20
	maxPixels      = 40_000_000 // refuse before decoding anything larger
	ratioTolerance = 0.02
)

// Failure is an error the app shows: Code is stable, Message is Indonesian.
type Failure struct {
	Status  int
	Code    string
	Message string
}

func (f Failure) Error() string { return f.Message }

var (
	errFormat   = Failure{http.StatusUnprocessableEntity, "photo_format", "Foto harus berformat JPG atau PNG."}
	errTooLarge = Failure{http.StatusRequestEntityTooLarge, "photo_too_large", "Ukuran foto maksimal 5 MB."}
	errMissing  = Failure{http.StatusBadRequest, "photo_missing", "Pilih foto dulu."}
)

// Shape is the size every photo of a kind is stored in, and the messages for
// a photo that is smaller or has another ratio.
type Shape struct {
	Width, Height   int
	TooSmall, Ratio string
}

// Prepare checks an uploaded photo and returns it as a JPEG in shape's size.
// Re-encoding drops EXIF data such as the GPS location.
func Prepare(data []byte, shape Shape) ([]byte, error) {
	if len(data) > MaxBytes {
		return nil, errTooLarge
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "jpeg" && format != "png") || cfg.Width*cfg.Height > maxPixels || cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, errFormat
	}
	if cfg.Width < shape.Width || cfg.Height < shape.Height {
		return nil, Failure{http.StatusUnprocessableEntity, "photo_too_small", shape.TooSmall}
	}
	want := float64(shape.Width) / float64(shape.Height)
	if math.Abs(float64(cfg.Width)/float64(cfg.Height)-want) > ratioTolerance {
		return nil, Failure{http.StatusUnprocessableEntity, "photo_ratio", shape.Ratio}
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, errFormat
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, downscale(src, shape.Width, shape.Height), &jpeg.Options{Quality: 88}); err != nil {
		return nil, errFormat
	}
	return buf.Bytes(), nil
}

// FormFile reads the multipart field "photo".
func FormFile(ctx *gin.Context) ([]byte, error) {
	// Room for the 5 MB photo plus the form fields; a bigger body is cut off
	// and then rejected as too large.
	ctx.Request.Body = http.MaxBytesReader(ctx.Writer, ctx.Request.Body, MaxBytes+(64<<10))
	fh, err := ctx.FormFile("photo")
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return nil, errTooLarge
		}
		return nil, errMissing
	}
	if fh.Size > MaxBytes {
		return nil, errTooLarge
	}
	file, err := fh.Open()
	if err != nil {
		return nil, errMissing
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, MaxBytes+1))
	if err != nil {
		return nil, errMissing
	}
	return data, nil
}

// downscale resizes by averaging the source pixels that fall in each target
// pixel (area average), which keeps faces smooth without extra libraries.
func downscale(src image.Image, w, h int) *image.RGBA {
	b := src.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	imgdraw.Draw(rgba, rgba.Bounds(), src, b.Min, imgdraw.Src)
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	sw, sh := b.Dx(), b.Dy()
	for y := 0; y < h; y++ {
		y0, y1 := y*sh/h, (y+1)*sh/h
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < w; x++ {
			x0, x1 := x*sw/w, (x+1)*sw/w
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var r, g, bl, n uint32
			for yy := y0; yy < y1; yy++ {
				i := rgba.PixOffset(x0, yy)
				for xx := x0; xx < x1; xx++ {
					r += uint32(rgba.Pix[i])
					g += uint32(rgba.Pix[i+1])
					bl += uint32(rgba.Pix[i+2])
					n++
					i += 4
				}
			}
			o := out.PixOffset(x, y)
			out.Pix[o], out.Pix[o+1], out.Pix[o+2], out.Pix[o+3] = uint8(r/n), uint8(g/n), uint8(bl/n), 255
		}
	}
	return out
}
