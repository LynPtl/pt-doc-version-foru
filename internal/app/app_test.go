package app

import (
	mrand "math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5"
)

func newApp(t *testing.T, o Options) (*App, string) {
	t.Helper()
	root := t.TempDir()
	if o.Author.Name == "" {
		o.Author = Author{Name: "测试文员", Email: "clerk@example.com"}
	}
	a, err := Init(root, o)
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	return a, root
}

func put(t *testing.T, root, name, content string) {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

// blob 生成压缩不动的伪随机十六进制内容，用来可靠触发容量阈值。
func blob(n int) string {
	r := mrand.New(mrand.NewPCG(7, 7))
	const hex = "0123456789abcdef"
	b := make([]byte, n)
	for i := range b {
		b[i] = hex[r.IntN(len(hex))]
	}
	return string(b)
}

func TestStatusReportsAccountQuotaAndShardLimit(t *testing.T) {
	a, _ := newApp(t, Options{})
	st := a.Status()
	if st.QuotaBytes != DefaultQuotaBytes {
		t.Fatalf("default quota = %d, want %d", st.QuotaBytes, DefaultQuotaBytes)
	}
	if st.LimitBytes != DefaultLimitBytes {
		t.Fatalf("default shard limit = %d", st.LimitBytes)
	}

	b, _ := newApp(t, Options{QuotaBytes: 10 << 30, LimitBytes: 200 << 20})
	st2 := b.Status()
	if st2.QuotaBytes != 10<<30 || st2.LimitBytes != 200<<20 {
		t.Fatalf("custom quota/limit ignored: %+v", st2)
	}
}

func TestCheckinPersistsDocIDAcrossReopen(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "合同/a.docx", "v1")

	vs, err := a.Checkin([]string{"合同/a.docx"}, "首次存档")
	if err != nil {
		t.Fatalf("Checkin: %v", err)
	}
	if len(vs) != 1 || vs[0].Note != "首次存档" || vs[0].Docs[0].ID == "" {
		t.Fatalf("unexpected versions: %+v", vs)
	}
	id := vs[0].Docs[0].ID

	a2, err := Open(root)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	put(t, root, "合同/a.docx", "v2")
	vs2, err := a2.Checkin([]string{"合同/a.docx"}, "第二版")
	if err != nil {
		t.Fatalf("Checkin v2: %v", err)
	}
	if vs2[0].Docs[0].ID != id {
		t.Fatalf("doc_id changed across reopen: %q → %q", id, vs2[0].Docs[0].ID)
	}
}

func TestCheckinRejectsPathOutsideWorkspace(t *testing.T) {
	a, _ := newApp(t, Options{})
	outside := filepath.Join(t.TempDir(), "steal.docx")
	if err := os.WriteFile(outside, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Checkin([]string{outside}, "越界"); err == nil {
		t.Fatal("expected error for path outside workspace")
	}
	if _, err := a.Checkin([]string{"../escape.docx"}, "越界"); err == nil {
		t.Fatal("expected error for ../ escape")
	}
}

func TestCheckinAcceptsAbsolutePathInsideWorkspace(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "a.docx", "v1")
	vs, err := a.Checkin([]string{filepath.Join(root, "a.docx")}, "绝对路径存档")
	if err != nil {
		t.Fatalf("Checkin abs: %v", err)
	}
	if vs[0].Docs[0].Path != "a.docx" {
		t.Fatalf("path must be workspace-relative, got %q", vs[0].Docs[0].Path)
	}
}

func TestRebuildIndexFromHistory(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "a.docx", "v1")
	vs, err := a.Checkin([]string{"a.docx"}, "首次")
	if err != nil {
		t.Fatalf("Checkin: %v", err)
	}
	origID := vs[0].Docs[0].ID

	if err := os.Remove(filepath.Join(root, ".docvault", "index.json")); err != nil {
		t.Fatal(err)
	}

	a2, err := Open(root)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	put(t, root, "a.docx", "v2")
	vs2, err := a2.Checkin([]string{"a.docx"}, "第二版")
	if err != nil {
		t.Fatalf("Checkin after rebuild: %v", err)
	}
	if vs2[0].Docs[0].ID != origID {
		t.Fatalf("doc_id not rebuilt: want %q got %q", origID, vs2[0].Docs[0].ID)
	}
}

