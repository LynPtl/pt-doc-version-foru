package render

// 国内网络下，官方下载站（winget 走的那条）通常只有几百 KB/s；
// 清华/中科大镜像同一条 msi 能跑到几 MB/s。这里提供镜像优先的下载与安装。

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 镜像目录（均已验证可访问）。路径结构不同，所以分开写。
var mirrors = []struct {
	Name string
	Base string // 到 stable 版本的目录
}{
	{"清华 TUNA", "https://mirrors.tuna.tsinghua.edu.cn/libreoffice/libreoffice/stable"},
	{"中科大 USTC", "https://mirrors.ustc.edu.cn/libreoffice"},
}

var versionRe = regexp.MustCompile(`href="(\d+\.\d+\.\d+)/"`)

// LatestMirrorVersion 从镜像目录里挑出最新的稳定版本。
func LatestMirrorVersion(ctx context.Context, client *http.Client) (string, error) {
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	var lastErr error
	for _, m := range mirrors {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.Base+"/", nil)
		if err != nil {
			return "", err
		}
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if err != nil {
			lastErr = err
			continue
		}
		vs := pickVersions(string(body))
		if len(vs) == 0 {
			lastErr = fmt.Errorf("%s 没有列出可用版本", m.Name)
			continue
		}
		return vs[0], nil
	}
	return "", lastErr
}

func pickVersions(html string) []string {
	seen := map[string]bool{}
	var vs []string
	for _, m := range versionRe.FindAllStringSubmatch(html, -1) {
		v := m[1]
		if !seen[v] {
			seen[v] = true
			vs = append(vs, v)
		}
	}
	sort.Slice(vs, func(i, j int) bool { return semverLess(vs[j], vs[i]) })
	return vs
}

func semverLess(a, b string) bool {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < 3; i++ {
		x, y := 0, 0
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			return x < y
		}
	}
	return false
}

// MSIURL 返回某个版本在指定镜像上的安装包地址（先清华，后中科大）。
func MSIURL(mirrorBase, version string) string {
	return fmt.Sprintf("%s/%s/win/x86_64/LibreOffice_%s_Win_x86-64.msi", mirrorBase, version, version)
}

// MirrorCandidates 返回按优先级排列的下载地址。
func MirrorCandidates(version string) []string {
	var out []string
	for _, m := range mirrors {
		out = append(out, MSIURL(m.Base, version))
	}
	return out
}

// Download 下载到 dest，progress 每约 2% 回调一次（可能为 nil）。
func Download(ctx context.Context, client *http.Client, url, dest string, progress func(done, total int64)) (int64, error) {
	if client == nil {
		client = &http.Client{Timeout: 0} // 大文件不设总超时，靠 ctx 控制
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("下载失败：HTTP %d", resp.StatusCode)
	}
	total := resp.ContentLength

	out, err := createFile(dest)
	if err != nil {
		return 0, err
	}
	defer out.Close()

	var done int64
	step := total / 50
	if step <= 0 {
		step = 1 << 20
	}
	next := step
	buf := make([]byte, 64*1024)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				return done, werr
			}
			done += int64(n)
			if progress != nil && (done >= next || total > 0 && done == total) {
				progress(done, total)
				next += step
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return done, rerr
		}
	}
	if total > 0 && done != total {
		return done, fmt.Errorf("下载不完整：%d/%d 字节", done, total)
	}
	return done, nil
}
