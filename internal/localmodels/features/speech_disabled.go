//go:build sailry_no_speech

package features

// Capture remains independent of the optional local inference engine.
const Capture = false
const Speech = Capture && ONNX
