package zzglob

import (
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
)

// complementStateLimit bounds the number of states in the deterministic
// automaton produced by [complement]. Determinisation can, in principle, blow
// up exponentially, so rather than chewing through all available memory, give
// up and report an error.
const complementStateLimit = 1000

// runeSet represents a set of runes: either exactly the runes listed in runes
// (negated == false), or every rune except those listed (negated == true).
// The two forms together are closed under both union and complement, which is
// what makes determinising (and therefore negating) part of a pattern possible.
type runeSet struct {
	runes   []rune
	negated bool
}

// contains reports whether the set contains r.
func (rs runeSet) contains(r rune) bool {
	return rs.negated != slices.Contains(rs.runes, r)
}

// exprRuneSet converts an expression into the set of runes that it matches.
func exprRuneSet(e expression) (runeSet, error) {
	switch e := e.(type) {
	case literalExp:
		return runeSet{runes: []rune{rune(e)}}, nil

	case starExp, questionExp:
		// Anything except the path separator.
		return runeSet{runes: []rune{'/'}, negated: true}, nil

	case doubleStarExp:
		// Anything at all. (The path separator is excluded from the alphabet
		// by complement, so within !(...) this ends up equivalent to *.)
		return runeSet{negated: true}, nil

	case negatedCCExp:
		return runeSet{runes: []rune(e), negated: true}, nil

	case negatedLiteralExp:
		return runeSet{runes: []rune{rune(e)}, negated: true}, nil

	default:
		return runeSet{}, fmt.Errorf("cannot negate expression of type %T", e)
	}
}

