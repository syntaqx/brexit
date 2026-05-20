// Package clock abstracts time.Now so that domain code and adapters can be
// driven by deterministic fakes in tests.
package clock

import "time"

// Clock is the minimal time-source contract used throughout Brexit.
type Clock interface {
	Now() time.Time
}

// System is the production clock backed by the real wall clock.
type System struct{}

// Now returns time.Now() in UTC, which is the canonical representation used
// across the platform.
func (System) Now() time.Time { return time.Now().UTC() }

// Fake is a controllable clock for tests.
type Fake struct {
	t time.Time
}

// NewFake returns a Fake locked to t.
func NewFake(t time.Time) *Fake { return &Fake{t: t.UTC()} }

// Now returns the currently set time.
func (f *Fake) Now() time.Time { return f.t }

// Advance moves the fake clock forward by d.
func (f *Fake) Advance(d time.Duration) { f.t = f.t.Add(d) }

// Set forces the clock to t.
func (f *Fake) Set(t time.Time) { f.t = t.UTC() }
