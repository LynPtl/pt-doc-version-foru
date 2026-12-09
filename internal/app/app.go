// Package app 把存储层、索引层和分片策略拼成一个可用的产品内核。
package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/go-git/go-git/v5/plumbing/transport"
	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"

	"pt-doc-version-foru/internal/cred"
	"pt-doc-version-foru/internal/diff"
	"pt-doc-version-foru/internal/doc"
	"pt-doc-version-foru/internal/index"
	"pt-doc-version-foru/internal/msg"
	"pt-doc-version-foru/internal/note"
	"pt-doc-version-foru/internal/remote"
	"pt-doc-version-foru/internal/store"
)

// Author 是提交者身份。
type Author = store.Author

var (
	// ErrOutside 表示要操作的文件不在工作目录内。
	ErrOutside = errors.New("该文件不在「我的文档」里，无法存档")
	// ErrNoShard 表示没有可写入的分片仓。
	ErrNoShard = errors.New("找不到可写入的仓库")
	// ErrShardNameTaken 表示远端已有同名仓库，不能覆盖。
	ErrShardNameTaken = errors.New("远端已有同名仓库")
)

const (
	stateDir  = ".docvault"
	stateFile = "state.json"
	indexFile = "index.json"
	reposDir  = "repos"

	// DefaultLimitBytes 是单仓封存阈值：500MB 上限 − 50MB 单文件上限。
	DefaultLimitBytes int64 = (500 - 50) << 20
	// DefaultQuotaBytes 是账号总容量（Gitee 免费社区版 5 GB）。
	DefaultQuotaBytes int64 = 5120 << 20
	// DefaultRepo 是第一个分片仓的名字。
	DefaultRepo = "docs-001"
	// DefaultPrefix 是分片仓的默认前缀。
	DefaultPrefix = "docs"
)

// Options 是初始化参数。
type Options struct {
	Author        Author
	Remote        string // 本地裸仓库基地址（离线模拟）；与 API 二选一
	API           RepoAPI
	Username      string // 托管平台账号名，仅用于展示与 URL
	Token         string // 私人令牌；Init 时用 DPAPI 加密写入 .docvault/cred
	LimitBytes    int64
	QuotaBytes    int64  // 账号总容量；0 表示用默认 5 GB
	BaselineBytes int64  // 账号在接入前已被占用的容量
	Prefix        string // 分片仓前缀，默认 docs
	Notes         note.Generator
}

// RepoAPI 是托管平台的建仓能力，便于测试注入。
type RepoAPI interface {
	ListRepos(ctx context.Context) (map[string]bool, error)
	CreateRepo(ctx context.Context, name string, private bool) error
	RepoURL(name string) string
	Usage(ctx context.Context) ([]remote.RepoUsage, error)
}

// Shard 是一个物理分片仓的元数据。
type Shard struct {
	Name   string `json:"name"`
	Sealed bool   `json:"sealed"`
}

type state struct {
	Author        Author  `json:"author"`
	Provider      string  `json:"provider"` // local / gitee
	Username      string  `json:"username,omitempty"`
	Remote        string  `json:"remote,omitempty"`
	LimitBytes    int64   `json:"limit_bytes"`
	QuotaBytes    int64   `json:"quota_bytes,omitempty"`
	BaselineBytes int64   `json:"baseline_bytes,omitempty"`
	OthersBytes   int64   `json:"others_bytes,omitempty"`       // 账号内其它仓库的实测占用
	OthersAt      int64   `json:"others_measured_at,omitempty"` // Unix 秒
	Prefix        string  `json:"prefix,omitempty"`
	Active        string  `json:"active"`
	Shards        []Shard `json:"shards"`
	Pending       bool    `json:"pending"`
	LastPull      int64   `json:"last_pull,omitempty"`
	PullError     string  `json:"pull_error,omitempty"` // 上次自动拉取失败/冲突的原因
}

// App 是一个工作目录上的完整会话。
type App struct {
	root        string
	st          state
	idx         *index.Index
	repos       map[string]*store.Repo
	api         RepoAPI
	token       string
	tokenSource string
	notes       note.Generator
	settings    appSettings
}

