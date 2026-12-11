package model

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/sailry/sailry-harness/internal/node/providers"
)

const moduleRasterBytes = 32 << 20

type mediaRaster struct {
	data          []byte
	format        string
	width, height int
	image         image.Image
}

func readMediaRaster(ctx context.Context, path string) (mediaRaster, error) {
	invalid := &Failure{Kind: InvalidRequest, Message: "expected a bounded local PNG or JPEG input"}
	if !filepath.IsAbs(path) {
		return mediaRaster{}, invalid
	}
	f, err := os.Open(path)
	if err != nil {
		return mediaRaster{}, invalid
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() < 1 || st.Size() > moduleRasterBytes {
		return mediaRaster{}, invalid
	}
	data, err := bounded(ctx, f, moduleRasterBytes)
	if err != nil {
		return mediaRaster{}, err
	}
	c, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || c.Width < 1 || c.Height < 1 || c.Width > (1<<24)/c.Height || (format != "png" && format != "jpeg") {
		return mediaRaster{}, invalid
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return mediaRaster{}, invalid
	}
	return mediaRaster{data: data, format: format, width: c.Width, height: c.Height, image: decoded}, nil
}

type mediaPart struct {
	field, name, contentType string
	data                     []byte
}

func (call *mediaCall) multipart(ctx context.Context, endpoint string, fields map[string]string, files ...mediaPart) (*http.Request, error) {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for name, value := range fields {
		if err := w.WriteField(name, value); err != nil {
			return nil, err
		}
	}
	for _, file := range files {
		header := make(textproto.MIMEHeader, 2)
		header.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": file.field, "filename": file.name}))
		header.Set("Content-Type", file.contentType)
		part, err := w.CreatePart(header)
		if err != nil {
			return nil, err
		}
		if _, err := part.Write(file.data); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	request, err := call.request(ctx, http.MethodPost, endpoint, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", w.FormDataContentType())
	request.Body, request.ContentLength = io.NopCloser(&body), int64(body.Len())
	return request, nil
}

// EditReferenceImage sends a reference and, for inpainting, a same-size mask.
// Input masks use white for the editable area. The provider uses transparent
// pixels for the editable area instead.
func EditReferenceImage(ctx context.Context, binding Binding, prompt, sourcePath, maskPath string) ([]byte, error) {
	source, err := readMediaRaster(ctx, sourcePath)
	if err != nil {
		return nil, err
	}
	parts := []mediaPart{{"image[]", "source." + source.format, "image/" + source.format, source.data}}
	if maskPath != "" {
		mask, err := readMediaRaster(ctx, maskPath)
		if err != nil {
			return nil, err
		}
		if mask.width != source.width || mask.height != source.height {
			return nil, &Failure{Kind: InvalidRequest, Message: "mask dimensions must match the reference"}
		}
		alpha := image.NewNRGBA(image.Rect(0, 0, mask.width, mask.height))
		for y := range mask.height {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			for x := range mask.width {
				shade := color.GrayModel.Convert(mask.image.At(x, y)).(color.Gray).Y
				alpha.Pix[y*alpha.Stride+x*4+3] = 255 - shade
			}
		}
		var data bytes.Buffer
		if err := png.Encode(&data, alpha); err != nil {
			return nil, err
		}
		if data.Len() > moduleRasterBytes {
			return nil, &Failure{Kind: InvalidRequest, Message: "encoded mask exceeds the size limit"}
		}
		parts = append(parts, mediaPart{"mask", "mask.png", "image/png", data.Bytes()})
	}
	call, err := newMediaCall(binding)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, mediaImageDeadline)
	defer cancel()
	req, err := call.multipart(ctx, "/images/edits", map[string]string{"model": call.config.Model, "prompt": prompt}, parts...)
	if err != nil {
		return nil, err
	}
	var result struct {
		Data []struct {
			Image string `json:"b64_json"`
		} `json:"data"`
	}
	if err := call.json(req, MaxMediaImageBytes*4/3+mediaJSONBytes, &result); err != nil {
		return nil, err
	}
	if len(result.Data) != 1 {
		return nil, &Failure{Kind: InvalidResponse, Message: "expected one edited image"}
	}
	data, err := decodeMedia(result.Data[0].Image, MaxMediaImageBytes)
	if err != nil {
		return nil, err
	}
	return pngImage(data)
}

// SubmitVideoReference records a single start frame using the OpenAI video
// upload contract. Other providers may support different frame or time limits.
func SubmitVideoReference(ctx context.Context, binding Binding, prompt, key, ratio string, durationMS int, path string) (string, error) {
	if key == "" || len(key) > 255 || strings.ContainsFunc(key, func(r rune) bool { return r < 33 || r > 126 }) {
		return "", &Failure{Kind: InvalidRequest, Message: "invalid video request key"}
	}
	frame, err := readMediaRaster(ctx, path)
	if err != nil {
		return "", err
	}
	managed := strings.TrimSpace(binding.Provider.ManagedSource) != ""
	size := "1280x720"
	if managed {
		switch strings.TrimSpace(ratio) {
		case "9:16":
			size = "720x1280"
		case "1:1":
			size = "1024x1024"
		default:
			size = "1280x720"
		}
		if durationMS <= 0 {
			durationMS = 5000
		}
		if durationMS < 1000 || durationMS > 15000 {
			return "", &Failure{Kind: InvalidRequest, Message: "reference video duration must be between 1 and 15 seconds"}
		}
	} else {
		if ratio == "9:16" && frame.width == 720 && frame.height == 1280 {
			size = "720x1280"
		} else if ratio != "16:9" || frame.width != 1280 || frame.height != 720 {
			return "", &Failure{Kind: InvalidRequest, Message: "start frame must match the 1280x720 or 720x1280 video canvas"}
		}
		if durationMS != 4000 && durationMS != 8000 && durationMS != 12000 {
			return "", &Failure{Kind: InvalidRequest, Message: "reference video duration must be 4, 8 or 12 seconds"}
		}
	}
	call, err := newMediaCall(binding)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, mediaVideoDeadline)
	defer cancel()
	fields := map[string]string{
		"model":   call.config.Model,
		"prompt":  prompt,
		"size":    size,
		"seconds": strconv.Itoa(max(1, (durationMS+500)/1000)),
	}
	if managed {
		fields["resolution"] = "720p"
		if r := strings.TrimSpace(ratio); r != "" {
			fields["aspect_ratio"] = r
		} else {
			fields["aspect_ratio"] = "16:9"
		}
	}
	req, err := call.multipart(ctx, "/videos", fields, mediaPart{"input_reference", "start." + frame.format, "image/" + frame.format, frame.data})
	if err != nil {
		return "", err
	}
	req.Header.Set("Idempotency-Key", key)
	var job videoJob
	if err := call.json(req, mediaJSONBytes, &job); err != nil {
		return "", err
	}
	if !providers.PathSegment(job.ID) {
		return "", &Failure{Kind: InvalidResponse, Message: "media provider returned an invalid video job"}
	}
	return job.ID, nil
}
