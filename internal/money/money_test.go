package money

import "testing"

func TestParseDollars(t *testing.T) {
	cases := []struct {
		in   string
		want int64
	}{
		{"0", 0},
		{"12", 1200},
		{"12.3", 1230},
		{"12.34", 1234},
		{"-8.00", -800},
		{"$1,234.56", 123456},
		{"  -0.01 ", -1},
		{".5", 50},
	}
	for _, tc := range cases {
		got, err := ParseDollars(tc.in)
		if err != nil {
			t.Fatalf("ParseDollars(%q): %v", tc.in, err)
		}
		if got != tc.want {
			t.Errorf("ParseDollars(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}
	for _, bad := range []string{"", "-", "abc", "1.234", "12.3a"} {
		if _, err := ParseDollars(bad); err == nil {
			t.Errorf("ParseDollars(%q) succeeded", bad)
		}
	}
}

func TestDollarsToCents(t *testing.T) {
	cases := []struct {
		in   float64
		want int64
	}{
		{10.10, 1010},
		{0.1, 10},
		{-1.23, -123},
		{19.99, 1999},
	}
	for _, tc := range cases {
		if got := DollarsToCents(tc.in); got != tc.want {
			t.Errorf("DollarsToCents(%v) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

func TestFormatUSD(t *testing.T) {
	if got := FormatUSD(123456); got != "$1,234.56" {
		t.Errorf("got %s", got)
	}
	if got := FormatUSD(-800); got != "-$8.00" {
		t.Errorf("got %s", got)
	}
	if got := FormatUSD(0); got != "$0.00" {
		t.Errorf("got %s", got)
	}
}
