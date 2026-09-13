package archive

// NaturalLess reports whether a should sort before b using natural
// (human-friendly) ordering: embedded digit runs compare numerically
// instead of lexicographically, so "page2.png" sorts before "page10.png"
// (and "page02.png" sorts the same as "page2.png"); letters compare
// case-insensitively (ASCII only), so "apple" sorts before "Banana"
// rather than all-uppercase names sorting before all-lowercase ones.
func NaturalLess(a, b string) bool {
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		ca, cb := a[i], b[j]
		if isDigit(ca) && isDigit(cb) {
			iStart, jStart := i, j
			for i < len(a) && isDigit(a[i]) {
				i++
			}
			for j < len(b) && isDigit(b[j]) {
				j++
			}
			aNum := stripLeadingZeros(a[iStart:i])
			bNum := stripLeadingZeros(b[jStart:j])
			if len(aNum) != len(bNum) {
				return len(aNum) < len(bNum)
			}
			if aNum != bNum {
				return aNum < bNum
			}
			continue
		}
		if fa, fb := toLowerASCII(ca), toLowerASCII(cb); fa != fb {
			return fa < fb
		}
		i++
		j++
	}
	return len(a)-i < len(b)-j
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func toLowerASCII(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + ('a' - 'A')
	}
	return c
}

func stripLeadingZeros(s string) string {
	i := 0
	for i < len(s)-1 && s[i] == '0' {
		i++
	}
	return s[i:]
}
