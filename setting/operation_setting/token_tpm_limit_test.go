package operation_setting

import "testing"

func TestParseTokenTPMWindowLimit(t *testing.T) {
	ResetTokenTPMWindowLimit()
	if err := ParseTokenTPMWindowLimit("120000"); err != nil || TokenTPMWindowLimit != 120000 {
		t.Fatalf("parse failed: %v %d", err, TokenTPMWindowLimit)
	}
	if err := ParseTokenTPMWindowLimit("-1"); err == nil {
		t.Fatal("negative should fail")
	}
	ResetTokenTPMWindowLimit()
	if TokenTPMWindowLimit != 0 {
		t.Fatal("reset failed")
	}
}
