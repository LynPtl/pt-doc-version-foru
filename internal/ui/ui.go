// Package ui 提供本机页面：列文件、看时间线、回滚、预览与对比。
//
// 只绑定 127.0.0.1，并强制带一次性访问密钥，避免本机其它程序顺手套取数据。
package ui

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"pt-doc-version-foru/internal/app"
	"pt-doc-version-foru/internal/diff"
	"pt-doc-version-foru/internal/store"
)

//go:embed index.html setup.html
var assets embed.FS

// Server 是本机 UI。
type Server struct {
	app *app.App
	key string

	mu     sync.Mutex
	briefs map[string]string // path|旧|新 → 一句话差异，进程内缓存

	swapMu sync.Mutex
	cur    http.Handler // 当前处理链；nil 表示下次请求按状态重建（引导 → 正式）

	// hits 记录页面被打开过几次（测试和排查用；启动器已经不再靠它判断浏览器）。
	hits atomic.Int64

	setupMu   sync.Mutex
	root      string // 引导模式：待初始化的工作目录
	needsInit bool
}

// New 构造服务并生成访问密钥。
func New(a *app.App) *Server {
	return &Server{app: a, key: newKey(), briefs: map[string]string{}}
}

// Key 返回访问密钥。
func (s *Server) Key() string { return s.key }

// SetKey 复用上次的页面密钥（只在 Listen 之前调用）。
// 同一存档跨重启保持同一个地址，旧标签页不会因为重启变成 403。
func (s *Server) SetKey(key string) {
	if key != "" {
		s.key = key
	}
}

// Listen 在 127.0.0.1 上启动，返回实际地址与关闭函数。
func (s *Server) Listen(port int) (string, func(), error) {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return "", nil, err
	}
	srv := &http.Server{Handler: s.Handler()}
	go srv.Serve(ln)
	addr := ln.Addr().String()
	url := fmt.Sprintf("http://%s/?k=%s", addr, s.key)
	return url, func() { srv.Close() }, nil
}

// Handler 返回当前该用的处理入口。
//
// 首次使用时先给初始化页；填完表单后同端口、同密钥切到正式页面，
// 所以「双击启动 → 填两个人名信息 → 直接用」不需要任何命令行步骤。
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.swapMu.Lock()
		h := s.cur
		s.swapMu.Unlock()
		if h == nil {
			h = s.build()
			s.swapMu.Lock()
			s.cur = h
			s.swapMu.Unlock()
		}
		h.ServeHTTP(w, r)
	})
}

// build 按当前状态组装处理链：还没初始化就只给引导页。
func (s *Server) build() http.Handler {
	if s.NeedsSetup() {
		return s.setupMux()
	}
	return s.appMux()
}

// appMux 返回带鉴权的正式页面路由。
func (s *Server) appMux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.guard(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		s.hits.Add(1)
		b, err := fs.ReadFile(assets, "index.html")
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(b)
	}))
	mux.HandleFunc("/api/status", s.guard(s.handleStatus))
	mux.HandleFunc("/api/docs", s.guard(s.handleDocs))
	mux.HandleFunc("/api/versions", s.guard(s.handleVersions))
	mux.HandleFunc("/api/briefs", s.guard(s.handleBriefs))
	mux.HandleFunc("/api/stamp", s.guard(s.handleStamp))
	mux.HandleFunc("/api/orphans", s.guard(s.handleOrphans))
	mux.HandleFunc("/api/resolve-pull", s.guard(s.handleResolvePull))
	mux.HandleFunc("/api/note", s.guard(s.handleNote))
	mux.HandleFunc("/api/preview", s.guard(s.handlePreview))
	mux.HandleFunc("/api/download", s.guard(s.handleDownload))
	mux.HandleFunc("/api/render", s.guard(s.handleRender))
	mux.HandleFunc("/api/sync", s.guard(s.handleSync))
	mux.HandleFunc("/api/diff", s.guard(s.handleDiffVersions))
	mux.HandleFunc("/api/checkin", s.guard(s.handleCheckin))
	mux.HandleFunc("/api/prepare", s.guard(s.handlePrepare))
	mux.HandleFunc("/api/llm", s.guard(s.handleLLM))
	mux.HandleFunc("/api/llm/test", s.guard(s.handleLLMTest))
	mux.HandleFunc("/api/llm/toggle", s.guard(s.handleLLMToggle))
	mux.HandleFunc("/api/office", s.guard(s.handleOffice))
	mux.HandleFunc("/api/pdf", s.guard(s.handlePDF))
	mux.HandleFunc("/api/restore", s.guard(s.handleRestore))
	mux.HandleFunc("/api/upload", s.guard(s.handleUpload))
	mux.HandleFunc("/api/delete", s.guard(s.handleDelete))
	mux.HandleFunc("/api/open-folder", s.guard(s.handleOpenFolder))
	return mux
}

