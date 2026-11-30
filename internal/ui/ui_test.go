package ui

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"

	"pt-doc-version-foru/internal/render"
	"testing"

	"github.com/go-git/go-git/v5"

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

func TestPreviewAndDownloadAndDiff(t *testing.T) {
	s, root := newUI(t)
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("金额为35万元"), 0o644)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/api/checkin?k="+s.Key(), strings.NewReader(`{"paths":["a.txt"]}`)))
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("金额为38万元"), 0o644)
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/api/checkin?k="+s.Key(), strings.NewReader(`{"paths":["a.txt"]}`)))

	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/versions?k="+s.Key()+"&path=a.txt", nil))
	var vs struct {
		Versions []struct {
			Hash string `json:"hash"`
		} `json:"versions"`
	}
	json.Unmarshal(rec.Body.Bytes(), &vs)
	if len(vs.Versions) != 2 {
		t.Fatalf("versions = %+v", vs)
	}
	oldV, newV := vs.Versions[1].Hash, vs.Versions[0].Hash

	// 预览旧版：内容应是旧版，且不动工作区
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/preview?k="+s.Key()+"&path=a.txt&version="+oldV, nil))
	if !strings.Contains(rec.Body.String(), "35") {
		t.Fatalf("preview = %s", rec.Body.String())
	}

	// 下载旧版
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/download?k="+s.Key()+"&path=a.txt&version="+oldV, nil))
	if rec.Code != 200 || rec.Body.String() != "金额为35万元" {
		t.Fatalf("download = %d %q", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatal("missing attachment header")
	}

	// 两版对比
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/diff?k="+s.Key()+"&path=a.txt&a="+oldV+"&b="+newV, nil))
	if !strings.Contains(rec.Body.String(), `"kind":"modify"`) {
		t.Fatalf("diff = %s", rec.Body.String())
	}

	// 全过程工作区仍是新版
	b, _ := os.ReadFile(filepath.Join(root, "a.txt"))
	if string(b) != "金额为38万元" {
		t.Fatalf("worktree changed: %q", b)
	}
}

func TestRenderReturnsStyledHTML(t *testing.T) {
	s, root := newUI(t)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("word/document.xml")
	w.Write([]byte(`<w:document xmlns:w="w"><w:body>
		<w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>合同标题</w:t></w:r></w:p>
		<w:p><w:r><w:rPr><w:b/></w:rPr><w:t>金额</w:t></w:r><w:r><w:t>：38 万元</w:t></w:r></w:p>
	</w:body></w:document>`))
	zw.Close()
	os.WriteFile(filepath.Join(root, "a.docx"), buf.Bytes(), 0o644)

	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/api/checkin?k="+s.Key(), strings.NewReader(`{"paths":["a.docx"]}`)))
	if rec.Code != 200 {
		t.Fatalf("checkin: %s", rec.Body.String())
	}
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/versions?k="+s.Key()+"&path=a.docx", nil))
	var vs struct {
		Versions []struct {
			Hash string `json:"hash"`
		} `json:"versions"`
	}
	json.Unmarshal(rec.Body.Bytes(), &vs)

	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/render?k="+s.Key()+"&path=a.docx&version="+vs.Versions[0].Hash, nil))
	body := rec.Body.String()
	if rec.Code != 200 {
		t.Fatalf("render: %d %s", rec.Code, body)
	}
	if !strings.Contains(body, "<h1>合同标题</h1>") || !strings.Contains(body, "font-weight:600") {
		t.Fatalf("formatting lost: %s", body)
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") {
		t.Fatalf("missing CSP: %q", csp)
	}
}

// 装了 LibreOffice 时 /api/pdf 返回真实 PDF；没装时明确返回 409 让前端回落。
func TestPDFEndpoint(t *testing.T) {
	s, root := newUI(t)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("[Content_Types].xml")
	w.Write([]byte(`<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`))
	w, _ = zw.Create("_rels/.rels")
	w.Write([]byte(`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`))
	w, _ = zw.Create("word/document.xml")
	w.Write([]byte(`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>PDF 测试</w:t></w:r></w:p></w:body></w:document>`))
	zw.Close()
	os.WriteFile(filepath.Join(root, "a.docx"), buf.Bytes(), 0o644)

	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/api/checkin?k="+s.Key(), strings.NewReader(`{"paths":["a.docx"]}`)))
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/versions?k="+s.Key()+"&path=a.docx", nil))
	var vs struct {
		Versions []struct {
			Hash string `json:"hash"`
		} `json:"versions"`
	}
	json.Unmarshal(rec.Body.Bytes(), &vs)

	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/pdf?k="+s.Key()+"&path=a.docx&version="+vs.Versions[0].Hash, nil))

	_, hasOffice := render.FindSoffice()
	if hasOffice {
		if rec.Code != 200 || !strings.HasPrefix(rec.Body.String(), "%PDF-") {
			t.Fatalf("expected PDF, got %d %q", rec.Code, rec.Body.String()[:20])
		}
	} else {
		if rec.Code != http.StatusConflict {
			t.Fatalf("expected 409 without LibreOffice, got %d", rec.Code)
		}
	}
}

