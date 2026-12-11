package agenttool

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func routedTool(name string, r Routing) *Tool {
	return &Tool{ID: uuid.New(), Name: name, SideEffect: ReadOnly, Routing: r}
}

func contains(names []string, want string) bool {
	for _, n := range names {
		if n == want {
			return true
		}
	}
	return false
}

// The headline case: fifty granted tools, a budget of five, and the obvious
// question still reaches the right tool.
func TestSelectorKeepsTheRightToolAtFiftyGrants(t *testing.T) {
	tools := []*Tool{
		routedTool("refund_order", Routing{Keywords: []string{"refund", "money back"}}),
		routedTool("get_order", Routing{Keywords: []string{"order", "status", "shipment"}}),
	}
	for i := 0; i < 48; i++ {
		tools = append(tools, routedTool("noise_tool_"+string(rune('a'+i%26))+strings.Repeat("x", i/26),
			Routing{Keywords: []string{"unrelated", "payroll", "hvac"}}))
	}

	sel := SelectTools(tools, SelectInput{Message: "can you refund this order for me"})
	if len(sel.Tools) > DefaultToolBudget {
		t.Fatalf("budget exceeded: %d tools offered", len(sel.Tools))
	}
	names := sel.Names()
	if !contains(names, "refund_order") || !contains(names, "get_order") {
		t.Fatalf("the obviously relevant tools were not offered: %v", names)
	}
}

// Typo tolerance and prefix matching exist for real user typing, but only for
// words long enough that a near-match means something.
func TestSelectorScoringLadder(t *testing.T) {
	cases := []struct {
		name    string
		message string
		tool    *Tool
		want    bool
	}{
		{"exact keyword", "where is my invoice", routedTool("inv", Routing{Keywords: []string{"invoice"}}), true},
		{"one typo", "where is my invoce", routedTool("inv", Routing{Keywords: []string{"invoice"}}), true},
		{"word prefix", "show me the shipm details", routedTool("shp", Routing{Keywords: []string{"shipment"}}), true},
		{"two typos is too far", "where is my inbvoce", routedTool("inv", Routing{Keywords: []string{"invoice"}}), false},
		// A short abbreviation stays exact: "po" would otherwise prefix-match
		// "post", "poll" and "pond" and surface a purchase-order tool for all.
		{"short keyword stays exact", "please post this note", routedTool("po", Routing{Keywords: []string{"po"}}), false},
		{"pattern beats everything", "look up PO-2024-119", routedTool("po_lookup",
			Routing{Patterns: []string{`\bpo-\d{4}-\d+\b`}}), true},
		{"tool named directly", "run churn_risk on this account", routedTool("churn_risk", Routing{}), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sel := SelectTools([]*Tool{c.tool}, SelectInput{Message: c.message})
			got := len(sel.Tools) > 0 && sel.Scores[0].Score > 0
			if got != c.want {
				t.Fatalf("matched=%v want=%v (scores=%v)", got, c.want, sel.Scores)
			}
		})
	}
}

// A pattern is the strongest signal because it was written for exactly this
// shape; ties fall to declared priority, then to registration order — every
// step total, so the same conversation always produces the same catalogue.
func TestSelectorOrderingIsTotalAndDeterministic(t *testing.T) {
	pattern := routedTool("by_pattern", Routing{Patterns: []string{`\bord-\d+\b`}})
	exact := routedTool("by_keyword", Routing{Keywords: []string{"order"}})
	lowPriority := routedTool("tie_low", Routing{Keywords: []string{"order"}, Priority: 1})
	highPriority := routedTool("tie_high", Routing{Keywords: []string{"order"}, Priority: 9})

	tools := []*Tool{exact, lowPriority, pattern, highPriority}
	first := SelectTools(tools, SelectInput{Message: "order ORD-99 please"}).Names()
	if first[0] != "by_pattern" {
		t.Errorf("a pattern match must outrank a keyword: %v", first)
	}
	if idxOf(first, "tie_high") > idxOf(first, "tie_low") {
		t.Errorf("priority did not break the tie: %v", first)
	}
	// Re-running must produce the identical order — a routing bug nobody can
	// reproduce is a routing bug nobody can fix.
	second := SelectTools(tools, SelectInput{Message: "order ORD-99 please"}).Names()
	if strings.Join(first, ",") != strings.Join(second, ",") {
		t.Errorf("selection is not deterministic: %v vs %v", first, second)
	}
}