// Init 在工作目录上建立第一个分片仓与本地状态。
func Init(root string, o Options) (*App, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if o.LimitBytes <= 0 {
		o.LimitBytes = DefaultLimitBytes
	}
	if o.QuotaBytes <= 0 {
		o.QuotaBytes = DefaultQuotaBytes
	}
	if err := os.MkdirAll(filepath.Join(abs, stateDir, reposDir), 0o755); err != nil {
		return nil, err
	}

	prefix := o.Prefix
	if prefix == "" {
		prefix = DefaultPrefix
	}
	first := fmt.Sprintf("%s-001", prefix)

	st := state{
		Author:        o.Author,
		Remote:        o.Remote,
		LimitBytes:    o.LimitBytes,
		QuotaBytes:    o.QuotaBytes,
		BaselineBytes: o.BaselineBytes,
		Prefix:        prefix,
		Active:        first,
		Shards:        []Shard{{Name: first}},
	}
	if o.API != nil {
		st.Provider = "gitee"
		st.Username = o.Username
	}

	a := &App{root: abs, st: st, repos: map[string]*store.Repo{}, api: o.API, token: o.Token, notes: o.Notes, settings: loadSettings(abs)}
	if o.Token != "" {
		a.tokenSource = "provided"
	} else {
		a.tokenSource = "none"
	}

	// 令牌必须能跨进程使用：agent 每次 reload 都是新进程。用 DPAPI 加密落盘。
	if o.Token != "" {
		if err := cred.Open(filepath.Join(abs, stateDir)).Save(o.Token); err != nil && !errors.Is(err, cred.ErrUnsupported) {
			return nil, fmt.Errorf("无法安全保存令牌: %w", err)
		}
	}
	if a.notes == nil {
		a.notes = generatorFromSettings(a)
	}

	joined := false
	if o.API != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		names, lerr := a.remoteShardNames(ctx)
		cancel()
		if lerr != nil {
			return nil, fmt.Errorf("读取远端仓库列表失败: %w", lerr)
		}
		if len(names) > 0 {
			// 这个账号下已经有历史（多半是另一台电脑建的）：接上它，不另起一条链。
			a.st.Shards = make([]Shard, len(names))
			for i, n := range names {
				a.st.Shards[i] = Shard{Name: n}
			}
			a.st.Active = names[len(names)-1]
			for _, n := range names {
				gitDir := filepath.Join(abs, stateDir, reposDir, n)
				// 本地已经有这个分片仓（状态文件丢了之类）：先复用，别拿远端覆盖本地。
				if _, err := os.Stat(gitDir); err == nil {
					if rp, oerr := store.Open(gitDir, abs, n, o.Author); oerr == nil {
						a.repos[n] = rp
						continue
					}
				}
				url, auth := a.pushTarget(n)
				rp, cerr := store.Clone(gitDir, abs, n, o.Author, url, auth)
				if cerr != nil {
					return nil, fmt.Errorf("拉取远端仓库 %s 失败: %w", n, cerr)
				}
				a.repos[n] = rp
			}
			joined = true
		} else if err := a.claimRemoteShard(first); err != nil {
			return nil, err
		}
		// 顺手测量一次账号占用：Gitee 没有容量字段，只能自己算。
		mctx, mcancel := context.WithTimeout(context.Background(), 20*time.Second)
		_, _ = a.MeasureAccount(mctx)
		mcancel()
	}

	if _, err := a.ensureRepo(a.st.Active); err != nil {
		return nil, err
	}
	ix, err := index.Open(filepath.Join(abs, stateDir, indexFile))
	if err != nil {
		return nil, err
	}
	a.idx = ix
	if joined {
		if err := a.mergeIndexFromHistory(); err != nil {
			return nil, err
		}
	}
	if err := a.saveState(); err != nil {
		return nil, err
	}
	return a, nil
}

// Open 打开已有工作目录；状态或索引缺失时从磁盘与历史重建。
func Open(root string) (*App, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	st, err := loadState(abs)
	recovered := false
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		st, err = recoverState(abs, DefaultLimitBytes)
		if err != nil {
			return nil, err
		}
		recovered = true
	}
	token := os.Getenv("DOCVAULT_TOKEN")
	tokenSource := "env"
	if token == "" {
		if saved, err := cred.Open(filepath.Join(abs, stateDir)).Load(); err == nil && saved != "" {
			token = saved
			tokenSource = "saved"
		} else {
			tokenSource = "none"
		}
	}
	a := &App{root: abs, st: st, repos: map[string]*store.Repo{}, token: token, tokenSource: tokenSource, settings: loadSettings(abs)}
	a.notes = generatorFromSettings(a)
	if st.Provider == "gitee" && a.token != "" {
		a.api = remote.NewGitee(st.Username, a.token)
	}
	for _, s := range st.Shards {
		if _, err := a.ensureRepo(s.Name); err != nil {
			return nil, err
		}
	}
	ix, err := index.Open(filepath.Join(abs, stateDir, indexFile))
	if err != nil {
		return nil, err
	}
	if ix.Len() == 0 {
		docs, derr := a.allDocs()
		if derr != nil {
			return nil, derr
		}
		if len(docs) > 0 {
			if err := ix.Merge(docs); err != nil {
				return nil, err
			}
			if err := ix.Save(filepath.Join(abs, stateDir, indexFile)); err != nil {
				return nil, err
			}
		}
	}
	a.idx = ix
	if recovered {
		if err := a.saveState(); err != nil {
			return nil, err
		}
	}
	a.maybePull()
	return a, nil
}

