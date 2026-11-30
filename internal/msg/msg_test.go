package msg

import (
	"reflect"
	"testing"
)

func TestFormatParseRoundTrip(t *testing.T) {
	in := Commit{
		Note:   "金额由35万改为38万；PPT 补充第3页数据来源",
		Source: "auto",
		Repo:   "docs-011",
		Docs: []Doc{
			{Path: "合同/2026-华东-框架协议.docx", ID: "7f3a9c21-0000-4000-8000-000000000001", Hash: "9f2c1e"},
			{Path: "汇报/2026-Q4经营分析.pptx", ID: "5b81d0e4-0000-4000-8000-000000000002", Hash: "71ab04"},
		},
	}

	out, err := Parse(Format(in))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Fatalf("round trip mismatch:\n in=%+v\nout=%+v", in, out)
	}
}

func TestParseForeignMessageFails(t *testing.T) {
	// 用户或别的工具提交的信息不能被误认为是我们的版本记录
	if _, err := Parse("Initial commit\n\nsome body"); err == nil {
		t.Fatal("expected error for message without docvault header")
	}
}

func TestParseCarriedFrom(t *testing.T) {
	s := "承接自旧库\n\n---\ndoc: a.docx\ndoc_id: id-1\nhash: h1\nsource: auto\nrepo: docs-002\ncarried_from: docs-001@abc1234\n"
	c, err := Parse(s)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if c.CarriedFrom != "docs-001@abc1234" {
		t.Fatalf("CarriedFrom = %q", c.CarriedFrom)
	}
	if len(c.Docs) != 1 || c.Docs[0].Path != "a.docx" {
		t.Fatalf("Docs = %+v", c.Docs)
	}
}

func TestFormatNoteStartsMessage(t *testing.T) {
	c := Commit{Note: "金额改为38万", Source: "manual", Repo: "docs-001", Docs: []Doc{{Path: "a.docx", ID: "i", Hash: "h"}}}
	got := Format(c)
	if len(got) < len(c.Note) || got[:len(c.Note)] != c.Note {
		t.Fatalf("note must start the message, got %q", got)
	}
}
