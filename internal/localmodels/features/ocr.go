//go:build !sailry_no_ocr

package features

// OCRAPI remains independent of the optional local inference engine.
const OCRAPI = true
const OCR = OCRAPI && ONNX