// Root 返回工作目录。
func (a *App) Root() string { return a.root }

// Active 返回当前可写入的分片仓名。
func (a *App) Active() string { return a.st.Active }

// HasToken 表示当前进程是否拿得到令牌（环境变量或已保存的凭据）。
func (a *App) HasToken() bool { return a.token != "" }

// TokenSource 返回令牌来源：env / saved / none。
func (a *App) TokenSource() string { return a.tokenSource }

// Files 返回已登记的文件数。
func (a *App) Files() int { return a.idx.Len() }

// Status 是容量看门狗需要的数字。
type Status struct {
	Active      string
	ShardBytes  int64 // 当前分片仓占用
	UsedBytes   int64 // 全账号占用 = 我方仓库 + 其它仓库（实测或登记）
	LimitBytes  int64 // 单仓封存阈值
	QuotaBytes  int64 // 账号总容量
	Baseline    int64 // 手工登记的其它仓库占用
	OthersBytes int64 // 自动实测的其它仓库占用
	OthersAt    time.Time
	Measured    bool   // 是否已有自动测量结果
	PullError   string // 上次自动拉取的问题（远端有新提交但本地也有）
	Shards      int
	Sealed      int
	Pending     bool
}

// Status 返回当前容量状况。
func (a *App) Status() Status {
	s := Status{
		Active:      a.st.Active,
		LimitBytes:  a.st.LimitBytes,
		QuotaBytes:  a.st.QuotaBytes,
		OthersAt:    time.Unix(a.st.OthersAt, 0),
		Measured:    a.st.OthersAt > 0,
		Shards:      len(a.st.Shards),
		Pending:     a.st.Pending,
		Baseline:    a.st.BaselineBytes,
		OthersBytes: a.st.OthersBytes,
		PullError:   a.st.PullError,
	}
	var ours int64
	for _, sh := range a.st.Shards {
		r := a.repos[sh.Name]
		if r == nil {
			continue
		}
		b, err := r.Bytes()
		if err != nil {
			continue
		}
		ours += b
		s.UsedBytes += b
		if sh.Name == a.st.Active {
			s.ShardBytes = b
		}
		if sh.Sealed {
			s.Sealed++
		}
	}
	// 其它仓库：优先用自动实测，其次用手工登记
	others := a.st.OthersBytes
	if a.st.OthersAt == 0 {
		others = a.st.BaselineBytes
	}
	s.UsedBytes += others
	return s
}

// gen 返回说明生成器；没有配置模型时用规则兜底。
func (a *App) gen() note.Generator {
	if a.notes != nil {
		return a.notes
	}
	return note.Rule{}
}

// Proposal 是一条待确认的版本说明。
type Proposal struct {
	Path        string `json:"path"`
	Note        string `json:"note"`
	Added       int    `json:"added"`
	Removed     int    `json:"removed"`
	Modified    int    `json:"modified"`
	First       bool   `json:"first"`       // 首次存档，没有可比较的上一版
	Unsupported bool   `json:"unsupported"` // 该类型无法比对内容
	Fallback    bool   `json:"fallback"`    // 配了模型但调用失败，本次用了规则
}