func TestAutoShardSwitchesAtLimit(t *testing.T) {
	a, root := newApp(t, Options{LimitBytes: 2048})
	put(t, root, "big.docx", blob(8000))

	vs, err := a.Checkin([]string{"big.docx"}, "大文件首次")
	if err != nil {
		t.Fatalf("Checkin: %v", err)
	}
	if vs[0].Repo != "docs-001" {
		t.Fatalf("first commit must land in docs-001, got %s", vs[0].Repo)
	}

	st := a.Status()
	if st.Active != "docs-002" {
		t.Fatalf("active shard must roll to docs-002, got %s", st.Active)
	}
	if st.Sealed != 1 {
		t.Fatalf("docs-001 must be sealed, sealed=%d", st.Sealed)
	}

	put(t, root, "other.docx", "small")
	vs2, err := a.Checkin([]string{"other.docx"}, "新文件")
	if err != nil {
		t.Fatalf("Checkin after roll: %v", err)
	}
	if vs2[0].Repo != "docs-002" {
		t.Fatalf("new writes must go to docs-002, got %s", vs2[0].Repo)
	}
}

func TestCarryOverKeepsDocIDAndRecordsSource(t *testing.T) {
	a, root := newApp(t, Options{LimitBytes: 2048})
	put(t, root, "big.docx", blob(8000))
	vs, err := a.Checkin([]string{"big.docx"}, "首次")
	if err != nil {
		t.Fatalf("Checkin: %v", err)
	}
	id := vs[0].Docs[0].ID
	firstHash := vs[0].Hash

	put(t, root, "big.docx", blob(8000))
	vs2, err := a.Checkin([]string{"big.docx"}, "改过之后")
	if err != nil {
		t.Fatalf("Checkin after roll: %v", err)
	}

	v := vs2[len(vs2)-1]
	if v.Repo != "docs-002" {
		t.Fatalf("carry-over must land in docs-002, got %s", v.Repo)
	}
	if v.CarriedFrom != "docs-001@"+firstHash[:7] {
		t.Fatalf("carried_from = %q, want docs-001@%s", v.CarriedFrom, firstHash[:7])
	}
	if v.Docs[0].ID != id {
		t.Fatalf("doc_id must survive carry-over: %q → %q", id, v.Docs[0].ID)
	}

	all, err := a.Log("big.docx")
	if err != nil {
		t.Fatalf("Log: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("log must span both shards, got %d entries", len(all))
	}
}

func TestStateLossRecoversActiveShard(t *testing.T) {
	a, root := newApp(t, Options{LimitBytes: 2048})
	put(t, root, "big.docx", blob(8000))
	if _, err := a.Checkin([]string{"big.docx"}, "首次"); err != nil {
		t.Fatalf("Checkin: %v", err)
	}

	if err := os.Remove(filepath.Join(root, ".docvault", "state.json")); err != nil {
		t.Fatal(err)
	}

	a2, err := Open(root)
	if err != nil {
		t.Fatalf("Open after state loss: %v", err)
	}
	if a2.Active() != "docs-002" {
		t.Fatalf("recovered active = %s, want docs-002", a2.Active())
	}
	put(t, root, "b.docx", "v1")
	if _, err := a2.Checkin([]string{"b.docx"}, "恢复后仍可写"); err != nil {
		t.Fatalf("Checkin after recovery: %v", err)
	}
}

func TestSyncPushesToLocalBareRemote(t *testing.T) {
	remoteBase := t.TempDir()
	a, root := newApp(t, Options{Remote: remoteBase})

	bare := filepath.Join(remoteBase, "docs-001.git")
	if _, err := git.PlainInit(bare, true); err != nil {
		t.Fatalf("init bare: %v", err)
	}

	put(t, root, "a.docx", "v1")
	if _, err := a.Checkin([]string{"a.docx"}, "首次"); err != nil {
		t.Fatalf("Checkin: %v", err)
	}
	if a.Status().Pending {
		t.Fatal("push to local bare remote should have succeeded")
	}

	br, err := git.PlainOpen(bare)
	if err != nil {
		t.Fatalf("open bare: %v", err)
	}
	if _, err := br.Head(); err != nil {
		t.Fatalf("bare remote has no head: %v", err)
	}
}

// 其它仓库的占用只能人工登记；登记后要能持久化并计入账号合计。
func TestSetBaselinePersistsAndCounts(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "a.txt", "v1")
	if _, err := a.Checkin([]string{"a.txt"}, "初次"); err != nil {
		t.Fatal(err)
	}

	mine := a.Status().UsedBytes
	if err := a.SetBaseline(320); err != nil {
		t.Fatalf("SetBaseline: %v", err)
	}

	a2, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	st := a2.Status()
	if st.Baseline != 320<<20 {
		t.Fatalf("baseline = %d", st.Baseline)
	}
	if st.UsedBytes != mine+320<<20 {
		t.Fatalf("total = %d, want %d", st.UsedBytes, mine+320<<20)
	}
	if got := st.UsedBytes - st.Baseline; got != mine {
		t.Fatalf("our repos = %d, want %d", got, mine)
	}
}

