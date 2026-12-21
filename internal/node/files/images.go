package files

import (
	"bytes"
	"context"
	"encoding/binary"
	"github.com/MoeForge/moego/base64"
	"github.com/sailry/sailry-harness/internal/core"
	"github.com/sailry/sailry-harness/internal/node/imagecheck"
	"github.com/sailry/sailry-harness/internal/protocol"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	"image/png"
)

func ReadImage(ctx context.Context, f *core.Files, path string) (protocol.FileImage, error) {
	out := protocol.DefaultFileImage()
	out.Path = path
	handle, e := f.Open(path)
	if e != nil {
		return out, e
	}
	defer handle.Close()
	before, e := handle.Stat()
	if e != nil {
		return out, e
	}
	data, e := readBounded(ctx, handle, protocol.MAX_IMAGE_BYTES)
	if e != nil {
		return out, e
	}
	after, e := handle.Stat()
	if e != nil {
		return out, e
	}
	if before.Size() != after.Size() || before.ModTime() != after.ModTime() || int64(len(data)) != before.Size() {
		return out, conflict("file changed during inspection")
	}
	out.Revision = revision(data)
	source, sent, encoded, e := PrepareImage(data)
	if e != nil {
		return out, e
	}
	out.Source, out.Sent = source, sent
	mime := source.MimeType
	if sent != nil {
		mime = sent.MimeType
	}
	out.InlineData = []protocol.InlineImage{{MimeType: mime, Data: base64.StdEncoding.EncodeToString(encoded)}}
	return out, nil
}

// MaxCaptureBytes is the largest screenshot a tool may hand to PrepareCapture.
const MaxCaptureBytes = 20 * 1024 * 1024

// sentImageBytes is the largest image sent to a model or a conversation.
const sentImageBytes = 1024 * 1024

// pngPreferMaxBytes is the threshold above which an opaque re-encoded image
// compares JPEG against lossless PNG so screenshots with wallpapers or photos
// do not inflate 5-10x when resized.
const pngPreferMaxBytes = 192 * 1024

// PrepareImage bounds an image a user or a file supplies. It returns the
// source facts, the facts of the reduced image when one was made, and the
// bytes to send.
func PrepareImage(data []byte) (protocol.ImageFacts, *protocol.ImageFacts, []byte, error) {
	if len(data) > protocol.MAX_IMAGE_BYTES {
		return protocol.ImageFacts{}, nil, nil, invalid("image exceeds the inspection limit")
	}
	return prepareImage(data)
}

// PrepareCapture bounds a screenshot a tool produced. A capture is taken at
// the size of its subject, so it is accepted up to MaxCaptureBytes and reduced
// like any other image instead of being refused.
func PrepareCapture(data []byte) (protocol.ImageFacts, *protocol.ImageFacts, []byte, error) {
	if len(data) > MaxCaptureBytes {
		return protocol.ImageFacts{}, nil, nil, invalid("capture exceeds 20 MiB")
	}
	return prepareImage(data)
}

