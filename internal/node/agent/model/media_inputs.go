package model

import (
	"bytes"
	"context"
	"fmt"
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
	return EditReferenceImagesWithOptions(ctx, binding, prompt, []string{sourcePath}, maskPath, "", 0, 0)
}

// EditReferenceImagesWithOptions sends one or more reference images, an optional
// mask, and optional target aspect ratio / dimensions to /images/edits.
func EditReferenceImagesWithOptions(ctx context.Context, binding Binding, prompt string, imagePaths []string, maskPath, ratio string, width, height int) ([]byte, error) {
	if len(imagePaths) == 0 || len(imagePaths) > 8 {
		return nil, &Failure{Kind: InvalidRequest, Message: "between 1 and 8 reference images are required"}
	}
	if width < 0 || height < 0 || (width == 0) != (height == 0) {
		return nil, &Failure{Kind: InvalidRequest, Message: "image width and height must both be positive"}
	}
	var parts []mediaPart
	var primaryWidth, primaryHeight int
	for i, p := range imagePaths {
		img, err := readMediaRaster(ctx, p)
		if err != nil {
			return nil, err
		}
		if i == 0 {
			primaryWidth, primaryHeight = img.width, img.height
		}
		fname := "source." + img.format
		if len(imagePaths) > 1 {
			fname = fmt.Sprintf("image-%d.%s", i+1, img.format)
		}
		parts = append(parts, mediaPart{"image[]", fname, "image/" + img.format, img.data})
	}
	if maskPath != "" {
		mask, err := readMediaRaster(ctx, maskPath)
		if err != nil {
			return nil, err
		}
		if mask.width != primaryWidth || mask.height != primaryHeight {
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
	fields := map[string]string{"model": call.config.Model, "prompt": prompt}
	if width > 0 && height > 0 {
		fields["size"] = fmt.Sprintf("%dx%d", width, height)
	}
	if strings.TrimSpace(binding.Provider.ManagedSource) != "" {
		if r := strings.TrimSpace(ratio); r != "" {
			fields["aspect_ratio"] = r
		}
	}
	req, err := call.multipart(ctx, "/images/edits", fields, parts...)
	if err != nil {
		return nil, err
	}
	var result struct {
		Data []struct {
			Image string `json:"b64_json"`
			URL   string `json:"url"`
		} `json:"data"`
	}
	if err := call.json(req, MaxMediaImageBytes*4/3+mediaJSONBytes, &result); err != nil {
		return nil, err
	}
	if len(result.Data) == 0 {
		return nil, &Failure{Kind: InvalidResponse, Message: "expected one edited image"}
	}
	var data []byte
	if result.Data[0].Image != "" {
		data, err = decodeMedia(result.Data[0].Image, MaxMediaImageBytes)
	} else if result.Data[0].URL != "" {
		data, err = call.download(ctx, result.Data[0].URL, MaxMediaImageBytes)
	} else {
		return nil, &Failure{Kind: InvalidResponse, Message: "expected one edited image"}
	}
	if err != nil {
		return nil, err
	}
	return pngImage(data)
}

// SubmitVideoReference records a single start frame using the OpenAI video
// upload contract. Other providers may support different frame or time limits.
func SubmitVideoReference(ctx context.Context, binding Binding, prompt, key, ratio string, durationMS int, path string) (string, error) {
	return SubmitVideoReferenceWithOptions(ctx, binding, prompt, key, ratio, durationMS, "", path, "")
}

// SubmitVideoReferenceWithOptions submits a frame-guided video job supporting
// start frame, optional end frame (last_frame), and target resolution.
func SubmitVideoReferenceWithOptions(ctx context.Context, binding Binding, prompt, key, ratio string, durationMS int, resolution, path, endPath string) (string, error) {
	if err := validateVideoKey(key); err != nil {
		return "", err
	}
	if durationMS < 0 {
		return "", &Failure{Kind: InvalidRequest, Message: "invalid video duration"}
	}
	frame, err := readMediaRaster(ctx, path)
	if err != nil {
		return "", err
	}
	managed := strings.TrimSpace(binding.Provider.ManagedSource) != ""
	res := strings.ToLower(strings.TrimSpace(resolution))
	if res == "" && managed {
		res = "720p"
	}
	if res != "" && res != "480p" && res != "720p" && res != "1080p" {
		return "", &Failure{Kind: InvalidRequest, Message: "unsupported video resolution"}
	}
	if !managed && res != "" && res != "720p" {
		return "", &Failure{Kind: InvalidRequest, Message: "unsupported video resolution"}
	}
	trimmedEnd := strings.TrimSpace(endPath)
	if !managed && trimmedEnd != "" {
		return "", &Failure{Kind: InvalidRequest, Message: "end frame is not supported by this video provider"}
	}
	size := "1280x720"
	if managed {
		r := strings.TrimSpace(ratio)
		if r == "" {
			r = "16:9"
		}
		if !validManagedVideoRatio(r) {
			return "", &Failure{Kind: InvalidRequest, Message: "unsupported video aspect ratio"}
		}
		if sz := videoSizeForRatioAndResolution(r, res); sz != "" {
			size = sz
		}
		if durationMS == 0 {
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
	parts := []mediaPart{{"input_reference", "start." + frame.format, "image/" + frame.format, frame.data}}
	if trimmedEnd != "" {
		endFrame, err := readMediaRaster(ctx, trimmedEnd)
		if err != nil {
			return "", err
		}
		parts = append(parts, mediaPart{"last_frame", "end." + endFrame.format, "image/" + endFrame.format, endFrame.data})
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
		if res != "" {
			fields["resolution"] = res
		}
		if r := strings.TrimSpace(ratio); r != "" {
			fields["aspect_ratio"] = r
		} else {
			fields["aspect_ratio"] = "16:9"
		}
	}
	req, err := call.multipart(ctx, "/videos", fields, parts...)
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