// 回滚会覆盖工作区文件；没存档的修改必须先自动存一版，否则会被静默丢掉。
func TestRestoreKeepsUnsavedEditsAsVersion(t *testing.T) {
	a, root := newApp(t, Options{})

	put(t, root, "合同.docx", "第一版")
	v1, err := a.Checkin([]string{"合同.docx"}, "第一版")
	if err != nil {
		t.Fatalf("checkin: %v", err)
	}
	put(t, root, "合同.docx", "第二版")
	if _, err := a.Checkin([]string{"合同.docx"}, "第二版"); err != nil {
		t.Fatalf("checkin: %v", err)
	}

	// 这一段还留在文件里，没存档。
	put(t, root, "合同.docx", "还没存的第三版")

	if _, err := a.Restore("合同.docx", v1[0].Hash); err != nil {
		t.Fatalf("restore: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(root, "合同.docx"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "第一版" {
		t.Fatalf("回滚后内容是 %q，想要第一版", got)
	}

	vs, err := a.Log("合同.docx")
	if err != nil {
		t.Fatal(err)
	}
	var notes []string
	saved := false
	for _, v := range vs {
		notes = append(notes, v.Note)
		if strings.Contains(v.Note, "回滚前自动存档") {
			saved = true
		}
	}
	if !saved {
		t.Fatalf("未存档的修改没被存下来，历史：%v", notes)
	}
	if got := vs[0].Note; !strings.Contains(got, "回到第 1 版：第一版") {
		t.Fatalf("回滚说明应指回人话版本，得到 %q", got)
	}
}

// 文件本来就和已存档的一致时，回滚不该多出一条记录。
func TestRestoreSkipsAutosaveWhenClean(t *testing.T) {
	a, root := newApp(t, Options{})

	put(t, root, "a.txt", "v1")
	v1, err := a.Checkin([]string{"a.txt"}, "第一版")
	if err != nil {
		t.Fatal(err)
	}
	put(t, root, "a.txt", "v2")
	if _, err := a.Checkin([]string{"a.txt"}, "第二版"); err != nil {
		t.Fatal(err)
	}

	before, err := a.Log("a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Restore("a.txt", v1[0].Hash); err != nil {
		t.Fatal(err)
	}
	after, err := a.Log("a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before)+1 {
		t.Fatalf("干净文件回滚应只多 1 条（回滚本身），实际 %d → %d", len(before), len(after))
	}
}

// 说明可以事后重写：历史不改，只覆盖显示文字，并且重启后还在。
func TestSetNoteOverridesDisplayedNote(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "a.txt", "v1")
	vs, err := a.Checkin([]string{"a.txt"}, "")
	if err != nil {
		t.Fatal(err)
	}
	h := vs[0].Hash

	if err := a.SetNote("a.txt", h[:7], "领导能看懂的一句话"); err != nil {
		t.Fatalf("SetNote: %v", err)
	}
	log, err := a.Log("a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if log[0].Note != "领导能看懂的一句话" {
		t.Fatalf("note = %q", log[0].Note)
	}

	if err := a.SetNote("a.txt", "zzzzzz", "x"); err == nil {
		t.Fatal("不存在的版本应该被拒绝")
	}
	if err := a.SetNote("a.txt", h[:7], "   "); err == nil {
		t.Fatal("空说明应该被拒绝")
	}

	a2, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	log2, err := a2.Log("a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if log2[0].Note != "领导能看懂的一句话" {
		t.Fatalf("重启后说明丢了：%q", log2[0].Note)
	}
}

