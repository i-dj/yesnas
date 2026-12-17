package i18n

import "strconv"

// Thousands adds thousands separators to a number, e.g. 30,825.
func Thousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
