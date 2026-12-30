package server

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
)

var pattern = regexp.MustCompile(`\[(\d+)-(\d+)\]|\[([a-z])-([a-z])\]|\[([A-Z])-([A-Z])\]`)

// Expand turns photo[001-100].jpg into a hundred addresses.
func Expand(s string) ([]string, error) {
	m := pattern.FindStringSubmatchIndex(s)
	if m == nil {
		return []string{s}, nil
	}
	pre, post := s[:m[0]], s[m[1]:]
	var mid []string
	if m[2] >= 0 {
		a, b := s[m[2]:m[3]], s[m[4]:m[5]]
		x, e1 := strconv.Atoi(a)
		y, e2 := strconv.Atoi(b)
		if e1 != nil || e2 != nil || x > y || y-x >= 10000 {
			return nil, errors.New("a pattern like [001-100] must go up and hold at most 10,000 numbers")
		}
		for ; x <= y; x++ {
			mid = append(mid, fmt.Sprintf("%0*d", len(a), x))
		}
	} else {
		i := 6
		if m[i] < 0 {
			i = 10
		}
		for c := s[m[i]]; c <= s[m[i+2]]; c++ {
			mid = append(mid, string(c))
		}
	}
	rest, err := Expand(post)
	if err != nil {
		return nil, err
	}
	if len(mid)*len(rest) > 10000 {
		return nil, errors.New("these patterns make more than 10,000 addresses")
	}
	var out []string
	for _, x := range mid {
		for _, r := range rest {
			out = append(out, pre+x+r)
		}
	}
	return out, nil
}
