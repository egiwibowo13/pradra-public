package generative

import "strings"

// DiffOp is the kind of change a diff line represents.
type DiffOp string

const (
	DiffEqual  DiffOp = "equal"
	DiffAdd    DiffOp = "add"
	DiffRemove DiffOp = "remove"
)

// DiffLine is one line of a prompt diff.
type DiffLine struct {
	Op   DiffOp `json:"op"`
	Text string `json:"text"`
}

// PromptDiff is a version-to-version prompt diff, so a reviewer can see exactly
// what changed between two prompt versions before one is deployed.
type PromptDiff struct {
	FromVersion int        `json:"from_version"`
	ToVersion   int        `json:"to_version"`
	Lines       []DiffLine `json:"lines"`
}

// diffLines computes a line-level LCS diff of two texts: shared lines are
// DiffEqual, lines only in old are DiffRemove, lines only in new are DiffAdd.
func diffLines(oldText, newText string) []DiffLine {
	a := strings.Split(oldText, "\n")
	b := strings.Split(newText, "\n")

	// LCS length table.
	n, m := len(a), len(b)
	lcs := make([][]int, n+1)
	for i := range lcs {
		lcs[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else if lcs[i+1][j] >= lcs[i][j+1] {
				lcs[i][j] = lcs[i+1][j]
			} else {
				lcs[i][j] = lcs[i][j+1]
			}
		}
	}

	var out []DiffLine
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			out = append(out, DiffLine{Op: DiffEqual, Text: a[i]})
			i++
			j++
		case lcs[i+1][j] >= lcs[i][j+1]:
			out = append(out, DiffLine{Op: DiffRemove, Text: a[i]})
			i++
		default:
			out = append(out, DiffLine{Op: DiffAdd, Text: b[j]})
			j++
		}
	}
	for ; i < n; i++ {
		out = append(out, DiffLine{Op: DiffRemove, Text: a[i]})
	}
	for ; j < m; j++ {
		out = append(out, DiffLine{Op: DiffAdd, Text: b[j]})
	}
	return out
}
