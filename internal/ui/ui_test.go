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

func TestPrepareAndCheckinWithNotes(t *testing.T) {
	s, root := newUI(t)
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("第一版"), 0o644); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/prepare?k="+s.Key(), strings.NewReader(`{"paths":["a.txt"]}`))
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("prepare status = %d: %s", rec.Code, rec.Body.String())
	}
	var prep struct {
		Proposals []struct {
			Path  string `json:"path"`
			Note  string `json:"note"`
			First bool   `json:"first"`
		} `json:"proposals"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &prep); err != nil {
		t.Fatalf("bad prepare body: %s", rec.Body.String())
	}
	if len(prep.Proposals) != 1 || !prep.Proposals[0].First || prep.Proposals[0].Note == "" {
		t.Fatalf("unexpected proposals: %+v", prep.Proposals)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest("POST", "/api/checkin?k="+s.Key(),
		strings.NewReader(`{"files":[{"path":"a.txt","note":"确认过的说明"}]}`))
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("checkin status = %d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/versions?k="+s.Key()+"&path=a.txt", nil))
	var vs struct {
		Versions []struct {
			Note string `json:"note"`
		} `json:"versions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &vs); err != nil {
		t.Fatalf("bad versions body: %s", rec.Body.String())
	}
	if len(vs.Versions) != 1 || vs.Versions[0].Note != "确认过的说明" {
		t.Fatalf("note not applied: %+v", vs.Versions)
	}
}

func uploadBody(fields map[string]string, fileName, content string) (*bytes.Buffer, string) {
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	for k, v := range fields {
		w.WriteField(k, v)
	}
	fw, _ := w.CreateFormFile("file", fileName)
	fw.Write([]byte(content))
	w.Close()
	return &b, w.FormDataContentType()
}

func TestUploadWritesIntoWorktree(t *testing.T) {
	s, root := newUI(t)
	body, ct := uploadBody(map[string]string{"target": "导入/采购合同.txt", "mode": "new"}, "采购合同.txt", "合同正文")
	req := httptest.NewRequest("POST", "/api/upload?k="+s.Key(), body)
	req.Header.Set("Content-Type", ct)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("upload status = %d: %s", rec.Code, rec.Body.String())
	}
	var res struct {
		OK    bool   `json:"ok"`
		Path  string `json:"path"`
		Saved bool   `json:"saved"`
		Note  string `json:"note"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || !res.OK || res.Path != "导入/采购合同.txt" || !res.Saved {
		t.Fatalf("upload response = %s", rec.Body.String())
	}
	if res.Note == "" || res.Note == "导入" {
		t.Fatalf("auto checkin note should be generated, got %q", res.Note)
	}
	b, err := os.ReadFile(filepath.Join(root, "导入", "采购合同.txt"))
	if err != nil || string(b) != "合同正文" {
		t.Fatalf("file not written: %q %v", b, err)
	}

	// 导入会自动记一版。
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/versions?k="+s.Key()+"&path=导入/采购合同.txt", nil))
	var vs struct {
		Versions []any `json:"versions"`
	}
	json.Unmarshal(rec.Body.Bytes(), &vs)
	if len(vs.Versions) != 1 {
		t.Fatalf("upload should auto-checkin one version: %s", rec.Body.String())
	}
}

func TestOpenFolderEndpoint(t *testing.T) {
	s, root := newUI(t)
	old := openFolder
	called := ""
	openFolder = func(dir string) error { called = dir; return nil }
	defer func() { openFolder = old }()

	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/api/open-folder?k="+s.Key(), nil))
	if rec.Code != 200 {
		t.Fatalf("open-folder status = %d: %s", rec.Code, rec.Body.String())
	}
	if called != root {
		t.Fatalf("opened %q, want %q", called, root)
	}

	// 选中次级目录里的文件时，应该打开它所在目录，而不是根目录。
	if err := os.MkdirAll(filepath.Join(root, "合同"), 0o755); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/api/open-folder?k="+s.Key(),
		strings.NewReader(`{"path":"合同/设备采购合同.txt"}`))
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("open-folder status = %d: %s", rec.Code, rec.Body.String())
	}
	if want := filepath.Join(root, "合同"); called != want {
		t.Fatalf("opened %q, want %q", called, want)
	}
}

func TestDeleteEndpointRemovesAndKeepsHistory(t *testing.T) {
	s, root := newUI(t)
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("v1"), 0o644)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/api/checkin?k="+s.Key(), strings.NewReader(`{"paths":["a.txt"]}`)))
	if rec.Code != 200 {
		t.Fatalf("checkin: %s", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/api/delete?k="+s.Key(), strings.NewReader(`{"path":"a.txt"}`)))
	if rec.Code != 200 {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(root, "a.txt")); !os.IsNotExist(err) {
		t.Fatal("file still exists")
	}
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/versions?k="+s.Key()+"&path=a.txt", nil))
	if !strings.Contains(rec.Body.String(), `"versions"`) || strings.Contains(rec.Body.String(), `"versions":[]`) {
		t.Fatalf("history lost: %s", rec.Body.String())
	}
}

// 覆盖导入也必须像普通存档一样生成说明，不能固定写「覆盖导入」。
func TestUploadReplaceGeneratesNote(t *testing.T) {
	s, _ := newUI(t)
	upload := func(mode, content string) []byte {
		body, ct := uploadBody(map[string]string{"target": "覆盖.txt", "mode": mode}, "覆盖.txt", content)
		req := httptest.NewRequest("POST", "/api/upload?k="+s.Key(), body)
		req.Header.Set("Content-Type", ct)
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("upload %s status = %d: %s", mode, rec.Code, rec.Body.String())
		}
		return rec.Body.Bytes()
	}

	var first struct {
		Note string `json:"note"`
	}
	if err := json.Unmarshal(upload("new", "第一段"), &first); err != nil {
		t.Fatal(err)
	}
	if first.Note == "" || first.Note == "导入" || first.Note == "覆盖导入" {
		t.Fatalf("first import note = %q", first.Note)
	}

	var second struct {
		Note  string `json:"note"`
		Saved bool   `json:"saved"`
	}
	if err := json.Unmarshal(upload("replace", "第一段\n新增的第二段"), &second); err != nil {
		t.Fatal(err)
	}
	if !second.Saved {
		t.Fatal("replace import was not saved")
	}
	if second.Note == "" || second.Note == "覆盖导入" || second.Note == "导入" {
		t.Fatalf("replace import must generate a note, got %q", second.Note)
	}
}
