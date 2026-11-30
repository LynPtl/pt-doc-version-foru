package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"pt-doc-version-foru/internal/diff"
	"pt-doc-version-foru/internal/render"
)

func TestPreviewDoesNotTouchWorktree(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "a.txt", "第一版内容")
	vs, err := a.Checkin([]string{"a.txt"}, "第一版")
	if err != nil {
		t.Fatal(err)
	}
	put(t, root, "a.txt", "第二版内容")
	if _, err := a.Checkin([]string{"a.txt"}, "第二版"); err != nil {
		t.Fatal(err)
	}

	pv, err := a.Preview("a.txt", vs[0].Hash)
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}
	if len(pv.Paragraphs) != 1 || pv.Paragraphs[0] != "第一版内容" {
		t.Fatalf("preview = %+v", pv)
	}
	if pv.Note != "第一版" || pv.Size == 0 {
		t.Fatalf("metadata missing: %+v", pv)
	}

	// 工作区仍是第二版，且没有产生新提交
	b, _ := os.ReadFile(filepath.Join(root, "a.txt"))
	if string(b) != "第二版内容" {
		t.Fatalf("worktree changed: %q", b)
	}
	log, _ := a.Log("a.txt")
	if len(log) != 2 {
		t.Fatalf("preview must not create a version, got %d", len(log))
	}
}

func TestPreviewAcceptsShortHash(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "a.txt", "内容")
	vs, _ := a.Checkin([]string{"a.txt"}, "初次")

	pv, err := a.Preview("a.txt", vs[0].Hash[:7])
	if err != nil {
		t.Fatalf("Preview with short hash: %v", err)
	}
	if pv.Version != vs[0].Hash {
		t.Fatalf("version not resolved: %q vs %q", pv.Version, vs[0].Hash)
	}
}

func TestPreviewUnsupportedType(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "scan.pdf", "%PDF-1.7")
	vs, _ := a.Checkin([]string{"scan.pdf"}, "扫描件")

	pv, err := a.Preview("scan.pdf", vs[0].Hash)
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}
	if !pv.Unsupported || len(pv.Paragraphs) != 0 || pv.Size == 0 {
		t.Fatalf("unexpected: %+v", pv)
	}
}

func TestSaveVersionWritesOutsideWorkspace(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "a.txt", "旧内容")
	vs, _ := a.Checkin([]string{"a.txt"}, "旧版")

	dest := filepath.Join(t.TempDir(), "另存", "a-旧版.txt")
	got, err := a.SaveVersion("a.txt", vs[0].Hash, dest)
	if err != nil {
		t.Fatalf("SaveVersion: %v", err)
	}
	b, _ := os.ReadFile(got)
	if string(b) != "旧内容" {
		t.Fatalf("content = %q", b)
	}
}

func TestSaveVersionRefusesInsideWorkspace(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "a.txt", "x")
	vs, _ := a.Checkin([]string{"a.txt"}, "初版")

	if _, err := a.SaveVersion("a.txt", vs[0].Hash, filepath.Join(root, "副本.txt")); err == nil {
		t.Fatal("must refuse saving inside the workspace")
	}
}

func TestDiffVersions(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "a.txt", "金额为35万元")
	v1, _ := a.Checkin([]string{"a.txt"}, "初版")
	put(t, root, "a.txt", "金额为38万元")
	v2, _ := a.Checkin([]string{"a.txt"}, "改金额")

	changes, err := a.DiffVersions("a.txt", v1[0].Hash, v2[0].Hash)
	if err != nil {
		t.Fatalf("DiffVersions: %v", err)
	}
	if len(changes) != 1 || changes[0].Kind != "modify" {
		t.Fatalf("changes = %+v", changes)
	}
	if !strings.Contains(changes[0].New, "38") {
		t.Fatalf("unexpected: %+v", changes[0])
	}
}

