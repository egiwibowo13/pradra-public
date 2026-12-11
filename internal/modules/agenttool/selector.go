package agenttool

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// Deterministic tool selection (P-206).
//
// WHY A BUDGET AT ALL. Every granted tool's name, description and argument
// schema are tokens in the system prompt of every turn of the loop. At fifty
// tools that is both expensive and counter-productive: a long catalogue makes
// the model's choice harder, not easier, and routing accuracy drops. So the
// model is offered a budgeted subset.
//
// WHY KEYWORDS AND NOT A MODEL ROUTER. This is free, reproducible and
// debuggable: a routing miss can be re-run with the same inputs and explained
// from the scores. A model router adds an LLM call per turn — cost, latency, and
// a failure nobody can reproduce. If one is ever wanted it can be a second
// strategy behind this same function.
//
// WHAT THE SELECTOR IS NOT. It never decides what MAY run. Dispatch's four
// policy steps are untouched, and a tool the model asks for by name that was not
// offered is still refused by the allowlist — being unlisted is not a
// permission, it is an omission.

// DefaultToolBudget is how many scored tools reach the model when a capability
// sets no budget of its own.
const DefaultToolBudget = 5

// MaxPinnedTools is the guaranteed-slot ceiling for an app context. Two,
// because every guaranteed slot is taken FROM the scored ones — pinning more
// than a couple turns the budget back into "send everything".
const MaxPinnedTools = 2

// Score weights, ordered by how much evidence each match carries. A regular
// expression was written for this shape; an exact keyword was chosen for it; a
// near-miss and a prefix are inferences, and score accordingly.
const (
	scorePattern     = 10
	scoreExactWord   = 6
	scoreFuzzyWord   = 3
	scoreWordPrefix  = 2
	scoreNameMention = 8
)

// minFuzzyLen is the shortest word eligible for typo tolerance and prefix
// matching. Below it, short forms and abbreviations ("po", "vat", "sku") would
// collide with everything — so they stay exact.
const minFuzzyLen = 4

// recentWeightDivisor scales the older part of the conversation. The current
// message decides the turn; earlier ones only break ties, so they contribute a
// fraction rather than accumulating until history outvotes the question.
const recentWeightDivisor = 3

// SelectInput is one selection round.
type SelectInput struct {
	// Message is what the user just asked. It carries full weight.
	Message string
	// Recent is earlier conversation text, weighted down.
	Recent string
	// Pinned names tools an app-context descriptor guarantees a slot to. At most
	// MaxPinnedTools are honoured; unknown names are ignored, not an error (a
	// descriptor can outlive a tool).
	Pinned []string
	// Budget is the maximum number of SCORED tools. Zero means DefaultToolBudget.
	Budget int
}

// Selection is the outcome, kept whole so the caller can log why a tool was or
// was not offered — a routing decision nobody can explain is a routing decision
// nobody can fix.
type Selection struct {
	Tools []*Tool
	// Scores is per-tool detail in scoring order, for debug logging.
	Scores []ToolScore
	// Budget is the budget actually applied.
	Budget int
}

// ToolScore explains one tool's placement.
type ToolScore struct {
	Name string
	// Score is 0 for a tool that matched nothing.
	Score int
	// Reason is why it was included: pinned, scored, always, fallback — or
	// empty when it was not.
	Reason string
}

// Names returns the selected tool names in order (logging, tests).
func (s Selection) Names() []string {
	out := make([]string, 0, len(s.Tools))
	for _, t := range s.Tools {
		out = append(out, t.Name)
	}
	return out
}

