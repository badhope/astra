package service

import "testing"

func TestSniffFileTypeUsesMimetypeLibrary(t *testing.T) {
	cases := []struct {
		name string
		data []byte
		want string
	}{
		{"pdf", []byte("%PDF-1.7\n1 0 obj\n"), "application/pdf"},
		{"png", []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0x0d}, "image/png"},
		{"webp", append([]byte("RIFF\x00\x00\x00\x00WEBPVP8 "), make([]byte, 16)...), "image/webp"},
		{"heic", []byte{0, 0, 0, 0x18, 'f', 't', 'y', 'p', 'h', 'e', 'i', 'c', 0, 0, 0, 0, 'm', 'i', 'f', '1', 'h', 'e', 'i', 'c'}, "image/heic"},
	}
	for _, tc := range cases {
		if got := sniffFileType(tc.data); got != tc.want {
			t.Errorf("%s: sniffFileType = %q, want %q", tc.name, got, tc.want)
		}
	}
	if got := sniffFileType(nil); got != "application/octet-stream" {
		t.Fatalf("empty sniff = %q", got)
	}
}

func TestMimeHelpersParseHeadersAndURL(t *testing.T) {
	if got := mimeTypeFromContentType("image/jpeg; charset=binary"); got != "image/jpeg" {
		t.Fatalf("content type = %q", got)
	}
	if got := mimeTypeFromContentType(""); got != "application/octet-stream" {
		t.Fatalf("empty content type = %q", got)
	}
	if got := mimeTypeFromContentDisposition(`attachment; filename="../报告.PNG"`); got != "image/png" {
		t.Fatalf("quoted filename = %q", got)
	}
	if got := mimeTypeFromContentDisposition("attachment; filename*=UTF-8''%E6%8A%A5%E5%91%8A.pdf"); got != "application/pdf" {
		t.Fatalf("rfc2231 filename = %q", got)
	}
	if got := mimeTypeFromContentDisposition("inline; filename=unknown.bin"); got != "application/octet-stream" {
		t.Fatalf("unknown filename = %q", got)
	}
	if got := guessMimeTypeFromURL("https://example.com/files/photo.WEBP?download=1"); got != "image/webp" {
		t.Fatalf("url ext = %q", got)
	}
	if got := guessMimeTypeFromURL("not a url"); got != "application/octet-stream" {
		t.Fatalf("bad url = %q", got)
	}
}