func (s *Server) guard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		k := r.URL.Query().Get("k")
		if k == "" {
			k = r.Header.Get("X-Docvault-Key")
		}
		if k != s.key {
			http.Error(w, "无权访问：请使用启动时打印的链接", http.StatusForbidden)
			return
		}
		next(w, r)
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.Encode(v)
}

func fail(w http.ResponseWriter, err error) {
	writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	// 账号占用超过 30 分钟就顺手刷新一次（Gitee 没有容量接口，只能遍历 tree）
	if s.app.HasRemote() && s.app.MeasureStale(30*time.Minute) {
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		_, _ = s.app.MeasureAccount(ctx)
		cancel()
	}
	st := s.app.Status()
	writeJSON(w, 200, map[string]any{
		"ok":         true,
		"active":     st.Active,
		"shardMB":    float64(st.ShardBytes) / (1 << 20),
		"usedMB":     float64(st.UsedBytes) / (1 << 20),
		"limitMB":    float64(st.LimitBytes) / (1 << 20),
		"quotaMB":    float64(st.QuotaBytes) / (1 << 20),
		"baselineMB": float64(st.Baseline) / (1 << 20),
		"othersMB":   float64(st.OthersBytes) / (1 << 20),
		"measured":   st.Measured,
		"measuredAt": st.OthersAt.Unix(),
		"shards":     st.Shards,
		"sealed":     st.Sealed,
		"pending":    st.Pending,
		"pullError":  st.PullError,
		"files":      s.app.Files(),
	})
}

func (s *Server) handleDocs(w http.ResponseWriter, r *http.Request) {
	changed := r.URL.Query().Get("changed") == "1"
	docs, err := s.app.ListDocs(changed)
	if err != nil {
		fail(w, err)
		return
	}
	type item struct {
		Path     string  `json:"path"`
		SizeKB   float64 `json:"sizeKB"`
		Modified string  `json:"modified"`
		Changed  bool    `json:"changed"`
		Tracked  bool    `json:"tracked"`
		Note     string  `json:"note"`
	}
	out := make([]item, 0, len(docs))
	for _, d := range docs {
		out = append(out, item{
			Path:     d.Path,
			SizeKB:   float64(d.Size) / 1024,
			Modified: d.Modified.Format("2006-01-02 15:04"),
			Changed:  d.Changed,
			Tracked:  d.Tracked,
			Note:     d.LastNote,
		})
	}
	writeJSON(w, 200, map[string]any{"ok": true, "docs": out})
}

func (s *Server) handleVersions(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	if path == "" {
		fail(w, fmt.Errorf("缺少 path 参数"))
		return
	}
	vs, err := s.app.Log(path)
	if err != nil {
		fail(w, err)
		return
	}
	type item struct {
		Hash  string `json:"hash"`
		Time  string `json:"time"`
		Note  string `json:"note"`
		Repo  string `json:"repo"`
		Short string `json:"short"`
	}
	out := make([]item, 0, len(vs))
	for _, v := range vs {
		short := v.Hash
		if len(short) > 7 {
			short = short[:7]
		}
		out = append(out, item{Hash: v.Hash, Time: v.Time.Format("2006-01-02 15:04"), Note: v.Note, Repo: v.Repo, Short: short})
	}
	writeJSON(w, 200, map[string]any{"ok": true, "versions": out})
}

