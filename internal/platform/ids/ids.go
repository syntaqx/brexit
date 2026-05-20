// Package ids defines Brexit's prefixed, typed identifier scheme.
//
// Every domain entity has a typed ID (e.g. CustomerID, CardID) backed by a
// string with a stable two- or three-letter prefix followed by an underscore
// and a 26-char Crockford-base32 body. Typed wrappers prevent passing the
// wrong ID to a function at compile time and let validation be centralized
// here.
//
// The body is a real RFC 9562 UUIDv7 - 48 bits of big-endian Unix-ms
// timestamp followed by version/variant bits and randomness. The
// base32 encoding preserves byte order, so the printable form sorts
// chronologically (cheap range scans, k-sortable indexes) and the raw
// 16 bytes can be lifted into a native Postgres `uuid` column without
// re-issuing IDs the day we move off `text` PKs (PG 18 ships a
// `uuidv7()` server function; until then we generate client-side).
package ids

import (
	"encoding/base32"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// Prefix is the canonical short string identifying an entity kind.
type Prefix string

const (
	PrefixCustomer    Prefix = "cus"
	PrefixEntity      Prefix = "ent"
	PrefixUser        Prefix = "usr"
	PrefixMembership  Prefix = "mbs"
	PrefixEntityAcc   Prefix = "ea"
	PrefixOperator    Prefix = "op"
	PrefixAccount     Prefix = "acc"
	PrefixTransaction Prefix = "txn"
	PrefixEntry       Prefix = "jen" // journal entry; "ent" is taken by legal entity
	PrefixHold        Prefix = "hld"
	PrefixCard        Prefix = "crd"
	PrefixCase        Prefix = "cse"
	PrefixApplication Prefix = "apl"
	PrefixBill        Prefix = "bil"
	PrefixVendor      Prefix = "vnd"
	PrefixBankAccount Prefix = "bnk"
	PrefixTransfer    Prefix = "tfr"
	PrefixBankLink    Prefix = "lnk"
	PrefixKYC         Prefix = "kyc"
	PrefixContact     Prefix = "ctc"
	PrefixActivity    Prefix = "act"
	PrefixPipeline    Prefix = "pip"
	PrefixMerchant    Prefix = "mer"
	PrefixIdempotency Prefix = "idm"
	PrefixApproval    Prefix = "apr"
	PrefixBudget      Prefix = "bdg"
	PrefixExpense     Prefix = "exp"
	PrefixUnderwrite  Prefix = "uw"
)

// crockfordBase32 is the lower-case Crockford alphabet; collision-resistant,
// human-readable, and trivially case-insensitive. NoPadding because 16 bytes
// encode cleanly to 26 chars (130 bits, with the trailing 2 bits zero).
var crockfordBase32 = base32.NewEncoding("0123456789abcdefghjkmnpqrstvwxyz").WithPadding(base32.NoPadding)

// New generates a new prefixed ID backed by a UUIDv7. Time-sortable in both
// the printable and binary forms.
func New(p Prefix) string {
	u, err := uuid.NewV7()
	if err != nil {
		panic(fmt.Errorf("ids: generate uuidv7: %w", err))
	}
	return string(p) + "_" + crockfordBase32.EncodeToString(u[:])
}

// Parse splits an ID into its prefix and body, validating the shape.
func Parse(id string) (Prefix, string, error) {
	i := strings.IndexByte(id, '_')
	if i <= 0 || i >= len(id)-1 {
		return "", "", errors.New("ids: malformed identifier")
	}
	return Prefix(id[:i]), id[i+1:], nil
}

// Validate confirms an ID starts with the expected prefix.
func Validate(p Prefix, id string) error {
	got, _, err := Parse(id)
	if err != nil {
		return err
	}
	if got != p {
		return fmt.Errorf("ids: expected prefix %q, got %q", p, got)
	}
	return nil
}

// ToUUID lifts a prefixed ID back to its underlying 16-byte UUIDv7. Use this
// when handing IDs to a system that wants a native uuid (e.g. a future PG
// column migration, or a vendor SDK that types its fields as uuid.UUID).
func ToUUID(id string) (uuid.UUID, error) {
	_, body, err := Parse(id)
	if err != nil {
		return uuid.Nil, err
	}
	raw, err := crockfordBase32.DecodeString(body)
	if err != nil {
		return uuid.Nil, fmt.Errorf("ids: decode body: %w", err)
	}
	if len(raw) != 16 {
		return uuid.Nil, fmt.Errorf("ids: expected 16-byte body, got %d", len(raw))
	}
	var u uuid.UUID
	copy(u[:], raw)
	return u, nil
}

// FromUUID builds a prefixed ID from an existing uuid.UUID. Symmetric with
// ToUUID; useful for backfills and for accepting IDs minted by Postgres
// when we move off client-side generation.
func FromUUID(p Prefix, u uuid.UUID) string {
	return string(p) + "_" + crockfordBase32.EncodeToString(u[:])
}
