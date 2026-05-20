# Contributing

Brexit is a personal portfolio project. It is published publicly so the
architecture can be read on its own merits and the playground at
[app.brexit.dev](https://app.brexit.dev) can be poked at by anyone, but
it is not soliciting external contributions or feature requests.

If you're reading the code:

- The big-picture write-up lives in [`docs/architecture.md`](./docs/architecture.md).
- What's actually wired vs. stubbed is tracked in
  [`docs/capability-states.md`](./docs/capability-states.md).
- The chronological build diary is
  [`docs/implementation-log.md`](./docs/implementation-log.md).

If you find a bug, a security issue, or something genuinely broken,
file an issue on
[github.com/syntaqx/brexit/issues](https://github.com/syntaqx/brexit/issues)
and I'll take a look. PRs are welcome but I make no guarantees about
review turnaround or whether the change fits the prototype's scope.

## Local development

`make dev && make seed && make run` gets the stack up with no
credentials. See the [README](./README.md#running-it-locally) for the
full local workflow and `make help` for every target.

## License

By contributing you agree that your contributions are licensed under
the MIT license - see [LICENSE](./LICENSE).
