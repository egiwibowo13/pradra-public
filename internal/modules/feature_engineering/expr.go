package feature_engineering

// Feature transform expressions (P-088). A feature set entry may carry an
// optional `transform` expression that derives its value from other columns of
// the dataset instead of mapping a source column directly, e.g.
//
//	customer_age_days = days_since(reference_time, signup_date)
//	temp_delta        = temp_in - temp_out
//
// The grammar is deliberately tiny and whitelist-only: numeric literals,
// column references, parentheses, the four arithmetic operators, unary minus,
// and three date-diff functions. There is no eval, no reflection, no
// user-defined functions, and no way to name anything the parser has not been
// told about. This matters because the expression is user input that reaches
// both a batch job and the live prediction path.
//
// Grammar:
//
//	expr    := term (('+' | '-') term)*
//	term    := factor (('*' | '/') factor)*
//	factor  := '-' factor | primary
//	primary := number | call | identifier | '(' expr ')'
//	call    := datefn '(' timeref ',' timeref ')'
//	timeref := identifier            // a column, or the reserved reference_time
//	datefn  := 'days_since' | 'months_since' | 'years_since'
//
// The parsed AST is JSON-serializable so the identical program can be shipped
// to the Python runtime and replayed at serving time (see transforms.py).

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/aiforge/aiforge/internal/pkg/temporal"
)

// ReferenceTimeIdent is the reserved identifier that resolves to the
// evaluation's reference time: frozen to the dataset version's creation time
// when materializing a feature set version, and the live request time when
// serving a prediction.
const ReferenceTimeIdent = "reference_time"

// NodeKind discriminates the AST node types. The set is closed — a program
// that deserializes to any other kind is rejected.
type NodeKind string

const (
	KindNumber  NodeKind = "number"
	KindColumn  NodeKind = "column"
	KindRefTime NodeKind = "reference_time"
	KindBinary  NodeKind = "binary"
	KindCall    NodeKind = "call"
)

// dateFns is the whitelist of callable functions, mapped to the number of days
// that one unit of their result represents. Using fixed average lengths (the
// mean Gregorian month and year) keeps the result a pure function of the two
// instants, so Go and Python compute bit-for-bit the same value — a calendar-
// aware month difference would need identical edge-case handling in both.
var dateFns = map[string]float64{
	"days_since":   1,
	"months_since": 30.436875,
	"years_since":  365.2425,
}

// Node is one AST node. Only the fields relevant to Kind are populated.
type Node struct {
	Kind  NodeKind `json:"type"`
	Value float64  `json:"value,omitempty"`
	Name  string   `json:"name,omitempty"`
	Op    string   `json:"op,omitempty"`
	Left  *Node    `json:"left,omitempty"`
	Right *Node    `json:"right,omitempty"`
	Fn    string   `json:"fn,omitempty"`
	Args  []*Node  `json:"args,omitempty"`
}

// Columns returns the dataset columns the node reads, in first-seen order.
func (n *Node) Columns() []string {
	seen := map[string]bool{}
	out := []string{}
	var walk func(*Node)
	walk = func(x *Node) {
		if x == nil {
			return
		}
		switch x.Kind {
		case KindColumn:
			if !seen[x.Name] {
				seen[x.Name] = true
				out = append(out, x.Name)
			}
		case KindBinary:
			walk(x.Left)
			walk(x.Right)
		case KindCall:
			for _, a := range x.Args {
				walk(a)
			}
		}
	}
	walk(n)
	return out
}

// --- lexer ---

type tokenKind int

const (
	tokEOF tokenKind = iota
	tokNumber
	tokIdent
	tokOp
	tokLParen
	tokRParen
	tokComma
)

type token struct {
	kind tokenKind
	text string
	num  float64
	pos  int
}

