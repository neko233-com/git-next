package gitx

import (
	"fmt"
	"strconv"
	"strings"
)

// The histogram diff is Git's --histogram algorithm: instead of a global LCS,
// each region anchors on the line with the smallest occurrence count that has a
// longest common run in both sides, then recurses left and right. It produces
// different (usually more readable) hunks than Myers on files with repeated
// lines, and it is what `git diff --histogram` prints.

const histogramCostLimit = 64

type lineMatch struct {
	a0, a1 int
	b0, b1 int
}

type diffOp struct {
	kind   byte // '=' equal, '-' delete, '+' insert
	a0, a1 int
	b0, b1 int
}

func histogramMatches(a, b []string) []lineMatch {
	var out []lineMatch
	var rec func(aLo, aHi, bLo, bHi int)
	rec = func(aLo, aHi, bLo, bHi int) {
		prefix := 0
		for aLo+prefix < aHi && bLo+prefix < bHi && a[aLo+prefix] == b[bLo+prefix] {
			prefix++
		}
		if prefix > 0 {
			out = append(out, lineMatch{aLo, aLo + prefix, bLo, bLo + prefix})
			aLo += prefix
			bLo += prefix
		}
		suffix := 0
		for aHi-suffix > aLo && bHi-suffix > bLo && a[aHi-1-suffix] == b[bHi-1-suffix] {
			suffix++
		}
		if suffix > 0 {
			aHi -= suffix
			bHi -= suffix
		}
		if aLo < aHi && bLo < bHi {
			bestLen, bestA, bestB := 0, -1, -1
			for _, uniqueOnly := range []bool{true, false} {
				countsA := map[string]int{}
				countsB := map[string]int{}
				for i := aLo; i < aHi; i++ {
					countsA[a[i]]++
				}
				for i := bLo; i < bHi; i++ {
					countsB[b[i]]++
				}
				for i := aLo; i < aHi && bestLen == 0; i++ {
					line := a[i]
					if uniqueOnly && (countsA[line] != 1 || countsB[line] != 1) {
						continue
					}
					if countsB[line] == 0 || countsA[line] > histogramCostLimit || countsB[line] > histogramCostLimit {
						continue
					}
					for j := bLo; j < bHi; j++ {
						if b[j] != line {
							continue
						}
						length := 0
						for i+length < aHi && j+length < bHi && a[i+length] == b[j+length] {
							length++
						}
						if length > bestLen {
							bestLen, bestA, bestB = length, i, j
						}
						break
					}
				}
				if bestLen > 0 {
					break
				}
			}
			if bestLen > 0 {
				rec(aLo, bestA, bLo, bestB)
				out = append(out, lineMatch{bestA, bestA + bestLen, bestB, bestB + bestLen})
				rec(bestA+bestLen, aHi, bestB+bestLen, bHi)
			} else {
				// Git falls back to its Myers split when a region has no usable
				// low-occurrence line; mirror that so hunk boundaries agree.
				for _, op := range myersOps(a[aLo:aHi], b[bLo:bHi]) {
					if op.kind == '=' {
						out = append(out, lineMatch{aLo + op.a0, aLo + op.a1, bLo + op.b0, bLo + op.b1})
					}
				}
			}
		}
		if suffix > 0 {
			out = append(out, lineMatch{aHi, aHi + suffix, bHi, bHi + suffix})
		}
	}
	rec(0, len(a), 0, len(b))
	return out
}

func histogramOps(a, b []string) []diffOp {
	matches := histogramMatches(a, b)
	var ops []diffOp
	aPos, bPos := 0, 0
	emitGap := func(aEnd, bEnd int) {
		if aPos < aEnd {
			ops = append(ops, diffOp{'-', aPos, aEnd, bPos, bPos})
			aPos = aEnd
		}
		if bPos < bEnd {
			ops = append(ops, diffOp{'+', aPos, aPos, bPos, bEnd})
			bPos = bEnd
		}
	}
	for _, match := range matches {
		emitGap(match.a0, match.b0)
		ops = append(ops, diffOp{'=', match.a0, match.a1, match.b0, match.b1})
		aPos, bPos = match.a1, match.b1
	}
	emitGap(len(a), len(b))
	return ops
}

type diffRow struct {
	kind byte
	text string
}

// renderUnified renders an edit script as unified hunks with the same header
// shape Git prints, including the optional function-name context.
func renderUnified(ops []diffOp, a, b []string, context int) string {
	rows := make([]diffRow, 0, len(a)+len(ops))
	for _, op := range ops {
		switch op.kind {
		case '=':
			for i := op.a0; i < op.a1; i++ {
				rows = append(rows, diffRow{'=', a[i]})
			}
		case '-':
			for i := op.a0; i < op.a1; i++ {
				rows = append(rows, diffRow{'-', a[i]})
			}
		case '+':
			for i := op.b0; i < op.b1; i++ {
				rows = append(rows, diffRow{'+', b[i]})
			}
		}
	}
	var changed []int
	for i, row := range rows {
		if row.kind != '=' {
			changed = append(changed, i)
		}
	}
	if len(changed) == 0 {
		return ""
	}
	type hunk struct{ first, last int }
	var hunks []hunk
	first, prev := changed[0], changed[0]
	for _, idx := range changed[1:] {
		if idx-prev > 2*context {
			hunks = append(hunks, hunk{first, prev})
			first = idx
		}
		prev = idx
	}
	hunks = append(hunks, hunk{first, prev})

	var out strings.Builder
	for _, h := range hunks {
		lo, hi := h.first-context, h.last+context+1
		if lo < 0 {
			lo = 0
		}
		if hi > len(rows) {
			hi = len(rows)
		}
		aBefore, bBefore := 0, 0
		for _, row := range rows[:lo] {
			if row.kind != '+' {
				aBefore++
			}
			if row.kind != '-' {
				bBefore++
			}
		}
		aCount, bCount := 0, 0
		for _, row := range rows[lo:hi] {
			if row.kind != '+' {
				aCount++
			}
			if row.kind != '-' {
				bCount++
			}
		}
		fmt.Fprintf(&out, "@@ -%s +%s @@", unifiedRange(aBefore, aCount), unifiedRange(bBefore, bCount))
		if name := funcName(a, aBefore-1); name != "" {
			out.WriteString(" " + name)
		}
		out.WriteString("\n")
		for _, row := range rows[lo:hi] {
			prefix := " "
			if row.kind != '=' {
				prefix = string(row.kind)
			}
			out.WriteString(prefix)
			out.WriteString(row.text)
			if !strings.HasSuffix(row.text, "\n") {
				out.WriteString("\n")
			}
		}
	}
	return out.String()
}

func unifiedRange(before, count int) string {
	if count == 0 {
		return strconv.Itoa(before) + ",0"
	}
	if count == 1 {
		return strconv.Itoa(before + 1)
	}
	return fmt.Sprintf("%d,%d", before+1, count)
}

// funcName mirrors Git's default function-context heuristic: scan backwards
// from the hunk for the nearest line that starts with a letter, '_' or '$'.
func funcName(lines []string, from int) string {
	for i := from; i >= 0 && i < len(lines); i-- {
		line := strings.TrimRight(lines[i], "\r\n")
		if line == "" {
			continue
		}
		c := line[0]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == '$' {
			if len(line) > 80 {
				line = line[:80]
			}
			return line
		}
	}
	return ""
}
