package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"pt-doc-version-foru/internal/note"
)

func TestLLMSettingsRoundTrip(t *testing.T) {
	a, root := newApp(t, Options{})
	if st := a.LLMStatus(); st["configured"] != false {
		t.Fatalf("fresh workspace should be local-only: %+v", st)
	}

	if err := a.SetLLM("http://127.0.0.1:11434/v1", "qwen2.5:7b", "sk-local"); err != nil {
		t.Fatalf("SetLLM: %v", err)
	}
	st := a.LLMStatus()
	if st["configured"] != true || st["hasKey"] != true || st["source"] != "saved" {
		t.Fatalf("unexpected status: %+v", st)
	}
	if _, err := os.Stat(filepath.Join(root, ".docvault", "llmcred")); err != nil {
		t.Fatalf("key was not saved: %v", err)
	}

	if err := a.SetLLM("", "", ""); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if st := a.LLMStatus(); st["configured"] != false || st["hasKey"] != false {
		t.Fatalf("clear left state behind: %+v", st)
	}
	if _, err := os.Stat(filepath.Join(root, ".docvault", "llmcred")); !os.IsNotExist(err) {
		t.Fatalf("key file should be removed, stat err = %v", err)
	}

	if err := a.SetLLM("http://127.0.0.1:11434/v1", "", ""); err == nil {
		t.Fatal("base without model must be rejected")
	}
}

func TestCheckinNotesUsesEachNote(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "a.txt", "甲")
	put(t, root, "b.txt", "乙")

	vs, err := a.CheckinNotes([]string{"a.txt", "b.txt"}, map[string]string{
		"a.txt": "甲文件的说明",
		"b.txt": "乙文件的说明",
	})
	if err != nil {
		t.Fatalf("CheckinNotes: %v", err)
	}
	if len(vs) != 2 {
		t.Fatalf("want 2 versions, got %d", len(vs))
	}
	for _, path := range []string{"a.txt", "b.txt"} {
		log, err := a.Log(path)
		if err != nil {
			t.Fatalf("Log %s: %v", path, err)
		}
		want := "甲文件的说明"
		if path == "b.txt" {
			want = "乙文件的说明"
		}
		if len(log) == 0 || log[0].Note != want {
			t.Fatalf("%s note = %q, want %q", path, log[0].Note, want)
		}
	}
}

type failingNotes struct{}

func (failingNotes) Generate(_ context.Context, _ []note.FileDiff) ([]string, error) {
	return nil, errors.New("model down")
}

func TestPrepareMarksFallback(t *testing.T) {
	a, root := newApp(t, Options{Notes: failingNotes{}})
	put(t, root, "a.txt", "内容")
	props, err := a.Prepare([]string{"a.txt"})
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if len(props) != 1 || !props[0].Fallback || props[0].Note == "" {
		t.Fatalf("fallback not reported: %+v", props)
	}
}

func TestLLMDisableKeepsConfigAndFallsBack(t *testing.T) {
	a, root := newApp(t, Options{})
	if err := a.SetLLM("http://127.0.0.1:11434/v1", "qwen2.5:7b", "sk-local"); err != nil {
		t.Fatal(err)
	}
	if err := a.SetLLMDisabled(true); err != nil {
		t.Fatalf("disable: %v", err)
	}
	st := a.LLMStatus()
	if st["enabled"] != false || st["configured"] != false || st["hasConfig"] != true {
		t.Fatalf("unexpected disabled status: %+v", st)
	}
	if st["base"] != "http://127.0.0.1:11434/v1" {
		t.Fatalf("config should be kept: %+v", st)
	}
	if _, err := os.Stat(filepath.Join(root, ".docvault", "llmcred")); err != nil {
		t.Fatalf("key should be kept: %v", err)
	}
	if _, ok := a.notes.(note.Rule); !ok {
		t.Fatalf("disabled generator = %T, want note.Rule", a.notes)
	}

	if err := a.SetLLMDisabled(false); err != nil {
		t.Fatalf("enable: %v", err)
	}
	if st := a.LLMStatus(); st["enabled"] != true || st["configured"] != true {
		t.Fatalf("unexpected enabled status: %+v", st)
	}
	if _, ok := a.notes.(*note.OpenAI); !ok {
		t.Fatalf("enabled generator = %T, want *note.OpenAI", a.notes)
	}
}
