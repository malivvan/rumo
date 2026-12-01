package token

import "testing"

// TestTokenString covers the rendered form of tokens, including the
// out-of-range fallback used by error messages.
func TestTokenString(t *testing.T) {
	cases := []struct {
		tok  Token
		want string
	}{
		{Illegal, "ILLEGAL"},
		{EOF, "EOF"},
		{Ident, "IDENT"},
		{Add, "+"},
		{ShlAssign, "<<="},
		{Define, ":="},
		{Arrow, "<-"},
		{Question, "?"},
		{For, "for"},
		{Func, "func"},
		{Type, "type"},
		{Token(-1), "token(-1)"},
		{Token(len(tokens)), "token(" + itoa(len(tokens)) + ")"},
	}
	for _, c := range cases {
		if got := c.tok.String(); got != c.want {
			t.Errorf("Token(%d).String() = %q, want %q", int(c.tok), got, c.want)
		}
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits []byte
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}

// TestTokenPrecedence covers every precedence level and the fallback.
func TestTokenPrecedence(t *testing.T) {
	cases := []struct {
		tok  Token
		want int
	}{
		{LOr, 1},
		{LAnd, 2},
		{Equal, 3},
		{NotEqual, 3},
		{Less, 3},
		{LessEq, 3},
		{Greater, 3},
		{GreaterEq, 3},
		{Add, 4},
		{Sub, 4},
		{Or, 4},
		{Xor, 4},
		{Mul, 5},
		{Quo, 5},
		{Rem, 5},
		{Shl, 5},
		{Shr, 5},
		{And, 5},
		{AndNot, 5},
		{Assign, LowestPrec},
		{Ident, LowestPrec},
	}
	for _, c := range cases {
		if got := c.tok.Precedence(); got != c.want {
			t.Errorf("%s.Precedence() = %d, want %d", c.tok, got, c.want)
		}
	}
}

// TestTokenClasses covers the literal, operator and keyword classifications,
// including the boundary markers themselves.
func TestTokenClasses(t *testing.T) {
	for _, tok := range []Token{Ident, Int, Float, Char, String} {
		if !tok.IsLiteral() {
			t.Errorf("%s.IsLiteral() = false, want true", tok)
		}
		if tok.IsOperator() || tok.IsKeyword() {
			t.Errorf("%s classified as operator/keyword", tok)
		}
	}
	for _, tok := range []Token{Add, ShlAssign, LAnd, Arrow, Assign} {
		if !tok.IsOperator() {
			t.Errorf("%s.IsOperator() = false, want true", tok)
		}
		if tok.IsLiteral() || tok.IsKeyword() {
			t.Errorf("%s classified as literal/keyword", tok)
		}
	}
	for _, tok := range []Token{Break, Func, For, Type, Struct, Switch} {
		if !tok.IsKeyword() {
			t.Errorf("%s.IsKeyword() = false, want true", tok)
		}
		if tok.IsLiteral() || tok.IsOperator() {
			t.Errorf("%s classified as literal/operator", tok)
		}
	}

	// The range markers themselves belong to no class.
	for _, tok := range []Token{Illegal, EOF, Comment, _literalBeg, _literalEnd,
		_operatorBeg, _operatorEnd, _keywordBeg, _keywordEnd} {
		if tok.IsLiteral() || tok.IsOperator() || tok.IsKeyword() {
			t.Errorf("marker %d classified as a token class", int(tok))
		}
	}
}

// TestLookup covers keyword recognition and the identifier fallback.
func TestLookup(t *testing.T) {
	cases := map[string]Token{
		"func":        Func,
		"for":         For,
		"if":          If,
		"else":        Else,
		"return":      Return,
		"true":        True,
		"false":       False,
		"undefined":   Undefined,
		"import":      Import,
		"export":      Export,
		"go":          Go,
		"defer":       Defer,
		"type":        Type,
		"struct":      Struct,
		"switch":      Switch,
		"case":        Case,
		"default":     Default,
		"fallthrough": Fallthrough,
		"select":      Select,
		"goto":        Goto,
		"var":         Var,
		"const":       Const,
		"break":       Break,
		"continue":    Continue,
		"in":          In,
		"error":       Error,
		"notakeyword": Ident,
		"Func":        Ident, // keywords are case-sensitive
		"":            Ident,
		"func_":       Ident,
	}
	for ident, want := range cases {
		if got := Lookup(ident); got != want {
			t.Errorf("Lookup(%q) = %s, want %s", ident, got, want)
		}
	}
}

// TestKeywordsTable verifies that init populated every keyword token: each
// keyword's rendered form must map back to the same token.
func TestKeywordsTable(t *testing.T) {
	if len(keywords) == 0 {
		t.Fatal("keywords table is empty")
	}
	for i := _keywordBeg + 1; i < _keywordEnd; i++ {
		tok := Token(i)
		name := tok.String()
		if got, ok := keywords[name]; !ok || got != tok {
			t.Errorf("keywords[%q] = %s (present=%v), want %s", name, got, ok, tok)
		}
	}
}