// SelectTools chooses which granted tools are offered to the model this run.
//
// Order of assembly:
//
//	pinned by app context (≤2)   — the screen the user is on beats a guess
//	+ highest scoring            — up to the budget
//	+ document search            — always, outside the budget
//	(or fallback tools, when nothing scored at all)
//
// A document-search tool (P-203) is added outside the budget because retrieval
// only happens if the model actually calls it: offering it costs one manifest
// entry and can never cost a wasted round trip the way a mis-selected write tool
// can.
func SelectTools(tools []*Tool, in SelectInput) Selection {
	budget := in.Budget
	if budget <= 0 {
		budget = DefaultToolBudget
	}
	sel := Selection{Budget: budget}
	if len(tools) == 0 {
		return sel
	}

	message := tokenize(in.Message)
	recent := tokenize(in.Recent)
	lowerMessage := strings.ToLower(in.Message + " " + in.Recent)

	type candidate struct {
		tool  *Tool
		score int
		order int
	}
	candidates := make([]candidate, 0, len(tools))
	for i, t := range tools {
		candidates = append(candidates, candidate{
			tool:  t,
			score: scoreTool(t, message, recent, lowerMessage),
			order: i,
		})
	}

	// Highest score first; ties by declared priority, then by registration
	// order. Every step is total and deterministic, so the same conversation
	// always yields the same catalogue — which is what makes a routing bug
	// reproducible.
	sort.SliceStable(candidates, func(a, b int) bool {
		if candidates[a].score != candidates[b].score {
			return candidates[a].score > candidates[b].score
		}
		if candidates[a].tool.Routing.Priority != candidates[b].tool.Routing.Priority {
			return candidates[a].tool.Routing.Priority > candidates[b].tool.Routing.Priority
		}
		return candidates[a].order < candidates[b].order
	})

	taken := map[string]bool{}
	add := func(t *Tool, score int, reason string) {
		key := strings.ToLower(t.Name)
		if taken[key] {
			return
		}
		taken[key] = true
		sel.Tools = append(sel.Tools, t)
		sel.Scores = append(sel.Scores, ToolScore{Name: t.Name, Score: score, Reason: reason})
	}

	byName := make(map[string]*Tool, len(tools))
	scoreOf := make(map[string]int, len(candidates))
	for _, c := range candidates {
		byName[strings.ToLower(c.tool.Name)] = c.tool
		scoreOf[strings.ToLower(c.tool.Name)] = c.score
	}

	// 1. Pinned slots. The app context knows what the user is looking at, which
	// is better evidence than any keyword in a three-word question.
	pinnedCount := 0
	for _, name := range in.Pinned {
		if pinnedCount >= MaxPinnedTools {
			break
		}
		t, ok := byName[strings.ToLower(strings.TrimSpace(name))]
		if !ok {
			continue // a descriptor may outlive a tool; that is not an error
		}
		add(t, scoreOf[strings.ToLower(t.Name)], "pinned")
		pinnedCount++
	}

	// 2. Scored tools, up to the remaining budget.
	scored := 0
	for _, c := range candidates {
		if len(sel.Tools) >= budget {
			break
		}
		if c.score <= 0 {
			break // sorted, so nothing after this scores either
		}
		before := len(sel.Tools)
		add(c.tool, c.score, "scored")
		if len(sel.Tools) > before {
			scored++
		}
	}

	// 3. Nothing matched: offer the fallbacks rather than an empty catalogue.
	// A model given no tools cannot ask for one, so a vague opening message
	// would be answered from nothing at all.
	if scored == 0 && pinnedCount == 0 {
		for _, c := range candidates {
			if !c.tool.Routing.Fallback {
				continue
			}
			if len(sel.Tools) >= budget {
				break
			}
			add(c.tool, c.score, "fallback")
		}
	}

	// 4. Document search, always, outside the budget.
	for _, c := range candidates {
		if isDocumentSearch(c.tool) {
			add(c.tool, c.score, "always")
		}
	}

	// Record the ones that did not make it, so a debug log answers "why was my
	// tool not offered" without a rebuild.
	for _, c := range candidates {
		if taken[strings.ToLower(c.tool.Name)] {
			continue
		}
		sel.Scores = append(sel.Scores, ToolScore{Name: c.tool.Name, Score: c.score})
	}
	return sel
}

// isDocumentSearch reports whether a tool is a P-203 knowledge search.
func isDocumentSearch(t *Tool) bool {
	if t.Backing != BackingNative {
		return false
	}
	kind, _ := t.BackingRef["kind"].(string)
	return kind == NativeKnowledgeSearch
}