// handleResolvePull 以远端为准；本机文件保留在工作区，重新存档即可。
func (s *Server) handleResolvePull(w http.ResponseWriter, r *http.Request) {
	backups, err := s.app.KeepRemoteFromPull()
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "count": len(backups)})
}

// handleOrphans 列出「历史里有、工作区里没了」的文件，分页给页面用。
func (s *Server) handleOrphans(w http.ResponseWriter, r *http.Request) {
	all, err := s.app.Orphans()
	if err != nil {
		fail(w, err)
		return
	}
	q := r.URL.Query()
	page := 1
	if v, err := strconv.Atoi(q.Get("page")); err == nil && v > 0 {
		page = v
	}
	size := 20
	if v, err := strconv.Atoi(q.Get("size")); err == nil && v > 0 && v <= 100 {
		size = v
	}
	start := (page - 1) * size
	if start > len(all) {
		start = len(all)
	}
	end := start + size
	if end > len(all) {
		end = len(all)
	}
	type item struct {
		Path    string `json:"path"`
		Version string `json:"version"`
		Short   string `json:"short"`
		Note    string `json:"note"`
		Time    string `json:"time"`
	}
	items := make([]item, 0, end-start)
	for _, d := range all[start:end] {
		short := d.LastVersion
		if len(short) > 7 {
			short = short[:7]
		}
		items = append(items, item{
			Path: d.Path, Version: d.LastVersion, Short: short,
			Note: d.LastNote, Time: d.Modified.Format("2006-01-02 15:04"),
		})
	}
	writeJSON(w, 200, map[string]any{"ok": true, "total": len(all), "page": page, "size": size, "items": items})
}

// handleStamp 给页面轮询用：只读各仓 HEAD，代价很小。
func (s *Server) handleStamp(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"ok": true, "stamp": s.app.Stamp()})
}

// handleBriefs 给时间线上每一版配一句「这版改了什么」。
// 每对相邻版本都要解析两份文档，所以限 1.5 秒、最多 20 条，结果缓存在进程内。
func (s *Server) handleBriefs(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	if path == "" {
		fail(w, fmt.Errorf("缺少 path 参数"))
		return
	}
	vs, err := s.app.Log(path)
	if err != nil {
		fail(w, err)
		return
	}
	out := map[string]string{}
	deadline := time.Now().Add(1500 * time.Millisecond)
	for i := 0; i+1 < len(vs) && i < 20; i++ {
		newer, older := vs[i], vs[i+1]
		key := path + "|" + older.Hash + "|" + newer.Hash
		s.mu.Lock()
		cached, ok := s.briefs[key]
		s.mu.Unlock()
		if !ok {
			if time.Now().After(deadline) {
				break // 剩下的让下一次请求接着算，已经算过的不会再算
			}
			changes, err := s.app.DiffVersions(path, older.Hash, newer.Hash)
			if err != nil {
				cached = ""
			} else {
				cached = summarize(changes)
			}
			s.mu.Lock()
			s.briefs[key] = cached
			s.mu.Unlock()
		}
		if cached != "" {
			out[newer.Hash] = cached
		}
	}
	writeJSON(w, 200, map[string]any{"ok": true, "briefs": out})
}

