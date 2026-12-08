package service

import (
	"os"
	"testing"

	"github.com/sailry/sailry-harness/internal/turso"
)

func TestMain(m *testing.M) {
	turso.EnableTestFastSync()
	os.Exit(m.Run())
}