// Prepare 计算每个文件的段落差异并预填说明，供用户确认后再存档。
func (a *App) Prepare(paths []string) ([]Proposal, error) {
	rel, err := a.relAll(paths)
	if err != nil {
		return nil, err
	}

	proposals := make([]Proposal, 0, len(rel))
	var pending []int
	var files []note.FileDiff

	for _, p := range rel {
		pr := Proposal{Path: p}
		if !doc.Supported(p) {
			pr.Unsupported = true
			proposals = append(proposals, pr)
			continue
		}

		curBytes, err := os.ReadFile(filepath.Join(a.root, filepath.FromSlash(p)))
		if err != nil {
			return nil, fmt.Errorf("读取 %s: %w", p, err)
		}
		cur, err := doc.ParagraphsBytes(p, curBytes)
		if err != nil {
			return nil, err
		}

		var prev []string
		if src, _ := a.locate(p); src != nil {
			vs, _ := src.Versions(p)
			if len(vs) > 0 {
				if b, err := src.FileAt(vs[0].Hash, p); err == nil {
					prev, _ = doc.ParagraphsBytes(p, b)
				}
			}
		}

		changes := diff.Paragraphs(prev, cur)
		pr.First = len(prev) == 0
		pr.Added, pr.Removed, pr.Modified = diff.Summary(changes)
		proposals = append(proposals, pr)

		idx := len(proposals) - 1
		pending = append(pending, idx)
		files = append(files, note.FileDiff{Path: p, Changes: changes})
	}

	if len(files) > 0 {
		fallback := false
		notes, err := a.gen().Generate(context.Background(), files)
		if err != nil {
			// 模型不可用时退回规则说明，绝不因为写不出说明就存不了档
			notes, _ = note.Rule{}.Generate(context.Background(), files)
			fallback = true
		}
		for i, idx := range pending {
			proposals[idx].Note = notes[i]
			proposals[idx].Fallback = fallback
			if proposals[idx].First {
				proposals[idx].Note = "首次存档"
			}
		}
	}
	return proposals, nil
}

// Checkin 存档一批文件。note 为空时按段落差异逐文件生成说明。
func (a *App) Checkin(paths []string, note string) ([]store.Version, error) {
	if unlock, err := a.lock(); err == nil {
		defer unlock()
	} else {
		return nil, err
	}

	if len(paths) == 0 {
		return nil, errors.New("请指定要存档的文件")
	}
	if note == "" {
		props, err := a.Prepare(paths)
		if err != nil {
			return nil, err
		}
		var out []store.Version
		for _, p := range props {
			n := p.Note
			if n == "" {
				n = "存档"
			}
			vs, err := a.checkinResolved([]string{p.Path}, n)
			if errors.Is(err, store.ErrNoChange) {
				continue
			}
			if err != nil {
				return out, err
			}
			out = append(out, vs...)
		}
		if len(out) == 0 {
			return nil, store.ErrNoChange
		}
		return out, nil
	}
	rel, err := a.relAll(paths)
	if err != nil {
		return nil, err
	}
	return a.checkinResolved(rel, note)
}

// CheckinNotes 逐文件提交，每个文件用自己确认过的说明。
func (a *App) CheckinNotes(paths []string, notes map[string]string) ([]store.Version, error) {
	if unlock, err := a.lock(); err == nil {
		defer unlock()
	} else {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, errors.New("请指定要存档的文件")
	}
	rel, err := a.relAll(paths)
	if err != nil {
		return nil, err
	}
	var out []store.Version
	for _, p := range rel {
		n := strings.TrimSpace(notes[p])
		if n == "" {
			n = "存档"
		}
		vs, err := a.checkinResolved([]string{p}, n)
		if errors.Is(err, store.ErrNoChange) {
			continue
		}
		if err != nil {
			return out, err
		}
		out = append(out, vs...)
	}
	if len(out) == 0 {
		return nil, store.ErrNoChange
	}
	return out, nil
}

// checkinResolved 接收已规范化的相对路径。
func (a *App) checkinResolved(rel []string, note string) ([]store.Version, error) {
	var carry, normal []string
	for _, p := range rel {
		if _, sealed := a.locate(p); sealed {
			carry = append(carry, p)
		} else {
			normal = append(normal, p)
		}
	}

	ids := make(map[string]string, len(rel))
	for _, p := range rel {
		ids[p] = a.idx.Resolve(p)
	}

	active := a.repos[a.st.Active]
	var out []store.Version

	if len(normal) > 0 {
		v, err := active.CheckinWith(normal, note, ids, "auto", "")
		if err != nil && !errors.Is(err, store.ErrNoChange) {
			return nil, err
		}
		if err == nil {
			out = append(out, v)
		}
	}

	// 上一版在已封存的仓里：在 active 仓建承接提交，doc_id 不变。
	for _, p := range carry {
		src, hash := a.sourceOf(p)
		v, err := active.CheckinWith([]string{p}, note, ids, "carry", src+"@"+short(hash))
		if errors.Is(err, store.ErrNoChange) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}

	if len(out) == 0 {
		return nil, store.ErrNoChange
	}
	if err := a.idx.Save(a.indexPath()); err != nil {
		return nil, err
	}
	if err := a.afterWrite(); err != nil {
		return out, err
	}
	return out, nil
}

