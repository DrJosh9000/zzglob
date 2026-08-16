package zzglob

import (
	"strings"
)

// Lexer tokens
// A non-negative token is a literal (it means the rune that it is).
// A negative token has special meaning (it's a token).
type token rune

type tokens []token

// Special tokens.
const (
	tokenStar          token = -'*' // *
	tokenQuestion      token = -'?' // ?
	tokenOpenBrace     token = -'{' // {  (alternation)
	tokenCloseBrace    token = -'}' // }  (alternation)
	tokenOpenBracket   token = -'[' // [  (char class)
	tokenCloseBracket  token = -']' // ]  (char class)
	tokenComma         token = -',' // ,  (alternation)
	tokenPipe          token = -'|' // |  (extglob)
	tokenCloseParen    token = -')' // )  (extglob)
	tokenDoubleStar    token = -128 // **
	tokenBracketCaret  token = -129 // [^ (negated char class)
	tokenQuestionParen token = -130 // ?( (extglob)
	tokenPlusParen     token = -131 // +( (extglob)
	tokenStarParen     token = -132 // *( (extglob)
	tokenAtParen       token = -133 // @( (extglob)
	tokenBangParen     token = -134 // !( (extglob)
)

func (t token) String() string {
	switch t {
	case tokenStar:
		return "*"
	case tokenQuestion:
		return "?"
	case tokenOpenBrace:
		return "{"
	case tokenCloseBrace:
		return "}"
	case tokenOpenBracket:
		return "["
	case tokenCloseBracket:
		return "]"
	case tokenComma:
		return ","
	case tokenPipe:
		return "|"
	case tokenCloseParen:
		return ")"
	case tokenDoubleStar:
		return "**"
	case tokenBracketCaret:
		return "[^"
	case tokenQuestionParen:
		return "?("
	case tokenPlusParen:
		return "+("
	case tokenStarParen:
		return "*("
	case tokenAtParen:
		return "@("
	case tokenBangParen:
		return "!("
	}
	return string(rune(t))
}

// literalRune returns the rune the token matches, and whether it is a literal.
// tokenPipe and tokenCloseParen count as literals, because they are only
// special within an extglob, which can only be entered through one of the
// extglob opening tokens.
func (t token) literalRune() (rune, bool) {
	if t >= 0 {
		return rune(t), true
	}
	switch t {
	case tokenPipe:
		return '|', true
	case tokenCloseParen:
		return ')', true
	}
	return 0, false
}

