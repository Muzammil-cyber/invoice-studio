package business

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // register the JPEG decoder
	_ "image/png"  // register the PNG decoder

	"invoice-studio/api/internal/imageutil"
)

// Logo limits.
const (
	MaxLogoBytes     = 5 << 20 // 5 MB
	MaxLogoDimension = 4000    // pixels, either side
	logoTrimPadding  = 4
)

// ErrLogo wraps every reason an uploaded logo is refused; its message is
// written for the person uploading.
var ErrLogo = errors.New("logo refused")

type logoError struct{ msg string }

func (e logoError) Error() string { return e.msg }
func (e logoError) Unwrap() error { return ErrLogo }

// Logo is a checked, ready-to-store logo.
type Logo struct {
	Data        []byte
	ContentType string // image/png or image/jpeg
	Ext         string // .png or .jpg
	Width       int
	Height      int
}

// PrepareLogo checks an uploaded logo by decoding it (never trusting the file
// name or declared type) and trims transparent borders from PNGs. Only PNG and
// JPEG are accepted: SVG can carry scripts.
func PrepareLogo(data []byte) (Logo, error) {
	if len(data) == 0 {
		return Logo{}, logoError{"The file is empty. Choose a PNG or JPEG image."}
	}
	if len(data) > MaxLogoBytes {
		return Logo{}, logoError{"The logo is larger than 5 MB. Export a smaller PNG or JPEG and try again."}
	}
	// Read the header first so a tiny file claiming huge dimensions is refused
	// before any pixels are allocated.
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Logo{}, logoError{"This file isn't a PNG or JPEG image. SVG and other formats aren't supported; export your logo as PNG (best for transparency) or JPEG."}
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > MaxLogoDimension || cfg.Height > MaxLogoDimension {
		return Logo{}, logoError{fmt.Sprintf("The logo is %d × %d pixels. Use an image at most %d pixels on each side.", cfg.Width, cfg.Height, MaxLogoDimension)}
	}
	if _, _, err := image.Decode(bytes.NewReader(data)); err != nil {
		return Logo{}, logoError{"The image is damaged and can't be read. Export it again and retry."}
	}
	switch format {
	case "png":
		trimmed, err := imageutil.TrimPNG(data, logoTrimPadding)
		if err != nil {
			return Logo{}, logoError{"The image is damaged and can't be read. Export it again and retry."}
		}
		c, _, err := image.DecodeConfig(bytes.NewReader(trimmed))
		if err != nil {
			return Logo{}, fmt.Errorf("trimmed logo: %w", err)
		}
		return Logo{Data: trimmed, ContentType: "image/png", Ext: ".png", Width: c.Width, Height: c.Height}, nil
	case "jpeg":
		return Logo{Data: data, ContentType: "image/jpeg", Ext: ".jpg", Width: cfg.Width, Height: cfg.Height}, nil
	}
	return Logo{}, logoError{"Only PNG and JPEG logos are supported."}
}
