package ui

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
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

func multipartBody(fields map[string]string, fileField, fileName, content string) (*bytes.Buffer, string) {
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	for k, v := range fields {
		w.WriteField(k, v)
	}
	fw, _ := w.CreateFormFile(fileField, fileName)
	fw.Write([]byte(content))
	w.Close()
	return &b, w.FormDataContentType()
}

// 页面必须能创建并行稿：浏览器拿不到路径，只能上传内容。
func TestImportUploadCreatesLine(t *testing.T) {
	s, root := newUI(t)
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("主线内容"), 0o644)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/api/checkin?k="+s.Key(), strings.NewReader(`{"paths":["a.txt"]}`)))
	if rec.Code != 200 {
		t.Fatalf("checkin failed: %s", rec.Body.String())
	}

	body, ct := multipartBody(map[string]string{"path": "a.txt"}, "file", "同事稿.txt", "同事改的内容")
	req := httptest.NewRequest("POST", "/api/import?k="+s.Key(), body)
	req.Header.Set("Content-Type", ct)
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("import failed: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/lines?k="+s.Key(), nil))
	if !strings.Contains(rec.Body.String(), `"merged":false`) {
		t.Fatalf("line not created: %s", rec.Body.String())
	}
}

func TestMergeUploadClosesLine(t *testing.T) {
	s, root := newUI(t)
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("主线"), 0o644)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/api/checkin?k="+s.Key(), strings.NewReader(`{"paths":["a.txt"]}`)))

	body, ct := multipartBody(map[string]string{"path": "a.txt"}, "file", "同事稿.txt", "同事改的")
	req := httptest.NewRequest("POST", "/api/import?k="+s.Key(), body)
	req.Header.Set("Content-Type", ct)
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("import failed: %s", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/lines?k="+s.Key(), nil))
	var lines struct {
		Lines []struct {
			Name string `json:"name"`
		} `json:"lines"`
	}
	json.Unmarshal(rec.Body.Bytes(), &lines)
	if len(lines.Lines) != 1 {
		t.Fatalf("lines = %+v", lines)
	}

	body, ct = multipartBody(map[string]string{"path": "a.txt", "line": lines.Lines[0].Name, "note": "合并"}, "file", "最终稿.txt", "最终内容")
	req = httptest.NewRequest("POST", "/api/merge?k="+s.Key(), body)
	req.Header.Set("Content-Type", ct)
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("merge failed: %d %s", rec.Code, rec.Body.String())
	}

	b, _ := os.ReadFile(filepath.Join(root, "a.txt"))
	if string(b) != "最终内容" {
		t.Fatalf("worktree not updated: %q", b)
	}
}

func TestImportRejectsWrongExtension(t *testing.T) {
	s, root := newUI(t)
	os.WriteFile(filepath.Join(root, "a.docx"), []byte("x"), 0o644)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/api/checkin?k="+s.Key(), strings.NewReader(`{"paths":["a.docx"]}`)))

	body, ct := multipartBody(map[string]string{"path": "a.docx"}, "file", "同事.txt", "文本内容")
	req := httptest.NewRequest("POST", "/api/import?k="+s.Key(), body)
	req.Header.Set("Content-Type", ct)
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 400 {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "扩展名不一致") {
		t.Fatalf("unhelpful error: %s", rec.Body.String())
	}
}
