package app

import (
	"os"
	"path/filepath"
	"testing"
)

func newApp(t *testing.T) (*App, string) {
	t.Helper()
	root := t.TempDir()
	a, err := Init(root, "docs-001", Author{Name: "测试文员", Email: "clerk@example.com"})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	return a, root
}

func put(t *testing.T, root, name, content string) {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func TestCheckinPersistsDocIDAcrossReopen(t *testing.T) {
	a, root := newApp(t)
	put(t, root, "合同/a.docx", "v1")

	v, err := a.Checkin([]string{"合同/a.docx"}, "首次存档")
	if err != nil {
		t.Fatalf("Checkin: %v", err)
	}
	if v.Note != "首次存档" || len(v.Docs) != 1 || v.Docs[0].ID == "" {
		t.Fatalf("unexpected version: %+v", v)
	}
	id := v.Docs[0].ID

	// 重开：索引必须从磁盘恢复，doc_id 不变
	a2, err := Open(root)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	put(t, root, "合同/a.docx", "v2")
	v2, err := a2.Checkin([]string{"合同/a.docx"}, "第二版")
	if err != nil {
		t.Fatalf("Checkin v2: %v", err)
	}
	if v2.Docs[0].ID != id {
		t.Fatalf("doc_id changed across reopen: %q → %q", id, v2.Docs[0].ID)
	}
}

func TestCheckinRejectsPathOutsideWorkspace(t *testing.T) {
	a, root := newApp(t)
	outside := filepath.Join(t.TempDir(), "steal.docx")
	if err := os.WriteFile(outside, []byte("x"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	if _, err := a.Checkin([]string{outside}, "越界"); err == nil {
		t.Fatal("expected error for path outside workspace")
	}
	if _, err := a.Checkin([]string{"../escape.docx"}, "越界"); err == nil {
		t.Fatal("expected error for ../ escape")
	}
	_ = root
}

func TestCheckinAcceptsAbsolutePathInsideWorkspace(t *testing.T) {
	a, root := newApp(t)
	put(t, root, "a.docx", "v1")
	abs := filepath.Join(root, "a.docx")

	v, err := a.Checkin([]string{abs}, "绝对路径存档")
	if err != nil {
		t.Fatalf("Checkin abs: %v", err)
	}
	if len(v.Docs) != 1 || v.Docs[0].Path != "a.docx" {
		t.Fatalf("path must be normalized to workspace-relative, got %+v", v.Docs)
	}
}

func TestRebuildIndexFromHistory(t *testing.T) {
	a, root := newApp(t)
	put(t, root, "a.docx", "v1")
	v, err := a.Checkin([]string{"a.docx"}, "首次")
	if err != nil {
		t.Fatalf("Checkin: %v", err)
	}
	origID := v.Docs[0].ID

	// 删掉索引，模拟损坏
	if err := os.Remove(filepath.Join(root, ".docvault", "index.json")); err != nil {
		t.Fatalf("remove index: %v", err)
	}

	a2, err := Open(root)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	put(t, root, "a.docx", "v2")
	v2, err := a2.Checkin([]string{"a.docx"}, "第二版")
	if err != nil {
		t.Fatalf("Checkin after rebuild: %v", err)
	}
	if v2.Docs[0].ID != origID {
		t.Fatalf("doc_id not rebuilt from history: want %q got %q", origID, v2.Docs[0].ID)
	}
}
