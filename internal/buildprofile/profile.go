// Package buildprofile resolves the full Node preset's optional implementations
// and native assets together. The standalone shell and loop need neither.
package buildprofile

import (
	"fmt"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/localmodels/features"
)

var optional = []string{
	"bot", "brief", "browser", "computer", "connectors", "decision", "device", "files",
	"hooks", "knowledge", "market", "media", "memory", "ocr", "onnx", "provider-status",
	"providers", "reminders", "remote", "runtime", "scheduled-tasks", "skills", "speech",
	"statistics", "teams", "terminal", "web-search",
}

type Plan struct {
	Enabled []string `json:"enabled"`
	Omitted []string `json:"omitted"`
	Tags    []string `json:"tags"`
	Groups  []string `json:"groups"`
	Host    bool     `json:"host"`
}

// Resolve accepts the empty default, all, or a comma-separated exclusion list.
// Stable ordering lets CI diff the plan between builds.
func Resolve(omit string, host bool) (Plan, error) {
	var p Plan
	p.Host = host
	disabled := make(map[string]bool)
	if omit != "" && omit != "all" {
		for name := range strings.SplitSeq(omit, ",") {
			name = strings.TrimSpace(name)
			if !slices.Contains(optional, name) {
				return Plan{}, fmt.Errorf("unknown optional module %q", name)
			}
			disabled[name] = true
		}
	}
	// OCR, speech and decisions are API capabilities even without local
	// engines. Excluding ONNX must not disable them or the microphone.
	if !features.Capture {
		disabled["speech"] = true
	}
	if !features.OCRAPI {
		disabled["ocr"] = true
	}
	if !features.DecisionAPI {
		disabled["decision"] = true
	}
	// Preserve explicit exclusions. Engines absent from the default build
	// need no negative tags, while a tagged inspector must reproduce its opt-ins.
	for _, name := range optional {
		if omit == "all" || disabled[name] {
			p.Tags = append(p.Tags, "sailry_no_"+strings.ReplaceAll(name, "-", "_"))
			p.Omitted = append(p.Omitted, name)
			continue
		}
		if name == "onnx" && !features.ONNX {
			p.Omitted = append(p.Omitted, name)
			continue
		}
		if name == "onnx" || name == "decision" && features.Decision {
			p.Tags = append(p.Tags, "sailry_with_"+name)
		}
		p.Enabled = append(p.Enabled, name)
	}
	p.Groups = []string{"python", "turso"}
	if slices.Contains(p.Enabled, "onnx") {
		p.Groups = append(p.Groups, "onnx")
	}
	if slices.Contains(p.Enabled, "computer") {
		p.Groups = append(p.Groups, "helper")
	}
	if features.Decision && slices.Contains(p.Enabled, "decision") {
		p.Groups = append(p.Groups, "llama")
	}
	if !host && slices.Contains(p.Enabled, "speech") {
		p.Groups = append(p.Groups, "capture")
		if slices.Contains(p.Enabled, "onnx") {
			p.Groups = append(p.Groups, "speech")
		}
	}
	slices.Sort(p.Groups)
	return p, nil
}
