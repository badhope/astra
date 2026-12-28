package common

import (
	"bytes"
	"testing"
)

func buildADTSFrame(payloadLen int, srIndex byte) []byte {
	frameLen := 7 + payloadLen
	b := make([]byte, frameLen)
	b[0] = 0xFF
	b[1] = 0xF1 // MPEG-4, layer 0, no CRC
	b[2] = srIndex << 2
	b[3] = 0x40 // 2 channels
	b[4] = byte((frameLen >> 11) & 0x03)
	b[5] = byte((frameLen >> 3) & 0xFF)
	b[6] = byte((frameLen&0x07)<<5) | 0x1F
	return b
}

func TestGetAACDurationStreamsADTSFrames(t *testing.T) {
	var buf bytes.Buffer
	buf.WriteString("ID3\x04\x00\x00\x00\x00\x00\x00") // ID3 header without valid ADTS sync
	for i := 0; i < 10; i++ {
		buf.Write(buildADTSFrame(3, 4)) // 44100 Hz
	}
	d, err := GetAudioDuration(t.Context(), bytes.NewReader(buf.Bytes()), ".aac")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := float64(10*1024) / 44100
	if diff := d - want; diff < -1e-6 || diff > 1e-6 {
		t.Fatalf("duration=%v want=%v", d, want)
	}
}

func TestGetAACDurationRejectsNonADTS(t *testing.T) {
	_, err := GetAudioDuration(t.Context(), bytes.NewReader([]byte("not an aac file")), ".aac")
	if err == nil {
		t.Fatal("expected error for non-ADTS input")
	}
}
