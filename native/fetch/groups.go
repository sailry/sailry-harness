package main

import (
	"fmt"
	"strings"

	"github.com/sailry/sailry-harness/internal/buildprofile"
)

// assetGroups is shared by staging and sealing. Both use the same platform
// dependencies and host restrictions, regardless of which files are cached.
type assetGroups uint16

const (
	onnx assetGroups = 1 << iota
	speech
	llama
	helper
	python
	turso
	capture
	windowsCRT
)

func profileGroups(selection, omit string, host bool, goos string) (assetGroups, error) {
	if selection == "default" {
		plan, err := buildprofile.Resolve(omit, host)
		if err != nil {
			return 0, err
		}
		selection = strings.Join(plan.Groups, ",")
	} else if omit != "" {
		return 0, fmt.Errorf("choose either -omit or -groups")
	}
	return selectGroups(selection, host, goos)
}

func selectGroups(value string, host bool, goos string) (assetGroups, error) {
	var groups assetGroups
	switch value {
	case "all":
		groups = onnx | llama | helper | python | turso
		if !host {
			groups |= speech | capture
		}
	case "none":
		return 0, nil
	default:
		for part := range strings.SplitSeq(value, ",") {
			name := strings.TrimSpace(part)
			group := map[string]assetGroups{
				"onnx": onnx, "speech": speech, "llama": llama,
				"helper": helper, "python": python, "turso": turso, "capture": capture,
			}[name]
			if group == 0 {
				return 0, fmt.Errorf("unknown native group %q", name)
			}
			if host && group&(speech|capture) != 0 {
				return 0, fmt.Errorf("native group %q is unavailable with -host", name)
			}
			groups |= group
		}
	}
	if groups&speech != 0 {
		groups |= onnx
	}
	if goos == "windows" && groups&(turso|llama|capture|onnx) != 0 {
		groups |= windowsCRT
	}
	return groups, nil
}

func (run *stage) stageGroups(groups assetGroups, artifacts string) error {
	for _, step := range []struct {
		group assetGroups
		stage func() error
	}{
		{onnx, func() error { return run.onnx(groups&speech == 0) }},
		{llama, run.llama},
		{helper, run.helper},
		{python, run.python},
		{windowsCRT, func() error { return run.windowsCRT(artifacts) }},
		{turso, func() error { return run.built(tursoLibrary(run.goos), "sh native/turso/build.sh", artifacts) }},
		{capture, func() error {
			return run.built(captureLibrary(run.goos), "sh native/capture/build.sh, on Windows see native/capture/README.md", artifacts)
		}},
	} {
		if groups&step.group != 0 {
			if err := step.stage(); err != nil {
				return err
			}
		}
	}
	return nil
}
