package money

import (
	"encoding/json"
	"testing"
)

func TestAddSubSameCurrency(t *testing.T) {
	a, b := InUSD(1000), InUSD(250)
	sum, err := a.Add(b)
	if err != nil || sum.Minor() != 1250 {
		t.Fatalf("add: %v / %d", err, sum.Minor())
	}
	diff, err := a.Sub(b)
	if err != nil || diff.Minor() != 750 {
		t.Fatalf("sub: %v / %d", err, diff.Minor())
	}
}

func TestAddDifferentCurrencyErrors(t *testing.T) {
	if _, err := InUSD(100).Add(InEUR(100)); err == nil {
		t.Fatal("expected currency mismatch")
	}
}

func TestStringFormatting(t *testing.T) {
	cases := map[string]string{
		InUSD(1234).String():  "USD 12.34",
		InUSD(-1234).String(): "USD -12.34",
		InUSD(50).String():    "USD 0.50",
		InBXP(500).String():   "BXP 500",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("got %q want %q", got, want)
		}
	}
}

func TestJSONRoundtrip(t *testing.T) {
	m := InUSD(4250)
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var back Money
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if !back.Equal(m) {
		t.Fatalf("roundtrip mismatch: %v vs %v", m, back)
	}
}
