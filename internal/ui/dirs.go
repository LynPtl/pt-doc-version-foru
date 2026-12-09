package ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// 引导页的文件夹浏览器：浏览器的文件选择控件拿不到完整路径，所以由本机服务
// 列目录、页面里点选。只在还没初始化时开放。

type dirEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

func (s *Server) handleDirs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "只支持 GET", http.StatusMethodNotAllowed)
		return
	}
	if !s.NeedsSetup() {
		fail(w, errors.New("这个文件夹已经初始化过了，刷新页面即可"))
		return
	}
	dirs, path, parent, err := listDirs(strings.TrimSpace(r.URL.Query().Get("path")))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"path":   path,
		"parent": parent,
		"dirs":   dirs,
	})
}

// handleNewDir 在引导页的文件夹浏览器里新建一个子目录。
func (s *Server) handleNewDir(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "需要 POST", http.StatusMethodNotAllowed)
		return
	}
	if !s.NeedsSetup() {
		fail(w, errors.New("这个文件夹已经初始化过了，刷新页面即可"))
		return
	}
	var in struct {
		Parent string `json:"parent"`
		Name   string `json:"name"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in); err != nil {
		fail(w, errors.New("表单内容读不懂"))
		return
	}
	parent := strings.TrimSpace(in.Parent)
	name := strings.TrimSpace(in.Name)
	if parent == "" {
		fail(w, errors.New("先进入一个磁盘，再新建文件夹"))
		return
	}
	if name == "" {
		fail(w, errors.New("请填新文件夹的名字"))
		return
	}
	if err := checkDirName(name); err != nil {
		fail(w, err)
		return
	}
	abs, err := filepath.Abs(parent)
	if err != nil {
		fail(w, fmt.Errorf("路径看不懂：%w", err))
		return
	}
	st, err := os.Stat(abs)
	if err != nil || !st.IsDir() {
		fail(w, errors.New("当前文件夹不存在，刷新列表再试"))
		return
	}
	target := filepath.Join(abs, name)
	if err := os.Mkdir(target, 0o755); err != nil {
		if errors.Is(err, os.ErrExist) {
			fail(w, errors.New("已经有同名的文件或文件夹了"))
			return
		}
		fail(w, fmt.Errorf("建不了文件夹：%w", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "dir": target})
}

// handleRenameDir 重命名当前文件夹。
func (s *Server) handleRenameDir(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "需要 POST", http.StatusMethodNotAllowed)
		return
	}
	if !s.NeedsSetup() {
		fail(w, errors.New("这个文件夹已经初始化过了，刷新页面即可"))
		return
	}
	var in struct {
		Path string `json:"path"`
		Name string `json:"name"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in); err != nil {
		fail(w, errors.New("表单内容读不懂"))
		return
	}
	path := strings.TrimSpace(in.Path)
	name := strings.TrimSpace(in.Name)
	if path == "" {
		fail(w, errors.New("先选一个文件夹"))
		return
	}
	if name == "" {
		fail(w, errors.New("请填新的文件夹名字"))
		return
	}
	if err := checkDirName(name); err != nil {
		fail(w, err)
		return
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		fail(w, fmt.Errorf("路径看不懂：%w", err))
		return
	}
	st, err := os.Stat(abs)
	if err != nil || !st.IsDir() {
		fail(w, errors.New("这个文件夹不存在，刷新列表再试"))
		return
	}
	if filepath.Dir(abs) == abs {
		fail(w, errors.New("磁盘根目录不能重命名"))
		return
	}
	target := filepath.Join(filepath.Dir(abs), name)
	if target == abs {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "dir": abs})
		return
	}
	if _, err := os.Stat(target); err == nil {
		fail(w, errors.New("已经有同名的文件或文件夹了"))
		return
	}
	if err := os.Rename(abs, target); err != nil {
		fail(w, fmt.Errorf("改名失败：%w", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "dir": target})
}

// checkDirName 校验用户输入的文件夹名。
func checkDirName(name string) error {
	if name == "." || name == ".." || strings.ContainsAny(name, `\/:*?"<>|`) || strings.HasSuffix(name, ".") {
		return errors.New(`名字里不能包含 \ / : * ? " < > |，也不能以点结尾`)
	}
	if len([]rune(name)) > 80 {
		return errors.New("名字太长了，80 个字以内就够")
	}
	return nil
}

// listDirs 列出目录下的子目录；path 为空时列出磁盘。
// path 返回规范化后的绝对路径，parent 为空表示上一级是磁盘列表。
func listDirs(raw string) (dirs []dirEntry, path, parent string, err error) {
	dirs = make([]dirEntry, 0) // 空目录也要序列化成 []，不能是 null
	if raw == "" {
		for _, d := range listDrives() {
			dirs = append(dirs, dirEntry{Name: d, Path: d})
		}
		return dirs, "", "", nil
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		return nil, "", "", fmt.Errorf("路径看不懂：%w", err)
	}
	st, err := os.Stat(abs)
	if err != nil {
		return nil, "", "", fmt.Errorf("打不开「%s」：%w", abs, err)
	}
	if !st.IsDir() {
		return nil, "", "", errors.New("选中的不是文件夹")
	}
	ents, err := os.ReadDir(abs)
	if err != nil {
		return nil, "", "", fmt.Errorf("打不开「%s」：%w", abs, err)
	}
	for _, e := range ents {
		if e.IsDir() {
			dirs = append(dirs, dirEntry{Name: e.Name(), Path: filepath.Join(abs, e.Name())})
		}
	}
	sort.Slice(dirs, func(i, j int) bool {
		return strings.ToLower(dirs[i].Name) < strings.ToLower(dirs[j].Name)
	})
	up := filepath.Dir(abs)
	if up == abs {
		up = "" // 磁盘根目录的上一级是磁盘列表
	}
	return dirs, abs, up, nil
}
