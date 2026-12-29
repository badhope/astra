package common

import (
	"bytes"
	"math"
	"testing"

	ebml "github.com/at-wat/ebml-go"
	"github.com/at-wat/ebml-go/webm"
)

func TestGetWebMDurationFromInfo(t *testing.T) {
	var buf bytes.Buffer
	doc := struct {
		EBML    webm.EBMLHeader `ebml:"EBML"`
		Segment struct {
			Info webm.Info `ebml:"Info"`
		} `ebml:"Segment"`
	}{
		EBML: webm.EBMLHeader{
			EBMLVersion: 1, EBMLReadVersion: 1, EBMLMaxIDLength: 4,
			EBMLMaxSizeLength: 8, DocType: "webm", DocTypeVersion: 4, DocTypeReadVersion: 2,
		},
	}
	doc.Segment.Info.TimecodeScale = 1000000
	doc.Segment.Info.Duration = 4321.5
	if err := ebml.Marshal(&doc, &buf); err != nil {
		t.Fatalf("marshal fixture: %v", err)
	}
	got, err := GetAudioDuration(t.Context(), bytes.NewReader(buf.Bytes()), ".webm")
	if err != nil {
		t.Fatalf("GetAudioDuration(.webm): %v", err)
	}
	want := 4.3215
	if math.Abs(got-want) > 1e-6 {
		t.Fatalf("duration = %v, want %v", got, want)
	}
}

func TestGetWebMDurationRejectsNonWebM(t *testing.T) {
	if _, err := GetAudioDuration(t.Context(), bytes.NewReader([]byte("not a webm file")), ".webm"); err == nil {
		t.Fatalf("expected error for invalid webm")
	}
}
