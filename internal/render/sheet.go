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

// XLSX 渲染表格：按单元格坐标排列，超出 60 行/20 列的部分截断。
func XLSX(b []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return "", fmt.Errorf("不是有效的 xlsx: %w", err)
	}
	shared, err := xlsxShared(zr)
	if err != nil {
		return "", err
	}

	var b2 strings.Builder
	b2.WriteString(`<table class="doc-table doc-sheet">`)
	sheets := 0
	for _, f := range zr.File {
		if !strings.HasPrefix(f.Name, "xl/worksheets/sheet") || !strings.HasSuffix(f.Name, ".xml") {
			continue
		}
		if sheets > 0 {
			b2.WriteString(`<tr><td class="doc-sheet-sep">下一张表</td></tr>`)
		}
		sheets++
		if err := xlsxSheet(f, shared, &b2); err != nil {
			return "", err
		}
	}
	b2.WriteString(`</table>`)
	if sheets == 0 {
		return `<div class="doc-img-note">这张表格是空的</div>`, nil
	}
	return b2.String(), nil
}

func xlsxShared(zr *zip.Reader) ([]string, error) {
	f, err := findZip(zr, "xl/sharedStrings.xml")
	if err != nil {
		return nil, nil
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	dec := xml.NewDecoder(rc)
	var out []string
	var cur strings.Builder
	inSI := false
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
			case "si":
				inSI = true
				cur.Reset()
			case "t":
				if inSI {
					var s string
					if err := dec.DecodeElement(&s, &t); err != nil {
						return nil, err
					}
					cur.WriteString(s)
				}
			}
		case xml.EndElement:
			if t.Name.Local == "si" && inSI {
				inSI = false
				out = append(out, cur.String())
			}
		}
	}
	return out, nil
}

func xlsxSheet(f *zip.File, shared []string, out *strings.Builder) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()

	dec := xml.NewDecoder(rc)
	rows := 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "row" {
			continue
		}
		rows++
		if rows > 60 {
			out.WriteString(`<tr><td class="doc-img-note">（表格较长，已截断）</td></tr>`)
			return nil
		}
		if err := xlsxRow(dec, se, shared, out); err != nil {
			return err
		}
	}
}

func xlsxRow(dec *xml.Decoder, row xml.StartElement, shared []string, out *strings.Builder) error {
	type cell struct {
		col  int
		text string
	}
	var cells []cell
	for {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local != "c" {
				continue
			}
			ref := attr(t, "r")
			typ := attr(t, "t")
			raw, err := readCellText(dec)
			if err != nil {
				return err
			}
			text := strings.TrimSpace(raw)
			if typ == "s" {
				if i, err := strconv.Atoi(text); err == nil && i >= 0 && i < len(shared) {
					text = shared[i]
				}
			}
			cells = append(cells, cell{col: colIndex(ref), text: text})
		case xml.EndElement:
			if t.Name.Local == "row" {
				sort.Slice(cells, func(i, j int) bool { return cells[i].col < cells[j].col })
				out.WriteString("<tr>")
				next := 0
				for _, c := range cells {
					for ; next < c.col; next++ {
						out.WriteString("<td></td>")
					}
					out.WriteString("<td>" + Escape(c.text) + "</td>")
					next++
				}
				out.WriteString("</tr>")
				return nil
			}
		}
	}
}

// readCellText 读完 <c>...</c> 内部，把 <v> 与 <t> 的文字拼起来。
// 不能直接 DecodeElement 成 string：单元格里常有嵌套元素（如 inlineStr）。
func readCellText(dec *xml.Decoder) (string, error) {
	var b strings.Builder
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if t.Name.Local == "v" || t.Name.Local == "t" {
				var s string
				if err := dec.DecodeElement(&s, &t); err != nil {
					return "", err
				}
				b.WriteString(s)
				depth--
			}
		case xml.EndElement:
			depth--
		}
	}
	return b.String(), nil
}

// colIndex 把 "C12" 里的列名转成 0 基下标。
func colIndex(ref string) int {
	n := 0
	for _, r := range ref {
		if r >= 'A' && r <= 'Z' {
			n = n*26 + int(r-'A'+1)
		} else {
			break
		}
	}
	if n == 0 {
		return 0
	}
	return n - 1
}
