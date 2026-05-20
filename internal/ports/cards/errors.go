package cards

import "errors"

// ErrNotFound is returned when an adapter cannot locate the requested card.
var ErrNotFound = errors.New("cards: not found")