func TestStatusReportsAccountQuota(t *testing.T) {
	s, _ := newUI(t)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/status?k="+s.Key(), nil))
	var st struct {
		QuotaMB float64 `json:"quotaMB"`
		LimitMB float64 `json:"limitMB"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("bad json: %v", err)
	}
	if st.QuotaMB != 5120 {
		t.Fatalf("quotaMB = %v, want 5120", st.QuotaMB)
	}
	if st.LimitMB != 450 {
		t.Fatalf("limitMB = %v, want 450", st.LimitMB)
	}
}

func TestSyncEndpointPushesPending(t *testing.T) {
	remote := t.TempDir()
	root := t.TempDir()
	a, err := app.Init(root, app.Options{
		Author: app.Author{Name: "文员", Email: "c@example.com"},
		Remote: remote,
	})
	if err != nil {
		t.Fatal(err)
	}
	bare := filepath.Join(remote, "docs-001.git")
	if _, err := git.PlainInit(bare, true); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("x"), 0o644)
	if _, err := a.Checkin([]string{"a.txt"}, "初稿"); err != nil {
		t.Fatal(err)
	}

	s := New(a)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/api/sync?k="+s.Key(), strings.NewReader("{}")))
	if rec.Code != 200 {
		t.Fatalf("sync failed: %d %s", rec.Code, rec.Body.String())
	}
	br, err := git.PlainOpen(bare)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := br.Head(); err != nil {
		t.Fatalf("remote has no head: %v", err)
	}
}

// 页面能直接改某一版的说明，不必经过助手。
func TestNoteEndpointRewritesNote(t *testing.T) {
	s, root := newUI(t)
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	vs, err := s.app.Checkin([]string{"a.txt"}, "")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"path": "a.txt", "version": vs[0].Hash[:7], "note": "改过的说明"})
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/api/note?k="+s.Key(), bytes.NewReader(body)))
	if rec.Code != 200 {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/versions?k="+s.Key()+"&path=a.txt", nil))
	var out struct {
		Versions []struct {
			Note string `json:"note"`
		} `json:"versions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Versions) == 0 || out.Versions[0].Note != "改过的说明" {
		t.Fatalf("unexpected versions: %s", rec.Body.String())
	}
}

// 时间线摘要接口在没法解析的文本文件上也不能报错。
func TestBriefsEndpointToleratesPlainText(t *testing.T) {
	s, root := newUI(t)
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.app.Checkin([]string{"a.txt"}, "第一版"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.app.Checkin([]string{"a.txt"}, "第二版"); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/briefs?k="+s.Key()+"&path=a.txt", nil))
	if rec.Code != 200 {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("bad body: %s", rec.Body.String())
	}
}

func TestStampEndpointTracksHistory(t *testing.T) {
	s, root := newUI(t)
	read := func() string {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/stamp?k="+s.Key(), nil))
		var out struct {
			OK    bool   `json:"ok"`
			Stamp string `json:"stamp"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || !out.OK {
			t.Fatalf("stamp endpoint: %s", rec.Body.String())
		}
		return out.Stamp
	}
	first := read()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.app.Checkin([]string{"a.txt"}, ""); err != nil {
		t.Fatal(err)
	}
	if second := read(); second == first {
		t.Fatal("存档后 stamp 没变，页面不会自动刷新")
	}
}

func TestOrphansEndpointPaginates(t *testing.T) {
	s, root := newUI(t)
	for _, n := range []string{"a.txt", "b.txt", "c.txt"} {
		if err := os.WriteFile(filepath.Join(root, n), []byte(n), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := s.app.Checkin([]string{n}, ""); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"a.txt", "b.txt", "c.txt"} {
		if err := os.Remove(filepath.Join(root, n)); err != nil {
			t.Fatal(err)
		}
	}

	read := func(q string) (int, int, []string) {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/orphans?k="+s.Key()+q, nil))
		var out struct {
			Total int `json:"total"`
			Items []struct {
				Path    string `json:"path"`
				Version string `json:"version"`
			} `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("bad body: %s", rec.Body.String())
		}
		var paths []string
		for _, it := range out.Items {
			if it.Version == "" {
				t.Fatalf("缺少版本号: %+v", it)
			}
			paths = append(paths, it.Path)
		}
		return out.Total, len(out.Items), paths
	}

	total, n1, _ := read("&size=2&page=1")
	if total != 3 || n1 != 2 {
		t.Fatalf("第一页 total=%d n=%d", total, n1)
	}
	total, n2, last := read("&size=2&page=2")
	if total != 3 || n2 != 1 {
		t.Fatalf("第二页 total=%d n=%d", total, n2)
	}
	if len(last) != 1 {
		t.Fatalf("第二页应为 1 条: %v", last)
	}
}
