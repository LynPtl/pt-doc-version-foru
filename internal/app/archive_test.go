package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestListDocsReportsChangedFiles(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "a.txt", "v1")
	if _, err := a.Checkin([]string{"a.txt"}, "初稿"); err != nil {
		t.Fatal(err)
	}

	docs, err := a.ListDocs(false)
	if err != nil {
		t.Fatalf("ListDocs: %v", err)
	}
	if len(docs) != 1 || docs[0].Path != "a.txt" || docs[0].Changed {
		t.Fatalf("clean file reported as changed: %+v", docs)
	}

	put(t, root, "a.txt", "v2")
	changed, err := a.ListDocs(true)
	if err != nil {
		t.Fatalf("ListDocs(true): %v", err)
	}
	if len(changed) != 1 || !changed[0].Changed {
		t.Fatalf("modified file not detected: %+v", changed)
	}
}

func TestExportArchiveIsSelfContained(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "合同.txt", "内容")
	if _, err := a.Checkin([]string{"合同.txt"}, "初稿"); err != nil {
		t.Fatal(err)
	}

	dest := filepath.Join(t.TempDir(), "archive")
	res, err := a.ExportArchive(dest)
	if err != nil {
		t.Fatalf("ExportArchive: %v", err)
	}
	if len(res.Shards) != 1 || res.Docs != 1 {
		t.Fatalf("unexpected result: %+v", res)
	}
	for _, want := range []string{"MANIFEST.json", "SHA256SUMS", filepath.Join("shards", "docs-001", "HEAD")} {
		if _, err := os.Stat(filepath.Join(dest, want)); err != nil {
			t.Fatalf("missing %s: %v", want, err)
		}
	}
}

func TestExportArchiveRefusesWorkspaceSubdir(t *testing.T) {
	a, root := newApp(t, Options{})
	if _, err := a.ExportArchive(filepath.Join(root, "backup")); err == nil {
		t.Fatal("must refuse exporting inside the workspace")
	}
}