// summarize 把段落差异压成一句人话：改 2 段、增 1 段；金额由 30 万改为 38 万。
func summarize(changes []diff.Change) string {
	if len(changes) == 0 {
		return "内容没变"
	}
	var add, del, mod int
	sample := ""
	for _, c := range changes {
		switch c.Kind {
		case diff.Added:
			add++
		case diff.Removed:
			del++
		case diff.Modified:
			mod++
		}
	}
	if mod > 0 || add > 0 || del > 0 {
		for _, c := range changes {
			if c.Kind == diff.Modified {
				sample = c.New
				break
			}
		}
	}
	if sample == "" {
		for _, c := range changes {
			if c.Kind == diff.Added {
				sample = c.New
				break
			}
		}
	}
	if sample == "" {
		for _, c := range changes {
			if c.Kind == diff.Removed {
				sample = c.Old
				break
			}
		}
	}

	var parts []string
	if mod > 0 {
		parts = append(parts, fmt.Sprintf("改 %d 段", mod))
	}
	if add > 0 {
		parts = append(parts, fmt.Sprintf("增 %d 段", add))
	}
	if del > 0 {
		parts = append(parts, fmt.Sprintf("删 %d 段", del))
	}
	head := strings.Join(parts, "、")
	sample = strings.Join(strings.Fields(sample), " ")
	sample = strings.TrimSpace(sample)
	sample = strings.TrimRight(sample, "。；;，,、!?！？")
	if sample == "" {
		return head
	}
	budget := 48 - len([]rune(head)) - 1
	if budget < 6 {
		return head
	}
	r := []rune(sample)
	if len(r) > budget {
		sample = string(r[:budget-1]) + "…"
	}
	return head + "；" + sample
}

// handleNote 改写某一版的说明。历史本身不改，只覆盖显示用的文字。
func (s *Server) handleNote(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path    string `json:"path"`
		Version string `json:"version"`
		Note    string `json:"note"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		fail(w, err)
		return
	}
	if err := s.app.SetNote(req.Path, req.Version, req.Note); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	pv, err := s.app.Preview(r.URL.Query().Get("path"), r.URL.Query().Get("version"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "preview": pv})
}

func (s *Server) handleSync(w http.ResponseWriter, r *http.Request) {
	if err := s.app.Sync(); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "pending": s.app.Status().Pending})
}

func (s *Server) handleRender(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	html, err := s.app.RenderVersion(q.Get("path"), q.Get("version"))
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src data:; style-src 'unsafe-inline'")
	w.Write([]byte(html))
}

func (s *Server) handleDiffVersions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	changes, err := s.app.DiffVersions(q.Get("path"), q.Get("a"), q.Get("b"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "changes": changes})
}

func (s *Server) handleDownload(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	path := q.Get("path")
	version := q.Get("version")
	content, err := s.app.VersionBytes(path, version)
	if err != nil {
		fail(w, err)
		return
	}
	short := version
	if len(short) > 7 {
		short = short[:7]
	}
	ext := filepath.Ext(path)
	base := strings.TrimSuffix(filepath.Base(path), ext)
	name := fmt.Sprintf("%s-v%s%s", base, short, ext)

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q; filename*=UTF-8''%s",
		asciiName(base)+"-v"+short+ext, url.PathEscape(name)))
	w.Write(content)
}

func asciiName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 128 {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "document"
	}
	return b.String()
}

func (s *Server) handleCheckin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Paths []string `json:"paths"`
		Note  string   `json:"note"`
		Files []struct {
			Path string `json:"path"`
			Note string `json:"note"`
		} `json:"files"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		fail(w, err)
		return
	}
	var vs []store.Version
	var err error
	if len(req.Files) > 0 {
		paths := make([]string, 0, len(req.Files))
		notes := make(map[string]string, len(req.Files))
		for _, f := range req.Files {
			paths = append(paths, f.Path)
			notes[f.Path] = f.Note
		}
		vs, err = s.app.CheckinNotes(paths, notes)
	} else {
		vs, err = s.app.Checkin(req.Paths, req.Note)
	}
	if err != nil {
		fail(w, err)
		return
	}
	var msgs []string
	for _, v := range vs {
		for _, d := range v.Docs {
			s := v.Hash
			if len(s) > 7 {
				s = s[:7]
			}
			msgs = append(msgs, d.Path+" → "+s+"："+v.Note)
		}
	}
	writeJSON(w, 200, map[string]any{"ok": true, "saved": msgs})
}

