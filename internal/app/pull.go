package app

// 多端支持：从远端拉取新提交。
//
// 原则是「只快进，不合并」。一个人在两台电脑上用同一条历史时，绝大多数情况
// 是一台在写、另一台只是要看到最新；这时快进就够。真出现两台都写了新提交，
// 宁可停下来报清楚，也不要自动合并出一份谁也说不清的历史。

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Pull 拉取远端新提交；返回实际快进了几个分片仓。
func (a *App) Pull() (int, error) {
	if unlock, err := a.lock(); err == nil {
		defer unlock()
	} else {
		return 0, err
	}
	return a.pullLocked()
}

func (a *App) pullLocked() (int, error) {
	if a.st.Remote == "" && a.api == nil {
		return 0, nil
	}
	pulled := 0
	var conflicts []string
	var firstErr error

	for _, sh := range a.st.Shards {
		r := a.repos[sh.Name]
		if r == nil {
			continue
		}
		url, auth := a.pushTarget(sh.Name)
		if err := r.FetchRefs(url, auth); err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("%s: %w", sh.Name, err)
			}
			continue
		}
		branch := r.CurrentBranch()
		remote, ok := r.RemoteBranch(branch)
		if !ok {
			continue
		}
		local, hasLocal := r.HeadHash()
		if hasLocal {
			if local == remote {
				continue
			}
			anc, err := r.IsAncestor(local, remote)
			if err != nil || !anc {
				conflicts = append(conflicts, sh.Name)
				continue
			}
		}
		if err := r.SetBranch(branch, remote); err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("%s: %w", sh.Name, err)
			}
			continue
		}
		r.SyncIndexToHead()
		pulled++
	}

	if pulled > 0 {
		if err := a.mergeIndexFromHistory(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if len(conflicts) > 0 {
		return pulled, fmt.Errorf("远端和本地都有新提交（%s），没有自动合并；请确认要保留哪边", strings.Join(conflicts, "、"))
	}
	return pulled, firstErr
}

// mergeIndexFromHistory 把历史里出现过的 doc_id 补进索引（拉取之后用）。
func (a *App) mergeIndexFromHistory() error {
	docs, err := a.allDocs()
	if err != nil {
		return err
	}
	if len(docs) == 0 {
		return nil
	}
	if err := a.idx.Merge(docs); err != nil {
		return err
	}
	return a.idx.Save(a.indexPath())
}

// remoteShardNames 列出账号里属于本工作区的分片仓（docs-001、docs-002…）。
func (a *App) remoteShardNames(ctx context.Context) ([]string, error) {
	if a.api == nil {
		return nil, nil
	}
	all, err := a.api.ListRepos(ctx)
	if err != nil {
		return nil, err
	}
	prefix := a.st.Prefix + "-"
	var names []string
	for n := range all {
		if !strings.HasPrefix(n, prefix) {
			continue
		}
		suffix := n[len(prefix):]
		if len(suffix) != 3 {
			continue
		}
		if _, err := strconv.Atoi(suffix); err != nil {
			continue
		}
		names = append(names, n)
	}
	sort.Strings(names)
	return names, nil
}

// maybePull 在打开工作区时顺手拉一次；离线和冲突都不影响本地使用。
func (a *App) maybePull() {
	if a.st.Remote == "" && a.api == nil {
		return
	}
	if time.Since(time.Unix(a.st.LastPull, 0)) < time.Minute {
		return
	}
	if _, err := a.Pull(); err != nil {
		a.st.PullError = err.Error()
	} else {
		a.st.PullError = ""
	}
	a.st.LastPull = time.Now().Unix()
	_ = a.saveState()
}

// KeepRemoteFromPull 以远端为准：主线对齐到远端，本地这条提交链存成一条并行稿。
// 不做自动合并，也不删本地提交——用户在页面上还能看到它，想找回就对比合并。
func (a *App) KeepRemoteFromPull() ([]string, error) {
	if unlock, err := a.lock(); err == nil {
		defer unlock()
	} else {
		return nil, err
	}

	var created []string
	for _, sh := range a.st.Shards {
		r := a.repos[sh.Name]
		if r == nil {
			continue
		}
		url, auth := a.pushTarget(sh.Name)
		if err := r.FetchRefs(url, auth); err != nil {
			return created, err
		}
		branch := r.CurrentBranch()
		remote, ok := r.RemoteBranch(branch)
		if !ok {
			continue
		}
		local, has := r.HeadHash()
		if !has || local == remote {
			continue
		}
		if anc, err := r.IsAncestor(local, remote); err == nil && anc {
			continue // 本来就能快进，交给 Pull 处理
		}

		name := lineName("本机")
		for i := 2; ; i++ {
			if _, exists := r.BranchHash(name); !exists {
				break
			}
			name = lineName("本机") + "-" + strconv.Itoa(i)
		}
		if err := r.CreateBranch(name, local); err != nil {
			return created, err
		}
		if err := r.SetBranch(branch, remote); err != nil {
			return created, err
		}
		r.SyncIndexToHead()
		created = append(created, name)
	}

	if len(created) > 0 {
		if err := a.mergeIndexFromHistory(); err != nil {
			return created, err
		}
		a.st.Pending = false
		a.st.PullError = ""
		_ = a.saveState()
		// 并行稿也要推上去：否则它只在这台机器上，换台电脑看不见，也起不到备份作用。
		if err := a.Sync(); err != nil {
			return created, fmt.Errorf("已对齐远端并把本地存成并行稿，但推送失败：%w", err)
		}
		return created, nil
	}
	_ = a.saveState()
	return created, nil
}
