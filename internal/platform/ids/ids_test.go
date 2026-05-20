package ids

import (
	"strings"
	"testing"
	"time"
)

func TestNewPrefixesAndShape(t *testing.T) {
	id := New(PrefixCustomer)
	if !strings.HasPrefix(id, "cus_") {
		t.Fatalf("expected cus_ prefix, got %q", id)
	}
	if len(id) != len("cus_")+26 {
		t.Fatalf("expected body length 26, got %d (%q)", len(id)-4, id)
	}
}

func TestParseAndValidate(t *testing.T) {
	id := New(PrefixCard)
	p, body, err := Parse(id)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if p != PrefixCard {
		t.Fatalf("wrong prefix: %q", p)
	}
	if len(body) != 26 {
		t.Fatalf("wrong body: %q", body)
	}
	if err := Validate(PrefixCard, id); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if err := Validate(PrefixCustomer, id); err == nil {
		t.Fatal("expected mismatch error")
	}
}

func TestParseRejectsMalformed(t *testing.T) {
	cases := []string{"", "noprefix", "_only", "cus_"}
	for _, c := range cases {
		if _, _, err := Parse(c); err == nil {
			t.Errorf("expected error for %q", c)
		}
	}
}

func TestUniqueness(t *testing.T) {
	seen := make(map[string]struct{}, 1024)
	for i := 0; i < 1024; i++ {
		id := New(PrefixAccount)
		if _, ok := seen[id]; ok {
			t.Fatalf("duplicate id at i=%d: %q", i, id)
		}
		seen[id] = struct{}{}
	}
}

func TestUUIDv7Roundtrip(t *testing.T) {
	id := New(PrefixCustomer)
	u, err := ToUUID(id)
	if err != nil {
		t.Fatalf("to uuid: %v", err)
	}
	if v := u.Version(); v != 7 {
		t.Fatalf("expected uuid v7, got v%d", v)
	}
	if got := FromUUID(PrefixCustomer, u); got != id {
		t.Fatalf("roundtrip mismatch: %q != %q", got, id)
	}
}

func TestPrintableOrderingMatchesTimeOrdering(t *testing.T) {
	a := New(PrefixCustomer)
	// UUIDv7 has 1ms timestamp resolution; ensure b is generated in a later ms.
	time.Sleep(2 * time.Millisecond)
	b := New(PrefixCustomer)
	if !(a < b) {
		t.Fatalf("expected lexicographic order to match time order: %q < %q", a, b)
	}
}
