package tenancy

import (
	"testing"

	"github.com/syntaqx/brexit/internal/platform/authn"
	"github.com/syntaqx/brexit/internal/platform/ids"
)

func userP(memberships ...authn.Membership) *authn.Principal {
	return &authn.Principal{
		Kind:        authn.PrincipalUser,
		UserID:      ids.UserID("usr_test"),
		Email:       "demo@example.com",
		Memberships: memberships,
	}
}

func TestResolveCustomer_SingleMembership(t *testing.T) {
	p := userP(authn.Membership{CustomerID: "cus_a", CustomerRole: "admin"})
	cid, m, err := ResolveCustomer(p, "")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if cid != "cus_a" || m == nil || m.CustomerRole != "admin" {
		t.Fatalf("unexpected: cid=%s m=%+v", cid, m)
	}
}

func TestResolveCustomer_MultipleRequiresHeader(t *testing.T) {
	p := userP(
		authn.Membership{CustomerID: "cus_a", CustomerRole: "admin"},
		authn.Membership{CustomerID: "cus_b", CustomerRole: "employee"},
	)
	if _, _, err := ResolveCustomer(p, ""); err != ErrCustomerMissing {
		t.Fatalf("want ErrCustomerMissing, got %v", err)
	}
	if _, _, err := ResolveCustomer(p, "cus_c"); err != ErrCustomerForbidden {
		t.Fatalf("want ErrCustomerForbidden, got %v", err)
	}
	cid, m, err := ResolveCustomer(p, "cus_b")
	if err != nil || cid != "cus_b" || m.CustomerRole != "employee" {
		t.Fatalf("unexpected: %s %v %v", cid, m, err)
	}
}

func TestResolveCustomer_TokenScopeWins(t *testing.T) {
	p := userP(
		authn.Membership{CustomerID: "cus_a", CustomerRole: "admin"},
		authn.Membership{CustomerID: "cus_b", CustomerRole: "employee"},
	)
	p.CustomerScope = "cus_a"
	cid, _, err := ResolveCustomer(p, "cus_b") // header tries cus_b but token pins cus_a
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if cid != "cus_a" {
		t.Fatalf("want cus_a, got %s", cid)
	}
}

func TestResolveEntity_ImplicitAdmin(t *testing.T) {
	p := userP(authn.Membership{CustomerID: "cus_a", CustomerRole: "owner"})
	eid, err := ResolveEntity(p, &p.Memberships[0], "ent_x")
	if err != nil || eid != "ent_x" {
		t.Fatalf("owner should bypass entity_access: %s %v", eid, err)
	}
}

func TestResolveEntity_ExplicitGrant(t *testing.T) {
	m := authn.Membership{
		CustomerID:   "cus_a",
		CustomerRole: "employee",
		Entities: []authn.EntityAccess{
			{LegalEntityID: "ent_x", EntityRole: "cardholder"},
		},
	}
	p := userP(m)
	if _, err := ResolveEntity(p, &p.Memberships[0], "ent_y"); err != ErrEntityForbidden {
		t.Fatalf("want ErrEntityForbidden, got %v", err)
	}
	if eid, err := ResolveEntity(p, &p.Memberships[0], "ent_x"); err != nil || eid != "ent_x" {
		t.Fatalf("explicit grant: %s %v", eid, err)
	}
}

func TestAccessibleEntities_AdminAll(t *testing.T) {
	p := userP(authn.Membership{CustomerID: "cus_a", CustomerRole: "admin"})
	entities, all := AccessibleEntities(p, &p.Memberships[0])
	if !all || entities != nil {
		t.Fatalf("admin should be all=true entities=nil; got %v %v", entities, all)
	}
}

func TestAccessibleEntities_EmployeeFiltered(t *testing.T) {
	m := authn.Membership{
		CustomerID:   "cus_a",
		CustomerRole: "employee",
		Entities: []authn.EntityAccess{
			{LegalEntityID: "ent_x"},
			{LegalEntityID: "ent_y"},
		},
	}
	p := userP(m)
	entities, all := AccessibleEntities(p, &p.Memberships[0])
	if all {
		t.Fatalf("employee should not be all=true")
	}
	if len(entities) != 2 {
		t.Fatalf("want 2 entities, got %d", len(entities))
	}
}

func TestExtractBearer(t *testing.T) {
	cases := map[string]string{
		"Bearer abc123": "abc123",
		"bearer xyz":    "xyz",
		"":              "",
		"Token foo":     "",
	}
	for in, want := range cases {
		if got := extractBearer(in); got != want {
			t.Errorf("extractBearer(%q) = %q, want %q", in, got, want)
		}
	}
}
