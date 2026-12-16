package runtimevariant

// Version is the numbers of a runtime version that a comparison reads: `0.9.0rc1` is 0.9.0.
type Version struct {
	Major, Minor, Patch int32
}

// maxVersionDigits is the longest number of a version: a longer one is no version, as in the
// generated version columns of `runtime_variant_presets`, which read the same prefix.
const maxVersionDigits = 9

const decimalBase = 10

// ParseVersion reads the version a text starts with: one to three numbers of at most nine
// digits, separated by dots. A missing number is 0, and what follows the version is ignored.
// ok is false for a text that does not start with a version.
func ParseVersion(s string) (v Version, ok bool) {
	var parts [3]int32
	pos := 0
	for i := range parts {
		start := pos
		if i > 0 {
			if pos >= len(s) || s[pos] != '.' {
				break
			}
			start = pos + 1
		}
		n, end := readNumber(s, start)
		if end == start {
			if i == 0 {
				return Version{}, false
			}
			break
		}
		parts[i], pos = n, end
	}
	return Version{Major: parts[0], Minor: parts[1], Patch: parts[2]}, true
}

// readNumber reads the number of one to maxVersionDigits digits at pos of s and returns it and
// where it ends. It ends at pos when there is no such number.
func readNumber(s string, pos int) (n int32, end int) {
	end = pos
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	if digits := end - pos; digits < 1 || digits > maxVersionDigits {
		return 0, pos
	}
	for _, c := range s[pos:end] {
		n = n*decimalBase + int32(c-'0')
	}
	return n, end
}