// Stamp 是「历史有没有变」的廉价指纹：各分片仓 HEAD 加当前仓。
// 页面靠它轮询，不必每次重新列举整个工作目录。
func (a *App) Stamp() string {
	var b strings.Builder
	b.WriteString("active=" + a.st.Active)
	for _, sh := range a.st.Shards {
		r := a.repos[sh.Name]
		if r == nil {
			continue
		}
		if h, ok := r.HeadHash(); ok {
			b.WriteString("\n" + sh.Name + "=" + h.String())
		}
	}
	return b.String()
}

// Log 返回某个文件的历史，跨全部分片仓，最新在前。
func (a *App) Log(path string) ([]store.Version, error) {
	rp, err := a.relAll([]string{path})
	if err != nil {
		return nil, err
	}
	var out []store.Version
	for _, sh := range a.st.Shards {
		r := a.repos[sh.Name]
		if r == nil {
			continue
		}
		vs, err := r.Versions(rp[0])
		if err != nil {
			return nil, err
		}
		out = append(out, vs...)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Time.Equal(out[j].Time) {
			return out[i].Time.After(out[j].Time)
		}
		// 同一秒内：后建的分片仓更新
		return out[i].Repo > out[j].Repo
	})
	// 提交信息不能改，但用户可以事后让助手把说明写得更像人话；
	// 覆盖只存在本地 notes.json，键是版本哈希。
	if ov := a.loadNotes(); len(ov) > 0 {
		for i := range out {
			if s, ok := ov[out[i].Hash]; ok && s != "" {
				out[i].Note = s
			}
		}
	}
	return out, nil
}

// Restore 把文件恢复到指定版本；内容取自已封存仓时，落到 active 仓。
func (a *App) Restore(path, version string) (store.Version, error) {
	if unlock, err := a.lock(); err == nil {
		defer unlock()
	} else {
		return store.Version{}, err
	}

	rp, err := a.relAll([]string{path})
	if err != nil {
		return store.Version{}, err
	}
	p := rp[0]

	src, full, ok := a.repoWith(p, version)
	if !ok {
		return store.Version{}, store.ErrNotFound
	}
	content, err := src.FileAt(full, p)
	if err != nil {
		return store.Version{}, err
	}
	out := filepath.Join(a.root, filepath.FromSlash(p))
	// 回滚会直接覆盖工作区里的文件。这里先检查有没有还没存档的改动，
	// 有就先替她存一版——否则这些改动会被静默丢掉，而且无法找回。
	if err := a.saveUnsavedBeforeRestore(p, out); err != nil {
		return store.Version{}, err
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return store.Version{}, err
	}
	if err := os.WriteFile(out, content, 0o644); err != nil {
		return store.Version{}, err
	}

	ids := map[string]string{p: a.idx.Resolve(p)}
	carriedFrom := ""
	for _, sh := range a.st.Shards {
		if sh.Name == src.Name() && sh.Sealed {
			carriedFrom = src.Name() + "@" + short(full)
		}
	}
	// 说明里不放哈希：用户认的是「第几版 + 那一版的说明」。
	note := "回到 " + short(full) + " 的版本"
	if old, verr := src.VersionByHash(full); verr == nil {
		note = "回到 " + old.Time.Format("2006-01-02 15:04") + " 的版本"
	}
	if vs, lerr := a.Log(p); lerr == nil {
		for i, old := range vs {
			if old.Hash == full {
				note = fmt.Sprintf("回到第 %d 版", len(vs)-i)
				if old.Note != "" {
					note += "：" + old.Note
				}
				break
			}
		}
	}
	v, err := a.repos[a.st.Active].CheckinWith([]string{p}, note, ids, "restore", carriedFrom)
	if errors.Is(err, store.ErrNoChange) {
		// 把删掉的文件恢复到它最新一版时，内容和历史里的一样，没有新提交可写；
		// 但文件已经被写回工作区，这对用户就是「找回来了」，不该报错。
		if old, verr := src.VersionByHash(full); verr == nil {
			return old, a.afterWrite()
		}
		return store.Version{}, err
	}
	if err != nil {
		return store.Version{}, err
	}
	if err := a.idx.Save(a.indexPath()); err != nil {
		return store.Version{}, err
	}
	return v, a.afterWrite()
}

