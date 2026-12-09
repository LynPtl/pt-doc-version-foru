package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImportNewFileAppendsExtension(t *testing.T) {
	a, root := newApp(t, Options{})

	res, err := a.ImportFile("导入/采购合同", []byte("合同正文"), "采购合同.docx", "new")
	if err != nil {
		t.Fatalf("ImportFile: %v", err)
	}
	if res.Path != "导入/采购合同.docx" {
		t.Fatalf("path = %q, want 导入/采购合同.docx", res.Path)
	}
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(res.Path)))
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "合同正文" {
		t.Fatalf("content = %q", b)
	}
	// 导入只写工作区，不提交；用户确认后还要走 checkin。
	if vs, err := a.Log(res.Path); err != nil || len(vs) != 0 {
		t.Fatalf("import must not create a version: %v %v", vs, err)
	}
}

func TestImportReplaceBacksUpOriginal(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "合同.docx", "v1")
	if _, err := a.Checkin([]string{"合同.docx"}, "初版"); err != nil {
		t.Fatal(err)
	}

	res, err := a.ImportFile("合同.docx", []byte("v2"), "同事稿.docx", "replace")
	if err != nil {
		t.Fatalf("ImportFile: %v", err)
	}
	if !res.Replaced || res.Backup == "" {
		t.Fatalf("expected replace + backup, got %+v", res)
	}
	b, _ := os.ReadFile(filepath.Join(root, "合同.docx"))
	if string(b) != "v2" {
		t.Fatalf("content = %q", b)
	}
	backup, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(res.Backup)))
	if err != nil {
		t.Fatalf("read backup: %v", err)
	}
	if string(backup) != "v1" {
		t.Fatalf("backup content = %q", backup)
	}
	vs, err := a.Log("合同.docx")
	if err != nil || len(vs) != 1 {
		t.Fatalf("import must not add a version: %v %v", vs, err)
	}
}

func TestImportRejectsUnsafeTargets(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "合同.docx", "v1")
	if _, err := a.Checkin([]string{"合同.docx"}, "初版"); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name   string
		target string
		mode   string
	}{
		{"outside", "../逃逸.docx", "new"},
		{"system dir", ".docvault/逃逸.docx", "new"},
		{"hidden", ".hidden/合同.docx", "new"},
		{"extension mismatch", "合同.docx", "replace"},
		{"exists as new", "合同.docx", "new"},
	}
	for _, c := range cases {
		src := "同事.docx"
		if c.name == "extension mismatch" {
			src = "同事.txt"
		}
		if _, err := a.ImportFile(c.target, []byte("x"), src, c.mode); err == nil {
			t.Fatalf("%s: expected error", c.name)
		}
	}
}

func TestImportRejectsOversize(t *testing.T) {
	a, _ := newApp(t, Options{})
	_, err := a.ImportFile("a.txt", make([]byte, int(MaxImportBytes)+1), "a.txt", "new")
	if err == nil || !strings.Contains(err.Error(), "太大") {
		t.Fatalf("expected size error, got %v", err)
	}
}
