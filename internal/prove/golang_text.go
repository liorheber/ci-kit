package prove

import (
	"go/ast"
	"regexp/syntax"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Patterns used in initializers may be far from the string-processing
// function that consumes them. Prefer a few possible subjects to a large
// cross product. These are probes, not assertions that a pattern matches.
func goPatternSubjects(literals []string) []string {
	var samples []string
	seen := map[string]bool{}
	for _, raw := range literals[:min(len(literals), 8)] {
		if len(raw) > 64 || !strings.ContainsAny(raw, `^$[(|\*+?`) {
			continue
		}
		re, err := syntax.Parse(raw, syntax.Perl)
		if err != nil {
			continue
		}
		for _, alternate := range []bool{false, true} {
			var text strings.Builder
			budget := 96
			if !goPatternPart(re, alternate, &text, &budget) {
				continue
			}
			s := text.String()
			if s != "" && s != raw && !seen[s] {
				seen[s] = true
				samples = append(samples, s)
			}
		}
	}
	return samples
}

// Walk the compact syntax tree without Simplify, which expands counted
// repetitions. Bound both visits and emitted bytes even for empty groups.
func goPatternPart(re *syntax.Regexp, alt bool, out *strings.Builder, budget *int) bool {
	if *budget <= 0 {
		return false
	}
	(*budget)--
	put := func(r rune) bool {
		if utf8.RuneLen(r)+out.Len() > 64 {
			return false
		}
		out.WriteRune(r)
		return true
	}
	switch re.Op {
	case syntax.OpEmptyMatch, syntax.OpBeginLine, syntax.OpEndLine, syntax.OpBeginText, syntax.OpEndText,
		syntax.OpWordBoundary, syntax.OpNoWordBoundary:
		return true
	case syntax.OpLiteral:
		for _, r := range re.Rune {
			if alt && re.Flags&syntax.FoldCase != 0 {
				r = unicode.SimpleFold(r)
			}
			if !put(r) {
				return false
			}
		}
		return true
	case syntax.OpCharClass:
		if len(re.Rune) == 0 || len(re.Rune) > 256 {
			return false
		}
		for _, c := range "aA1_ -." {
			for i := 0; i < len(re.Rune); i += 2 {
				if re.Rune[i] <= c && c <= re.Rune[i+1] {
					if alt && re.Rune[i+1] <= '~' {
						return put(re.Rune[i+1])
					}
					return put(c)
				}
			}
		}
		if alt {
			return put(re.Rune[len(re.Rune)-1])
		}
		return put(re.Rune[0])
	case syntax.OpAnyChar, syntax.OpAnyCharNotNL:
		return put('a')
	case syntax.OpConcat, syntax.OpCapture:
		for _, child := range re.Sub {
			if !goPatternPart(child, alt, out, budget) {
				return false
			}
		}
		return true
	case syntax.OpAlternate:
		i := 0
		if alt {
			i = len(re.Sub) - 1
		}
		return goPatternPart(re.Sub[i], alt, out, budget)
	case syntax.OpQuest, syntax.OpStar, syntax.OpPlus, syntax.OpRepeat:
		n := re.Min
		if re.Op == syntax.OpPlus {
			n = 1
		}
		if alt && (re.Op != syntax.OpRepeat || re.Max != n) {
			n++
		}
		for i := 0; i < n; i++ {
			if !goPatternPart(re.Sub[0], alt, out, budget) {
				return false
			}
		}
		return true
	}
	return false
}

// Preserve the original test examples, boundary probes and parameter pairs.
// Only use spare slots, varying one direct string or byte slice at a time.
func (s *goSeeds) textInputs(fn *ast.FuncDecl, base []any, add func([]any)) {
	lexical := s.lexical || s.hasLoop && s.hasSwitch
	if !lexical && len(s.patterns) == 0 {
		return
	}
	type slot struct {
		index int
		bytes bool
	}
	var slots []slot
	pos := fn.Recv.NumFields()
	for _, field := range fn.Type.Params.List {
		t := s.callbackType(field.Type)
		list, bytes := t.(*ast.ArrayType)
		if bytes && list.Len == nil {
			t = s.callbackType(list.Elt)
		}
		id, ok := t.(*ast.Ident)
		n := max(1, len(field.Names))
		if ok && (!bytes && id.Name == "string" || bytes && (id.Name == "byte" || id.Name == "uint8")) {
			for i := 0; i < n && len(slots) < 4; i++ {
				slots = append(slots, slot{pos + i, bytes})
			}
		}
		pos += n
	}
	if len(slots) == 0 {
		return
	}
	values := append([]string(nil), s.patterns...)
	if lexical {
		// Probe both directions across letter, digit and separator runs.
		for _, sep := range []string{"-", "_", " ", "."} {
			values = append(values, "12"+sep+"Ab", "ab"+sep+"23", "A2"+sep+sep+"b")
		}
		values = append(values, "x42Y", "ABc9", "é3Z")
	}
	for _, v := range values {
		for _, slot := range slots {
			args := append([]any(nil), base...)
			if slot.bytes {
				args[slot.index] = []byte(v)
			} else {
				args[slot.index] = v
			}
			add(args)
		}
	}
}
