package zzglob

import (
	"io"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// extGlobMatchTests are pattern/path/expectation triples. Expectations were
// checked against Bash with `shopt -s extglob` enabled, except for the cases
// involving the path separator: Bash's [[ ]] operator matches strings rather
// than paths, so unlike Bash pathname expansion it lets !(...) match across /.
var extGlobMatchTests = []struct {
	pattern, path string
	want          bool
}{
	// @( ) - exactly one
	{"@(a|b)", "a", true},
	{"@(a|b)", "b", true},
	{"@(a|b)", "c", false},
	{"@(a|b)", "", false},
	{"@(a|b)", "ab", false},
	{"@(a)", "a", true},
	{"@()", "", true},
	{"@()", "a", false},
	{"x@(a|b)y", "xay", true},
	{"x@(a|b)y", "xby", true},
	{"x@(a|b)y", "xy", false},
	{"x@(a|b)y", "xaby", false},
	{"@(foo|bar|baz).txt", "bar.txt", true},
	{"@(foo|bar|baz).txt", "qux.txt", false},
	{"@(a|bc|def)", "def", true},
	{"@(a|bc|def)", "de", false},

	// ?( ) - zero or one
	{"?(a|b)", "", true},
	{"?(a|b)", "a", true},
	{"?(a|b)", "b", true},
	{"?(a|b)", "ab", false},
	{"?(a|b)", "aa", false},
	{"x?(a)y", "xy", true},
	{"x?(a)y", "xay", true},
	{"x?(a)y", "xaay", false},
	{"foo?(.txt)", "foo", true},
	{"foo?(.txt)", "foo.txt", true},
	{"foo?(.txt)", "foo.txt.txt", false},

	// *( ) - zero or more
	{"*(a|b)", "", true},
	{"*(a|b)", "a", true},
	{"*(a|b)", "ab", true},
	{"*(a|b)", "abababba", true},
	{"*(a|b)", "abc", false},
	{"*(ab)", "abab", true},
	{"*(ab)", "aba", false},
	{"x*(ab)y", "xy", true},
	{"x*(ab)y", "xababy", true},
	{"x*(ab)y", "xabay", false},

	// +( ) - one or more
	{"+(a|b)", "", false},
	{"+(a|b)", "a", true},
	{"+(a|b)", "ba", true},
	{"+(a|b)", "bac", false},
	{"+(ab)", "ab", true},
	{"+(ab)", "abab", true},
	{"+(ab)", "", false},
	{"x+(ab)y", "xy", false},
	{"x+(ab)y", "xaby", true},
	{"+([0123])", "1230", true},
	{"+([0123])", "12a0", false},

	// !( ) - anything but
	{"!(a|b)", "a", false},
	{"!(a|b)", "b", false},
	{"!(a|b)", "c", true},
	{"!(a|b)", "", true},
	{"!(a|b)", "ab", true},
	{"!(a)", "a", false},
	{"!(a)", "aa", true},
	{"!(a)", "", true},
	{"!()", "", false},
	{"!()", "a", true},
	{"!(*.go)", "main.go", false},
	{"!(*.go)", "main.c", true},
	{"!(*.go)", "go", true},
	{"!(*.go)", ".go", false},
	{"!(*.go|*.c)", "main.go", false},
	{"!(*.go|*.c)", "main.c", false},
	{"!(*.go|*.c)", "main.rs", true},
	{"x!(a)y", "xy", true},
	{"x!(a)y", "xay", false},
	{"x!(a)y", "xby", true},
	{"x!(a)y", "xaay", true},
	{"!(foo)bar", "bar", true},
	{"!(foo)bar", "foobar", false},
	{"!(foo)bar", "bazbar", true},
	{"!(*bar)", "foobar", false},
	{"!(*bar)", "foobaz", true},
	{"!(?)", "a", false},
	{"!(?)", "ab", true},
	{"!(?)", "", true},
	{"!([abc])", "a", false},
	{"!([abc])", "d", true},
	{"!([^abc])", "a", true},
	{"!([^abc])", "d", false},

	// Nesting
	{"@(a|@(b|c))", "c", true},
	{"@(a|@(b|c))", "d", false},
	{"+(@(a|b)c)", "acbc", true},
	{"+(@(a|b)c)", "acdc", false},
	{"!(@(a|b))", "a", false},
	{"!(@(a|b))", "c", true},
	{"!(!(a))", "a", true},
	{"!(!(a))", "b", false},
	{"!(*(a))", "aaa", false},
	{"!(*(a))", "aab", true},
	{"*(!(a))", "b", true},
	{"@(!(a)|b)", "b", true},

	// Interaction with the rest of the syntax
	{"*@(.go)", "main.go", true},
	{"*@(.go)", "main.c", false},
	{"?@(bc)", "abc", true},
	{"?@(bc)", "abd", false},
	{"[xy]@(a|b)", "xa", true},
	{"[xy]@(a|b)", "za", false},
	{"@(a|b)*", "axyz", true},
	{"@(a|b)*", "cxyz", false},
	{"!(a)*", "b", true},
	{"@(a|b)/@(c|d)", "a/c", true},
	{"@(a|b)/@(c|d)", "a/e", false},
	{"!(a)/!(b)", "x/y", true},
	{"!(a)/!(b)", "a/y", false},
	{"!(a)/!(b)", "x/b", false},

	// !( ) never matches across path segments.
	{"!(a)", "x/y", false},
	{"!(a)b", "x/yb", false},
	{"!(**)", "x/y", false},

	// Escaping the leading operator character makes the whole thing literal
	// (the parentheses aren't operators on their own).
	{`\@(a|b)`, "@(a|b)", true},
	{`\@(a|b)`, "@a", false},
	{`\!(a)`, "!(a)", true},
	{`\!(a)`, "!a", false},
	{`\+(a)`, "+(a)", true},
	{`\?(a)`, "?(a)", true},
	{`\*(a)`, "*(a)", true},
	{`a\|b`, "a|b", true},

	// Characters that are only special as part of an extglob.
	{"a|b", "a|b", true},
	{"a)b", "a)b", true},
	{"a+b", "a+b", true},
	{"a@b", "a@b", true},
	{"a!b", "a!b", true},
	{"(a)", "(a)", true},
	{"+", "+", true},
	{"@", "@", true},
	{"!", "!", true},
	{"?", "a", true},
	{"?", "ab", false},
	{"a?", "ab", true},
}

func TestExtGlob_Match(t *testing.T) {
	for _, test := range extGlobMatchTests {
		p, err := Parse(test.pattern, EnableExtGlob(true), WithSwapSlashes(false))
		if err != nil {
			t.Errorf("Parse(%q, EnableExtGlob(true)) error = %v", test.pattern, err)
			continue
		}
		if got, want := p.Match(test.path), test.want; got != want {
			t.Errorf("(%q).Match(%q) = %t, want %t", test.pattern, test.path, got, want)
		}
	}
}

// TestExtGlob_DisabledByDefault checks that the extglob operators are inert
// unless EnableExtGlob is used.
func TestExtGlob_DisabledByDefault(t *testing.T) {
	tests := []struct {
		pattern, path string
		want          bool
	}{
		// @( ) etc are literal, except that ? and * keep their usual meanings.
		{"@(a)", "@(a)", true},
		{"@(a)", "a", false},
		{"+(a)", "+(a)", true},
		{"!(a)", "!(a)", true},
		{"?(a)", "x(a)", true},  // ? matches one char
		{"?(a)", "(a)", false},  // ? must match something
		{"*(a)", "xy(a)", true}, // * matches anything
		{"*(a)", "a", false},
		{"a|b", "a|b", true},
	}
	for _, test := range tests {
		p, err := Parse(test.pattern, WithSwapSlashes(false))
		if err != nil {
			t.Errorf("Parse(%q) error = %v", test.pattern, err)
			continue
		}
		if got, want := p.Match(test.path), test.want; got != want {
			t.Errorf("(%q).Match(%q) = %t, want %t", test.pattern, test.path, got, want)
		}
	}
}

// TestExtGlob_WithOtherSyntaxDisabled checks that extglob operators still work
// when the operators they are spelled with are individually disabled.
func TestExtGlob_WithOtherSyntaxDisabled(t *testing.T) {
	tests := []struct {
		name          string
		opts          []ParseOption
		pattern, path string
		want          bool
	}{
		{
			name:    "AllowStar disabled",
			opts:    []ParseOption{AllowStar(false)},
			pattern: "*(a)b",
			path:    "aab",
			want:    true,
		},
		{
			name:    "AllowStar disabled, bare star is literal",
			opts:    []ParseOption{AllowStar(false)},
			pattern: "*a",
			path:    "*a",
			want:    true,
		},
		{
			name:    "AllowDoubleStar disabled",
			opts:    []ParseOption{AllowDoubleStar(false)},
			pattern: "*(a)b",
			path:    "aab",
			want:    true,
		},
		{
			name:    "AllowQuestion disabled",
			opts:    []ParseOption{AllowQuestion(false)},
			pattern: "?(a)b",
			path:    "ab",
			want:    true,
		},
		{
			name:    "AllowQuestion disabled, bare question is literal",
			opts:    []ParseOption{AllowQuestion(false)},
			pattern: "a?",
			path:    "a?",
			want:    true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			opts := append([]ParseOption{EnableExtGlob(true), WithSwapSlashes(false)}, test.opts...)
			p, err := Parse(test.pattern, opts...)
			if err != nil {
				t.Fatalf("Parse(%q) error = %v", test.pattern, err)
			}
			if got, want := p.Match(test.path), test.want; got != want {
				t.Errorf("(%q).Match(%q) = %t, want %t", test.pattern, test.path, got, want)
			}
		})
	}
}

