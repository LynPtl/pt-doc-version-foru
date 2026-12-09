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

// backupName 是冲突时给本机提交留的隐藏备份分支；不展示给用户。
func backupName(label string) string {
	base := strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == ' ' {
			return '-'
		}
		return r
	}, label)
	return "backup/" + base + "-" + time.Now().Format("0102-1504")
}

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

// KeepRemoteFromPull 以远端为准：主线对齐到远端，本机原来的提交留成一条隐藏备份分支。
// 分支不展示给用户；工作区文件不动，用户重新存档即可把本机内容记到新主线之上。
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

		name := backupName("本机")
		for i := 2; ; i++ {
			if _, exists := r.BranchHash(name); !exists {
				break
			}
			name = backupName("本机") + "-" + strconv.Itoa(i)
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
		// 备份分支也要推上去：否则它只在这台机器上，换台电脑看不见。
		if err := a.Sync(); err != nil {
			return created, fmt.Errorf("已按远端对齐，但本机备份没推上去：%w", err)
		}
		return created, nil
	}
	_ = a.saveState()
	return created, nil
}
