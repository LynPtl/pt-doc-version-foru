package app

// 跨进程写锁：同一工作目录可能同时被多个 agent 打开（STDIO 是"一个客户端
// 一个进程"），没有锁就会有两个进程同时写同一份树，产生重复或丢失提交。

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const (
	lockFile      = "lock"
	lockStale     = 15 * time.Minute
	lockRetry     = 30
	lockRetryWait = 100 * time.Millisecond
)

// lock 获取工作目录写锁，返回释放函数。
func (a *App) lock() (func(), error) {
	p := filepath.Join(a.root, stateDir, lockFile)
	for i := 0; i < lockRetry; i++ {
		f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			fmt.Fprintf(f, "%d %s\n", os.Getpid(), time.Now().Format(time.RFC3339))
			f.Close()
			return func() { os.Remove(p) }, nil
		}
		if !os.IsExist(err) {
			return nil, fmt.Errorf("获取写锁失败: %w", err)
		}
		// 陈旧锁：进程崩了没来得及删
		if info, serr := os.Stat(p); serr == nil && time.Since(info.ModTime()) > lockStale {
			os.Remove(p)
			continue
		}
		time.Sleep(lockRetryWait)
	}
	return nil, fmt.Errorf("另一个程序正在写入「%s」，稍等几秒再试", a.root)
}