// 装了 LibreOffice 时：转出 PDF 并按内容哈希缓存，第二次不再转换。
func TestPDFVersionCaches(t *testing.T) {
	if _, ok := render.FindSoffice(); !ok {
		t.Skip("未安装 LibreOffice")
	}
	a, root := newApp(t, Options{})
	put(t, root, "a.txt", "第一版内容")
	vs, err := a.Checkin([]string{"a.txt"}, "初版")
	if err != nil {
		t.Fatal(err)
	}

	pdf, avail, err := a.PDFVersion("a.txt", vs[0].Hash)
	if err != nil {
		t.Fatalf("PDFVersion: %v", err)
	}
	if !avail || !strings.HasPrefix(string(pdf), "%PDF-") {
		t.Fatalf("avail=%v head=%q", avail, string(pdf[:min(5, len(pdf))]))
	}

	cacheDir := filepath.Join(root, ".docvault", "cache", "pdf")
	entries, _ := os.ReadDir(cacheDir)
	if len(entries) != 1 {
		t.Fatalf("want 1 cached pdf, got %d", len(entries))
	}

	// 再取一次应命中缓存（内容一致）
	again, _, err := a.PDFVersion("a.txt", vs[0].Hash)
	if err != nil || len(again) != len(pdf) {
		t.Fatalf("cache miss: %v", err)
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// 版本哈希不可变，同一对版本第二次比较必须直接读缓存，不再解压文档。
func TestDiffVersionsUsesDiskCache(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "a.txt", "第一版")
	v1, err := a.Checkin([]string{"a.txt"}, "第一版")
	if err != nil {
		t.Fatal(err)
	}
	put(t, root, "a.txt", "第二版改了一点")
	v2, err := a.Checkin([]string{"a.txt"}, "第二版")
	if err != nil {
		t.Fatal(err)
	}

	first, err := a.DiffVersions("a.txt", v1[0].Hash, v2[0].Hash)
	if err != nil || len(first) == 0 {
		t.Fatalf("first diff: %v %v", first, err)
	}
	cachePath := a.diffCachePath("a.txt", v1[0].Hash, v2[0].Hash)
	if _, err := os.Stat(cachePath); err != nil {
		t.Fatalf("缓存文件没写出来: %v", err)
	}

	// 投毒：第二个调用只能来自缓存，否则会重新算出真实差异。
	poison, _ := json.Marshal([]diff.Change{{Kind: diff.Added, New: "缓存命中"}})
	if err := os.WriteFile(cachePath, poison, 0o644); err != nil {
		t.Fatal(err)
	}
	second, err := a.DiffVersions("a.txt", v1[0].Hash, v2[0].Hash)
	if err != nil {
		t.Fatal(err)
	}
	if len(second) != 1 || second[0].New != "缓存命中" {
		t.Fatalf("第二次没有走缓存: %+v", second)
	}
}

// 引擎超时一次之后，短时间内不该让用户再等一遍。
func TestPDFFailureIsRemembered(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "a.txt", "内容")
	vs, err := a.Checkin([]string{"a.txt"}, "第一版")
	if err != nil {
		t.Fatal(err)
	}

	fake := filepath.Join(t.TempDir(), "soffice.exe")
	if err := os.WriteFile(fake, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DOCVAULT_SOFFICE", fake)

	old := convertToPDF
	calls := 0
	convertToPDF = func(soffice, name string, content []byte) ([]byte, error) {
		calls++
		return nil, render.ErrTimeout
	}
	defer func() { convertToPDF = old }()

	if _, avail, err := a.PDFVersion("a.txt", vs[0].Hash); err == nil || !avail {
		t.Fatalf("第一次应报超时：err=%v avail=%v", err, avail)
	}
	if calls != 1 {
		t.Fatalf("第一次调用次数 = %d", calls)
	}
	if !a.PDFBlocked() {
		t.Fatal("超时之后没有进入冷却")
	}

	_, _, err = a.PDFVersion("a.txt", vs[0].Hash)
	if err == nil || !strings.Contains(err.Error(), "不再重试") {
		t.Fatalf("冷却期内应直接拒绝：%v", err)
	}
	if calls != 1 {
		t.Fatalf("冷却期内又调用了转换，calls=%d", calls)
	}

	// 冷却过期后应该重新尝试
	past := strconv.FormatInt(time.Now().Add(-time.Minute).Unix(), 10)
	if err := os.WriteFile(a.pdfBlockFile(), []byte(past), 0o644); err != nil {
		t.Fatal(err)
	}
	if a.PDFBlocked() {
		t.Fatal("冷却过期了还显示 blocked")
	}
	_, _, _ = a.PDFVersion("a.txt", vs[0].Hash)
	if calls != 2 {
		t.Fatalf("冷却过期后应重试，calls=%d", calls)
	}
}
