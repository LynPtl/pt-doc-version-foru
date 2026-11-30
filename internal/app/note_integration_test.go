package app

import (
	"strings"
	"testing"
)

func TestPrepareMarksFirstArchive(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "note.txt", "第一行\n第二行")

	props, err := a.Prepare([]string{"note.txt"})
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if len(props) != 1 || !props[0].First {
		t.Fatalf("first archive not marked: %+v", props)
	}
	if props[0].Note != "首次存档" {
		t.Fatalf("note = %q", props[0].Note)
	}
}

func TestPrepareDescribesModification(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "contract.txt", "金额为35万元\n付款方式为电汇")
	if _, err := a.Checkin([]string{"contract.txt"}, "初稿"); err != nil {
		t.Fatalf("Checkin: %v", err)
	}

	put(t, root, "contract.txt", "金额为38万元\n付款方式为电汇")
	props, err := a.Prepare([]string{"contract.txt"})
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if props[0].First {
		t.Fatal("must not be treated as first archive")
	}
	if props[0].Modified != 1 {
		t.Fatalf("modified = %d", props[0].Modified)
	}
	if !strings.Contains(props[0].Note, "38") {
		t.Fatalf("note should mention the new value: %q", props[0].Note)
	}
}

func TestCheckinWithoutNoteGeneratesOnePerFile(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "a.txt", "甲")
	put(t, root, "b.txt", "乙")
	if _, err := a.Checkin([]string{"a.txt", "b.txt"}, "初始版本"); err != nil {
		t.Fatalf("Checkin: %v", err)
	}

	put(t, root, "a.txt", "甲改")
	put(t, root, "b.txt", "乙改")
	vs, err := a.Checkin([]string{"a.txt", "b.txt"}, "")
	if err != nil {
		t.Fatalf("Checkin auto: %v", err)
	}
	if len(vs) != 2 {
		t.Fatalf("want one commit per file with its own note, got %d", len(vs))
	}
	seen := map[string]string{}
	for _, v := range vs {
		seen[v.Docs[0].Path] = v.Note
	}
	if !strings.Contains(seen["a.txt"], "甲改") || !strings.Contains(seen["b.txt"], "乙改") {
		t.Fatalf("notes do not match files: %+v", seen)
	}
}

func TestPrepareMarksUnsupportedFiles(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "scan.pdf", "%PDF-1.7")

	props, err := a.Prepare([]string{"scan.pdf"})
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if !props[0].Unsupported || props[0].Note != "" {
		t.Fatalf("unsupported file must have no auto note: %+v", props[0])
	}
}
