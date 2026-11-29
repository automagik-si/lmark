package probe

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

type assertion struct {
	Field     string  `json:"field"`
	Expected  any     `json:"expected"`
	Displayed string  `json:"displayed"`
	Converted any     `json:"converted"`
	Tolerance float64 `json:"tolerance"`
	Pass      bool    `json:"pass"`
}
type assertions []assertion

func (a *assertions) check(field string, expected any, display string, ok bool) {
	*a = append(*a, assertion{Field: field, Expected: expected, Displayed: display, Pass: ok})
}

func (a *assertions) number(field string, want float64, display, unit string) {
	got, tol, ok := displayedNumber(display, unit)
	*a = append(*a, assertion{Field: field, Expected: want, Displayed: display, Converted: got, Tolerance: tol,
		Pass: ok && math.Abs(got-want) <= tol+1e-10})
}
func (a *assertions) optional(field string, want *float64, display, unit string) {
	if want == nil {
		a.check(field, nil, display, named(display, "Unavailable", "Missing", "N/A", "—", "–", "-", "Not measured", "Not scored", "Not available"))
		return
	}
	a.number(field, *want, display, unit)
}
func (a *assertions) interval(field string, expected []float64, displayed, unit string) {
	if len(expected) == 0 {
		a.optional(field, nil, displayed, unit)
		return
	}
	m := intervalPattern.FindStringSubmatch(strings.TrimSpace(displayed))
	if len(m) != 3 || len(expected) != 2 {
		a.check(field, expected, displayed, false)
		return
	}
	a.number(field+" lower", expected[0], m[1], unit)
	a.number(field+" upper", expected[1], m[2], unit)
}

var numberPattern = regexp.MustCompile(`^(?:\$\s*)?([+−-]?(?:\d{1,3}(?:,\d{3})+|\d+)(?:\.\d+)?)(?:\s*([%a-zA-Z]+))?$`)
var intervalPattern = regexp.MustCompile(`(?i)^\s*[\[(]?\s*([+−-]?\d[\d,.]*)\s*(?:to|[–—,-])\s*([+−-]?\d[\d,.]*)\s*[\])]?$\s*`)
var clockPattern = regexp.MustCompile(`^(\d+):(\d\d)(?::(\d\d))?$`)

func displayedNumber(raw, unit string) (float64, float64, bool) {
	raw = strings.TrimSpace(raw)
	if unit == "seconds" {
		if m := clockPattern.FindStringSubmatch(raw); m != nil {
			left, _ := strconv.Atoi(m[1])
			middle, _ := strconv.Atoi(m[2])
			if middle >= 60 {
				return 0, 0, false
			}
			if m[3] != "" {
				right, _ := strconv.Atoi(m[3])
				return float64(3600*left + 60*middle + right), 0.5, right < 60
			}
			return float64(60*left + middle), 0.5, true
		}
	}
	m := numberPattern.FindStringSubmatch(raw)
	if m == nil {
		return 0, 0, false
	}
	value := strings.ReplaceAll(strings.ReplaceAll(m[1], ",", ""), "−", "-")
	n, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return 0, 0, false
	}
	places := 0
	if i := strings.IndexByte(value, '.'); i >= 0 {
		places = len(value) - i - 1
	}
	scale, cap := 1.0, math.Pow10(-places)
	suffix := strings.ToLower(m[2])
	ok := false
	switch unit {
	case "exact":
		return n, 0, suffix == "" && n == math.Trunc(n)
	case "points":
		cap, ok = 1, suffix == "" || suffix == "lmark" || suffix == "points"
	case "tokens":
		switch suffix {
		case "", "tokens":
			ok = true
		case "k":
			scale, ok = 1e3, true
		case "m":
			scale, ok = 1e6, true
		}
		cap = math.Pow10(-places) * scale
	case "percent":
		scale, cap, ok = 0.01, 0.01, suffix == "%"
	case "usd":
		cap, ok = 0.01, suffix == "" || suffix == "usd"
	case "seconds":
		cap = 1
		switch suffix {
		case "", "s", "sec", "seconds":
			ok = true
		case "ms":
			scale, ok = 0.001, true
		case "min", "minutes":
			scale, ok = 60, true
		}
	default:
		ok = suffix == ""
	}
	return n * scale, math.Min(math.Pow10(-places)*scale, cap) / 2, ok
}

func field(p page, names ...string) string {
	var found []string
	for name, values := range p.Fields {
		if named(name, names...) {
			found = append(found, values...)
		}
	}
	if len(found) == 1 {
		return found[0]
	}
	return ""
}

func column(t observedTable, heads ...string) int {
	for i, h := range t.Headers {
		if named(h, heads...) {
			return i
		}
	}
	return -1
}
func cellText(row []cell, i int) string {
	if i < 0 || i >= len(row) {
		return ""
	}
	return row[i].Text
}

func matchingTable(p page, required ...[]string) (observedTable, bool) {
	var matched observedTable
	count := 0
	for _, t := range p.Tables {
		matches := true
		for _, headers := range required {
			matches = matches && column(t, headers...) >= 0
		}
		if matches {
			matched, count = t, count+1
		}
	}
	return matched, count == 1
}
