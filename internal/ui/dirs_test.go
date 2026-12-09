package ui

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestListDirs(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"beta", "Alpha"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "note.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	dirs, path, parent, err := listDirs(dir)
	if err != nil {
		t.Fatalf("列目录失败：%v", err)
	}
	if path != filepath.Clean(dir) {
		t.Fatalf("path = %q，想要 %q", path, filepath.Clean(dir))
	}
	if parent != filepath.Dir(filepath.Clean(dir)) {
		t.Fatalf("parent = %q，想要 %q", parent, filepath.Dir(filepath.Clean(dir)))
	}
	if len(dirs) != 2 || dirs[0].Name != "Alpha" || dirs[1].Name != "beta" {
		t.Fatalf("子目录不对：%+v", dirs)
	}
	empty := filepath.Join(dir, "empty")
	if err := os.Mkdir(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	if dirs, _, _, err := listDirs(empty); err != nil || dirs == nil {
		t.Fatalf("空目录应返回空数组而不是 nil：dirs=%v err=%v", dirs, err)
	}

	if _, _, _, err := listDirs(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("不存在的目录应该报错")
	}
	if _, _, _, err := listDirs(filepath.Join(dir, "note.txt")); err == nil {
		t.Fatal("文件应该报错")
	}
}

func TestNewDirEndpoint(t *testing.T) {
	root := t.TempDir()
	s := NewSetup(root)
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	post := func(name string) (int, string) {
		body, _ := json.Marshal(map[string]string{"parent": root, "name": name})
		resp, err := http.Post(ts.URL+"/api/newdir", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(raw)
	}

	code, msg := post("新文件夹")
	if code != http.StatusOK {
		t.Fatalf("新建文件夹 = %d %s", code, msg)
	}
	target := filepath.Join(root, "新文件夹")
	if st, err := os.Stat(target); err != nil || !st.IsDir() {
		t.Fatalf("文件夹没建出来：%v", err)
	}
	if code, _ := post("新文件夹"); code != http.StatusBadRequest {
		t.Fatalf("同名文件夹应被拒绝，实际 %d", code)
	}
	if code, _ := post(".."); code != http.StatusBadRequest {
		t.Fatalf("非法名字应被拒绝，实际 %d", code)
	}
}

func TestRenameEndpoint(t *testing.T) {
	root := t.TempDir()
	old := filepath.Join(root, "old")
	if err := os.Mkdir(old, 0o755); err != nil {
		t.Fatal(err)
	}
	s := NewSetup(root)
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	post := func(path, name string) (int, string) {
		body, _ := json.Marshal(map[string]string{"path": path, "name": name})
		resp, err := http.Post(ts.URL+"/api/rename", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(raw)
	}

	if code, msg := post(old, "new"); code != http.StatusOK {
		t.Fatalf("重命名 = %d %s", code, msg)
	}
	if st, err := os.Stat(filepath.Join(root, "new")); err != nil || !st.IsDir() {
		t.Fatalf("改名后的文件夹不存在：%v", err)
	}
	if _, err := os.Stat(old); err == nil {
		t.Fatal("旧名字还在")
	}
	if code, _ := post(filepath.Join(root, "new"), ".."); code != http.StatusBadRequest {
		t.Fatalf("非法名字应被拒绝，实际 %d", code)
	}
	if err := os.Mkdir(filepath.Join(root, "other"), 0o755); err != nil {
		t.Fatal(err)
	}
	if code, _ := post(filepath.Join(root, "other"), "new"); code != http.StatusBadRequest {
		t.Fatalf("重名应被拒绝，实际 %d", code)
	}
}
