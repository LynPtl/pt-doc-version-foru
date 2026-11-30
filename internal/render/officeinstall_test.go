package render

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestPickVersionsSortsDescending(t *testing.T) {
	html := `<a href="25.8.7/">25.8.7/</a><a href="26.8.3/">26.8.3/</a><a href="26.2.7/">26.2.7/</a><a href="../">../</a>`
	got := pickVersions(html)
	if len(got) != 3 {
		t.Fatalf("got %v", got)
	}
	if got[0] != "26.8.3" || got[1] != "26.2.7" || got[2] != "25.8.7" {
		t.Fatalf("order = %v", got)
	}
}

func TestLatestMirrorVersionUsesListing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<a href="26.8.3/">26.8.3/</a><a href="25.8.7/">25.8.7/</a>`))
	}))
	defer srv.Close()

	old := mirrors
	mirrors = []struct {
		Name string
		Base string
	}{{"test", srv.URL}}
	defer func() { mirrors = old }()

	v, err := LatestMirrorVersion(context.Background(), srv.Client())
	if err != nil {
		t.Fatalf("LatestMirrorVersion: %v", err)
	}
	if v != "26.8.3" {
		t.Fatalf("version = %q", v)
	}
}

func TestDownloadReportsProgressAndVerifiesSize(t *testing.T) {
	payload := make([]byte, 300*1024)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "307200")
		w.Write(payload)
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "x.msi")
	var calls int
	n, err := Download(context.Background(), srv.Client(), srv.URL, dest, func(done, total int64) {
		calls++
	})
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	if n != int64(len(payload)) {
		t.Fatalf("bytes = %d", n)
	}
	if calls == 0 {
		t.Fatal("progress never called")
	}
	st, err := os.Stat(dest)
	if err != nil || st.Size() != int64(len(payload)) {
		t.Fatalf("file size mismatch: %v", err)
	}
}

func TestMSIURLFormat(t *testing.T) {
	got := MSIURL("https://mirrors.tuna.tsinghua.edu.cn/libreoffice/libreoffice/stable", "26.8.3")
	want := "https://mirrors.tuna.tsinghua.edu.cn/libreoffice/libreoffice/stable/26.8.3/win/x86_64/LibreOffice_26.8.3_Win_x86-64.msi"
	if got != want {
		t.Fatalf("got %s", got)
	}
}

func TestMirrorCandidatesOrder(t *testing.T) {
	got := MirrorCandidates("26.8.3")
	if len(got) != 2 || !contains(got[0], "tuna") || !contains(got[1], "ustc") {
		t.Fatalf("candidates = %v", got)
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 || indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
