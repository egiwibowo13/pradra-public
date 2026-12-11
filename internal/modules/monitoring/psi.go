package monitoring

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

const (
	// numericBins is the number of quantile bins used for a numeric column.
	// Ten is the conventional PSI bucket count: enough resolution to see a
	// shift, coarse enough that a few hundred serving rows still populate it.
	numericBins = 10

	// maxCategories caps how many distinct labels a categorical baseline
	// keeps; the remainder folds into __other__. Without a cap a high
	// cardinality column (an id, a free-text field) would store one bin per
	// training row.
	maxCategories = 20

	// psiEpsilon floors a bin's proportion before the log. An empty bin on
	// either side makes ln(a/e) infinite, so PSI would be +Inf for any
	// distribution that simply never hit one bucket.
	psiEpsilon = 1e-6
)

// buildNumericBaseline bins values into quantile buckets with unbounded outer
// edges, plus a trailing __missing__ bin. Duplicate quantile edges (a column
// where one value dominates) collapse, so a constant column yields a single
// bin and can never report drift from binning artifacts alone.
func buildNumericBaseline(name string, values []float64, missing int64) ColumnBaseline {
	cb := ColumnBaseline{Name: name, Kind: KindNumeric}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)

	// Bins are [lower, upper): the first lower and the last upper are
	// unbounded so a serving value outside the training range is counted at
	// the tail rather than dropped.
	edges := quantileEdges(sorted, numericBins)
	for i := 0; i <= len(edges); i++ {
		b := Bin{}
		if i > 0 {
			lower := edges[i-1]
			b.Lower = &lower
		}
		if i < len(edges) {
			upper := edges[i]
			b.Upper = &upper
		}
		cb.Bins = append(cb.Bins, b)
	}
	for _, v := range sorted {
		cb.Bins[numericBinIndex(cb.Bins, v)].Count++
	}
	cb.Bins = append(cb.Bins, Bin{Label: BinMissing, Count: missing})
	cb.Total = int64(len(values)) + missing
	return cb
}

// quantileEdges returns the interior bin boundaries (strictly increasing, so
// at most bins-1 of them) for an ascending slice.
func quantileEdges(sorted []float64, bins int) []float64 {
	if len(sorted) == 0 || bins < 2 {
		return nil
	}
	var edges []float64
	for i := 1; i < bins; i++ {
		idx := i * len(sorted) / bins
		if idx >= len(sorted) {
			idx = len(sorted) - 1
		}
		e := sorted[idx]
		if len(edges) > 0 && e <= edges[len(edges)-1] {
			continue // collapsed edge: the quantile is a repeated value
		}
		if e <= sorted[0] {
			continue // degenerate leading edge
		}
		edges = append(edges, e)
	}
	return edges
}

// numericBinIndex finds the [lower, upper) bin holding v. Labelled bins
// (__missing__) are skipped: they hold no interval and must only be reached
// deliberately.
func numericBinIndex(bins []Bin, v float64) int {
	for i, b := range bins {
		if b.Label != "" {
			continue
		}
		if b.contains(v) {
			return i
		}
	}
	return 0
}

// buildCategoricalBaseline keeps the top maxCategories labels by frequency and
// folds the rest into __other__, then appends a __missing__ bin. Both special
// bins always exist so a serving value that is unseen (or absent) has
// somewhere to land — an unseen category showing up at serving is drift, not
// an error (docs/16 drift triggers).
func buildCategoricalBaseline(name string, counts map[string]int64, missing int64) ColumnBaseline {
	cb := ColumnBaseline{Name: name, Kind: KindCategorical}
	type kv struct {
		label string
		count int64
	}
	pairs := make([]kv, 0, len(counts))
	var total int64
	for l, c := range counts {
		pairs = append(pairs, kv{l, c})
		total += c
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].count == pairs[j].count {
			return pairs[i].label < pairs[j].label
		}
		return pairs[i].count > pairs[j].count
	})

	var other int64
	for i, p := range pairs {
		if i < maxCategories {
			cb.Bins = append(cb.Bins, Bin{Label: p.label, Count: p.count})
			continue
		}
		other += p.count
	}
	cb.Bins = append(cb.Bins,
		Bin{Label: BinOther, Count: other},
		Bin{Label: BinMissing, Count: missing},
	)
	cb.Total = total + missing
	return cb
}

