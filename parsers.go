package zzglob

import (
	"errors"
	"fmt"
	"slices"
)

type parserContext int

const (
	parserInsideNothing parserContext = iota
	parserInsideAlternation
	parserInsideExtGlob
)

// parseSequence parses a sequence.
func parseSequence(tkns *tokens, pctx parserContext) (start, end *state, endedWith token, err error) {
	start = &state{}
	end = start
	appendExp := func(e expression) {
		next := &state{}
		end.Out = append(end.Out, edge{
			Expr:  e,
			State: next,
		})
		end = next
	}

	for {
		t, ok := tkns.next()
		if !ok {
			return start, end, 0, nil
		}

		if t >= 0 {
			appendExp(literalExp(t))
			continue
		}

		switch t {
		case tokenStar:
			end.Out = append(end.Out, edge{
				Expr:  starExp{},
				State: end,
			})

		case tokenDoubleStar:
			end.Out = append(end.Out, edge{
				Expr:  doubleStarExp{},
				State: end,
			})

		case tokenQuestion:
			appendExp(questionExp{})

		case tokenOpenBrace:
			ed, err := parseAlternation(tkns, end)
			if err != nil {
				return nil, nil, 0, err
			}
			end = ed

		case tokenCloseBrace:
			if pctx == parserInsideAlternation {
				return start, end, t, nil
			}
			appendExp(literalExp('}'))

		case tokenComma:
			if pctx == parserInsideAlternation {
				return start, end, t, nil
			}
			appendExp(literalExp(','))

		case tokenPipe:
			if pctx == parserInsideExtGlob {
				return start, end, t, nil
			}
			appendExp(literalExp('|'))

		case tokenCloseParen:
			if pctx == parserInsideExtGlob {
				return start, end, t, nil
			}
			appendExp(literalExp(')'))

		case tokenQuestionParen, tokenStarParen, tokenPlusParen, tokenAtParen:
			ed, err := parseExtGlob(tkns, end, t)
			if err != nil {
				return nil, nil, 0, err
			}
			end = ed

		case tokenBangParen:
			ed, err := parseNegatedExtGlob(tkns, end)
			if err != nil {
				return nil, nil, 0, err
			}
			end = ed

		case tokenOpenBracket:
			ed, err := parseCharClass(tkns, end)
			if err != nil {
				return nil, nil, 0, err
			}
			end = ed

		case tokenCloseBracket:
			appendExp(literalExp(']'))

		case tokenBracketCaret:
			ed, err := parseNegatedCharClass(tkns, end)
			if err != nil {
				return nil, nil, 0, err
			}
			end = ed

		default:
			return nil, nil, 0, fmt.Errorf("invalid punctuation %c", t)
		}
	}
}

// parseAlternation appends a branch to the automaton, a sequence in each
// branch, then a merge.
func parseAlternation(tks *tokens, from *state) (end *state, err error) {
	end = &state{}
	for {
		st, ed, done, err := parseSequence(tks, parserInsideAlternation)
		if err != nil {
			return nil, err
		}
		from.Out = append(from.Out, edge{
			Expr:  nil,
			State: st,
		})
		ed.Out = append(ed.Out, edge{
			Expr:  nil,
			State: end,
		})

		switch done {
		case tokenComma:
			continue

		case tokenCloseBrace:
			return end, nil

		default:
			return nil, errors.New("unterminated alternation - missing closing brace")
		}
	}
}

// parseExtGlobBody parses the alternatives of an extglob (the part between the
// opening parenthesis and its matching close parenthesis), appending a branch
// for each alternative from `from`, and merging them all into the returned
// state.
func parseExtGlobBody(tks *tokens, from *state) (end *state, err error) {
	end = &state{}
	for {
		st, ed, done, err := parseSequence(tks, parserInsideExtGlob)
		if err != nil {
			return nil, err
		}
		from.Out = append(from.Out, edge{
			Expr:  nil,
			State: st,
		})
		ed.Out = append(ed.Out, edge{
			Expr:  nil,
			State: end,
		})

		switch done {
		case tokenPipe:
			continue

		case tokenCloseParen:
			return end, nil

		default:
			return nil, errors.New("unterminated extglob - missing closing parenthesis")
		}
	}
}

// parseExtGlob parses any of the extglob patterns except !(...). kind is the
// token that opened the extglob (one of ?(, *(, +( or @( ).
func parseExtGlob(tks *tokens, from *state, kind token) (end *state, err error) {
	// The alternatives hang off a dedicated state, rather than off `from`
	// directly, so that the repetition edge added below can't accidentally
	// re-enable edges out of `from` that belong to an earlier part of the
	// pattern.
	branch := &state{}
	from.Out = append(from.Out, edge{Expr: nil, State: branch})

	end, err = parseExtGlobBody(tks, branch)
	if err != nil {
		return nil, err
	}

	if kind == tokenQuestionParen || kind == tokenStarParen {
		// ?( matches zero or one, *( matches zero or more, so both can match
		// nothing at all. Add an edge that skips the alternatives entirely.
		from.Out = append(from.Out, edge{Expr: nil, State: end})
	}
	if kind == tokenPlusParen || kind == tokenStarParen {
		// +( matches one or more, *( matches zero or more, so both can repeat.
		// Add an edge that goes back for another round.
		end.Out = append(end.Out, edge{Expr: nil, State: branch})
	}
	// @( matches exactly one, so it works just like an alternation.

	return end, nil
}

// parseNegatedExtGlob parses !(...). The alternatives are parsed into a
// sub-automaton, which is then complemented (see [complement]).
func parseNegatedExtGlob(tks *tokens, from *state) (end *state, err error) {
	subStart := &state{}
	subEnd, err := parseExtGlobBody(tks, subStart)
	if err != nil {
		return nil, err
	}

	cStart, cEnd, err := complement(subStart, subEnd)
	if err != nil {
		return nil, err
	}
	from.Out = append(from.Out, edge{Expr: nil, State: cStart})
	return cEnd, nil
}

// parseCharClass is like parseAlternation, except each branch only matches
// exactly one character.
func parseCharClass(tks *tokens, from *state) (end *state, err error) {
	end = &state{}
	for {
		t, ok := tks.next()
		if !ok {
			return nil, errors.New("unterminated char class - missing closing square bracket")
		}
		if t >= 0 {
			from.Out = append(from.Out, edge{
				Expr:  literalExp(t),
				State: end,
			})
			continue
		}

		if t != tokenCloseBracket {
			return nil, fmt.Errorf("invalid %s (%d) within char class", t, t)
		}
		return end, nil
	}
}

// parseNegatedCharClass parses a negated char class. tks should start with the
// the first token following `[^`.
func parseNegatedCharClass(tks *tokens, from *state) (*state, error) {
	runes := make(map[rune]struct{})
	for {
		t, ok := tks.next()
		if !ok {
			return nil, errors.New("unterminated negated char class - missing closing square bracket")
		}
		if t >= 0 {
			runes[rune(t)] = struct{}{}
			continue
		}

		if t != tokenCloseBracket {
			return nil, fmt.Errorf("invalid %s (%d) within negated char class", t, t)
		}
		break
	}

	end := &state{}

	expr := make(negatedCCExp, 0, len(runes))
	for r := range runes {
		expr = append(expr, r)
	}
	if len(expr) == 1 {
		from.Out = append(from.Out, edge{
			Expr:  negatedLiteralExp(expr[0]),
			State: end,
		})
		return end, nil
	}

	slices.Sort(expr)

	from.Out = append(from.Out, edge{
		Expr:  expr,
		State: end,
	})
	return end, nil
}
