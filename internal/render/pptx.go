package render

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
)

// PPTX 渲染成一组"幻灯片卡片"：每页一个块，段落逐条列出。
func PPTX(b []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return "", fmt.Errorf("不是有效的 pptx: %w", err)
	}

	type slide struct {
		index int
		file  *zip.File
	}
	var slides []slide
	for _, f := range zr.File {
		if !strings.HasPrefix(f.Name, "ppt/slides/slide") || !strings.HasSuffix(f.Name, ".xml") {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(f.Name, "ppt/slides/slide"), ".xml"))
		if err != nil {
			n = len(slides) + 1
		}
		slides = append(slides, slide{index: n, file: f})
	}
	sort.Slice(slides, func(i, j int) bool { return slides[i].index < slides[j].index })
	if len(slides) == 0 {
		return "", fmt.Errorf("这份演示文稿没有可显示的页面")
	}

	var out strings.Builder
	for _, s := range slides {
		paras, err := slideParagraphs(s.file)
		if err != nil {
			return "", err
		}
		out.WriteString(`<div class="doc-slide"><div class="doc-slide-no">第 ` + strconv.Itoa(s.index) + ` 页</div>`)
		for _, p := range paras {
			out.WriteString(`<p>` + Escape(p) + `</p>`)
		}
		out.WriteString("</div>")
	}
	return out.String(), nil
}

func slideParagraphs(f *zip.File) ([]string, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	dec := xml.NewDecoder(rc)
	var out []string
	var cur strings.Builder
	depth := 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "p":
				depth++
				if depth == 1 {
					cur.Reset()
				}
			case "t":
				var s string
				if err := dec.DecodeElement(&s, &t); err != nil {
					return nil, err
				}
				cur.WriteString(s)
			}
		case xml.EndElement:
			if t.Name.Local == "p" && depth > 0 {
				depth--
				if depth == 0 {
					if s := strings.TrimSpace(cur.String()); s != "" {
						out = append(out, s)
					}
				}
			}
		}
	}
	return out, nil
}