func lex(src string) ([]token, error) {
	var toks []token
	rs := []rune(src)
	i := 0
	for i < len(rs) {
		c := rs[i]
		switch {
		case unicode.IsSpace(c):
			i++
		case c == '(':
			toks = append(toks, token{kind: tokLParen, text: "(", pos: i})
			i++
		case c == ')':
			toks = append(toks, token{kind: tokRParen, text: ")", pos: i})
			i++
		case c == ',':
			toks = append(toks, token{kind: tokComma, text: ",", pos: i})
			i++
		case c == '+' || c == '-' || c == '*' || c == '/':
			toks = append(toks, token{kind: tokOp, text: string(c), pos: i})
			i++
		case unicode.IsDigit(c) || c == '.':
			start := i
			for i < len(rs) && (unicode.IsDigit(rs[i]) || rs[i] == '.') {
				i++
			}
			text := string(rs[start:i])
			v, err := strconv.ParseFloat(text, 64)
			if err != nil {
				return nil, fmt.Errorf("invalid number %q at position %d", text, start)
			}
			toks = append(toks, token{kind: tokNumber, text: text, num: v, pos: start})
		case c == '_' || unicode.IsLetter(c):
			start := i
			for i < len(rs) && (rs[i] == '_' || unicode.IsLetter(rs[i]) || unicode.IsDigit(rs[i])) {
				i++
			}
			toks = append(toks, token{kind: tokIdent, text: string(rs[start:i]), pos: start})
		default:
			return nil, fmt.Errorf("unexpected character %q at position %d", string(c), i)
		}
	}
	toks = append(toks, token{kind: tokEOF, pos: len(rs)})
	return toks, nil
}

// --- parser ---

type parser struct {
	toks []token
	i    int
}

// ParseExpression parses src into an AST, rejecting anything outside the
// whitelist grammar. The returned error is safe to surface to the API caller.
func ParseExpression(src string) (*Node, error) {
	if strings.TrimSpace(src) == "" {
		return nil, fmt.Errorf("expression is empty")
	}
	toks, err := lex(src)
	if err != nil {
		return nil, err
	}
	p := &parser{toks: toks}
	n, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	if p.peek().kind != tokEOF {
		return nil, fmt.Errorf("unexpected trailing input at position %d", p.peek().pos)
	}
	return n, nil
}

func (p *parser) peek() token { return p.toks[p.i] }

func (p *parser) next() token {
	t := p.toks[p.i]
	if p.i < len(p.toks)-1 {
		p.i++
	}
	return t
}

func (p *parser) parseExpr() (*Node, error) {
	left, err := p.parseTerm()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tokOp && (p.peek().text == "+" || p.peek().text == "-") {
		op := p.next().text
		right, err := p.parseTerm()
		if err != nil {
			return nil, err
		}
		left = &Node{Kind: KindBinary, Op: op, Left: left, Right: right}
	}
	return left, nil
}

func (p *parser) parseTerm() (*Node, error) {
	left, err := p.parseFactor()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tokOp && (p.peek().text == "*" || p.peek().text == "/") {
		op := p.next().text
		right, err := p.parseFactor()
		if err != nil {
			return nil, err
		}
		left = &Node{Kind: KindBinary, Op: op, Left: left, Right: right}
	}
	return left, nil
}

func (p *parser) parseFactor() (*Node, error) {
	// Unary minus desugars to (0 - x) so the AST stays at five node kinds.
	if p.peek().kind == tokOp && p.peek().text == "-" {
		p.next()
		inner, err := p.parseFactor()
		if err != nil {
			return nil, err
		}
		return &Node{Kind: KindBinary, Op: "-", Left: &Node{Kind: KindNumber, Value: 0}, Right: inner}, nil
	}
	return p.parsePrimary()
}

func (p *parser) parsePrimary() (*Node, error) {
	t := p.next()
	switch t.kind {
	case tokNumber:
		return &Node{Kind: KindNumber, Value: t.num}, nil
	case tokLParen:
		n, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		if p.next().kind != tokRParen {
			return nil, fmt.Errorf("missing closing parenthesis")
		}
		return n, nil
	case tokIdent:
		if p.peek().kind == tokLParen {
			return p.parseCall(t)
		}
		return identNode(t.text), nil
	case tokEOF:
		return nil, fmt.Errorf("unexpected end of expression")
	default:
		return nil, fmt.Errorf("unexpected token %q at position %d", t.text, t.pos)
	}
}

