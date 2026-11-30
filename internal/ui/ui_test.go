package ui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pt-doc-version-foru/internal/app"
)

func newUI(t *testing.T) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	a, err := app.Init(root, app.Options{Author: app.Author{Name: "文员", Email: "c@example.com"}})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	return New(a), root
}

func TestRequiresKey(t *testing.T) {
	s, _ := newUI(t)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}

func TestServesPageAndDocs(t *testing.T) {
	s, root := newUI(t)
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("内容"), 0o644); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/?k="+s.Key(), nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "我的文档") {
		t.Fatalf("page not served: %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/docs?k="+s.Key(), nil))
	var body struct {
		OK   bool `json:"ok"`
		Docs []struct {
			Path    string `json:"path"`
			Changed bool   `json:"changed"`
		} `json:"docs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("bad json: %v", err)
	}
	if !body.OK || len(body.Docs) != 1 || !body.Docs[0].Changed {
		t.Fatalf("unexpected docs: %+v", body)
	}
}

func TestCheckinAndVersionsThroughAPI(t *testing.T) {
	s, root := newUI(t)
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("v1"), 0o644)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/checkin?k="+s.Key(), strings.NewReader(`{"paths":["a.txt"]}`))
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("checkin failed: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/versions?k="+s.Key()+"&path=a.txt", nil))
	if !strings.Contains(rec.Body.String(), "首次存档") {
		t.Fatalf("versions missing: %s", rec.Body.String())
	}
}
