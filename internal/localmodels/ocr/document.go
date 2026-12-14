package ocr

import "github.com/sailry/sailry-harness/internal/localmodels/pageimage"

const (
	MaxImagePixels = pageimage.MaxImagePixels
	MaxImageSide   = pageimage.MaxImageSide
)

var ErrImageSize = pageimage.ErrImageSize

func Supported(name string) bool       { return pageimage.Supported(name) }
func Decode(data []byte) (*RGB, error) { return pageimage.Decode(data) }
