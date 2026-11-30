package note

import (
	"context"
	"encoding/json"
	"net/http"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"pt-doc-version-foru/internal/diff"
)

func TestRuleDescribesSingleModification(t *testing.T) {
	got, err := Rule{}.Generate(context.Background(), []FileDiff{{
		Path: "合同/a.docx",
		Changes: []diff.Change{{
			Kind: diff.Modified,
			Old:  "金额为35万元",
			New:  "金额为38万元",
		}},
	}})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if len(got) != 1 || !strings.Contains(got[0], "38") || !strings.Contains(got[0], "修改") {
		t.Fatalf("got %q", got)
	}
}

func TestRuleCountsWhenManyChanges(t *testing.T) {
	got, err := Rule{}.Generate(context.Background(), []FileDiff{{
		Path: "a.docx",
		Changes: []diff.Change{
			{Kind: diff.Modified, Old: "a", New: "b"},
			{Kind: diff.Modified, Old: "c", New: "d"},
			{Kind: diff.Added, New: "e"},
			{Kind: diff.Removed, Old: "f"},
		},
	}})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if !strings.Contains(got[0], "修改：b") || !strings.Contains(got[0], "另修改1段") ||
		!strings.Contains(got[0], "另新增1段") || !strings.Contains(got[0], "另删除1段") {
		t.Fatalf("got %q", got[0])
	}
}

func TestRuleNoteIsShort(t *testing.T) {
	long := strings.Repeat("很长的段落内容", 20)
	got, _ := Rule{}.Generate(context.Background(), []FileDiff{{
		Path:    "a.docx",
		Changes: []diff.Change{{Kind: diff.Modified, Old: "x", New: long}},
	}})
	if n := len([]rune(got[0])); n > 40 {
		t.Fatalf("note too long (%d runes): %q", n, got[0])
	}
}

func TestRuleNoChanges(t *testing.T) {
	got, _ := Rule{}.Generate(context.Background(), []FileDiff{{Path: "a.docx"}})
	if got[0] != "内容无变化" {
		t.Fatalf("got %q", got[0])
	}
}

func TestOpenAIRequestsAndParses(t *testing.T) {
	var gotAuth, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Errorf("path = %s", r.URL.Path)
		}
		gotAuth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"content":"[\"金额改为38万\",\"补充第3页数据\"]"}}]}`))
	}))
	defer srv.Close()

	o := &OpenAI{BaseURL: srv.URL, Key: "K", Model: "m", HTTP: srv.Client()}
	got, err := o.Generate(context.Background(), []FileDiff{
		{Path: "合同/a.docx", Changes: []diff.Change{{Kind: diff.Modified, Old: "35万", New: "38万"}}},
		{Path: "汇报/b.pptx", Changes: []diff.Change{{Kind: diff.Added, New: "第3页数据"}}},
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if len(got) != 2 || got[0] != "金额改为38万" {
		t.Fatalf("got %q", got)
	}
	if gotAuth != "Bearer K" {
		t.Fatalf("auth = %q", gotAuth)
	}
	if !strings.Contains(gotBody, `"model":"m"`) || !strings.Contains(gotBody, "a.docx") {
		t.Fatalf("body = %s", gotBody)
	}
}

func TestOpenAIRejectsWrongCount(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"choices":[{"message":{"content":"[\"只有一条\"]"}}]}`))
	}))
	defer srv.Close()

	o := &OpenAI{BaseURL: srv.URL, Key: "K", Model: "m", HTTP: srv.Client()}
	_, err := o.Generate(context.Background(), []FileDiff{
		{Path: "a.docx", Changes: []diff.Change{{Kind: diff.Added, New: "x"}}},
		{Path: "b.docx", Changes: []diff.Change{{Kind: diff.Added, New: "y"}}},
	})
	if err == nil {
		t.Fatal("expected error when model returns wrong number of notes")
	}
}

func TestOpenAIHandlesCodeFence(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": "```json\n[\"改了金额\"]\n```"}}}}
		json.NewEncoder(w).Encode(body)
	}))
	defer srv.Close()

	o := &OpenAI{BaseURL: srv.URL, Key: "K", Model: "m", HTTP: srv.Client()}
	got, err := o.Generate(context.Background(), []FileDiff{{Path: "a.docx"}})
	if err != nil || len(got) != 1 || got[0] != "改了金额" {
		t.Fatalf("got %q err %v", got, err)
	}
}
