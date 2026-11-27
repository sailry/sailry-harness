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
	req, err := call.request(ctx, http.MethodPost, "/videos", map[string]any{"model": call.config.Model, "prompt": prompt})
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

// SubmitVideoJob returns as soon as the provider accepts the request. Callers
// persist the ID before querying status or downloading content.
func SubmitVideoJob(ctx context.Context, binding Binding, prompt, key string) (string, error) {
	if key == "" || len(key) > 255 || strings.ContainsFunc(key, func(r rune) bool { return r < 33 || r > 126 }) {
		return "", &Failure{Kind: InvalidResponse, Message: "invalid video request key"}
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
