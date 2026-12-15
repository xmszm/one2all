package version

import (
	"regexp"
	"strconv"
)

var releasePattern = regexp.MustCompile(`^v(0|[1-9][0-9]{0,4})\.(0|[1-9][0-9]?)\.(0|[1-9][0-9]?)$`)

// Number converts canonical release tags, rejecting malformed and ambiguous input.
func Number(s string) int {
	m := releasePattern.FindStringSubmatch(s)
	if m == nil {
		return -1
	}
	v := 0
	for _, part := range m[1:] {
		n, _ := strconv.Atoi(part)
		v = v*100 + n
	}
	return v
}