// saveUnsavedBeforeRestore 在覆盖文件之前，把它当前的内容存成一版。
// 调用方必须已经持有写锁（Restore 持有），所以这里走不加锁的 checkinResolved。
func (a *App) saveUnsavedBeforeRestore(p, out string) error {
	cur, err := os.ReadFile(out)
	if err != nil {
		return nil // 文件不在或读不到，没有可丢的内容
	}
	if head, herr := a.repos[a.st.Active].FileAt("HEAD", p); herr == nil && bytes.Equal(cur, head) {
		return nil // 和已存档的完全一致
	}
	if _, err := a.checkinResolved([]string{p}, "回滚前自动存档（未存档的修改）"); err != nil && !errors.Is(err, store.ErrNoChange) {
		return fmt.Errorf("回滚已取消：当前的修改没能先存下来（%v）。文件没有被改动", err)
	}
	return nil
}

// Sync 把尚未推送的分片仓推到远端。
func (a *App) Sync() error {
	if a.st.Provider == "gitee" && a.token == "" {
		return errors.New("缺少私人令牌：请设置环境变量 DOCVAULT_TOKEN")
	}
	if a.st.Remote == "" && a.api == nil {
		return nil
	}
	var firstErr error
	for _, sh := range a.st.Shards {
		r := a.repos[sh.Name]
		if r == nil {
			continue
		}
		url, auth := a.pushTarget(sh.Name)
		// 推之前先确认远端没有本地不知道的提交：真推上去会覆盖掉另一台电脑的版本。
		ahead, cerr := r.RemoteAhead(url, auth)
		if cerr != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("%s: 检查远端失败: %w", sh.Name, cerr)
			}
			continue
		}
		if ahead {
			if firstErr == nil {
				firstErr = fmt.Errorf("%s: 远端有本地没有的提交（可能在另一台电脑上），已拒绝覆盖；先运行 docvault pull", sh.Name)
			}
			continue
		}
		if err := r.PushWith(url, auth); err != nil && firstErr == nil {
			firstErr = fmt.Errorf("%s: %w", sh.Name, err)
		}
	}
	if firstErr != nil {
		a.st.Pending = true
		a.st.PullError = firstErr.Error()
		a.saveState()
		return firstErr
	}
	if a.st.Pending || a.st.PullError != "" {
		a.st.Pending = false
		a.st.PullError = ""
		a.saveState()
	}
	return nil
}

// pushTarget 返回分片仓的推送地址与认证方式。
func (a *App) pushTarget(name string) (string, transport.AuthMethod) {
	if a.api != nil {
		if a.st.Username != "" && a.token != "" {
			return a.api.RepoURL(name), &githttp.BasicAuth{Username: a.st.Username, Password: a.token}
		}
		return a.api.RepoURL(name), nil
	}
	return a.remoteURL(name), nil
}

func (a *App) remoteURL(name string) string {
	return strings.TrimRight(a.st.Remote, "/") + "/" + name + ".git"
}

// afterWrite 负责切仓与推送。
func (a *App) afterWrite() error {
	active := a.repos[a.st.Active]
	b, err := active.Bytes()
	if err != nil {
		return err
	}
	if b >= a.st.LimitBytes {
		if err := a.rollShard(); err != nil {
			return err
		}
	}
	return a.syncBestEffort()
}

// rollShard 封存当前仓并启用下一个。
func (a *App) rollShard() error {
	for i := range a.st.Shards {
		if a.st.Shards[i].Name == a.st.Active {
			a.st.Shards[i].Sealed = true
		}
	}
	prefix := a.st.Prefix
	if prefix == "" {
		prefix = DefaultPrefix
	}
	next := ""
	for n := len(a.st.Shards) + 1; ; n++ {
		cand := fmt.Sprintf("%s-%03d", prefix, n)
		if _, err := os.Stat(filepath.Join(a.root, stateDir, reposDir, cand)); os.IsNotExist(err) {
			next = cand
			break
		}
	}
	a.st.Shards = append(a.st.Shards, Shard{Name: next})
	a.st.Active = next
	if _, err := a.ensureRepo(next); err != nil {
		return err
	}
	if a.api != nil {
		if err := a.api.CreateRepo(context.Background(), next, true); err != nil && !errors.Is(err, remote.ErrExists) {
			return fmt.Errorf("创建远端仓库 %s 失败: %w", next, err)
		}
	} else if a.st.Provider == "gitee" {
		return errors.New("缺少私人令牌：请设置环境变量 DOCVAULT_TOKEN 后重试")
	}
	return a.saveState()
}

