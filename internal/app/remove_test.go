package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemoveDocumentKeepsHistoryAndCanRestore(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "合同/合同.docx", "v1")
	if _, err := a.Checkin([]string{"合同/合同.docx"}, "初版"); err != nil {
		t.Fatal(err)
	}

	if err := a.RemoveDocument("合同/合同.docx"); err != nil {
		t.Fatalf("RemoveDocument: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "合同", "合同.docx")); !os.IsNotExist(err) {
		t.Fatalf("file still exists: %v", err)
	}
	vs, err := a.Log("合同/合同.docx")
	if err != nil || len(vs) != 1 {
		t.Fatalf("history should remain: %v %v", vs, err)
	}

	orphans, err := a.Orphans()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, o := range orphans {
		if o.Path == "合同/合同.docx" {
			found = true
		}
	}
	if !found {
		t.Fatalf("removed file not listed as orphan: %+v", orphans)
	}

	if _, err := a.Restore("合同/合同.docx", vs[0].Hash); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	b, _ := os.ReadFile(filepath.Join(root, "合同", "合同.docx"))
	if string(b) != "v1" {
		t.Fatalf("restored content = %q", b)
	}
}

func TestRemoveSavesUnsavedChangesFirst(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "合同.docx", "v1")
	if _, err := a.Checkin([]string{"合同.docx"}, "初版"); err != nil {
		t.Fatal(err)
	}
	put(t, root, "合同.docx", "v2 还没存")

	if err := a.RemoveDocument("合同.docx"); err != nil {
		t.Fatalf("RemoveDocument: %v", err)
	}
	vs, err := a.Log("合同.docx")
	if err != nil || len(vs) == 0 {
		t.Fatalf("log = %v %v", vs, err)
	}
	if !strings.Contains(vs[0].Note, "删除前自动存档") {
		t.Fatalf("latest note = %q", vs[0].Note)
	}
	if _, err := a.Restore("合同.docx", vs[0].Hash); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(root, "合同.docx"))
	if string(b) != "v2 还没存" {
		t.Fatalf("restored content = %q", b)
	}
}

func TestRemoveUntrackedAndOutside(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "a.txt", "x")
	if err := a.RemoveDocument("a.txt"); err != nil {
		t.Fatalf("remove untracked: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "a.txt")); !os.IsNotExist(err) {
		t.Fatal("untracked file still exists")
	}
	if err := a.RemoveDocument("../逃逸.txt"); err == nil {
		t.Fatal("outside path must be refused")
	}
}
