package app

// 账号容量：Gitee 没有容量字段，但 git tree API 能给出每个文件的字节数。
// 这里遍历账号下所有仓库求和，得到"其它仓库占用"；我方分片仓用本地 .git 实测。

import (
	"context"
	"fmt"
	"time"
)

// MeasureAccount 用远端 API 统计账号内其它仓库的占用并落盘。
func (a *App) MeasureAccount(ctx context.Context) (Status, error) {
	if a.api == nil {
		return a.Status(), fmt.Errorf("没有配置远端账号，无法测量账号容量")
	}
	usages, err := a.api.Usage(ctx)
	if err != nil {
		return a.Status(), err
	}

	ours := make(map[string]bool, len(a.st.Shards))
	for _, sh := range a.st.Shards {
		ours[sh.Name] = true
	}
	var others int64
	for _, u := range usages {
		if !ours[u.Name] {
			others += u.Bytes
		}
	}

	a.st.OthersBytes = others
	a.st.OthersAt = time.Now().Unix()
	if err := a.saveState(); err != nil {
		return a.Status(), err
	}
	return a.Status(), nil
}

// MeasureStale 判断测量结果是否过期。
func (a *App) MeasureStale(d time.Duration) bool {
	if a.st.OthersAt == 0 {
		return true
	}
	return time.Since(time.Unix(a.st.OthersAt, 0)) > d
}

// HasRemote 表示是否接了远端账号。
func (a *App) HasRemote() bool { return a.api != nil }

// OthersMeasuredAt 返回测量时间。
func (a *App) OthersMeasuredAt() time.Time { return time.Unix(a.st.OthersAt, 0) }
