package index

import (
	"path/filepath"
	"testing"

	"pt-doc-version-foru/internal/msg"
)

func TestResolveIsStable(t *testing.T) {
	ix := New()
	a := ix.Resolve("合同/a.docx")
	b := ix.Resolve("合同/a.docx")
	if a == "" {
		t.Fatal("doc_id must not be empty")
	}
	if a != b {
		t.Fatalf("doc_id changed: %q then %q", a, b)
	}
}

func TestResolveDistinctForDifferentPaths(t *testing.T) {
	ix := New()
	if ix.Resolve("a.docx") == ix.Resolve("b.docx") {
		t.Fatal("different paths must get different doc_ids")
	}
}

func TestSaveOpenRoundTrip(t *testing.T) {
	f := filepath.Join(t.TempDir(), "index.json")
	ix := New()
	id := ix.Resolve("合同/a.docx")
	if err := ix.Save(f); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := Open(f)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if got.Resolve("合同/a.docx") != id {
		t.Fatalf("doc_id lost across save/open")
	}
}

func TestMergeRestoresLostIndex(t *testing.T) {
	ix := New()
	if err := ix.Merge([]msg.Doc{
		{Path: "a.docx", ID: "id-a"},
		{Path: "b.docx", ID: "id-b"},
	}); err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if ix.Resolve("a.docx") != "id-a" || ix.Resolve("b.docx") != "id-b" {
		t.Fatal("merge did not restore mapping")
	}
}

func TestOpenMissingFileReturnsEmptyIndex(t *testing.T) {
	ix, err := Open(filepath.Join(t.TempDir(), "nope.json"))
	if err != nil {
		t.Fatalf("Open missing: %v", err)
	}
	if ix.Resolve("x.docx") == "" {
		t.Fatal("empty index must still mint ids")
	}
}
