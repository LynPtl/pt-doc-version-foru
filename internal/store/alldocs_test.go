package store

import "testing"

func TestAllDocsCoversEveryVersion(t *testing.T) {
	r, dir := newRepo(t)

	writeFile(t, dir, "a.docx", "a1")
	if _, err := r.Checkin([]string{"a.docx"}, "a1", map[string]string{"a.docx": "id-a"}); err != nil {
		t.Fatalf("Checkin a1: %v", err)
	}
	writeFile(t, dir, "a.docx", "a2")
	if _, err := r.Checkin([]string{"a.docx"}, "a2", nil); err != nil {
		t.Fatalf("Checkin a2: %v", err)
	}
	writeFile(t, dir, "b.docx", "b1")
	if _, err := r.Checkin([]string{"b.docx"}, "b1", map[string]string{"b.docx": "id-b"}); err != nil {
		t.Fatalf("Checkin b1: %v", err)
	}

	docs, err := r.AllDocs()
	if err != nil {
		t.Fatalf("AllDocs: %v", err)
	}
	if len(docs) != 3 {
		t.Fatalf("want 3 doc records, got %d: %+v", len(docs), docs)
	}
	// 必须按时间正序返回，索引重建时「最早的那个 doc_id」才是原始身份。
	if docs[0].Path != "a.docx" || docs[0].ID != "id-a" {
		t.Fatalf("first record must be the oldest a.docx with id-a, got %+v", docs[0])
	}
	if docs[2].Path != "b.docx" {
		t.Fatalf("last record must be b.docx, got %+v", docs[2])
	}
}
