package zzglob

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestTokeniser(t *testing.T) {
	tests := []struct {
		pattern string
		want    *tokens
	}{
		{
			pattern: "ab/cde",
			want: &tokens{
				token('a'),
				token('b'),
				token('/'),
				token('c'),
				token('d'),
				token('e'),
			},
		},
		{
			pattern: "\\ jam\\",
			want: &tokens{
				token(' '),
				token('j'),
				token('a'),
				token('m'),
				token('\\'),
			},
		},
		{
			pattern: "* or ** or \\*? *",
			want: &tokens{
				tokenStar,
				token(' '),
				token('o'),
				token('r'),
				token(' '),
				tokenDoubleStar,
				token(' '),
				token('o'),
				token('r'),
				token(' '),
				token('*'),
				tokenQuestion,
				token(' '),
				tokenStar,
			},
		},
		{
			pattern: "{a,b,c}[d*\\]e]]",
			want: &tokens{
				tokenOpenBrace,
				token('a'),
				tokenComma,
				token('b'),
				tokenComma,
				token('c'),
				tokenCloseBrace,
				tokenOpenBracket,
				token('d'),
				token('*'),
				token(']'),
				token('e'),
				tokenCloseBracket,
				token(']'),
			},
		},
	}

	// Fix the config in case this test is ever run on Windows.
	cfg := defaultParseConfig
	cfg.allowEscaping = true
	cfg.swapSlashes = false

	for _, test := range tests {
		got := tokenise(test.pattern, &cfg)
		if diff := cmp.Diff(got, test.want); diff != "" {
			t.Errorf("tokenise(%q) diff (-got +want):\n%s", test.pattern, diff)
		}
	}
}

func TestTokeniser_ExtGlob(t *testing.T) {
	tests := []struct {
		pattern string
		want    *tokens
	}{
		{
			pattern: "?(a)*(b)+(c)@(d)!(e)",
			want: &tokens{
				tokenQuestionParen, token('a'), tokenCloseParen,
				tokenStarParen, token('b'), tokenCloseParen,
				tokenPlusParen, token('c'), tokenCloseParen,
				tokenAtParen, token('d'), tokenCloseParen,
				tokenBangParen, token('e'), tokenCloseParen,
			},
		},
		{
			pattern: "@(a|b|c)",
			want: &tokens{
				tokenAtParen,
				token('a'),
				tokenPipe,
				token('b'),
				tokenPipe,
				token('c'),
				tokenCloseParen,
			},
		},
		{
			// ?, *, ** and ( are unaffected when not forming an extglob.
			pattern: "?*(**?",
			want: &tokens{
				tokenQuestion,
				tokenStarParen,
				tokenDoubleStar,
				tokenQuestion,
			},
		},
		{
			// Trailing operators that turned out not to open an extglob.
			pattern: "a?",
			want:    &tokens{token('a'), tokenQuestion},
		},
		{
			pattern: "a+",
			want:    &tokens{token('a'), token('+')},
		},
		{
			pattern: "a@",
			want:    &tokens{token('a'), token('@')},
		},
		{
			pattern: "a!",
			want:    &tokens{token('a'), token('!')},
		},
		{
			pattern: "a*",
			want:    &tokens{token('a'), tokenStar},
		},
		{
			// Escaping the operator prevents the extglob; the parentheses are
			// then just literals.
			pattern: `\@(a)`,
			want: &tokens{
				token('@'), token('('), token('a'), tokenCloseParen,
			},
		},
		{
			// Extglob operators are not special within a char class.
			pattern: "[?*+@!|)]",
			want: &tokens{
				tokenOpenBracket,
				token('?'), token('*'), token('+'), token('@'),
				token('!'), token('|'), token(')'),
				tokenCloseBracket,
			},
		},
	}

	// Fix the config in case this test is ever run on Windows.
	cfg := defaultParseConfig
	cfg.allowEscaping = true
	cfg.swapSlashes = false
	cfg.enableExtGlob = true

	for _, test := range tests {
		got := tokenise(test.pattern, &cfg)
		if diff := cmp.Diff(got, test.want); diff != "" {
			t.Errorf("tokenise(%q) diff (-got +want):\n%s", test.pattern, diff)
		}
	}
}

func TestTokeniser_SwapSlashes(t *testing.T) {
	tests := []struct {
		pattern string
		want    *tokens
	}{
		{
			pattern: "ab/cde",
			want: &tokens{
				token('a'),
				token('b'),
				token('c'),
				token('d'),
				token('e'),
			},
		},
		{
			pattern: "\\ jam\\",
			want: &tokens{
				token('/'),
				token(' '),
				token('j'),
				token('a'),
				token('m'),
				token('/'),
			},
		},
		{
			pattern: "* or ** or \\*? *",
			want: &tokens{
				tokenStar,
				token(' '),
				token('o'),
				token('r'),
				token(' '),
				tokenDoubleStar,
				token(' '),
				token('o'),
				token('r'),
				token(' '),
				token('/'),
				tokenStar,
				tokenQuestion,
				token(' '),
				tokenStar,
			},
		},
		{
			pattern: "{a,b,c}[d*\\]e]]",
			want: &tokens{
				tokenOpenBrace,
				token('a'),
				tokenComma,
				token('b'),
				tokenComma,
				token('c'),
				tokenCloseBrace,
				tokenOpenBracket,
				token('d'),
				token('*'),
				token('\\'),
				tokenCloseBracket,
				token('e'),
				token(']'),
				token(']'),
			},
		},
	}

	// Fix the config in case this test is ever run on !Windows.
	cfg := defaultParseConfig
	cfg.allowEscaping = true
	cfg.swapSlashes = true

	for _, test := range tests {
		got := tokenise(test.pattern, &cfg)
		if diff := cmp.Diff(got, test.want); diff != "" {
			t.Errorf("tokenise(%q) diff (-got +want):\n%s", test.pattern, diff)
		}
	}
}
