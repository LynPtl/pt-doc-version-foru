// Package diff 做段落级差异。
//
// docx/xlsx/pptx 是二进制容器，行级 diff 没有意义；段落是它们共同的最小
// 语义单位，也是文员能理解的粒度（"第 3 段改了"）。
package diff

// Kind 是变更类型。
type Kind string

const (
	Added    Kind = "add"
	Removed  Kind = "remove"
	Modified Kind = "modify"
)

// Change 是一条段落变更。
type Change struct {
	Kind     Kind   `json:"kind"`
	Old      string `json:"old"`
	New      string `json:"new"`
	OldIndex int    `json:"oldIndex"`
	NewIndex int    `json:"newIndex"`
}

// Paragraphs 返回把 old 变成 new 所需要的变更。
// 相邻的「删一段 + 加一段」在内容相似时合并成 Modified。
func Paragraphs(old, new []string) []Change {
	ops := editScript(old, new)
	out := make([]Change, 0, len(ops))
	for i := 0; i < len(ops); i++ {
		if ops[i].kind == opEqual {
			continue
		}
		// 收集一段连续的删除与插入
		var dels, ins []op
		j := i
		for j < len(ops) && ops[j].kind != opEqual {
			if ops[j].kind == opDelete {
				dels = append(dels, ops[j])
			} else {
				ins = append(ins, ops[j])
			}
			j++
		}
		for k := 0; k < len(dels) || k < len(ins); k++ {
			switch {
			case k < len(dels) && k < len(ins):
				if similar(dels[k].text, ins[k].text) {
					out = append(out, Change{Kind: Modified, Old: dels[k].text, New: ins[k].text, OldIndex: dels[k].index, NewIndex: ins[k].index})
				} else {
					out = append(out,
						Change{Kind: Removed, Old: dels[k].text, OldIndex: dels[k].index},
						Change{Kind: Added, New: ins[k].text, NewIndex: ins[k].index},
					)
				}
			case k < len(dels):
				out = append(out, Change{Kind: Removed, Old: dels[k].text, OldIndex: dels[k].index})
			default:
				out = append(out, Change{Kind: Added, New: ins[k].text, NewIndex: ins[k].index})
			}
		}
		i = j - 1
	}
	return out
}

type opKind int

const (
	opEqual opKind = iota
	opDelete
	opInsert
)

type op struct {
	kind  opKind
	text  string
	index int
}

// editScript 用最长公共子序列生成等/删/插序列。
func editScript(a, b []string) []op {
	n, m := len(a), len(b)
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}

	var out []op
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			out = append(out, op{kind: opEqual, text: a[i], index: i})
			i++
			j++
		case dp[i+1][j] >= dp[i][j+1]:
			out = append(out, op{kind: opDelete, text: a[i], index: i})
			i++
		default:
			out = append(out, op{kind: opInsert, text: b[j], index: j})
			j++
		}
	}
	for ; i < n; i++ {
		out = append(out, op{kind: opDelete, text: a[i], index: i})
	}
	for ; j < m; j++ {
		out = append(out, op{kind: opInsert, text: b[j], index: j})
	}
	return out
}

// similar 用字符多重集重合度判断两段是否"改过"而非"换掉"。
func similar(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	ra := []rune(a)
	rb := []rune(b)
	count := map[rune]int{}
	for _, r := range ra {
		count[r]++
	}
	common := 0
	for _, r := range rb {
		if count[r] > 0 {
			count[r]--
			common++
		}
	}
	return float64(2*common)/float64(len(ra)+len(rb)) >= 0.5
}

// Summary 用计数描述变更，供没有模型时兜底。
func Summary(changes []Change) (added, removed, modified int) {
	for _, c := range changes {
		switch c.Kind {
		case Added:
			added++
		case Removed:
			removed++
		case Modified:
			modified++
		}
	}
	return
}
