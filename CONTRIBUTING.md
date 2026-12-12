# Contributing

Get into dev shell:

```sh
devenv shell
```

Tasks that are used are implemented in [Taskfile.yml](Taskfile.yml).

Check commands for usage:

```sh
go-task

# or if you configure alias
task
```

Code has to pass `task ci` checks, if larger or critical sections were changed, then also `task go:test:e2e`.

Deployment options are defined in [nix/config/schema.nix](nix/config/schema.nix). Use the same lower camel case name in the schema, Go JSON tags, and the [stock command catalog](nix/config/command-defaults.json). The flake derives `lib.options` and the options reference from the schema. After checking the whole project, [the Nix evaluator](nix/config/eval.nix) selects targets and fills unset lists without renaming options or user-defined keys. Go resolves SSH and other runtime values and checks the selected deployment. Snapshots serialize [Config](internal/config/config.go) directly. The [config contract test](internal/config/project_contract_test.go) runs the Nix schema fixture through Go; cover new settings with a non-default value so the test can catch one that's accepted but ignored.

Go builds embed the Nix schema and `flake.lock`, not nixpkgs itself. The Nix package links a store path into the binary so its [runtime closure](https://nix.dev/manual/nix/2.35/store/building#scanning-for-references) includes only the pinned library and its license from nixpkgs.

Plain `go build` and `go run` need no generation step. The devenv shells with Go or E2E tools provision the locked Nix library if it is missing, including in CI. `task update` also provisions it after changing the lock. Panix and `task nix:check-config` use the cached library without fetching it.

`task update` also records the latest stable Determinate Nix installer release and its published SHA-256 hashes for the E2E fixture. Builds use that recorded release so the guest can install from the transferred binary without network access.

`task ci` runs `task generate` to refresh generated artifacts and docs blocks. After changing CLI flags, the [init example](examples/panix.demo.nix), output types, or built-in themes, include the regenerated tracked files. CI's clean-tree check fails when they diverge.

`task generate` also refreshes the searchable options catalog from the Panix schema. `task docs:dev` and `task docs:build` regenerate it independently and fetch the demo GIF if needed. The generated `docs/src/generated/options.json` is ignored by Git; update the option definitions in `nix/config/schema.nix` instead.

The [fleet example](examples/panix.demo.nix) is shared by `panix init`, the homepage, and the README. Run `task generate` to sync the README block and `devenv --profile docs shell -- task docs:build` to check the rendered site. Quick Start uses a separate [single-host example](docs/src/snippets/panix.quickstart.nix).

## Binary cache

CI pushes Nix build results to the [mihakrumpestar Cachix cache](https://app.cachix.org/cache/mihakrumpestar). Pushing requires the `CACHIX_AUTH_TOKEN` secret to be set on the repository; without it the workflow skips pushing and only builds.

## CI environment profiles

The GitHub Actions workflows use slim devenv profiles so each job only realizes the tools it needs (~1 GiB instead of the full ~3.5 GiB closure), which keeps runs fast and the Nix store cacheable.

- `devenv --profile ci shell`: only the Go lint/test toolchain (used by `task ci`, the `go:*` tasks and the Nix build job).
- `devenv --profile docs shell`: only Bun (used by `task docs:*`).

A plain `devenv shell` still enables every tool group. The groups are exposed as options (`panix.groups.<go|docs|e2e|release>.enable`, all default `true`) and can be toggled per invocation, e.g. `devenv --option panix.groups.e2e.enable:bool false shell`.

All profiles register the same pre-commit hook, `task ci`. Use a shell with the Go toolchain when committing; the docs-only profile is intended for working on the site.

## Release process

Releases use two tasks in [Taskfile.yml](Taskfile.yml), run from the devenv shell. Both need `GH_TOKEN`.

```sh
task release            # opens your editor to pick the version, then pauses
# write the release description in CHANGELOG.md, under the new '## [X.Y.Z]' heading
task release:publish    # shows the section, confirms, then creates the GitHub release
```

When the version changes, `task release` writes `gen/VERSION` and runs `task generate`. It then prepends the generated section to `CHANGELOG.md` and pauses while you write the release description under the new heading. On Enter it commits with `chore: bump version to X.Y.Z`, pushes and creates the tag. It refuses to run when a local `vX.Y.Z` tag or a `CHANGELOG.md` section for that version already exists; drop prepared changes with `git restore CHANGELOG.md gen/`. Set `RELEASE_OFFLINE=1` to render without GitHub PR links and author logins.

`task release:publish` extracts the `gen/VERSION` section from `CHANGELOG.md`, shows it and, after the y/N confirmation, creates the GitHub release with `gh release create "vX.Y.Z" --notes-file -`.

## Testing Conventions

- **Table-driven tests**: use `[]struct{ name string; ... }` with `t.Run(tt.name, func(t *testing.T) { ... })`. See existing tests for examples.
- **Parallel execution**: every subtest calls `t.Parallel()` at the top.
- **Assertions**: use `testify/assert` for non-fatal checks, `testify/require` for fatal preconditions. Expected value comes first (enforced by `testifylint`).
- **Same-package testing**: tests live in the same package as the code they test (no `_test` suffix packages).
- **Test data**: use `testdata/` directories for fixture files (e.g. `internal/config/testdata/`).
- **Test factories**: use `internal/testutil/faker.go` for generating fake domain objects (SSH clients, machines, configs, flakes, fleets).
- **Linting**: `testifylint` is enforced via golangci-lint with all checks enabled.
- **Coverage**: `task go:test` runs with `-race -shuffle=on`, generates a coverage profile at `test/cover.out` and a badge at `gen/coverage.svg`. CI enforces a minimum total coverage of 60%.
- **Clean tree**: CI tasks must leave the repository unchanged. At the end of the job, CI's "Verify clean working tree" step fails the build on any uncommitted change.

Icons from [nerdfonts](https://www.nerdfonts.com/cheat-sheet).

## Future

Future potential/to-do list (by priority):

- improve code quality
- increase unit tests

## Past

The following packages were inadequate for use for Panix:

- [bubbletea](https://github.com/charmbracelet/bubbletea): too slow, it is severely unoptimized
- [Koanf link to issue](https://github.com/knadh/koanf/issues/221)
- [Viper link to issue](https://github.com/spf13/viper/issues/819)
- [urfave/cli](https://github.com/urfave/cli): using with [sflags](https://github.com/urfave/sflags) keeps placeholders just as "value" in help, does not properly generate env vars and flag names (have to manually specify them)
- [nix-fast-build](https://github.com/Mic92/nix-fast-build) instead of `nix build`: speed is about the same, and it does not seem to provide a meaningful benefit over `nix build`
- [nixos-facter](https://github.com/nix-community/nixos-facter): the generated json contains way too much unnecessary/verbose, and also sensitive data, like exact BIOS version and motherboard model/revision, that may be used against individuals. While some of the probes may be disabled, the project itself does not have meaningful benefits (at least not yet) against the `nixos-generate-config`.

## Demo video

Record using OBS with [these settings](assets/obs), and show keys on screen:

```sh
nix-shell -p showmethekey --command "sudo showmethekey-gtk"
```

Trim later if needed with:

```sh
nix run nixpkgs#losslesscut
```

### GIF

Convert using ([article](https://www.ffmpeg.media/articles/working-with-gifs-convert-optimize)):

```sh
nix run nixpkgs#ffmpeg -- -i demo.mp4 -vf "fps=10,scale=iw*0.8:-1:flags=lanczos,format=rgba,eq=saturation=1:contrast=1.3,split[s0][s1];[s0]palettegen=stats_mode=diff[p];[s1][p]paletteuse=dither=bayer:bayer_scale=5:diff_mode=rectangle" -loop 0 demo.gif
```

### MP4

Convert using:

```sh
INPUT="kexec-demo.mp4"
OUTPUT="kexec-demo-output.mp4"

nix run nixpkgs#ffmpeg-full -- -hide_banner -loglevel error -stats -i "$INPUT" \
  -vf "scale=-2:1080,fps=24" \
  -c:v libsvtav1 -crf 35 \
  -an \
  "$OUTPUT"
```
