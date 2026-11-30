package app

import (
	"context"
	"testing"

	"pt-doc-version-foru/internal/remote"
)

// 自动测量：只统计"其它仓库"，我方分片仓不算在内（那是本地实测的）。
func TestMeasureAccountSumsOtherRepos(t *testing.T) {
	root := t.TempDir()
	api := &fakeAPI{usage: []remote.RepoUsage{
		{Name: "docs-001", Bytes: 100}, // 我方
		{Name: "old-project", Bytes: 2000},
		{Name: "archive", Bytes: 3000},
	}}
	a, err := Init(root, Options{
		Author:   Author{Name: "文员", Email: "c@example.com"},
		API:      api,
		Username: "acme",
		Token:    "t",
		Prefix:   "docs",
	})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}

	st, err := a.MeasureAccount(context.Background())
	if err != nil {
		t.Fatalf("MeasureAccount: %v", err)
	}
	if !st.Measured {
		t.Fatal("should be marked measured")
	}
	if st.OthersBytes != 5000 {
		t.Fatalf("others = %d, want 5000", st.OthersBytes)
	}
	if !st.OthersAt.After(st.OthersAt.Add(-1)) || st.OthersAt.IsZero() {
		t.Fatalf("bad timestamp: %v", st.OthersAt)
	}

	// 重开：测量结果要持久化
	a2, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	st2 := a2.Status()
	if !st2.Measured || st2.OthersBytes != 5000 {
		t.Fatalf("measurement not persisted: %+v", st2)
	}
}

func TestMeasureAccountWithoutRemoteFails(t *testing.T) {
	a, _ := newApp(t, Options{})
	if _, err := a.MeasureAccount(context.Background()); err == nil {
		t.Fatal("expected error without remote account")
	}
}
