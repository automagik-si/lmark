package jcs

import (
	"math"
	"strings"
	"testing"
)

// RFC 8785 Appendix B: IEEE 754 bit patterns and their canonical text.
func TestFormatNumberAppendixB(t *testing.T) {
	cases := []struct {
		bits uint64
		want string
	}{
		{0x0000000000000000, "0"},
		{0x8000000000000000, "0"},
		{0x0000000000000001, "5e-324"},
		{0x8000000000000001, "-5e-324"},
		{0x7fefffffffffffff, "1.7976931348623157e+308"},
		{0xffefffffffffffff, "-1.7976931348623157e+308"},
		{0x4340000000000000, "9007199254740992"},
		{0xc340000000000000, "-9007199254740992"},
		{0x4430000000000000, "295147905179352830000"},
		{0x44b52d02c7e14af5, "9.999999999999997e+22"},
		{0x44b52d02c7e14af6, "1e+23"},
		{0x44b52d02c7e14af7, "1.0000000000000001e+23"},
		{0x444b1ae4d6e2ef4e, "999999999999999700000"},
		{0x444b1ae4d6e2ef4f, "999999999999999900000"},
		{0x444b1ae4d6e2ef50, "1e+21"},
		{0x3eb0c6f7a0b5ed8c, "9.999999999999997e-7"},
		{0x3eb0c6f7a0b5ed8d, "0.000001"},
		{0x41b3de4355555553, "333333333.3333332"},
		{0x41b3de4355555554, "333333333.33333325"},
		{0x41b3de4355555555, "333333333.3333333"},
		{0x41b3de4355555556, "333333333.3333334"},
		{0x41b3de4355555557, "333333333.33333343"},
		{0xbecbf647612f3696, "-0.0000033333333333333333"},
		{0x43143ff3c1cb0959, "1424953923781206.2"},
	}
	for _, c := range cases {
		got, err := FormatNumber(math.Float64frombits(c.bits))
		if err != nil {
			t.Fatalf("%016x: %v", c.bits, err)
		}
		if got != c.want {
			t.Errorf("%016x: got %s want %s", c.bits, got, c.want)
		}
	}
	for _, bits := range []uint64{0x7fffffffffffffff, 0x7ff0000000000000, 0xfff0000000000000} {
		if _, err := FormatNumber(math.Float64frombits(bits)); err == nil {
			t.Errorf("%016x: want an error for NaN or Infinity", bits)
		}
	}
}

// RFC 8785 section 3.2.2 example.
func TestCanonicalizeSection322(t *testing.T) {
	bs := `\`
	in := `{
  "numbers": [333333333.33333329, 1E30, 4.50, 2e-3, 0.000000000000000000000000001],
  "string": "` + bs + "u20ac$" + bs + "u000F" + bs + "u000aA'" + bs + "u0042" + bs + "u0022" + bs + "u005c" + `\\\"\/",
  "literals": [null, true, false]
}`
	want := `{"literals":[null,true,false],"numbers":[333333333.3333333,1e+30,4.5,0.002,1e-27],"string":"€$\u000f\nA'B\"\\\\\"/"}`
	got, err := CanonicalizeJSON([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// RFC 8785 section 3.2.3: keys sorted by UTF-16 code units.
func TestCanonicalizeSortingSection323(t *testing.T) {
	in := `{
  "€": "Euro Sign",
  "\r": "Carriage Return",
  "דּ": "Hebrew Letter Dalet With Dagesh",
  "1": "One",
  "😀": "Emoji: Grinning Face",
  "\u0080": "Control",
  "ö": "Latin Small Letter O With Diaeresis"
}`
	got, err := CanonicalizeJSON([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	order := []string{"Carriage Return", "One", "Control", "Latin Small Letter O With Diaeresis", "Euro Sign",
		"Emoji: Grinning Face", "Hebrew Letter Dalet With Dagesh"}
	last := -1
	for _, v := range order {
		i := strings.Index(string(got), `"`+v+`"`)
		if i < 0 || i < last {
			t.Fatalf("value %q out of order in %s", v, got)
		}
		last = i
	}
}

func TestGoValuesMatchDecodedJSON(t *testing.T) {
	built := map[string]any{
		"b": true, "i": 277692, "i64": int64(5600000000), "f": 0.913, "s": "a\tb <&>", "n": nil,
		"list": []any{1, 2.5, "x"}, "typed": []string{"a", "b"}, "nested": map[string]any{"z": 1, "a": 2},
	}
	k1, err := SHA256Key(built)
	if err != nil {
		t.Fatal(err)
	}
	c, err := Canonicalize(built)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"b":true,"f":0.913,"i":277692,"i64":5600000000,"list":[1,2.5,"x"],"n":null,"nested":{"a":2,"z":1},"s":"a\tb` +
		" " + `<&>","typed":["a","b"]}`
	if string(c) != want {
		t.Errorf("got  %s\nwant %s", c, want)
	}
	again, err := CanonicalizeJSON(c)
	if err != nil {
		t.Fatal(err)
	}
	if string(again) != string(c) {
		t.Errorf("canonical form is not a fixed point: %s", again)
	}
	k2, err := SHA256Key(map[string]any{"nested": map[string]any{"a": 2, "z": 1}, "typed": []any{"a", "b"},
		"list": []any{1.0, 2.5, "x"}, "n": nil, "s": "a\tb <&>", "f": 0.913, "i64": 5.6e9, "i": 277692.0,
		"b": true})
	if err != nil {
		t.Fatal(err)
	}
	if k1 != k2 {
		t.Errorf("same value, different keys: %s %s", k1, k2)
	}
	if !strings.HasPrefix(k1, "sha256:") || len(k1) != 71 {
		t.Errorf("bad key form %s", k1)
	}
}

func TestRejectsHugeIntegersAndNaN(t *testing.T) {
	if _, err := Canonicalize(int64(1) << 60); err == nil {
		t.Error("want an error for an integer beyond 2^53")
	}
	if _, err := Canonicalize(math.NaN()); err == nil {
		t.Error("want an error for NaN")
	}
}