func (p *parser) parseCall(name token) (*Node, error) {
	if _, ok := dateFns[name.text]; !ok {
		return nil, fmt.Errorf("unknown function %q: allowed functions are %s", name.text, allowedFnList())
	}
	p.next() // consume '('
	args := []*Node{}
	for {
		// Date-diff arguments are restricted to a column or reference_time —
		// arithmetic over instants is not part of the grammar.
		t := p.next()
		if t.kind != tokIdent {
			return nil, fmt.Errorf("%s: argument %d must be a column name or %s", name.text, len(args)+1, ReferenceTimeIdent)
		}
		if p.peek().kind == tokLParen {
			return nil, fmt.Errorf("%s: nested function calls are not allowed", name.text)
		}
		args = append(args, identNode(t.text))
		if p.peek().kind == tokComma {
			p.next()
			continue
		}
		break
	}
	if p.next().kind != tokRParen {
		return nil, fmt.Errorf("%s: missing closing parenthesis", name.text)
	}
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects 2 arguments, got %d", name.text, len(args))
	}
	return &Node{Kind: KindCall, Fn: name.text, Args: args}, nil
}

func identNode(name string) *Node {
	if name == ReferenceTimeIdent {
		return &Node{Kind: KindRefTime}
	}
	return &Node{Kind: KindColumn, Name: name}
}

func allowedFnList() string {
	// Deterministic order for stable error messages.
	return "days_since, months_since, years_since"
}

// --- evaluator ---

// ErrNullValue signals that an expression could not be evaluated because a
// source column was absent or empty. Callers decide whether that means the
// feature's fill value or a null cell.
type ErrNullValue struct{ Column string }

func (e *ErrNullValue) Error() string { return fmt.Sprintf("column %q is null", e.Column) }

// EvalNode evaluates n against a single row (column name -> raw cell value)
// and the given reference time, returning the numeric result.
func EvalNode(n *Node, row map[string]string, refTime time.Time) (float64, error) {
	if n == nil {
		return 0, fmt.Errorf("empty expression")
	}
	switch n.Kind {
	case KindNumber:
		return n.Value, nil
	case KindColumn:
		raw, ok := row[n.Name]
		if !ok || strings.TrimSpace(raw) == "" {
			return 0, &ErrNullValue{Column: n.Name}
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		if err != nil {
			return 0, fmt.Errorf("column %q is not numeric: %q", n.Name, raw)
		}
		return v, nil
	case KindRefTime:
		return 0, fmt.Errorf("%s is only valid as a date-diff argument", ReferenceTimeIdent)
	case KindBinary:
		l, err := EvalNode(n.Left, row, refTime)
		if err != nil {
			return 0, err
		}
		r, err := EvalNode(n.Right, row, refTime)
		if err != nil {
			return 0, err
		}
		return applyOp(n.Op, l, r)
	case KindCall:
		unit, ok := dateFns[n.Fn]
		if !ok {
			return 0, fmt.Errorf("unknown function %q", n.Fn)
		}
		if len(n.Args) != 2 {
			return 0, fmt.Errorf("%s expects 2 arguments", n.Fn)
		}
		a, err := evalTime(n.Args[0], row, refTime)
		if err != nil {
			return 0, err
		}
		b, err := evalTime(n.Args[1], row, refTime)
		if err != nil {
			return 0, err
		}
		return a.Sub(b).Hours() / 24 / unit, nil
	default:
		return 0, fmt.Errorf("unsupported node type %q", n.Kind)
	}
}

func applyOp(op string, l, r float64) (float64, error) {
	switch op {
	case "+":
		return l + r, nil
	case "-":
		return l - r, nil
	case "*":
		return l * r, nil
	case "/":
		if r == 0 {
			return 0, fmt.Errorf("division by zero")
		}
		v := l / r
		if math.IsInf(v, 0) || math.IsNaN(v) {
			return 0, fmt.Errorf("division produced a non-finite value")
		}
		return v, nil
	default:
		return 0, fmt.Errorf("unsupported operator %q", op)
	}
}

func evalTime(n *Node, row map[string]string, refTime time.Time) (time.Time, error) {
	switch n.Kind {
	case KindRefTime:
		return refTime, nil
	case KindColumn:
		raw, ok := row[n.Name]
		if !ok || strings.TrimSpace(raw) == "" {
			return time.Time{}, &ErrNullValue{Column: n.Name}
		}
		return ParseTimeValue(strings.TrimSpace(raw))
	default:
		return time.Time{}, fmt.Errorf("date-diff arguments must be a column or %s", ReferenceTimeIdent)
	}
}

// ParseTimeValue parses a datetime cell using the accepted layouts. The layout
// list is shared with the prediction contract validator and mirrored by the
// Python runtime — see internal/pkg/temporal.
func ParseTimeValue(raw string) (time.Time, error) { return temporal.Parse(raw) }