func TestExtGlob_ParseErrors(t *testing.T) {
	tests := []struct {
		pattern string
		wantErr string
	}{
		{"@(a", "unterminated extglob"},
		{"@(a|b", "unterminated extglob"},
		{"!(a", "unterminated extglob"},
		{"*(a|b", "unterminated extglob"},
		{"+(", "unterminated extglob"},
		{"@({a,b)", "unterminated alternation"},
		{"!(a/b)", "path separator not supported"},
		{"!(a|b/c)", "path separator not supported"},
		{"x!(/)y", "path separator not supported"},
	}
	for _, test := range tests {
		_, err := Parse(test.pattern, EnableExtGlob(true), WithSwapSlashes(false))
		if err == nil {
			t.Errorf("Parse(%q, EnableExtGlob(true)) error = nil, want error containing %q", test.pattern, test.wantErr)
			continue
		}
		if !strings.Contains(err.Error(), test.wantErr) {
			t.Errorf("Parse(%q, EnableExtGlob(true)) error = %q, want error containing %q", test.pattern, err, test.wantErr)
		}
	}
}

func TestExtGlob_Root(t *testing.T) {
	// The literal prefix should still be identified as the walk root.
	tests := []struct {
		pattern, wantRoot string
	}{
		{"a/b/@(c|d)", "a/b/"},
		{"a/b/!(c)", "a/b/"},
		// All literal: root only, no state machine. | and ) are only special
		// within an extglob, so they don't prevent this.
		{"a/b/c", "a/b/c"},
		{"a/b|c/d", "a/b|c/d"},
		{"a/b)c/d", "a/b)c/d"},
		// ...but they do still work as literals after a real operator.
		{"a/b|c/@(d|e)", "a/b|c/"},
	}
	for _, test := range tests {
		p, err := Parse(test.pattern, EnableExtGlob(true), WithSwapSlashes(false))
		if err != nil {
			t.Errorf("Parse(%q) error = %v", test.pattern, err)
			continue
		}
		if got, want := p.root, test.wantRoot; got != want {
			t.Errorf("Parse(%q).root = %q, want %q", test.pattern, got, want)
		}
	}
}

