package health

import (
	"math"
	"slices"
	"strconv"
	"strings"
)

// sumByName reads Prometheus text format just far enough for named counters: the sum of each named metric over its
// label sets. A name that never appears is left out of the result.
func sumByName(text string, names ...string) map[string]float64 {
	sums := map[string]float64{}
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		end := strings.IndexAny(line, " \t{")
		if strings.HasPrefix(line, "#") || end <= 0 || !slices.Contains(names, line[:end]) {
			continue
		}
		name := line[:end]
		rest := strings.TrimLeft(line[end:], " \t")
		if strings.HasPrefix(rest, "{") {
			closing := labelsEnd(rest)
			if closing < 0 {
				continue
			}
			rest = strings.TrimLeft(rest[closing+1:], " \t")
		}
		// The value, then optionally a timestamp.
		fields := strings.Fields(rest)
		if len(fields) < 1 || len(fields) > 2 {
			continue
		}
		value, err := strconv.ParseFloat(fields[0], 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
			continue
		}
		sums[name] += value
	}
	return sums
}

// labelsEnd returns the index of the brace that closes a label set. A brace inside a quoted label value does not count.
func labelsEnd(text string) int {
	quoted := false
	for i := 1; i < len(text); i++ {
		switch {
		case quoted && text[i] == '\\':
			i++
		case text[i] == '"':
			quoted = !quoted
		case !quoted && text[i] == '}':
			return i
		}
	}
	return -1
}
