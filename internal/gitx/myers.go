package gitx

// Myers' O(ND) diff, the algorithm Git uses by default. It replaced the
// archived go-difflib dependency so every hunk this client prints comes from
// code it owns, and so hunk boundaries match Git rather than Python's
// Ratcliff/Obershelp matcher.

// myersOps returns the edit script between a and b as ordered diffOps.
func myersOps(a, b []string) []diffOp {
	n, m := len(a), len(b)
	if n == 0 && m == 0 {
		return nil
	}
	if n == 0 {
		return []diffOp{{'+', 0, 0, 0, m}}
	}
	if m == 0 {
		return []diffOp{{'-', 0, n, 0, 0}}
	}
	max := n + m
	offset := max
	v := make([]int, 2*max+2)
	var trace [][]int
	found := false
	for d := 0; d <= max && !found; d++ {
		snapshot := make([]int, len(v))
		copy(snapshot, v)
		trace = append(trace, snapshot)
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[offset+k-1] < v[offset+k+1]) {
				x = v[offset+k+1]
			} else {
				x = v[offset+k-1] + 1
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x++
				y++
			}
			v[offset+k] = x
			if x >= n && y >= m {
				found = true
				break
			}
		}
	}

	x, y := n, m
	var reversed []diffOp
	for d := len(trace) - 1; d >= 0; d-- {
		snapshot := trace[d]
		k := x - y
		var prevK int
		if k == -d || (k != d && snapshot[offset+k-1] < snapshot[offset+k+1]) {
			prevK = k + 1
		} else {
			prevK = k - 1
		}
		prevX := snapshot[offset+prevK]
		prevY := prevX - prevK
		for x > prevX && y > prevY {
			reversed = append(reversed, diffOp{'=', x - 1, x, y - 1, y})
			x--
			y--
		}
		if d > 0 {
			if x == prevX {
				reversed = append(reversed, diffOp{'+', x, x, prevY, y})
			} else {
				reversed = append(reversed, diffOp{'-', prevX, x, y, y})
			}
		}
		x, y = prevX, prevY
	}
	ops := make([]diffOp, 0, len(reversed))
	for i := len(reversed) - 1; i >= 0; i-- {
		ops = append(ops, reversed[i])
	}
	return mergeOps(ops)
}

// mergeOps joins adjacent ops of the same kind so rendering sees long runs.
func mergeOps(ops []diffOp) []diffOp {
	if len(ops) == 0 {
		return ops
	}
	merged := []diffOp{ops[0]}
	for _, op := range ops[1:] {
		last := &merged[len(merged)-1]
		switch {
		case op.kind == '=' && last.kind == '=' && last.a1 == op.a0 && last.b1 == op.b0:
			last.a1, last.b1 = op.a1, op.b1
		case op.kind == '-' && last.kind == '-' && last.a1 == op.a0:
			last.a1 = op.a1
		case op.kind == '+' && last.kind == '+' && last.b1 == op.b0:
			last.b1 = op.b1
		default:
			merged = append(merged, op)
		}
	}
	return merged
}
