package model

import (
	"context"
	"net/http"
	"strings"

	"github.com/sailry/sailry-harness/internal/node/providers"
)

type videoJob struct {
	ID     string       `json:"id"`
	Status string       `json:"status"`
	Usage  *mediaTokens `json:"usage"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (call *mediaCall) submitVideo(ctx context.Context, prompt, key string) (videoJob, error) {
	return call.submitVideoPayload(ctx, map[string]any{"model": call.config.Model, "prompt": prompt}, key)
}

func (call *mediaCall) submitVideoPayload(ctx context.Context, body map[string]any, key string) (videoJob, error) {
	req, err := call.request(ctx, http.MethodPost, "/videos", body)
	if err != nil {
		return videoJob{}, err
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	var result videoJob
	if err := call.json(req, mediaJSONBytes, &result); err != nil {
		return videoJob{}, err
	}
	if !providers.PathSegment(result.ID) {
		return videoJob{}, &Failure{Kind: InvalidResponse, Message: "media provider returned an invalid video job"}
	}
	return result, nil
}
func (call *mediaCall) readVideo(ctx context.Context, id string) (videoJob, error) {
	if !providers.PathSegment(id) {
		return videoJob{}, &Failure{Kind: InvalidResponse, Message: "invalid video job identifier"}
	}
	req, err := call.request(ctx, http.MethodGet, "/videos/"+id, nil)
	if err != nil {
		return videoJob{}, err
	}
	var result videoJob
	if err := call.json(req, mediaJSONBytes, &result); err != nil {
		return videoJob{}, err
	}
	if result.ID != "" && result.ID != id {
		return videoJob{}, &Failure{Kind: InvalidResponse, Message: "video job identity changed"}
	}
	return result, nil
}
func (call *mediaCall) downloadVideo(ctx context.Context, id string) ([]byte, error) {
	if !providers.PathSegment(id) {
		return nil, &Failure{Kind: InvalidResponse, Message: "invalid video job identifier"}
	}
	req, err := call.request(ctx, http.MethodGet, "/videos/"+id+"/content", nil)
	if err != nil {
		return nil, err
	}
	resp, err := call.send(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := bounded(ctx, resp.Body, MaxMediaVideoBytes)
	if err != nil {
		return nil, err
	}
	if len(data) < 12 || string(data[4:8]) != "ftyp" {
		return nil, &Failure{Kind: InvalidResponse, Message: "media provider returned a video that is not MP4"}
	}
	return data, nil
}

func validateVideoKey(key string) error {
	if key == "" || len(key) > 255 || strings.ContainsFunc(key, func(r rune) bool { return r < 33 || r > 126 }) {
		return &Failure{Kind: InvalidRequest, Message: "invalid video request key"}
	}
	return nil
}

func validManagedVideoRatio(ratio string) bool {
	switch ratio {
	case "16:9", "9:16", "1:1", "4:3", "3:4", "21:9":
		return true
	default:
		return false
	}
}

// SubmitVideoJob returns as soon as the provider accepts the request. Callers
// persist the ID before querying status or downloading content.
func SubmitVideoJob(ctx context.Context, binding Binding, prompt, key string) (string, error) {
	if err := validateVideoKey(key); err != nil {
		return "", err
	}
	call, err := newMediaCall(binding)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, mediaVideoDeadline)
	defer cancel()
	job, err := call.submitVideo(ctx, prompt, key)
	return job.ID, err
}

// SubmitVideoJobWithOptions submits a text-to-video job carrying duration,
// aspect ratio, and resolution options. Managed cloud providers also receive
// default seconds and resolution ("720p") so OpenAI-compatible managed gateways
// accept the submission directly.
func SubmitVideoJobWithOptions(ctx context.Context, binding Binding, prompt, key, ratio string, durationMS int, resolution string) (string, error) {
	if err := validateVideoKey(key); err != nil {
		return "", err
	}
	if durationMS < 0 {
		return "", &Failure{Kind: InvalidRequest, Message: "invalid video duration"}
	}
	managed := strings.TrimSpace(binding.Provider.ManagedSource) != ""
	if durationMS > 0 {
		if managed {
			if durationMS < 1000 || durationMS > 15000 {
				return "", &Failure{Kind: InvalidRequest, Message: "video duration must be between 1 and 15 seconds"}
			}
		} else if durationMS != 4000 && durationMS != 8000 && durationMS != 12000 {
			return "", &Failure{Kind: InvalidRequest, Message: "video duration must be 4, 8 or 12 seconds"}
		}
	}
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
	r := strings.TrimSpace(ratio)
	if r == "" && managed {
		r = "16:9"
	}
	if r != "" && !validManagedVideoRatio(r) {
		return "", &Failure{Kind: InvalidRequest, Message: "unsupported video aspect ratio"}
	}
	call, err := newMediaCall(binding)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, mediaVideoDeadline)
	defer cancel()
	body := map[string]any{
		"model":  call.config.Model,
		"prompt": prompt,
	}
	if durationMS > 0 {
		sec := max(1, (durationMS+500)/1000)
		body["seconds"] = sec
	} else if managed {
		body["seconds"] = 5
	}
	if managed {
		if res != "" {
			body["resolution"] = res
		}
		if r != "" {
			body["aspect_ratio"] = r
		}
	}
	if r != "" {
		if sz := videoSizeForRatioAndResolution(r, res); sz != "" {
			body["size"] = sz
		}
	}
	job, err := call.submitVideoPayload(ctx, body, key)
	return job.ID, err
}

func videoSizeForRatioAndResolution(ratio, resolution string) string {
	switch resolution {
	case "1080p":
		switch ratio {
		case "16:9":
			return "1920x1080"
		case "9:16":
			return "1080x1920"
		case "1:1":
			return "1080x1080"
		case "4:3":
			return "1440x1080"
		case "3:4":
			return "1080x1440"
		case "21:9":
			return "2520x1080"
		}
	case "480p":
		switch ratio {
		case "16:9":
			return "854x480"
		case "9:16":
			return "480x854"
		case "1:1":
			return "480x480"
		case "4:3":
			return "640x480"
		case "3:4":
			return "480x640"
		case "21:9":
			return "1120x480"
		}
	}
	switch ratio {
	case "16:9":
		return "1280x720"
	case "9:16":
		return "720x1280"
	case "1:1":
		return "1024x1024"
	case "4:3":
		return "1024x768"
	case "3:4":
		return "768x1024"
	case "21:9":
		return "1344x576"
	default:
		return ""
	}
}
func ReadVideoJob(ctx context.Context, binding Binding, id string) (string, error) {
	call, err := newMediaCall(binding)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, mediaVideoDeadline)
	defer cancel()
	job, err := call.readVideo(ctx, id)
	return job.Status, err
}
func DownloadVideoJob(ctx context.Context, binding Binding, id string) ([]byte, error) {
	call, err := newMediaCall(binding)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, mediaVideoDeadline)
	defer cancel()
	return call.downloadVideo(ctx, id)
}
