package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPDFPreviewReturnsSourcePDF(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "scan.pdf", "%PDF-1.7\n")
	vs, err := a.Checkin([]string{"scan.pdf"}, "扫描件")
	if err != nil {
		t.Fatal(err)
	}
	data, available, err := a.PDFPreview("scan.pdf", vs[0].Hash)
	if err != nil || !available {
		t.Fatalf("PDFPreview: available=%v err=%v", available, err)
	}
	if string(data) != "%PDF-1.7\n" {
		t.Fatalf("pdf bytes = %q", data)
	}
}

func TestPDFPreviewWithoutOfficeFallsBack(t *testing.T) {
	t.Setenv("DOCVAULT_SOFFICE", filepath.Join(t.TempDir(), "missing-soffice.exe"))
	a, root := newApp(t, Options{})
	put(t, root, "a.docx", "not-a-real-docx")
	vs, err := a.Checkin([]string{"a.docx"}, "初版")
	if err != nil {
		t.Fatal(err)
	}
	data, available, err := a.PDFPreview("a.docx", vs[0].Hash)
	if err != nil {
		t.Fatalf("PDFPreview: %v", err)
	}
	if available || len(data) != 0 {
		t.Fatalf("expected unavailable, got available=%v len=%d", available, len(data))
	}
	if _, err := os.Stat(filepath.Join(root, ".docvault", "preview-cache")); !os.IsNotExist(err) {
		t.Fatalf("no cache should be written: %v", err)
	}
}