// 页面靠 Stamp 判断「历史有没有变」；存档前后必须不同，否则页面不会自动刷新。
func TestStampChangesAfterCheckin(t *testing.T) {
	a, root := newApp(t, Options{})
	before := a.Stamp()
	put(t, root, "a.txt", "v1")
	if _, err := a.Checkin([]string{"a.txt"}, "第一版"); err != nil {
		t.Fatal(err)
	}
	after := a.Stamp()
	if before == after {
		t.Fatalf("存档后 Stamp 没变：%q", after)
	}
	if again := a.Stamp(); again != after {
		t.Fatalf("没有新提交时 Stamp 不该变：%q → %q", after, again)
	}
}

// Windows 上文件名不分大小写：同一份文件写成 合同.TXT 也必须落到同一个身份，
// 否则历史会分叉成两条「首次存档」。
func TestCheckinIsCaseInsensitive(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "合同.txt", "第一版")
	if _, err := a.Checkin([]string{"合同.txt"}, "第一版"); err != nil {
		t.Fatal(err)
	}
	put(t, root, "合同.txt", "第二版")
	if _, err := a.Checkin([]string{"合同.TXT"}, "第二版"); err != nil {
		t.Fatal(err)
	}
	log, err := a.Log("合同.txt")
	if err != nil {
		t.Fatal(err)
	}
	if len(log) != 2 {
		t.Fatalf("大小写不同被当成了另一份文件，历史只有 %d 条", len(log))
	}
	if log[0].Docs[0].ID != log[1].Docs[0].ID {
		t.Fatalf("doc_id 不同：%s vs %s", log[0].Docs[0].ID, log[1].Docs[0].ID)
	}
}

// 文件被删掉之后，历史必须还能找回来。
func TestOrphansListsDeletedFiles(t *testing.T) {
	a, root := newApp(t, Options{})
	put(t, root, "报告.txt", "内容")
	v, err := a.Checkin([]string{"报告.txt"}, "存档一次")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "报告.txt")); err != nil {
		t.Fatal(err)
	}
	orphans, err := a.Orphans()
	if err != nil {
		t.Fatal(err)
	}
	if len(orphans) != 1 || orphans[0].Path != "报告.txt" {
		t.Fatalf("orphans = %+v", orphans)
	}
	if orphans[0].LastVersion != v[0].Hash || orphans[0].LastNote != "存档一次" {
		t.Fatalf("缺少最后一次版本信息: %+v", orphans[0])
	}

	// 恢复之后就不该再出现在列表里
	if _, err := a.Restore("报告.txt", v[0].Hash); err != nil {
		t.Fatal(err)
	}
	if left, _ := a.Orphans(); len(left) != 0 {
		t.Fatalf("恢复后仍是孤儿: %+v", left)
	}
}