// scoreTool sums the evidence that this tool is relevant to what was asked.
func scoreTool(t *Tool, message, recent map[string]int, lowerText string) int {
	score := 0

	// A pattern was written specifically to recognize this shape, so it is the
	// strongest signal — and it is matched against the raw text, since a shape
	// like "PO-2024-119" does not survive tokenization.
	for _, p := range t.Routing.Patterns {
		re, err := regexp.Compile("(?i)" + p)
		if err != nil {
			continue // refused at save; skipped here rather than crashing a run
		}
		if re.MatchString(lowerText) {
			score += scorePattern
		}
	}

	for _, kw := range t.Routing.Keywords {
		score += scoreWord(strings.ToLower(strings.TrimSpace(kw)), message, 1)
		score += scoreWord(strings.ToLower(strings.TrimSpace(kw)), recent, recentWeightDivisor)
	}

	// The tool's own name: someone who writes "run churn_risk on this account"
	// has named the tool, and no keyword list should be needed for that.
	//
	// Matched as a WHOLE TOKEN, never as a substring. A substring check makes a
	// two-letter tool called "po" match "please post this note" — and then a
	// short-named tool wins every selection regardless of what was asked.
	name := strings.ToLower(strings.TrimSpace(t.Name))
	if _, ok := message[name]; ok && name != "" {
		score += scoreNameMention
	} else if _, ok := recent[name]; ok && name != "" {
		score += scoreNameMention / recentWeightDivisor
	}
	return score
}

// scoreWord scores one keyword against a tokenized text, dividing by weight so
// older conversation contributes a fraction.
func scoreWord(keyword string, tokens map[string]int, weight int) int {
	if keyword == "" || len(tokens) == 0 {
		return 0
	}
	if weight < 1 {
		weight = 1
	}
	// A multi-word keyword ("purchase order") is scored per word: matching both
	// words scores twice, which is the intent.
	parts := strings.Fields(keyword)
	total := 0
	for _, part := range parts {
		total += scoreSingle(part, tokens)
	}
	return total / weight
}

func scoreSingle(word string, tokens map[string]int) int {
	if _, ok := tokens[word]; ok {
		return scoreExactWord
	}
	if len([]rune(word)) < minFuzzyLen {
		// Short forms stay exact: "po" would otherwise prefix-match "post",
		// "poll", "pond" and surface a purchase-order tool for all of them.
		return 0
	}
	best := 0
	for token := range tokens {
		if len([]rune(token)) < minFuzzyLen {
			continue
		}
		if strings.HasPrefix(token, word) || strings.HasPrefix(word, token) {
			if scoreWordPrefix > best {
				best = scoreWordPrefix
			}
			continue
		}
		if withinOneEdit(word, token) && scoreFuzzyWord > best {
			best = scoreFuzzyWord
		}
	}
	return best
}

// withinOneEdit reports whether a and b differ by at most one insertion,
// deletion or substitution — the typo tolerance. One edit, not two: at two, most
// four-letter words become each other's neighbours and the score stops meaning
// anything.
func withinOneEdit(a, b string) bool {
	ra, rb := []rune(a), []rune(b)
	if len(ra) > len(rb) {
		ra, rb = rb, ra
	}
	if len(rb)-len(ra) > 1 {
		return false
	}
	i, j, edits := 0, 0, 0
	for i < len(ra) && j < len(rb) {
		if ra[i] == rb[j] {
			i++
			j++
			continue
		}
		edits++
		if edits > 1 {
			return false
		}
		if len(ra) == len(rb) {
			i++
			j++
			continue
		}
		j++ // skip the extra rune in the longer string
	}
	if j < len(rb) || i < len(ra) {
		edits += (len(rb) - j) + (len(ra) - i)
	}
	return edits <= 1
}

// tokenize lowercases and splits text into words, dropping punctuation. The
// counts are unused today but keep the shape ready for frequency weighting
// without changing every caller.
func tokenize(text string) map[string]int {
	if strings.TrimSpace(text) == "" {
		return map[string]int{}
	}
	out := map[string]int{}
	for _, field := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_'
	}) {
		if field == "" {
			continue
		}
		out[field]++
	}
	return out
}