func TestExtGlob_WriteDotSmoke(t *testing.T) {
	tests := []string{
		"a/@(b|c)/d",
		"a/?(b)*(c)+(d)/e",
		"a/!(b|c*)/d",
		"a/!(!(b))/d",
	}
	for _, pattern := range tests {
		p, err := Parse(pattern, EnableExtGlob(true), WithSwapSlashes(false))
		if err != nil {
			t.Fatalf("Parse(%q) error = %v", pattern, err)
		}
		if err := p.WriteDot(io.Discard, nil); err != nil {
			t.Errorf("(%q).WriteDot(io.Discard) = %v", pattern, err)
		}
	}
}

// TestExtGlob_Deterministic checks that parsing the same pattern twice produces
// the same automaton, i.e. that determinisation doesn't depend on Go's
// randomised map iteration order.
func TestExtGlob_Deterministic(t *testing.T) {
	const pattern = "!(a|b*|[cd]e)"
	first, err := Parse(pattern, EnableExtGlob(true), WithSwapSlashes(false))
	if err != nil {
		t.Fatalf("Parse(%q) error = %v", pattern, err)
	}
	for i := 0; i < 20; i++ {
		next, err := Parse(pattern, EnableExtGlob(true), WithSwapSlashes(false))
		if err != nil {
			t.Fatalf("Parse(%q) error = %v", pattern, err)
		}
		if diff := cmp.Diff(next.initial, first.initial); diff != "" {
			t.Fatalf("Parse(%q) automaton diff (-run %d +run 0):\n%s", pattern, i+1, diff)
		}
	}
}