// claimRemoteShard 在初始化时占用第一个远端仓库；已存在则要求换前缀，绝不覆盖。
func (a *App) claimRemoteShard(name string) error {
	if a.api == nil {
		return nil
	}
	ctx := context.Background()
	existing, err := a.api.ListRepos(ctx)
	if err != nil {
		return fmt.Errorf("读取远端仓库列表失败: %w", err)
	}
	if existing[name] {
		return fmt.Errorf("%w：账号里已经有 %s，请换一个前缀（--prefix）", ErrShardNameTaken, name)
	}
	if err := a.api.CreateRepo(ctx, name, true); err != nil && !errors.Is(err, remote.ErrExists) {
		return fmt.Errorf("创建远端仓库 %s 失败: %w", name, err)
	}
	return nil
}

func (a *App) syncBestEffort() error {
	if a.st.Remote == "" && a.api == nil {
		return nil
	}
	if err := a.Sync(); err != nil {
		// 本地提交是安全的，推送失败不阻断存档
		return nil
	}
	return nil
}

func (a *App) ensureRepo(name string) (*store.Repo, error) {
	if r, ok := a.repos[name]; ok {
		return r, nil
	}
	gitDir := filepath.Join(a.root, stateDir, reposDir, name)
	r, err := store.Open(gitDir, a.root, name, a.st.Author)
	if err != nil {
		r, err = store.Init(gitDir, a.root, name, a.st.Author)
		if err != nil {
			return nil, err
		}
	}
	a.repos[name] = r
	return r, nil
}

// locate 判断文件最新一版在哪个仓，以及那个仓是否已封存。
func (a *App) locate(p string) (*store.Repo, bool) {
	best := time.Time{}
	var bestRepo *store.Repo
	for _, sh := range a.st.Shards {
		r := a.repos[sh.Name]
		if r == nil {
			continue
		}
		vs, err := r.Versions(p)
		if err != nil || len(vs) == 0 {
			continue
		}
		if vs[0].Time.After(best) {
			best = vs[0].Time
			bestRepo = r
		}
	}
	if bestRepo == nil {
		return nil, false
	}
	for _, sh := range a.st.Shards {
		if sh.Name == bestRepo.Name() {
			return bestRepo, sh.Sealed
		}
	}
	return bestRepo, false
}

// sourceOf 返回文件最新一版所在的仓名与版本号。
func (a *App) sourceOf(p string) (string, string) {
	r, _ := a.locate(p)
	if r == nil {
		return "", ""
	}
	vs, _ := r.Versions(p)
	if len(vs) == 0 {
		return r.Name(), ""
	}
	return r.Name(), vs[0].Hash
}

// repoWith 找到持有某个版本的仓，并返回完整 hash（允许只给前几位）。
func (a *App) repoWith(p, version string) (*store.Repo, string, bool) {
	for _, sh := range a.st.Shards {
		r := a.repos[sh.Name]
		if r == nil {
			continue
		}
		vs, err := r.Versions(p)
		if err != nil {
			continue
		}
		for _, v := range vs {
			if v.Hash == version || (len(version) >= 4 && strings.HasPrefix(v.Hash, version)) {
				return r, v.Hash, true
			}
		}
	}
	return nil, "", false
}

func (a *App) allDocs() ([]msg.Doc, error) {
	var out []msg.Doc
	for _, sh := range a.st.Shards {
		r := a.repos[sh.Name]
		if r == nil {
			continue
		}
		docs, err := r.AllDocs()
		if err != nil {
			return nil, err
		}
		out = append(out, docs...)
	}
	return out, nil
}

func (a *App) indexPath() string {
	return filepath.Join(a.root, stateDir, indexFile)
}

func (a *App) notesPath() string {
	return filepath.Join(a.root, stateDir, "notes.json")
}

// loadNotes 读本地说明覆盖表；没有文件时返回 nil。
func (a *App) loadNotes() map[string]string {
	b, err := os.ReadFile(a.notesPath())
	if err != nil {
		return nil
	}
	m := map[string]string{}
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	return m
}

// SetNote 重写某个版本的说明。
// 提交信息本身改不了（那是历史），所以覆盖表单独存放，键是版本哈希。
// version 可以是完整哈希，也可以是唯一前缀。
func (a *App) SetNote(path, version, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return errors.New("说明不能为空")
	}
	vs, err := a.Log(path)
	if err != nil {
		return err
	}
	full := ""
	ver := strings.ToLower(strings.TrimSpace(version))
	if ver == "" {
		return errors.New("请给出要改说明的版本号")
	}
	for _, v := range vs {
		if strings.HasPrefix(v.Hash, ver) || strings.EqualFold(v.Hash, ver) {
			if full != "" {
				return fmt.Errorf("版本号 %s 太短，匹配到不止一个版本", version)
			}
			full = v.Hash
		}
	}
	if full == "" {
		return fmt.Errorf("这个文件下找不到版本 %s", version)
	}
	m := a.loadNotes()
	if m == nil {
		m = map[string]string{}
	}
	m[full] = text
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	tmp := a.notesPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, a.notesPath())
}

