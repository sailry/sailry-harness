package audiowire

import (
	"encoding/binary"
	"math"
	"testing"
)

func TestWAV(t *testing.T) {
	clip := WAV([]float32{-1, 0, 0.5, 1, float32(math.NaN())})
	if len(clip) != 54 || string(clip[:4]) != "RIFF" || string(clip[8:12]) != "WAVE" || binary.LittleEndian.Uint32(clip[24:28]) != 16000 || binary.LittleEndian.Uint16(clip[22:24]) != 1 || binary.LittleEndian.Uint16(clip[34:36]) != 16 {
		t.Fatal("not mono PCM16 WAV")
	}
	for i, want := range []int16{-32767, 0, 16383, 32767, 0} {
		if got := int16(binary.LittleEndian.Uint16(clip[44+2*i:])); got != want {
			t.Fatalf("sample %d = %d, want %d", i, got, want)
		}
	}
}