// assign maps one live value onto a baseline bin index. A value that cannot be
// read as the baseline's kind (a string where a number is expected, nil, an
// empty string) counts as missing rather than being discarded: a serving path
// that suddenly sends nulls has drifted.
func (cb ColumnBaseline) assign(v any) int {
	if isMissing(v) {
		return cb.binIndex(BinMissing)
	}
	switch cb.Kind {
	case KindNumeric:
		f, ok := toFloat(v)
		if !ok {
			return cb.binIndex(BinMissing)
		}
		return numericBinIndex(cb.Bins, f)
	default:
		label := toLabel(v)
		if i := cb.binIndex(label); i >= 0 {
			return i
		}
		return cb.binIndex(BinOther)
	}
}

// binIndex returns the index of the bin with the given label, or -1.
func (cb ColumnBaseline) binIndex(label string) int {
	for i, b := range cb.Bins {
		if b.Label == label {
			return i
		}
	}
	return -1
}

// liveCounts buckets the live values against the baseline's bins.
func (cb ColumnBaseline) liveCounts(values []any) []int64 {
	counts := make([]int64, len(cb.Bins))
	for _, v := range values {
		if i := cb.assign(v); i >= 0 && i < len(counts) {
			counts[i]++
		}
	}
	return counts
}

// scores computes PSI and KL divergence of the live values against the
// baseline. PSI is symmetric-ish and is the alerting signal; KL(live‖baseline)
// is reported alongside it for interpretation. Both use the same epsilon floor,
// so an empty bin contributes a large-but-finite term instead of +Inf.
//
// A baseline with a single populated bin (a constant training column) yields
// PSI 0 for any live distribution that also lands in that bin, and a finite
// large score once live values escape it.
func (cb ColumnBaseline) scores(values []any) (psi, kl float64) {
	if cb.Total == 0 || len(values) == 0 {
		return 0, 0
	}
	live := cb.liveCounts(values)
	liveTotal := float64(len(values))
	baseTotal := float64(cb.Total)

	for i, b := range cb.Bins {
		e := proportion(float64(b.Count), baseTotal)
		a := proportion(float64(live[i]), liveTotal)
		ratio := math.Log(a / e)
		psi += (a - e) * ratio
		kl += a * ratio
	}
	return roundScore(psi), roundScore(kl)
}

// proportion floors a share at psiEpsilon so the log stays finite.
func proportion(count, total float64) float64 {
	if total <= 0 {
		return psiEpsilon
	}
	p := count / total
	if p < psiEpsilon {
		return psiEpsilon
	}
	return p
}

func roundScore(f float64) float64 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return math.Round(f*1e6) / 1e6
}

// isMissing reports whether a live value carries no information.
func isMissing(v any) bool {
	if v == nil {
		return true
	}
	s, ok := v.(string)
	return ok && strings.TrimSpace(s) == ""
}

// toFloat reads a JSON-decoded value as a number. Numeric strings are accepted
// because prediction history round-trips through jsonb and a contract may
// declare a numeric field the caller sends quoted.
func toFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case float32:
		return float64(t), true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case bool:
		if t {
			return 1, true
		}
		return 0, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
		if err != nil {
			return 0, false
		}
		return f, true
	}
	return 0, false
}

// toLabel renders a live value as the categorical label the baseline stored.
// Whole floats print without a trailing ".0" so a JSON 3 and a CSV "3" are the
// same category — jsonb decodes every number as float64.
func toLabel(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		if t == math.Trunc(t) && math.Abs(t) < 1e15 {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(t)
	}
	return fmt.Sprint(v)
}