func prepareImage(data []byte) (protocol.ImageFacts, *protocol.ImageFacts, []byte, error) {
	var facts protocol.ImageFacts
	config, format, e := image.DecodeConfig(bytes.NewReader(data))
	if e != nil {
		return facts, nil, nil, invalid("image could not be decoded")
	}
	if format != "png" && format != "jpeg" && format != "gif" && format != "webp" && format != "bmp" {
		return facts, nil, nil, invalid("image format is not supported")
	}
	if config.Width <= 0 || config.Height <= 0 || uint64(config.Width)*uint64(config.Height) > 256*1024*1024/4 {
		return facts, nil, nil, invalid("image dimensions exceed the decoding limit")
	}
	mime := "image/" + format
	if format == "jpeg" {
		mime = "image/jpeg"
	}
	facts = protocol.ImageFacts{MimeType: mime, Width: uint32(config.Width), Height: uint32(config.Height), Size: uint64(len(data))}
	accepted := format == "png" || format == "jpeg"
	if format == "gif" {
		animated, e := animatedGIF(data)
		if e != nil {
			return facts, nil, nil, invalid("image could not be decoded")
		}
		accepted = !animated
	}
	if format == "webp" {
		accepted = !animatedWebP(data)
	}
	orientation := jpegOrientation(data)
	// A valid header does not guarantee decodable pixel data. Check even
	// pass-through images before they can become durable tool results.
	if accepted && config.Width <= protocol.MAX_IMAGE_SIDE && config.Height <= protocol.MAX_IMAGE_SIDE && len(data) <= sentImageBytes {
		if imagecheck.Invalid(mime, data) {
			return facts, nil, nil, invalid("image could not be decoded")
		}
		return facts, nil, data, nil
	}
	decoded, _, e := image.Decode(bytes.NewReader(data))
	if e != nil {
		return facts, nil, nil, invalid("image could not be decoded")
	}
	decoded = orientImage(decoded, orientation)
	bounds := decoded.Bounds()
	// The longest side shrinks by a quarter while the encoding does not fit.
	longest := max(bounds.Dx(), bounds.Dy())
	for side := min(longest, protocol.MAX_IMAGE_SIDE); ; side = side * 3 / 4 {
		if side < minimumImageSide && side < min(longest, protocol.MAX_IMAGE_SIDE) {
			break
		}
		scale := float64(side) / float64(longest)
		w, h := max(1, int(float64(bounds.Dx())*scale)), max(1, int(float64(bounds.Dy())*scale))
		resized := image.NewNRGBA(image.Rect(0, 0, w, h))
		scalePrepared(resized, decoded)
		mime, encoded, e := encodePreparedImage(resized, format)
		if e != nil {
			return facts, nil, nil, invalid("image could not be encoded")
		}
		if len(encoded) <= sentImageBytes {
			sent := &protocol.ImageFacts{MimeType: mime, Width: uint32(w), Height: uint32(h), Size: uint64(len(encoded))}
			return facts, sent, encoded, nil
		}
	}
	return facts, nil, nil, invalid("image cannot be reduced below the model input limit")
}

// EncodePreparedImage scales source to fit the model image bounds and encodes
// it cleanly, preferring compact JPEG for opaque images when lossless PNG
// would bloat.
func EncodePreparedImage(source image.Image) (string, []byte, uint32, uint32, error) {
	bounds := source.Bounds()
	if bounds.Dx() <= 0 || bounds.Dy() <= 0 {
		return "", nil, 0, 0, invalid("image dimensions are invalid")
	}
	longest := max(bounds.Dx(), bounds.Dy())
	for side := min(longest, protocol.MAX_IMAGE_SIDE); ; side = side * 3 / 4 {
		if side < minimumImageSide && side < min(longest, protocol.MAX_IMAGE_SIDE) {
			break
		}
		scale := float64(side) / float64(longest)
		w, h := max(1, int(float64(bounds.Dx())*scale)), max(1, int(float64(bounds.Dy())*scale))
		resized := image.NewNRGBA(image.Rect(0, 0, w, h))
		if w == bounds.Dx() && h == bounds.Dy() {
			draw.Draw(resized, resized.Bounds(), source, bounds.Min, draw.Src)
		} else {
			scalePrepared(resized, source)
		}
		mime, encoded, err := encodePreparedImage(resized, "png")
		if err != nil {
			return "", nil, 0, 0, invalid("image could not be encoded")
		}
		if len(encoded) <= sentImageBytes {
			return mime, encoded, uint32(w), uint32(h), nil
		}
	}
	return "", nil, 0, 0, invalid("image cannot be reduced below the model input limit")
}

