package models

import "testing"

func TestParseWatts(t *testing.T) {
	valid := []struct {
		name string
		raw  string
		want int32
	}{
		{name: "integer", raw: "150", want: 150},
		{name: "float formatting from java.lang.Float", raw: "956.0", want: 956},
		{name: "rounds down", raw: "970.4", want: 970},
		{name: "rounds up", raw: "1234.6", want: 1235},
		{name: "negative float", raw: "-700.5", want: -701},
		{name: "padded", raw: " 42 ", want: 42},
		{name: "exponent", raw: "1e3", want: 1000},
	}

	for _, tc := range valid {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseWatts(tc.raw)
			if err != nil {
				t.Fatalf("ParseWatts(%q): unexpected error: %v", tc.raw, err)
			}
			if got != tc.want {
				t.Errorf("ParseWatts(%q) = %d, want %d", tc.raw, got, tc.want)
			}
		})
	}

	invalid := []struct {
		name string
		raw  string
	}{
		{name: "blank", raw: ""},
		{name: "spaces only", raw: "   "},
		{name: "garbage", raw: "not-a-number"},
		{name: "double separator", raw: "12.3.4"},
		{name: "above int32", raw: "99999999999"},
		{name: "below int32", raw: "-1e12"},
	}

	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := ParseWatts(tc.raw); err == nil {
				t.Errorf("ParseWatts(%q) = %d, want error", tc.raw, got)
			}
		})
	}
}
