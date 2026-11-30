// Package render 把 Office 文档转成浏览器能显示的 HTML 片段。
//
// 目标不是像素级还原，而是"能看清结构"：标题、加粗、字号、颜色、对齐、
// 列表、表格、图片、超链接、分页符。全程离线，不依赖 Office 或 LibreOffice。
package render

import (
	"fmt"
	"path/filepath"
	"strings"
)

// Render 按扩展名选择渲染器。
func Render(name string, b []byte) (string, error) {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".docx":
		return DOCX(b)
	case ".xlsx":
		return XLSX(b)
	case ".pptx":
		return PPTX(b)
	case ".txt", ".md":
		return Preformatted(b), nil
	default:
		return "", fmt.Errorf("这类文件无法在页面里排版显示")
	}
}

// Preformatted 把纯文本放进保留换行的块里。
func Preformatted(b []byte) string {
	return `<pre class="doc-pre">` + Escape(string(b)) + `</pre>`
}

// Escape 转义 HTML 文本。
func Escape(s string) string {
	return strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		"'", "&#39;",
	).Replace(s)
}