func encodePreparedImage(resized *image.NRGBA, format string) (string, []byte, error) {
	encodeJPEG := func(isOpaque bool) ([]byte, error) {
		var buf bytes.Buffer
		// Opaque NRGBA already has identical premultiplied bytes. JPEG
		// encoding only reads the source, so no second frame is needed.
		opaque := &image.RGBA{Pix: resized.Pix, Stride: resized.Stride, Rect: resized.Rect}
		if !isOpaque {
			opaque = image.NewRGBA(resized.Bounds())
			draw.Draw(opaque, opaque.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
			draw.Draw(opaque, opaque.Bounds(), resized, image.Point{}, draw.Over)
		}
		if err := jpeg.Encode(&buf, opaque, &jpeg.Options{Quality: 85}); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	}
	if format == "jpeg" {
		data, err := encodeJPEG(resized.Opaque())
		return "image/jpeg", data, err
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, resized); err != nil {
		return "", nil, err
	}
	if format == "webp" || pngBuf.Len() > pngPreferMaxBytes {
		isOpaque := resized.Opaque()
		if !isOpaque && pngBuf.Len() <= sentImageBytes {
			return "image/png", pngBuf.Bytes(), nil
		}
		if jpegData, err := encodeJPEG(isOpaque); err == nil {
			if pngBuf.Len() > sentImageBytes || len(jpegData)*100 <= pngBuf.Len()*85 {
				return "image/jpeg", jpegData, nil
			}
		}
	}
	return "image/png", pngBuf.Bytes(), nil
}

// minimumImageSide is where reduction stops: a smaller image is not legible.
const minimumImageSide = 320

// EXIF orientation is a single TIFF tag. Other metadata is left untouched.
func jpegOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xff || data[1] != 0xd8 {
		return 1
	}
	for offset := 2; offset+4 <= len(data); {
		if data[offset] != 0xff {
			return 1
		}
		marker := data[offset+1]
		offset += 2
		if marker == 0xda || marker == 0xd9 {
			return 1
		}
		length := int(binary.BigEndian.Uint16(data[offset : offset+2]))
		if length < 2 || offset+length > len(data) {
			return 1
		}
		segment := data[offset+2 : offset+length]
		offset += length
		if marker != 0xe1 || !bytes.HasPrefix(segment, []byte("Exif\x00\x00")) {
			continue
		}
		tiff := segment[6:]
		if len(tiff) < 8 {
			return 1
		}
		var order binary.ByteOrder = binary.LittleEndian
		if string(tiff[:2]) == "MM" {
			order = binary.BigEndian
		} else if string(tiff[:2]) != "II" {
			return 1
		}
		index := uint64(order.Uint32(tiff[4:8]))
		if index+2 > uint64(len(tiff)) {
			return 1
		}
		count := uint64(order.Uint16(tiff[index : index+2]))
		for i := uint64(0); i < count; i++ {
			at := index + 2 + i*12
			if at+12 > uint64(len(tiff)) {
				return 1
			}
			entry := tiff[at : at+12]
			if order.Uint16(entry[:2]) == 0x112 && order.Uint16(entry[2:4]) == 3 && order.Uint32(entry[4:8]) == 1 {
				value := int(order.Uint16(entry[8:10]))
				if value >= 1 && value <= 8 {
					return value
				}
			}
		}
	}
	return 1
}
func orientImage(source image.Image, orientation int) image.Image {
	if orientation <= 1 || orientation > 8 {
		return source
	}
	b := source.Bounds()
	w, h := b.Dx(), b.Dy()
	nw, nh := w, h
	if orientation >= 5 {
		nw, nh = h, w
	}
	target := image.NewNRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < nh; y++ {
		for x := 0; x < nw; x++ {
			sx, sy := x, y
			switch orientation {
			case 2:
				sx = w - 1 - x
			case 3:
				sx, sy = w-1-x, h-1-y
			case 4:
				sy = h - 1 - y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, h-1-x
			case 7:
				sx, sy = w-1-y, h-1-x
			case 8:
				sx, sy = w-1-y, x
			}
			target.Set(x, y, source.At(b.Min.X+sx, b.Min.Y+sy))
		}
	}
	return target
}