func idxOf(names []string, want string) int {
	for i, n := range names {
		if n == want {
			return i
		}
	}
	return len(names)
}

// A vague opening message must not reach the model with an empty catalogue: a
// model with no tools cannot ask for one.
func TestSelectorFallsBackWhenNothingScores(t *testing.T) {
	tools := []*Tool{
		routedTool("specific", Routing{Keywords: []string{"invoice"}}),
		routedTool("general_help", Routing{Fallback: true}),
	}
	sel := SelectTools(tools, SelectInput{Message: "hi"})
	if names := sel.Names(); len(names) != 1 || names[0] != "general_help" {
		t.Fatalf("expected the fallback to be offered, got %v", names)
	}
}

// Document search is added outside the budget: retrieval only happens if the
// model calls it, so offering it can never cost a wasted round trip.
func TestSelectorAlwaysOffersDocumentSearch(t *testing.T) {
	docs := &Tool{ID: uuid.New(), Name: "policy_search", SideEffect: ReadOnly,
		Backing: BackingNative, BackingRef: map[string]any{"kind": NativeKnowledgeSearch}}
	tools := []*Tool{docs}
	for i := 0; i < 6; i++ {
		tools = append(tools, routedTool("scored_"+string(rune('a'+i)), Routing{Keywords: []string{"refund"}}))
	}
	sel := SelectTools(tools, SelectInput{Message: "refund refund refund", Budget: 2})
	names := sel.Names()
	if !contains(names, "policy_search") {
		t.Fatalf("document search was dropped by the budget: %v", names)
	}
	if len(names) != 3 { // 2 scored + the always-on searcher
		t.Fatalf("expected budget+1 tools, got %v", names)
	}
}

// A pinned tool takes a guaranteed slot FROM the scored ones, and at most two:
// more than a couple turns the budget back into "send everything".
func TestSelectorPinsAtMostTwo(t *testing.T) {
	tools := []*Tool{
		routedTool("pin_a", Routing{}),
		routedTool("pin_b", Routing{}),
		routedTool("pin_c", Routing{}),
		routedTool("scored", Routing{Keywords: []string{"refund"}}),
	}
	sel := SelectTools(tools, SelectInput{
		Message: "refund it", Pinned: []string{"pin_a", "pin_b", "pin_c"}, Budget: 4,
	})
	names := sel.Names()
	if contains(names, "pin_c") {
		t.Errorf("more than two pins were honoured: %v", names)
	}
	if !contains(names, "pin_a") || !contains(names, "pin_b") || !contains(names, "scored") {
		t.Errorf("expected both pins plus the scored tool: %v", names)
	}
}

// A descriptor can outlive a tool. An unknown pin is skipped, never an error —
// grounding must degrade, not fail.
func TestSelectorIgnoresUnknownPins(t *testing.T) {
	sel := SelectTools([]*Tool{routedTool("real", Routing{Keywords: []string{"refund"}})},
		SelectInput{Message: "refund", Pinned: []string{"deleted_tool"}})
	if names := sel.Names(); len(names) != 1 || names[0] != "real" {
		t.Fatalf("unknown pin was not skipped cleanly: %v", names)
	}
}

// The current message decides the turn; older conversation only breaks ties.
func TestSelectorWeightsTheCurrentMessageHigher(t *testing.T) {
	current := routedTool("current_topic", Routing{Keywords: []string{"refund"}})
	old := routedTool("old_topic", Routing{Keywords: []string{"payroll"}})

	sel := SelectTools([]*Tool{old, current}, SelectInput{
		Message: "can you refund it",
		Recent:  "payroll payroll payroll payroll payroll",
	})
	if names := sel.Names(); names[0] != "current_topic" {
		t.Fatalf("history outvoted the question: %v (scores %v)", names, sel.Scores)
	}
}

// With nothing granted there is nothing to select, and no panic on the way.
func TestSelectorHandlesAnEmptyAllowlist(t *testing.T) {
	if sel := SelectTools(nil, SelectInput{Message: "anything"}); len(sel.Tools) != 0 {
		t.Fatal("expected no tools")
	}
}