// relAll 把用户给的路径规范成工作目录内的相对路径。
func (a *App) relAll(paths []string) ([]string, error) {
	out := make([]string, 0, len(paths))
	seen := map[string]bool{}
	for _, p := range paths {
		abs := p
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(a.root, p)
		}
		abs, err := filepath.Abs(abs)
		if err != nil {
			return nil, err
		}
		rp, err := filepath.Rel(a.root, abs)
		if err != nil {
			return nil, err
		}
		if rp == ".." || strings.HasPrefix(rp, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("%w：%s", ErrOutside, p)
		}
		rp = a.canonicalRel(filepath.ToSlash(rp))
		if seen[rp] {
			continue
		}
		seen[rp] = true
		out = append(out, rp)
	}
	return out, nil
}

// canonicalRel 把路径逐段对齐到磁盘上的真实写法。
// Windows/macOS 的文件名不分大小写，但索引是精确匹配的：
// 用户或助手写成 合同.TXT 时，必须落到和 合同.txt 同一个身份上。
// 路径中不存在的部分原样保留（比如还没建出来的文件）。
func (a *App) canonicalRel(rel string) string {
	parts := strings.Split(rel, "/")
	cur := a.root
	for i, part := range parts {
		if part == "" || part == "." {
			continue
		}
		entries, err := os.ReadDir(cur)
		if err != nil {
			return strings.Join(parts, "/")
		}
		real := ""
		for _, e := range entries {
			if e.Name() == part {
				real = e.Name()
				break
			}
			if real == "" && strings.EqualFold(e.Name(), part) {
				real = e.Name()
			}
		}
		if real == "" {
			return strings.Join(parts, "/")
		}
		parts[i] = real
		cur = filepath.Join(cur, real)
	}
	return strings.Join(parts, "/")
}

func (a *App) saveState() error {
	b, err := json.MarshalIndent(a.st, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(a.root, stateDir), 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(a.root, stateDir, stateFile+".tmp")
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(a.root, stateDir, stateFile))
}

// recoverState 在 state.json 丢失时，从磁盘上的分片仓推断状态。
func recoverState(root string, limit int64) (state, error) {
	dir := filepath.Join(root, stateDir, reposDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return state{}, fmt.Errorf("找不到工作目录状态，也没有可恢复的仓库: %w", err)
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), "docs-") {
			names = append(names, e.Name())
		}
	}
	if len(names) == 0 {
		return state{}, errors.New("找不到可恢复的仓库")
	}
	sort.Strings(names)

	st := state{LimitBytes: limit, QuotaBytes: DefaultQuotaBytes}
	if i := strings.LastIndex(names[0], "-"); i > 0 {
		st.Prefix = names[0][:i]
	}
	for _, n := range names {
		r, err := store.Open(filepath.Join(dir, n), root, n, Author{})
		if err != nil {
			return state{}, err
		}
		b, err := r.Bytes()
		sealed := err == nil && b >= st.LimitBytes
		st.Shards = append(st.Shards, Shard{Name: n, Sealed: sealed})
		if au, err := r.HeadAuthor(); err == nil && au.Name != "" {
			st.Author = au
		}
	}
	st.Active = names[len(names)-1]
	for i := len(st.Shards) - 1; i >= 0; i-- {
		if !st.Shards[i].Sealed {
			st.Active = st.Shards[i].Name
			break
		}
	}
	return st, nil
}

func loadState(root string) (state, error) {
	b, err := os.ReadFile(filepath.Join(root, stateDir, stateFile))
	if err != nil {
		return state{}, fmt.Errorf("这不是一个已初始化的工作目录（缺少 %s）: %w", stateFile, err)
	}
	var st state
	if err := json.Unmarshal(b, &st); err != nil {
		return state{}, fmt.Errorf("本地状态损坏: %w", err)
	}
	if st.LimitBytes <= 0 {
		st.LimitBytes = DefaultLimitBytes
	}
	if st.QuotaBytes <= 0 {
		st.QuotaBytes = DefaultQuotaBytes
	}
	return st, nil
}

func short(hash string) string {
	if len(hash) > 7 {
		return hash[:7]
	}
	return hash
}
