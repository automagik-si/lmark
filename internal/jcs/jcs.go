// Package jcs implements the JSON Canonicalization Scheme of RFC 8785 for the value types lmark records use:
// strings, integers, finite floats (formatted as ECMAScript formats numbers), booleans, null, arrays and objects.
//
// Values are the ones encoding/json decodes into an interface{} (map[string]any, []any, string, float64, bool,
// nil, json.Number) plus Go integer types, so a record can be canonicalized both while it is built and after it
// is read back from disk.
package jcs

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Canonicalize returns the RFC 8785 canonical form of v.
func Canonicalize(v any) ([]byte, error) {
	var b strings.Builder
	if err := write(&b, v); err != nil {
		return nil, err
	}
	return []byte(b.String()), nil
}

// CanonicalizeJSON parses JSON text and returns its canonical form.
func CanonicalizeJSON(data []byte) ([]byte, error) {
	var v any
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return Canonicalize(v)
}

// Normalize turns any JSON-marshalable value (structs, typed maps) into the generic form by a JSON round trip,
// so that a value built in Go and the same value read back from disk canonicalize identically.
func Normalize(v any) (any, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out any
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.UseNumber()
	if err := dec.Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

// SHA256Key is "sha256:" plus the hex sha256 of the canonical form of v (after Normalize).
func SHA256Key(v any) (string, error) {
	n, err := Normalize(v)
	if err != nil {
		return "", err
	}
	c, err := Canonicalize(n)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(c)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func write(b *strings.Builder, v any) error {
	switch x := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		if x {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case string:
		return writeString(b, x)
	case json.Number:
		f, err := strconv.ParseFloat(string(x), 64)
		if err != nil {
			return fmt.Errorf("jcs: number %q: %w", x, err)
		}
		s, err := FormatNumber(f)
		if err != nil {
			return err
		}
		b.WriteString(s)
	case float64:
		s, err := FormatNumber(x)
		if err != nil {
			return err
		}
		b.WriteString(s)
	case float32:
		s, err := FormatNumber(float64(x))
		if err != nil {
			return err
		}
		b.WriteString(s)
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		f, err := intToFloat(x)
		if err != nil {
			return err
		}
		s, err := FormatNumber(f)
		if err != nil {
			return err
		}
		b.WriteString(s)
	case []any:
		b.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := write(b, e); err != nil {
				return err
			}
		}
		b.WriteByte(']')
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			if !utf8.ValidString(k) {
				return fmt.Errorf("jcs: object key is not valid UTF-8")
			}
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return lessUTF16(keys[i], keys[j]) })
		b.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := writeString(b, k); err != nil {
				return err
			}
			b.WriteByte(':')
			if err := write(b, x[k]); err != nil {
				return err
			}
		}
		b.WriteByte('}')
	default:
		// Typed slices, maps and structs: normalize through encoding/json, then canonicalize the result.
		rv := reflect.ValueOf(v)
		switch rv.Kind() {
		case reflect.Slice, reflect.Array, reflect.Map, reflect.Struct, reflect.Pointer:
			n, err := Normalize(v)
			if err != nil {
				return err
			}
			return write(b, n)
		}
		return fmt.Errorf("jcs: unsupported type %T", v)
	}
	return nil
}

func intToFloat(x any) (float64, error) {
	const limit = 1 << 53
	var f float64
	switch n := x.(type) {
	case int:
		f = float64(n)
	case int8:
		f = float64(n)
	case int16:
		f = float64(n)
	case int32:
		f = float64(n)
	case int64:
		if n > limit || n < -limit {
			return 0, fmt.Errorf("jcs: integer %d is outside the IEEE 754 exact range", n)
		}
		f = float64(n)
	case uint:
		if uint64(n) > limit {
			return 0, fmt.Errorf("jcs: integer %d is outside the IEEE 754 exact range", n)
		}
		f = float64(n)
	case uint8:
		f = float64(n)
	case uint16:
		f = float64(n)
	case uint32:
		f = float64(n)
	case uint64:
		if n > limit {
			return 0, fmt.Errorf("jcs: integer %d is outside the IEEE 754 exact range", n)
		}
		f = float64(n)
	}
	return f, nil
}

// FormatNumber formats a finite IEEE 754 double the way ECMAScript's Number.prototype.toString does
// (RFC 8785 section 3.2.2.3).
func FormatNumber(f float64) (string, error) {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return "", fmt.Errorf("jcs: %v is not a valid JSON number", f)
	}
	if f == 0 {
		return "0", nil // also -0
	}
	if f < 0 {
		s, err := FormatNumber(-f)
		return "-" + s, err
	}
	// Shortest round-trip digits: "d.ddddde±XX".
	e := strconv.FormatFloat(f, 'e', -1, 64)
	mant, expPart, _ := strings.Cut(e, "e")
	digits := strings.Replace(mant, ".", "", 1)
	exp, err := strconv.Atoi(expPart)
	if err != nil {
		return "", err
	}
	k := len(digits)
	n := exp + 1 // value = 0.digits × 10^n
	switch {
	case k <= n && n <= 21:
		return digits + strings.Repeat("0", n-k), nil
	case 0 < n && n <= 21:
		return digits[:n] + "." + digits[n:], nil
	case -6 < n && n <= 0:
		return "0." + strings.Repeat("0", -n) + digits, nil
	}
	sign := "+"
	if n-1 < 0 {
		sign = "-"
	}
	ex := n - 1
	if ex < 0 {
		ex = -ex
	}
	if k == 1 {
		return digits + "e" + sign + strconv.Itoa(ex), nil
	}
	return digits[:1] + "." + digits[1:] + "e" + sign + strconv.Itoa(ex), nil
}

func writeString(b *strings.Builder, s string) error {
	if !utf8.ValidString(s) {
		return fmt.Errorf("jcs: string is not valid UTF-8")
	}
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 {
				fmt.Fprintf(b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return nil
}

// lessUTF16 orders strings by their UTF-16 code units (RFC 8785 section 3.2.3).
func lessUTF16(a, b string) bool {
	ua := utf16.Encode([]rune(a))
	ub := utf16.Encode([]rune(b))
	for i := 0; i < len(ua) && i < len(ub); i++ {
		if ua[i] != ub[i] {
			return ua[i] < ub[i]
		}
	}
	return len(ua) < len(ub)
}