func TestExtGlob_Glob(t *testing.T) {
	tests := []struct {
		pattern string
		want    []walkFuncArgs
	}{
		{
			pattern: "fixtures/spec/@(foo|bar)_spec.rb",
			want: []walkFuncArgs{
				{Path: "fixtures/spec/bar_spec.rb"},
				{Path: "fixtures/spec/foo_spec.rb"},
			},
		},
		{
			pattern: "fixtures/spec/*_+(spec.rb|test.go)",
			want: []walkFuncArgs{
				{Path: "fixtures/spec/bar_spec.rb"},
				{Path: "fixtures/spec/foo_spec.rb"},
				{Path: "fixtures/spec/foo_test.go"},
			},
		},
		{
			// Directories are only reported if the pattern also matches the
			// trailing path separator, so only files (and symlinks) appear here.
			pattern: "fixtures/spec/!(*_spec.rb|*.py|*.txt|borked)",
			want: []walkFuncArgs{
				{Path: "fixtures/spec/foo_test.go"},
			},
		},
		{
			pattern: "fixtures/spec/!(model|snake)/*_test.go",
			want: []walkFuncArgs{
				{Path: "fixtures/spec/cmd/cmd_test.go"},
			},
		},
		{
			// !(a|i) also matches the empty string, so cd matches as well as cod.
			pattern: "fixtures/a/b/c!(a|i)d/e?f/[ghi]/{j,k,l}/**/m",
			want: []walkFuncArgs{
				{Path: "fixtures/a/b/cd/elf/g/j/absurdity/m"},
				{Path: "fixtures/a/b/cod/erf/h/k/m"},
				{Path: "fixtures/a/b/cod/erf/h/k/n/m"},
			},
		},
		{
			pattern: "fixtures/a/b/c@(a|o)d/e?f/[ghi]/{j,k,l}/**/m",
			want: []walkFuncArgs{
				{Path: "fixtures/a/b/cod/erf/h/k/m"},
				{Path: "fixtures/a/b/cod/erf/h/k/n/m"},
			},
		},
	}

	for _, test := range tests {
		t.Run(test.pattern, func(t *testing.T) {
			p, err := Parse(test.pattern, EnableExtGlob(true), WithSwapSlashes(false))
			if err != nil {
				t.Fatalf("Parse(%q) error = %v", test.pattern, err)
			}

			var got walkFuncCalls
			if err := p.Glob(got.walkFunc, traceLogOpt, TraverseSymlinks(false)); err != nil {
				t.Fatalf("Glob(...) = %v", err)
			}
			got.sortCalls()

			if diff := cmp.Diff(got.calls, test.want); diff != "" {
				t.Errorf("walked paths diff (-got +want):\n%s", diff)
			}
		})
	}
}

// TestExtGlob_ComplexNegation checks that determinising a negation that would
// otherwise blow up produces an error, rather than consuming all memory.
func TestExtGlob_ComplexNegation(t *testing.T) {
	// "an 'a' exactly 20 characters from the end" requires the determinised
	// automaton to remember the last 20 characters, i.e. 2^20 states.
	pattern := "!(*a" + strings.Repeat("?", 20) + ")"

	if _, err := Parse(pattern, EnableExtGlob(true), WithSwapSlashes(false)); err == nil {
		t.Errorf("Parse(%q, EnableExtGlob(true)) error = nil, want an error", pattern)
	}
}

func FuzzParseMatchExtGlob(f *testing.F) {
	f.Add("@(a|b)", "a")
	f.Add("!(a|b*)", "ab")
	f.Add("x*(a)+(b)?(c)y", "xaabcy")
	f.Fuzz(func(t *testing.T, pattern, path string) {
		p, err := Parse(pattern, EnableExtGlob(true), WithSwapSlashes(false))
		if err != nil {
			return
		}
		_ = p.Match(path)
	})
}