func (s *Server) handlePrepare(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Paths []string `json:"paths"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		fail(w, err)
		return
	}
	props, err := s.app.Prepare(req.Paths)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "proposals": props})
}

func (s *Server) handleLLM(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, 200, map[string]any{"ok": true, "llm": s.app.LLMStatus()})
		return
	}
	var req struct {
		Base  string `json:"base"`
		Model string `json:"model"`
		Key   string `json:"key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		fail(w, err)
		return
	}
	if err := s.app.SetLLM(req.Base, req.Model, req.Key); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "llm": s.app.LLMStatus()})
}

func (s *Server) handleLLMToggle(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Disabled bool `json:"disabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		fail(w, err)
		return
	}
	if err := s.app.SetLLMDisabled(req.Disabled); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "llm": s.app.LLMStatus()})
}

func (s *Server) handleOffice(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"ok": true, "office": s.app.OfficeStatus()})
}

func (s *Server) handlePDF(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	data, available, err := s.app.PDFPreview(q.Get("path"), q.Get("version"))
	if err != nil {
		fail(w, err)
		return
	}
	if !available {
		http.Error(w, "没有检测到 LibreOffice", http.StatusUnsupportedMediaType)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", "inline")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Write(data)
}

func (s *Server) handleLLMTest(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Base  string `json:"base"`
		Model string `json:"model"`
		Key   string `json:"key"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	if err := s.app.TestLLMConfig(ctx, req.Base, req.Model, req.Key); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) handleRestore(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path    string `json:"path"`
		Version string `json:"version"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		fail(w, err)
		return
	}
	v, err := s.app.Restore(req.Path, req.Version)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "version": v.Hash, "note": v.Note})
}

// handleUpload 把上传文件写进工作目录，并自动记一版。
func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 60<<20)
	if err := r.ParseMultipartForm(60 << 20); err != nil {
		fail(w, fmt.Errorf("读取上传失败（单个文件上限 50 MB）: %w", err))
		return
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		fail(w, fmt.Errorf("没有收到文件: %w", err))
		return
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		fail(w, err)
		return
	}
	res, err := s.app.ImportFile(r.FormValue("target"), data, hdr.Filename, r.FormValue("mode"))
	if err != nil {
		fail(w, err)
		return
	}
	// 导入也走与「存档」相同的说明生成：模型可用就当次生成；
	// 模型不可用时 Prepare 会退回规则说明。不要把「导入」当成固定版本说明。
	vs, saveErr := s.app.Checkin([]string{res.Path}, "")
	if saveErr != nil {
		// 文件不是可解析的 docx/xlsx/pptx 时，说明生成会失败；不能因此不存档。
		fallback := "导入"
		if res.Replaced {
			fallback = "覆盖导入"
		}
		vs, saveErr = s.app.Checkin([]string{res.Path}, fallback)
	}
	out := map[string]any{
		"ok": true, "path": res.Path, "mode": res.Mode,
		"replaced": res.Replaced, "backup": res.Backup, "size": res.Size,
	}
	if saveErr != nil {
		out["saved"] = false
		out["save_error"] = saveErr.Error()
	} else {
		out["saved"] = true
		if len(vs) > 0 {
			out["version"] = vs[0].Hash
			out["note"] = vs[0].Note
		}
	}
	writeJSON(w, 200, out)
}

// openFolder 可以在测试里替换，避免真的弹出资源管理器。
var openFolder = openFolderImpl

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		fail(w, err)
		return
	}
	if err := s.app.RemoveDocument(req.Path); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) handleOpenFolder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	dir, err := s.app.DirToOpen(req.Path)
	if err != nil {
		fail(w, err)
		return
	}
	if err := openFolder(dir); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

// parsePort 兼容 "0"（随机端口）。
func parsePort(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 0 || n > 65535 {
		return 0
	}
	return n
}

// ParsePort 给 CLI 用。
func ParsePort(s string) int { return parsePort(s) }
