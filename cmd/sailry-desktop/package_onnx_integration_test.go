//go:build integration && sailry_with_onnx && !sailry_no_onnx

package main

import (
	"os"
	"testing"

	"github.com/sailry/sailry-harness/internal/localmodels/onnx"
)

func TestPackagedOnnx(t *testing.T) {
	if os.Getenv("SAILRY_PACKAGE_PROBE") != "1" {
		t.Skip("run beside an opted-in package")
	}
	if err := onnx.Initialize(); err != nil {
		t.Errorf("onnxruntime: %v", err)
	}
}
