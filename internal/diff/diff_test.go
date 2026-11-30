package diff

import (
	"strings"
	"testing"
)

func TestIdenticalHasNoChanges(t *testing.T) {
	a := []string{"一", "二", "三"}
	if got := Paragraphs(a, a); len(got) != 0 {
		t.Fatalf("want no changes, got %+v", got)
	}
}

func TestAppendedParagraphIsAdded(t *testing.T) {
	got := Paragraphs([]string{"一", "二"}, []string{"一", "二", "三"})
	if len(got) != 1 || got[0].Kind != Added || got[0].New != "三" {
		t.Fatalf("got %+v", got)
	}
}

func TestChangedParagraphIsModifiedNotAddRemove(t *testing.T) {
	got := Paragraphs(
		[]string{"金额为35万元", "付款方式为电汇"},
		[]string{"金额为38万元", "付款方式为电汇"},
	)
	if len(got) != 1 {
		t.Fatalf("want 1 change, got %+v", got)
	}
	if got[0].Kind != Modified {
		t.Fatalf("kind = %s, want modify", got[0].Kind)
	}
	if !strings.Contains(got[0].Old, "35") || !strings.Contains(got[0].New, "38") {
		t.Fatalf("old/new swapped: %+v", got[0])
	}
}

func TestDeletedParagraph(t *testing.T) {
	got := Paragraphs([]string{"一", "二", "三"}, []string{"一", "三"})
	if len(got) != 1 || got[0].Kind != Removed || got[0].Old != "二" {
		t.Fatalf("got %+v", got)
	}
}

func TestMultipleChangesReportedInOrder(t *testing.T) {
	got := Paragraphs(
		[]string{"标题", "正文A", "正文B"},
		[]string{"标题2", "正文A", "正文B", "新增结尾"},
	)
	if len(got) != 2 {
		t.Fatalf("want 2 changes, got %+v", got)
	}
	if got[0].Kind != Modified || got[1].Kind != Added {
		t.Fatalf("order/kinds wrong: %+v", got)
	}
}
