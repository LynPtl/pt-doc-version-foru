// Package cred 保存 Gitee 令牌。
//
// 令牌必须能跨进程使用（agent 每次 /mcp reload 都是新进程），所以不能只放内存；
// 又不能明文落盘。Windows 上用 DPAPI 加密：密文绑定当前 Windows 用户，
// 换用户或换机器都解不开。
package cred

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// ErrUnsupported 表示当前平台没有可用的凭据保护。
var ErrUnsupported = errors.New("当前系统不支持安全保存凭据")

// Store 是工作目录里的一个凭据文件。
type Store struct {
	path string
}

// Open 返回 dir 下的凭据存储。
func Open(dir string) *Store {
	return OpenNamed(dir, "cred")
}

// OpenNamed 返回 dir 下指定文件名的凭据存储（例如模型 key）。
func OpenNamed(dir, name string) *Store {
	return &Store{path: filepath.Join(dir, name)}
}

// Path 返回凭据文件位置。
func (s *Store) Path() string { return s.path }

// Save 加密并写入令牌。
func (s *Store) Save(token string) error {
	if token == "" {
		return s.Clear()
	}
	blob, err := protect([]byte(token))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	enc := base64.StdEncoding.EncodeToString(blob)
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, []byte(enc), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// Load 读出令牌；没有或解不开都返回空字符串。
func (s *Store) Load() (string, error) {
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	blob, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil {
		return "", err
	}
	plain, err := unprotect(blob)
	if err != nil {
		// 换了 Windows 用户或换了机器：当作没有凭据，让用户重新配置
		return "", nil
	}
	return string(plain), nil
}

// Clear 删除已保存的令牌。
func (s *Store) Clear() error {
	if err := os.Remove(s.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
