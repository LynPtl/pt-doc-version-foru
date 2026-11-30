// Package doc 从办公文档里抽出可比较的文本段落。
//
// 只做"足够做段落级 diff"的抽取：docx 取正文段落、xlsx 取每行单元格文本、
// pptx 取每页文字、纯文本按行。PDF/扫描件不支持——没有可比文本，硬做差异
// 只会产出噪音。
package doc

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ErrUnsupported 表示该类型无法抽取文本。
var ErrUnsupported = errors.New("这类文件无法比对内容（只存版本，不生成说明）")

// Paragraphs 读取文件并抽取段落。
func Paragraphs(path string) ([]string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParagraphsBytes(path, b)
}

// ParagraphsBytes 按文件名后缀解析内存中的文档内容。
// 历史版本以字节形式存在 git 对象里，走这条路径可以避免落临时文件。
func ParagraphsBytes(name string, b []byte) ([]string, error) {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".docx":
		return fromZip(b, "word/document.xml", "p")
	case ".pptx":
		return fromZip(b, "ppt/slides", "p")
	case ".xlsx":
		return fromXlsx(b)
	case ".txt", ".md":
		return fromPlain(b), nil
	default:
		return nil, ErrUnsupported
	}
}

// Supported 判断该文件能否生成内容说明。
func Supported(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".docx", ".pptx", ".xlsx", ".txt", ".md":
		return true
	}
	return false
}

func fromPlain(b []byte) []string {
	var out []string
	for _, line := range strings.Split(string(b), "\n") {
		if s := strings.TrimSpace(strings.TrimSuffix(line, "\r")); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func zipReader(b []byte) (*zip.Reader, error) {
	return zip.NewReader(bytes.NewReader(b), int64(len(b)))
}

func fromZip(b []byte, entry, paraTag string) ([]string, error) {
	zr, err := zipReader(b)
	if err != nil {
		return nil, fmt.Errorf("打开文档失败: %w", err)
	}

	if entry == "ppt/slides" {
		var out []string
		for _, f := range zr.File {
			if !strings.HasPrefix(f.Name, entry+"/slide") || !strings.HasSuffix(f.Name, ".xml") {
				continue
			}
			ps, err := paragraphsOf(f, paraTag)
			if err != nil {
				return nil, err
			}
			out = append(out, ps...)
		}
		return out, nil
	}

	for _, f := range zr.File {
		if f.Name == entry {
			return paragraphsOf(f, paraTag)
		}
	}
	return nil, fmt.Errorf("文档缺少 %s", entry)
}

func paragraphsOf(f *zip.File, paraTag string) ([]string, error) {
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
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case paraTag:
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
			if t.Name.Local == paraTag && depth > 0 {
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

func fromXlsx(b []byte) ([]string, error) {
	zr, err := zipReader(b)
	if err != nil {
		return nil, fmt.Errorf("打开表格失败: %w", err)
	}
	shared, err := sharedStrings(zr)
	if err != nil {
		return nil, err
	}

	var out []string
	for _, f := range zr.File {
		if !strings.HasPrefix(f.Name, "xl/worksheets/sheet") {
			continue
		}
		rows, err := sheetRows(f, shared)
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
	}
	return out, nil
}

func sharedStrings(zr *zip.Reader) ([]string, error) {
	for _, f := range zr.File {
		if f.Name != "xl/sharedStrings.xml" {
			continue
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
			if errors.Is(err, io.EOF) {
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
	return nil, nil
}

func sheetRows(f *zip.File, shared []string) ([]string, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	dec := xml.NewDecoder(rc)
	var out []string
	var row []string
	var cell strings.Builder
	cellType := ""
	inValue := false
	inInline := false

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "c":
				cell.Reset()
				cellType = ""
				for _, a := range t.Attr {
					if a.Name.Local == "t" {
						cellType = a.Value
					}
				}
			case "v":
				inValue = true
			case "is":
				inInline = true
			case "t":
				if inInline {
					var s string
					if err := dec.DecodeElement(&s, &t); err != nil {
						return nil, err
					}
					cell.WriteString(s)
				}
			}
		case xml.CharData:
			if inValue {
				cell.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "v":
				inValue = false
			case "is":
				inInline = false
			case "c":
				row = append(row, resolveCell(cellType, strings.TrimSpace(cell.String()), shared))
			case "row":
				if joined := strings.TrimSpace(strings.Join(row, " ")); joined != "" {
					out = append(out, joined)
				}
				row = row[:0]
			}
		}
	}
	return out, nil
}

func resolveCell(cellType, raw string, shared []string) string {
	if cellType != "s" {
		return raw
	}
	i, err := strconv.Atoi(raw)
	if err != nil || i < 0 || i >= len(shared) {
		return ""
	}
	return shared[i]
}