// complement builds a new sub-automaton accepting exactly those strings (not
// containing the path separator) which the sub-automaton between subStart and
// subEnd does *not* accept. It returns the start and end (accepting) states of
// the new sub-automaton.
//
// Complementing requires a deterministic automaton, so this determinises the
// input by subset construction, then inverts which states accept. Rather than
// treating every possible rune as its own input symbol, only the runes that
// appear in the sub-automaton are considered individually; every other rune
// behaves identically, so they are all handled by a single extra symbol. The
// path separator is deliberately excluded from the alphabet, so no transition
// ever consumes one.
func complement(subStart, subEnd *state) (start, end *state, err error) {
	// Enumerate the states of the sub-automaton (deterministically, for
	// reproducible output), converting each expression into a runeSet as we go.
	index := map[*state]int{subStart: 0}
	order := []*state{subStart}
	sets := make(map[*state][]runeSet)
	for i := 0; i < len(order); i++ {
		s := order[i]
		ss := make([]runeSet, len(s.Out))
		for j, e := range s.Out {
			if e.Expr != nil {
				rs, err := exprRuneSet(e.Expr)
				if err != nil {
					return nil, nil, err
				}
				if !rs.negated && slices.Contains(rs.runes, '/') {
					return nil, nil, errors.New("path separator not supported within !(...)")
				}
				ss[j] = rs
			}
			if _, seen := index[e.State]; !seen {
				index[e.State] = len(order)
				order = append(order, e.State)
			}
		}
		sets[s] = ss
	}

	// The alphabet: every rune mentioned by the sub-automaton, except the path
	// separator, which !(...) must never match.
	var alphabet []rune
	seen := map[rune]bool{'/': true}
	for _, s := range order {
		for _, rs := range sets[s] {
			for _, r := range rs.runes {
				if seen[r] {
					continue
				}
				seen[r] = true
				alphabet = append(alphabet, r)
			}
		}
	}
	slices.Sort(alphabet)

	// Symbols are indexes into alphabet, plus one extra symbol (equal to
	// len(alphabet)) standing for every rune not in the alphabet.
	otherSymbol := len(alphabet)

	// matches reports whether the rune set contains the runes denoted by sym.
	matches := func(rs runeSet, sym int) bool {
		if sym == otherSymbol {
			// Runes outside the alphabet are, by construction, not listed in
			// rs.runes.
			return rs.negated
		}
		return rs.contains(alphabet[sym])
	}

	// keyOf produces a comparable key identifying a set of sub-automaton states.
	keyOf := func(set stateSet) string {
		idxs := make([]int, 0, len(set))
		for s := range set {
			idxs = append(idxs, index[s])
		}
		slices.Sort(idxs)
		b := make([]byte, 0, len(idxs)*2)
		for _, i := range idxs {
			b = binary.AppendUvarint(b, uint64(i))
		}
		return string(b)
	}

	// Each state of the new automaton corresponds to a set of sub-automaton
	// states.
	type dfaState struct {
		set stateSet
		out *state
	}

	end = &state{}
	byKey := make(map[string]*dfaState)
	var queue []*dfaState

	// dfaStateFor finds or creates the new state corresponding to set.
	dfaStateFor := func(set stateSet) (*dfaState, error) {
		k := keyOf(set)
		if d := byKey[k]; d != nil {
			return d, nil
		}
		if len(byKey) >= complementStateLimit {
			return nil, fmt.Errorf("negated extglob too complex: determinising exceeded %d states", complementStateLimit)
		}
		d := &dfaState{set: set, out: &state{}}
		if _, accepted := set[subEnd]; !accepted {
			// The sub-automaton doesn't accept here, so the complement does:
			// allow leaving the sub-automaton at this point.
			d.out.Out = append(d.out.Out, edge{Expr: nil, State: end})
		}
		byKey[k] = d
		queue = append(queue, d)
		return d, nil
	}

	initial := singleton(subStart)
	transitiveClosure(initial)
	startState, err := dfaStateFor(initial)
	if err != nil {
		return nil, nil, err
	}

	for len(queue) > 0 {
		d := queue[0]
		queue = queue[1:]

		// Which symbols lead to which new state? Group them, so that the
		// resulting automaton gets one expression per destination rather than
		// one per rune.
		var destKeys []string
		dests := make(map[string]*dfaState)
		symbols := make(map[string][]int)

		for sym := 0; sym <= otherSymbol; sym++ {
			next := make(stateSet)
			for s := range d.set {
				for j, e := range s.Out {
					if e.Expr == nil {
						// Already accounted for by transitiveClosure.
						continue
					}
					if !matches(sets[s][j], sym) {
						continue
					}
					next[e.State] = struct{}{}
				}
			}
			transitiveClosure(next)

			nd, err := dfaStateFor(next)
			if err != nil {
				return nil, nil, err
			}
			k := keyOf(next)
			if dests[k] == nil {
				dests[k] = nd
				destKeys = append(destKeys, k)
			}
			symbols[k] = append(symbols[k], sym)
		}

		for _, k := range destKeys {
			addSymbolEdges(d.out, dests[k].out, symbols[k], alphabet)
		}
	}

	return startState.out, end, nil
}

// addSymbolEdges appends edges from `from` to `to` matching exactly the runes
// denoted by syms (indexes into alphabet, plus len(alphabet) meaning "every
// rune outside the alphabet").
func addSymbolEdges(from, to *state, syms []int, alphabet []rune) {
	other := false
	included := make(map[rune]bool, len(syms))
	for _, sym := range syms {
		if sym == len(alphabet) {
			other = true
			continue
		}
		included[alphabet[sym]] = true
	}

	if !other {
		// A finite set of runes: one literal edge each, like a char class.
		for _, r := range alphabet {
			if included[r] {
				from.Out = append(from.Out, edge{Expr: literalExp(r), State: to})
			}
		}
		return
	}

	// Everything outside the alphabet matches, so this is more compactly
	// expressed as a negated set: the path separator (never matched by
	// !(...)), plus whichever alphabet runes are excluded.
	excluded := []rune{'/'}
	for _, r := range alphabet {
		if !included[r] {
			excluded = append(excluded, r)
		}
	}
	slices.Sort(excluded)

	if len(excluded) == 1 {
		from.Out = append(from.Out, edge{Expr: negatedLiteralExp(excluded[0]), State: to})
		return
	}
	from.Out = append(from.Out, edge{Expr: negatedCCExp(excluded), State: to})
}