func tokenise(p string, cfg *parseConfig) *tokens {
	// Most tokens are single runes, so preallocate len(p).
	tks := make(tokens, 0, len(p))

	pathSep := '/'
	escapeChar := '\\'
	if cfg.swapSlashes {
		pathSep, escapeChar = escapeChar, pathSep
	}

	// Tokenisation state.
	// prev is the previous rune read, but only where that rune influences the
	// interpretation of the next rune, e.g. \ or *. Otherwise it is 0.
	var prev rune
	insideCC := false // within a char class

	// Walk through string, producing tokens.
	for _, c := range p {
		// Escaping something?
		if prev == escapeChar {
			// The escapeChar escaped c, so c is a literal.
			prev = 0
			tks = append(tks, token(c))
			continue
		}

		// Possible double-rune token?
		switch prev {
		case '*':
			// Could be *, ** or *( depending on options
			prev = 0
			if c == '*' && cfg.allowStar && cfg.allowDoubleStar {
				tks = append(tks, tokenDoubleStar)
				continue
			}
			if c == '(' && cfg.enableExtGlob {
				tks = append(tks, tokenStarParen)
				continue
			}

			// The previous char was * with possible extra meaning, but c
			// doesn't make it anything special.
			// Emit *, then process c normally.
			if cfg.allowStar {
				tks = append(tks, tokenStar)
			} else {
				tks = append(tks, token('*'))
			}

		case '?':
			// Could be ? or ?( - the latter only with extglob enabled, which is
			// the only reason prev is ever ?.
			prev = 0
			if c == '(' {
				tks = append(tks, tokenQuestionParen)
				continue
			}

			// Emit ?, then process c normally.
			if cfg.allowQuestion {
				tks = append(tks, tokenQuestion)
			} else {
				tks = append(tks, token('?'))
			}

		case '+', '@', '!':
			// These are only ever special as +(, @( and !(, which requires
			// extglob to be enabled (the only reason prev is ever one of these).
			p := prev
			prev = 0
			if c == '(' {
				switch p {
				case '+':
					tks = append(tks, tokenPlusParen)
				case '@':
					tks = append(tks, tokenAtParen)
				case '!':
					tks = append(tks, tokenBangParen)
				}
				continue
			}

			// Emit the literal, then process c normally.
			tks = append(tks, token(p))

		case '[':
			prev = 0
			insideCC = true
			if c == '^' {
				tks = append(tks, tokenBracketCaret)
				continue
			} else {
				tks = append(tks, tokenOpenBracket)
			}
		}

		// Within a char class? No escaping required, other than ].
		// But the user can optionally escape everything, and must if they want
		// ], so escape is higher priority.
		if insideCC {
			switch c {
			case escapeChar:
				if cfg.allowEscaping { // Start of escape
					prev = escapeChar
				} else {
					tks = append(tks, token(escapeChar))
				}

			case ']':
				// End of cc
				tks = append(tks, tokenCloseBracket)
				insideCC = false

			case '^':
				// Negated char class only if ^ is first char inside [ ]
				// That's handled by prev switch
				tks = append(tks, token('^'))

			default:
				tks = append(tks, token(c))
			}

			continue
		}

		switch c {
		case '*': // note prev != '*'
			// It could be a *, ** or *( depending on options.
			switch {
			case (cfg.allowStar && cfg.allowDoubleStar) || cfg.enableExtGlob:
				// It could be ** or *(
				prev = '*'

			case cfg.allowStar:
				// It has to be *
				tks = append(tks, tokenStar)

			default:
				// * is not allowed to be anything special.
				tks = append(tks, token('*'))
			}

		case escapeChar:
			if !cfg.allowEscaping {
				tks = append(tks, token(escapeChar))
				break
			}
			// Next char is escaped.
			prev = escapeChar

		case pathSep:
			// Always represent the path separator with / for consistency
			// with io/fs.
			tks = append(tks, token('/'))

		case '[':
			if cfg.allowCharClass {
				// It could be [ or [^
				prev = '['
			} else {
				tks = append(tks, token('['))
			}

		case '?':
			if cfg.enableExtGlob {
				// It could be ? or ?(
				prev = '?'
				break
			}
			if cfg.allowQuestion {
				tks = append(tks, tokenQuestion)
			} else {
				tks = append(tks, token('?'))
			}

		case ']':
			// We only get here if insideCC is false...
			tks = append(tks, token(']'))

		case '{', '}', ',':
			if cfg.allowAlternation {
				switch c {
				case '{':
					tks = append(tks, tokenOpenBrace)
				case '}':
					tks = append(tks, tokenCloseBrace)
				case ',':
					tks = append(tks, tokenComma)
				}
			} else {
				tks = append(tks, token(c))
			}

		case '+', '@', '!':
			// These could begin +(, @( or !( if extglob is enabled.
			if cfg.enableExtGlob {
				prev = c
			} else {
				tks = append(tks, token(c))
			}

		case '|':
			// | separates the alternatives within an extglob.
			if cfg.enableExtGlob {
				tks = append(tks, tokenPipe)
			} else {
				tks = append(tks, token('|'))
			}

		case ')':
			// ) terminates an extglob.
			if cfg.enableExtGlob {
				tks = append(tks, tokenCloseParen)
			} else {
				tks = append(tks, token(')'))
			}

		default:
			// It's a literal.
			tks = append(tks, token(c))
		}
	}

	// Unprocessed 'prev' at end of string?
	switch prev {
	case '*':
		if cfg.allowStar {
			tks = append(tks, tokenStar)
		} else {
			tks = append(tks, token('*'))
		}

	case '?':
		if cfg.allowQuestion {
			tks = append(tks, tokenQuestion)
		} else {
			tks = append(tks, token('?'))
		}

	case 0:
		// Nothing unprocessed

	default: // escapeChar, [, +, @ or !
		tks = append(tks, token(prev))
	}

	return &tks
}

// next uses a pointer to a slice as a consuming reader.
func (r *tokens) next() (token, bool) {
	if r == nil || len(*r) == 0 {
		return 0, false
	}
	defer func() { *r = (*r)[1:] }()
	return (*r)[0], true
}

// allLiteral returns a string consisting of all tokens runic equivalents.
// r must consist solely of literals, otherwise it returns the empty string.
func (r tokens) allLiteral() string {
	b := strings.Builder{}
	b.Grow(len(r))
	for _, t := range r {
		c, ok := t.literalRune()
		if !ok {
			return ""
		}
		b.WriteRune(c)
	}
	return b.String()
}
