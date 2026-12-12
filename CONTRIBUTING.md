# Contributing to laravel-go-gravatar

Thank you for helping. Every kind of contribution is welcome: bug reports, reproductions, failing tests,
parity cases, docs and typo fixes, and new features. Small pull requests are fine.

The general guide is the kit's
[CONTRIBUTING.md](https://github.com/bowerbird-si/package-kit/blob/2a186f65d569102ea4a8517762e17933a5cb3031/CONTRIBUTING.md), and the rules
are the [package standards](https://github.com/bowerbird-si/package-kit/blob/2a186f65d569102ea4a8517762e17933a5cb3031/STANDARDS.md). This
page adds what is specific to this package.

## AI-assisted contributions

Pull requests written with AI coding agents are welcome, on the same bar as any other: a behaviour change
includes a test, `scripts/kit ci` passes before merge, and the pull request says what you checked and what
happened. A failing test on its own is welcome too.

## Run the checks

```sh
scripts/kit ci          # everything CI runs
scripts/kit ci --list   # the steps; run one with scripts/kit ci <step>
```

You need git, Python 3.11 or newer and Go 1.27 or newer.

## Change behaviour

This package follows creativeorange/gravatar, and PHP is the oracle:

1. Add PHP cases in the Rust port, which owns and regenerates the shared fixtures.
2. Update the fixture source pin in `parity.toml` and copy the owner's fixtures with
   `scripts/kit parity sync`.
3. Make the Go change and its tests, then update the ability in `parity.toml`.

In the Go runner, `replaceConfig` applies explicit
clears for settings missing from a replaced PHP default group. Go applications request those
clears themselves with options such as `NoFallback()` and `Size(0)`.

## Commits and pull requests

Conventional Commits (`fix: …`, `feat(config): …`, `feat!: …` for a breaking change). Describe what you
changed and how you tested it. A breaking change also adds a **Breaking:** line to `CHANGELOG.md`.

If your first CI run is waiting for approval, a maintainer will review it; you don't need to resubmit. A
maintainer reviews every pull request. If you aren't sure where to start, open an issue first.
