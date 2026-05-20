# Brexit - Internal Docs Index

The architecture narrative lives in [`README.md`](../README.md) at the
repo root. Working notes for whoever is editing the codebase (human or
AI) live in [`AGENTS.md`](../AGENTS.md). The forward-looking gap list
lives in [`TODO.md`](../TODO.md). This directory holds the two
pieces of running state worth tracking separately:

- [`capability-states.md`](./capability-states.md) - the LIVE / WIRED /
  STUB+UI / STUB / NOT STARTED matrix for every capability. Update
  this when a capability transitions.
- [`decisions/`](./decisions/) - short ADR-style notes capturing
  decisions that materially shape the architecture. Numbered, dated,
  immutable once committed (supersede by adding a later note that
  refers back).

A chronological build diary used to live here; it's gone now. Use
`git log` for that.
