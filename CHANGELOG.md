# Changelog

## [0.14.0](https://github.com/mihakrumpestar/panix/compare/v0.13.0..v0.14.0) - 2026-12-20

### Your fleet is now a Nix module

Write your deployment configuration in `panix.nix` beside `flake.nix`. You can now use Nix functions to generate targets, share settings across machines, and split a fleet into modules without changing the flakes you deploy.

> [!WARNING]
> **Upgrading from 0.13.0?** Panix no longer reads YAML. Port `panix.yml` to [`panix.nix`](https://panix.xyz/configuration/reference/) and custom themes to [`panix-themes.nix`](https://panix.xyz/configuration/themes/#custom-themes). `panix init` writes a fresh example, not a conversion.

### 225 searchable configuration options

Search the [Options page](https://panix.xyz/configuration/options/) by name or description to find a setting, see its type, and check its default. The same schema powers the reference, [editor completion](https://panix.xyz/configuration/ide-support/), and project validation.

![Panix 0.14.0 options](https://github.com/user-attachments/assets/b38184c4-1822-4d9d-b51d-42f9f6b5a2a9)

### From one host to a fleet

Suppose your flake exports `nixosConfigurations.web` and you connect with `ssh web`. Here's how you described that target in 0.13.0:

```yaml
fleet:
  flakes:
    infra:
      installables:
        nixosConfigurations:
          web:
            machines:
              web: {}
```

In 0.14.0, the output name doubles as the SSH alias:

```nix
{
  fleet.infra.nixosConfigurations.web = { };
}
```

Now put the same system on three servers. Choose `web-01` to build it and derive each hostname from the machine name:

```nix
{ lib, ... }:
{
  fleet.infra.nixosConfigurations.web = {
    buildOn = "web-01";
    machines = lib.genAttrs [ "web-01" "web-02" "web-03" ] (name: {
      ssh.hostname = "${name}.example.org";
    });
  };
}
```

Panix builds once on `web-01` and deploys the result to all three machines. To add a fourth server, add its name to the list. Reordering the list won't change the [remote builder](https://panix.xyz/configuration/build-modes/).

### Check your fleet before deploying

- **Which machines will receive `web`?** [`panix config eval --tags web`](https://panix.xyz/cli/other-commands/#config-eval) validates the project and shows the selected machines, resolved SSH settings, and builder.
- **What will Nix build?** [`panix eval --tags web`](https://panix.xyz/cli/other-commands/#eval) prints one derivation path for the shared output without building it or contacting the servers.

### Deployment fixes

- On Linux, [SSH reachability checks](https://panix.xyz/guides/ssh-config/#use-an-ssh-alias) can now use systemd-resolved's split DNS to find hosts on private networks.
- If a server disappears from SSH during its first automatic reboot, retrying won't repeat the [NixOS installation](https://panix.xyz/guides/bootstrap/).

### Upgrade checklist

- **Shared settings:** Replace YAML inheritance with shared Nix values. The [configuration model](https://panix.xyz/concepts/configuration-model/) shows which settings belong on an output and which belong on a machine.
- **Scripts and snapshots:** Switch scripts that read configuration from `panix eval` to `panix config eval`. The new JSON uses lower camel case and objects keyed by name. Replay [older snapshots](https://panix.xyz/guides/snapshots/#replaying-a-snapshot) with the version that recorded them.
- **Target selection:** An empty [tag filter](https://panix.xyz/configuration/tag-filtering/) selects all enabled targets. If you use `buildOn`, keep the builder in the selection.
- **SSH aliases:** Without a `User` setting, remote aliases now default to your local username instead of `root`. Verify the resolved user with `panix config eval` before deploying.

New to Panix? Follow the [Quick Start](https://panix.xyz/getting-started/) to deploy your first NixOS configuration.

### Features

- [**breaking**] Migrate Panix configuration from YAML to Nix ([#38](https://github.com/mihakrumpestar/panix/pull/38)) by @mihakrumpestar ([4b24049](https://github.com/mihakrumpestar/panix/commit/4b2404987eac79edfb475f5ebc6e3c8c31fe9bc1))
- Support split DNS via systemd-resolved without CGO by @mihakrumpestar ([bed42c4](https://github.com/mihakrumpestar/panix/commit/bed42c4ab6d46f425fb5ce96374df6ffb201032c))

### Refactor

- [**breaking**] Unify configuration and snapshot schemas and adopt JSON v2 by @mihakrumpestar ([8615a95](https://github.com/mihakrumpestar/panix/commit/8615a9508ba936d12c4c6edd7470cb0191f71150))

## [0.13.0](https://github.com/mihakrumpestar/panix/compare/v0.12.0..v0.13.0) - 2026-12-02

> [!WARNING]
> **0.13.0 is the last release to use YAML-based configuration.** The next release will switch to Nix-based configuration. This will be a major breaking change: existing YAML configs will not work and will have to be migrated.

**Highlights**

- **Per-step command overrides:** Swap in your own tools for builds, closure copies, profile updates, file transfers, and bootstrap. The built-in flag defaults are now listed in the configuration reference and YAML schema.
- **Hardware config without a deploy:** Run `panix hardware-config` to regenerate the hardware config for an installed NixOS machine and save it locally. Use `hardware_config.generate` to choose a different generator or arguments.
- **Progress in console and JSON output:** See each machine's phase, status, elapsed time, and recent command output every 10 seconds by default. Change the interval with `--logging.progress-interval`, or set it to `0s` to disable progress logs.

**Breaking changes in 0.13.0**

- Replace `hardware_config_path` with `hardware_config.path`. The old key is no longer accepted.
- If you override `*_default_flags`, keep the required arguments. Panix no longer appends the profile path, closure, or destination store URL for you. Use `$PANIX_PROFILE_PATH`, `$PANIX_CLOSURE`, or `$PANIX_STORE_URL` where needed. Built-in install and profile commands reject overrides that omit required arguments.

`panix eval` now resolves logging and theme defaults correctly. Workflow logs keep queued machines pending and report the correct final status even for phases that ran no commands. Remote reboots no longer fail just because the target closes the SSH connection before returning an exit status.

### Bug Fixes

- Declare the flag groups eval loads by @mihakrumpestar ([bebad67](https://github.com/mihakrumpestar/panix/commit/bebad675eb90f173e1e37b5cb59ebac98d015843))
- Report commandless phases and queued machines correctly by @mihakrumpestar ([e1988d5](https://github.com/mihakrumpestar/panix/commit/e1988d5b14a1b097bba020d16de3dcecffdba681))

### Features

- [**breaking**] Overridable deploy commands, tag defaults, and hardware-config command by @mihakrumpestar ([294d56a](https://github.com/mihakrumpestar/panix/commit/294d56a12757edefec7b6fe58d14de4fd4909aa2))
- Log periodic workflow progress with per-machine output by @mihakrumpestar ([9b4e99c](https://github.com/mihakrumpestar/panix/commit/9b4e99c2d6643079ee2cf98348549626ef0c456c))

### Miscellaneous

- Remove Ko-fi funding link by @mihakrumpestar ([ccd5521](https://github.com/mihakrumpestar/panix/commit/ccd5521c8588a5e85ceb64d62334cbcea1dabca2))

## [0.12.0](https://github.com/mihakrumpestar/panix/compare/v0.11.0..v0.12.0) - 2026-10-24

The TUI is now fully themeable, and flags resolve consistently:

- 34 embedded themes, each a partial over the full `panix` default. Select with `flags.tui.theme`, `--tui.theme`, or `PANIX_TUI_THEME`, browse live with `ctrl+t`, and add your own in `panix-themes.yml`.
- Glyph widths are measured in the terminal before the first frame, so tables, borders, and spinners align with any font or emoji.
- One precedence everywhere: CLI > `PANIX_*` env > config file > default.

**Breaking:**

- `--output` is now `--output-mode`, and `PANIX_OUTPUT` is now `PANIX_OUTPUT_MODE`.
- `colorscheme` is now `theme`, and the theme schema drops `header.border`, `table.header`, and `table.row_alt`.

**Security and reliability:**

- Private SSH control sockets, with `extra_flags` able to override panix defaults.
- Bootstrap downloads are https-only, and resume is stripped.
- Inspect is required for every phase except Build.
- Command secrets are staged and atomically renamed.
- Token-aware log redaction, SGR-only terminal output, and four-digit octal `permissions`.
- Internal zone markers no longer leak, rollback no longer overwrites activation output, and auto-sized viewports no longer jump while output streams.
- `SECURITY.md` documents vulnerability reporting.

### Bug Fixes

- Never emit internal zone markers to the terminal ([#32](https://github.com/mihakrumpestar/panix/pull/32)) by @mihakrumpestar ([414806c](https://github.com/mihakrumpestar/panix/commit/414806c39076c6779c705bf8c5138dc2aa0a3cd1))
- Unique command xpaths so rollback output doesn't overwrite activation output, fixes #33 by @mihakrumpestar ([4837aec](https://github.com/mihakrumpestar/panix/commit/4837aece035fbdd0d31ad01b136dae567ed8a0d1))
- Tighten SSH, bootstrap, secret, and output handling by @mihakrumpestar ([ed7e164](https://github.com/mihakrumpestar/panix/commit/ed7e164bf0fd55bd40667a0d612f7d23c1be46ee))
- Make pre-commit hook run properly by @mihakrumpestar ([4ae2f87](https://github.com/mihakrumpestar/panix/commit/4ae2f873b39c38879b32f403be824f16b16871f5))

### Features

- Custom themes, measured glyph widths, and standard flag precedence ([#34](https://github.com/mihakrumpestar/panix/pull/34)) by @mihakrumpestar ([0ee6ac9](https://github.com/mihakrumpestar/panix/commit/0ee6ac96ab7575a247734c23a6bd008f3bff494c))
- Make viewport resizing more stable by @mihakrumpestar ([de11fcc](https://github.com/mihakrumpestar/panix/commit/de11fccd6d20fbb6059fc311586073e7571b76c7))

## [0.11.0](https://github.com/mihakrumpestar/panix/compare/v0.10.0..v0.11.0) - 2026-10-08

Targets without Nix now bootstrap: non-NixOS built-in installable types (and custom types via `bootstrap_mode: nix-install | nixos` in `output_types`) get Nix installed automatically during Bootstrap when missing, before Build, Transfer, Secrets, and Activate. No opt-in needed, unlike the NixOS bootstrap; `disable_nix_install` opts out, `force_bootstrap` re-runs. Default is the zero-config Determinate installer (`install --no-confirm`); `bootstrap.nix.url` accepts a local path for offline machines.

New `activation_hooks` attribute: `pre`/`post` command lists at fleet, flake, installable, or machine level, inherited downward. Entries run as `sh -c` on the target, fail fast: a `pre` failure skips activation, a `post` failure fails the phase without auto rollback. Env vars like `PANIX_CLOSURE` are provided, plus the `waitForOnline`/`waitForOffline` keywords.

macOS: the clipboard now uses `pbcopy` instead of falling through to OSC52, Inspect detects the OS family and versions via `sw_vers` instead of the nonexistent `/etc/os-release`, and a NixOS bootstrap against a macOS host fails fast at Inspect.

Along the way:

- disko attrpath now honors `output_type_attr`/`omit_type_from_attr_path`
- the `/mnt` redirect applies only to the NixOS bootstrap, so non-NixOS secrets land on the live root
- `snapshot.dir` is no longer required to exist at config validation (#30)
- docs improvements (beta warning removed, comparison table)
- devbox to devenv migration with Nix store caching and slim per-job CI tool profiles

### Bug Fixes

- Don't require snapshot.dir to exist at config validation, fixes #30 by @mihakrumpestar ([e80414d](https://github.com/mihakrumpestar/panix/commit/e80414d8ae4c7177360ae4fe1782af16a61a0c58))

### Documentation

- Remove beta warning, improve docs navbar by @mihakrumpestar ([a4fcf73](https://github.com/mihakrumpestar/panix/commit/a4fcf738c8e1ab963d08195f1f64fc3674ba4f69))
- Add wire tool to comparison table, improve comparison table by @mihakrumpestar ([4c6863c](https://github.com/mihakrumpestar/panix/commit/4c6863c96a784fbd089f5fd681fda6fc89542cb1))
- Add devenv machines to comparison table by @mihakrumpestar ([e4253b5](https://github.com/mihakrumpestar/panix/commit/e4253b56c1f9d2b0a6ff27f70fce7dcd21c4e1ee))

### Features

- Nix-installer for non-NixOS systems and pre/post activation hooks ([#27](https://github.com/mihakrumpestar/panix/pull/27)) by @mihakrumpestar ([d126577](https://github.com/mihakrumpestar/panix/commit/d1265777b6a36095b1860a88f21a21aeda21e434))

### Build

- Migrate from devbox to devenv, improve ci by @mihakrumpestar ([f7a0bb2](https://github.com/mihakrumpestar/panix/commit/f7a0bb2d96f1f4b7f221d44f14742ec6aefc23ea))

### Misc

- Add work deploy machine to example by @mihakrumpestar ([c7c98ad](https://github.com/mihakrumpestar/panix/commit/c7c98ad2625784b3ae9cb8c8b5badd2fd4cefc97))

## [0.10.0](https://github.com/mihakrumpestar/panix/compare/v0.9.3..v0.10.0) - 2026-09-22

Secrets can now come from a command: the new `command` field runs on the control host and streams its stdout into the destination file, so anything that prints a secret works (`sops --decrypt`, `age`, `pass show`, `op read`) and encrypted material can stay encrypted in the repo until transfer. It combines with `local_path`, exported as `PANIX_SECRET_LOCAL_PATH`, and bootstrap disk encryption keys accept it too. No temporary file is written on either side and the output is never logged; content that already matches is skipped by hash, leaving the file untouched.

Elevation is now a single code path for every installable type. `user` is honored everywhere: a system-level installable with a non-root target user runs through `su -l <user> -c "sudo <cmd>"` (that user needs passwordless sudo), while system-level `user: root` means unset. Misconfigurations fail fast at Inspect instead of hanging on a `su` password prompt. Bootstrap now elevates `nixos-install`, disko and reboot, which previously only worked when the SSH user was root.

`hardware_config_path` is now written locally on the control host and staged with `git add -N` so the flake can see it; machines that need kexec get it generated right after kexec, before disko. SSH arguments are single-quoted, hook commands run via `sh -c`, and the kexec `image` placeholder is now `$PANIX_ARCH` instead of `<arch>`, so explicit `image` values need updating.

**Note:** with `output` unset, non-TTY runs such as pipes and CI now select `console` instead of `tui`.

This release also fixes PTY reads on macOS and BSD, where the final chunk of output was dropped from every PTY-backed command (#15), adds unit and e2e coverage for the new paths, and rebuilds the docs site with generated output-type tables and schema.

### Bug Fixes

- Mac pty EOF, fixes #15 ([#16](https://github.com/mihakrumpestar/panix/pull/16)) by @mihakrumpestar ([13006ef](https://github.com/mihakrumpestar/panix/commit/13006efaddc3ccf831be78d5b3d9073fa78e27f2))

### Features

- Docs refactor and fix their code misalignment ([#20](https://github.com/mihakrumpestar/panix/pull/20)) by @mihakrumpestar ([7d0c24b](https://github.com/mihakrumpestar/panix/commit/7d0c24b65f6ffcd6c8872c7945f711c9df38c891))
- Encrypted secrets at rest with command output ([#21](https://github.com/mihakrumpestar/panix/pull/21)) by @mihakrumpestar ([67efec8](https://github.com/mihakrumpestar/panix/commit/67efec80ef4e66ad53f0a31f35aff4e7ac98cdb3))

### Miscellaneous

- Improve cliff by mihakrumpestar ([542b405](https://github.com/mihakrumpestar/panix/commit/542b405f5911b2b0efca4adb47a3308292c76580))

## [0.9.3](https://github.com/mihakrumpestar/panix/compare/v0.9.2..v0.9.3) - 2026-09-07

Panix can now leave GC roots for built closures: the new `--out-links` flag (or `out_links`/`out_links_dir` in the flags section) creates a symlink per built installable, laid out along the installable xpath as `<out_links_dir>/<flake>/<output_type>/<name>`, so built closures survive garbage collection and are easy to inspect. Bootstrapped installables also get a `-disko` outlink for their disko script. Remote build mode gets no outlinks, since the closure lives on the builder machine's store (#13).

Remote builds are pinned to the installable's first declared machine: build and transfer both target that builder, and the closure is copied from it to the remaining machines. A guard fails the Transfer phase early when no closure was built, e.g. with `--skip-phases=build`.

Environment variables that must reach the final command are now delivered through the command argv (`env KEY=VAL ...`) instead of the process environment, so they survive sudo `env_reset`, `su -l` login resets, and remote SSH shells. The nix pager is also disabled on the PTY, so `nix-env --list-generations` no longer hangs during Inspect (#14).

This release also fixes the eval and template commands (runtime tunables, yaml output, validation), adds unit tests, and cleans up CI and flake.nix.

### Bug Fixes

- Pin remote builds to first machine, fix eval/template bugs, add transfer guard, tests, docs by @mihakrumpestar ([ef14fde](https://github.com/mihakrumpestar/panix/commit/ef14fdeb5465011b5c8f1e2a006b4668aeced244))
- Disable nix pager on PTY and deliver env through argv, fixes #14 by @mihakrumpestar ([bbcef7e](https://github.com/mihakrumpestar/panix/commit/bbcef7eafd05bb144e3eb3061717b5adbac66728))
- Unit test coverage by @mihakrumpestar ([18ae371](https://github.com/mihakrumpestar/panix/commit/18ae371a98abf2e7bbed8db0da2bf0082de9fc5b))

### Features

- Add build out-links, solves #13 by @mihakrumpestar ([3c4374f](https://github.com/mihakrumpestar/panix/commit/3c4374f7dcc945ad6da82e21f885eea65ce1a849))

### Miscellaneous

- Update CI by @mihakrumpestar ([e0eef92](https://github.com/mihakrumpestar/panix/commit/e0eef92c67c49954bd1083c37a139650fd0f74f0))
- Clean flake.nix, remove outdated numtide/clean-git-action by @mihakrumpestar ([9261eb1](https://github.com/mihakrumpestar/panix/commit/9261eb125914d17726ae15f9d0a7bd4acc49bcd5))
- Remove PTY regression test and revert CI nix install by @mihakrumpestar ([95c6c49](https://github.com/mihakrumpestar/panix/commit/95c6c49d1d39ecfee9d428636510170b93a64be0))

## [0.9.2](https://github.com/mihakrumpestar/panix/compare/v0.9.1..v0.9.2) - 2026-08-17

Panix can now automatically recover failed deploys: the new `auto_rollback` attribute (opt-in, settable at fleet, flake, installable, or machine level and inherited downward) reverts machines to the pre-deploy generation captured during the Inspect phase when activation fails.

The rollback is shown in build logs as an explicit step, and the deploy still reports the original activation failure so a rolled-back deploy never looks successful.

This release also drops the pond and uniseg dependencies for a smaller binary, improves SSH error handling, and adds an optional Cachix cache.

The nix build path is fixed as well (version parsing and linking).

### Bug Fixes

- Strip trailing newline from version in nix build by @mihakrumpestar ([1b069aa](https://github.com/mihakrumpestar/panix/commit/1b069aa34069616c323f4c4542fed6d352d7bab8))
- Add back linking for nix build by @mihakrumpestar ([ab643e9](https://github.com/mihakrumpestar/panix/commit/ab643e92734a4a354ec50db35e0b8fa409b889c3))

### Features

- Add auto-rollback by @mihakrumpestar ([78c7567](https://github.com/mihakrumpestar/panix/commit/78c75670f5c6d0decafaf5f17be73676570a792a))

### Refactor

- Drop pond and uniseg deps (decrease binary size), forbid fmt.Errorf by @mihakrumpestar ([2a45b8f](https://github.com/mihakrumpestar/panix/commit/2a45b8f60b3ff215dc9d4ad3dd3dfa38a47c4724))

### Misc

- Update assets and docs, improve SSH error handling, add optional cachix cache by @mihakrumpestar ([efcefc0](https://github.com/mihakrumpestar/panix/commit/efcefc0b808b9d9dc9872cfafb98a3d8a33bd469))

## [0.9.1](https://github.com/mihakrumpestar/panix/compare/v0.9.0..v0.9.1) - 2026-08-14

Panix now supports **custom output types**: declare any flake output under the top-level `output_types` section with custom build and activation semantics. `output_type_attr` overrides the flake attribute used in the attrpath (per type or per installable), and a built-in `maidConfigurations` preset handles nix-maid bundles out of the box. This release also adds shell completions that activate automatically in Nix environments, fixes Lix profile installs (#12), improves TUI navigation and quit behavior, and repositions Panix as a Universal Nix Deployment Orchestrator.

**Note:** `--no-update-lock-file` is no longer included in default build flags; builds will now update the lock file by default.

### Bug Fixes

- Include header in Github release by @mihakrumpestar ([a49893c](https://github.com/mihakrumpestar/panix/commit/a49893cedf01b19374798c04c8ccfd4a44f4c8be))
- Packages installables with E2E tests by @mihakrumpestar ([c50512b](https://github.com/mihakrumpestar/panix/commit/c50512b25589bcc30a8682f543d688a75e1bc556))
- Toggle selection on re-click and fix navigation bounce between stats table and phase flow by @mihakrumpestar ([693dfc8](https://github.com/mihakrumpestar/panix/commit/693dfc8b4a157230f4968b98265d8b933df6d310))
- Replace goreportcard badge by @mihakrumpestar ([d43d557](https://github.com/mihakrumpestar/panix/commit/d43d557b28a5d1f078f474ed1029cb4c751895c5))
- Lix workaround for profile install, fixes #12 by @mihakrumpestar ([a1bd393](https://github.com/mihakrumpestar/panix/commit/a1bd3937dbd86b88f6228cf22680191906836661))

### Documentation

- Reposition as Universal Nix Deployment Orchestrator by @mihakrumpestar ([a402222](https://github.com/mihakrumpestar/panix/commit/a402222da01f833f2bacf2dd436cdd2314512561))

### Features

- Add shell completion by @mihakrumpestar ([1b97e84](https://github.com/mihakrumpestar/panix/commit/1b97e840cc9955e1903a08db69ad2ec68a0aac75))
- Update docs for explaining local_machine_hostname flag by @mihakrumpestar ([855515c](https://github.com/mihakrumpestar/panix/commit/855515c595629c2c3fc1aabfc2d1ecdb2fe2abc4))
- Improve Template Engine docs by @mihakrumpestar ([323a8f8](https://github.com/mihakrumpestar/panix/commit/323a8f82a58c1347afc4cc45a4bd54ac2f2d9509))
- Improve shell completions, now they work automatically in Nix environments by @mihakrumpestar ([89ad2bb](https://github.com/mihakrumpestar/panix/commit/89ad2bb45b66259451632e863a48a9fc52efc656))
- Remove --no-update-lock-file from default build flags by @mihakrumpestar ([5bc7d4a](https://github.com/mihakrumpestar/panix/commit/5bc7d4ad3e7decd24088a8179e26436b5eb9d758))
- Custom output types by @mihakrumpestar ([61aa8eb](https://github.com/mihakrumpestar/panix/commit/61aa8eb0a3899a14a1cabb1b5c6e8ac69a8fb887))
- Improve quit-ing TUI experiance, new color for output type in TUI by @mihakrumpestar ([888c3dc](https://github.com/mihakrumpestar/panix/commit/888c3dc8f2918b1fe7d35be0a6c9fed1b7314fd3))

### Miscellaneous

- Update deps by @mihakrumpestar ([57b0ae5](https://github.com/mihakrumpestar/panix/commit/57b0ae5f7b82cfd3bd2eb127eb4630f35eb6d6ab))
- Update Go to 1.26.5 by @mihakrumpestar ([d12f39f](https://github.com/mihakrumpestar/panix/commit/d12f39fde2365079473e026a73b8fbbf2b77e347))
- Add ctrl+q to docs by @mihakrumpestar ([eee00db](https://github.com/mihakrumpestar/panix/commit/eee00db0116641d633249bd5e34c4a35a1479dac))

## [0.9.0](https://github.com/mihakrumpestar/panix/compare/v0.8.1..v0.9.0) - 2026-08-05

Panix is now a general installable deployment orchestrator. Installables are no longer limited to NixOS profiles; any installable type with an activation mode can be deployed. Default options and flags are overridable, and nix options can be set via environment variables.

**Breaking:** the config schema for installables has changed. Existing configs need to be updated to the new installable-based format.

Migration: rename `configurations` to `installables` and nest your output type (e.g. `nixosConfigurations`) as a key under it:

Before:
```yaml
fleet:
  flakes:
    my-infra:
      configurations:
        workstation:
          machines:
            workstation:
```

After:
```yaml
fleet:
  flakes:
    my-infra:
      installables:
        nixosConfigurations:
          workstation:
            machines:
              workstation:
```

### Bug Fixes

- Update fullscrean viewport by @mihakrumpestar ([9a209c7](https://github.com/mihakrumpestar/panix/commit/9a209c7cd30715cbfb881e831aa30e4173bde303))

### Features

- Make Panix a general installable deployment orchestrator ([#11](https://github.com/mihakrumpestar/panix/pull/11)) by @mihakrumpestar ([9bc070a](https://github.com/mihakrumpestar/panix/commit/9bc070a152941d332ef6a1512859356c68dde002))

### Miscellaneous

- Small Taskfile and docs reverts by @mihakrumpestar ([cd21519](https://github.com/mihakrumpestar/panix/commit/cd21519fd97a8e3072097d551623d9ffdedf0966))

## [0.8.1](https://github.com/mihakrumpestar/panix/compare/v0.8.0..v0.8.1) - 2026-07-08

### Bug Fixes

- Make kexec properly use default port 22 by @mihakrumpestar ([02a0922](https://github.com/mihakrumpestar/panix/commit/02a092240903a3df7846db2ae69b7d0f469a80b9))

### Features

- Improve e2e benchmarks and update go benchmarks, update docs by @mihakrumpestar ([7b1c022](https://github.com/mihakrumpestar/panix/commit/7b1c02259ae0e4419a09ce7f99936d11ca04cc6e))
- Improve snapshot json entities ordering, improve docs by @mihakrumpestar ([981407b](https://github.com/mihakrumpestar/panix/commit/981407b9eeeceaf6febdeb605ff1868e43524fb2))
- Add limit to scrollback max lines, fixes #10 by @mihakrumpestar ([98c721b](https://github.com/mihakrumpestar/panix/commit/98c721b7009b64d77a9e6c5640f00175a0778cd4))

### Miscellaneous

- Simplify bench_graph output by @mihakrumpestar ([d322285](https://github.com/mihakrumpestar/panix/commit/d32228511f6a8e2318039cff44d5024d8392551f))

## [0.8.0](https://github.com/mihakrumpestar/panix/compare/v0.7.1..v0.8.0) - 2026-06-23

### Bug Fixes

- (pty) Handle split ANSI escapes and cursor flag leaks in terminal output processor; feat: added --keep-going to base args of nix build by @mihakrumpestar ([bba2a67](https://github.com/mihakrumpestar/panix/commit/bba2a671c50fdbc13ff3cd8b15a6e30ac52279cc))
- Nix build, e2e test bench, readme by @mihakrumpestar ([f0ba28e](https://github.com/mihakrumpestar/panix/commit/f0ba28ea50890e8636afc9dfbff53d6f3b053bfd))

### Features

- Small optimizations in TUI  ([#9](https://github.com/mihakrumpestar/panix/pull/9)) by @mihakrumpestar ([fde5446](https://github.com/mihakrumpestar/panix/commit/fde54467ec7219bdedb2e5dd2f5a9323f50c82bd))

### Testing

- Make e2e test more deterministic (using local binary cache); chore: split go.mod for e2e tests and main by @mihakrumpestar ([9c0d7cd](https://github.com/mihakrumpestar/panix/commit/9c0d7cdcb1020682d0a8d8ea107a173b408480df))

## [0.7.1](https://github.com/mihakrumpestar/panix/compare/v0.7.0..v0.7.1) - 2026-06-03

### Bug Fixes

- Fix cliff config by @mihakrumpestar ([c018b3c](https://github.com/mihakrumpestar/panix/commit/c018b3c6bbbd5c823a05c07efda832d2d5b2916b))
- Improve panix config example, fix Viewport race condition, make NixConfig be properly initialized, merged and referenced in readme by @mihakrumpestar ([5f1a993](https://github.com/mihakrumpestar/panix/commit/5f1a993b990a205b07f53ef39020a831f791720a))
- Make commands string be marshalled on snapshot by @mihakrumpestar ([d74ced8](https://github.com/mihakrumpestar/panix/commit/d74ced8dc4dd00a0d56bac87a7529ec7593e7d55))
- Port in Lix store path fix, feat: add nix version to snapshots and config by @mihakrumpestar ([59395c4](https://github.com/mihakrumpestar/panix/commit/59395c4bebcd696c27355b170f024b215c2cae1d))

### Documentation

- Replace tui.png by @mihakrumpestar ([1e64964](https://github.com/mihakrumpestar/panix/commit/1e6496456bd723f8195de9f7c70ddc646859ac78))
- Migrated from readme to wiki by @mihakrumpestar ([e034fd4](https://github.com/mihakrumpestar/panix/commit/e034fd42289b57b0dc8b62f37bb6365aae03d22c))

## [0.7.0](https://github.com/mihakrumpestar/panix/compare/v0.6.0..v0.7.0) - 2026-05-22

### Bug Fixes

- Restore live flag in StartTimer so elapsed time updates after retry by @mihakrumpestar ([6d3c317](https://github.com/mihakrumpestar/panix/commit/6d3c317536df23ad4f2c7a8ce31b90a0d82c69fb))
- Build command by @mihakrumpestar ([89f2caf](https://github.com/mihakrumpestar/panix/commit/89f2caf41406577e78e677593472216c13defa62))
- Seperate eval-cache path to prevent SQlite busy warnings, switch build to --print-out-paths from --json by @mihakrumpestar ([b45c50e](https://github.com/mihakrumpestar/panix/commit/b45c50e416f2629d515d133032a9d0e7bc6edab5))
- Slight changes to benchmarks, no change in results by @mihakrumpestar ([b42235a](https://github.com/mihakrumpestar/panix/commit/b42235a8f715ccf10f309b0aead5a4bdb0b3cfba))
- Make SSH config read only machines left after filtering, fix SSH target resolution by @mihakrumpestar ([7ef8f3d](https://github.com/mihakrumpestar/panix/commit/7ef8f3d111b18231f1aa393eb02dde2f43d21955))
- Prevent overwriting shared memory buffer of viewport in build_logs by @mihakrumpestar ([8328c61](https://github.com/mihakrumpestar/panix/commit/8328c61e789d702d6fe815ee656f49439031d3f7))
- Proper len for prev fix by @mihakrumpestar ([69c8c34](https://github.com/mihakrumpestar/panix/commit/69c8c34b8ae87da03e6015ea03468d60ae73ac1b))
- Prevent SSH config errors on non-existant SSH config by @mihakrumpestar ([36bc366](https://github.com/mihakrumpestar/panix/commit/36bc366c91a517b489f444d94c275b4502832ed6))
- Fix all linter errors, use testify for all tests by @mihakrumpestar ([c92c1b6](https://github.com/mihakrumpestar/panix/commit/c92c1b673464ac2675a15f43cfc9dc0dbafbdbe6))

### Documentation

- Add diagrams to readme by @mihakrumpestar ([1cc7c25](https://github.com/mihakrumpestar/panix/commit/1cc7c256372dc630e180a475fe1d21babe7242d6))

### Features

- Remote builds, custom build TUI library (zeroterm), benchmarks, e2e tests, fixes  by @mihakrumpestar ([1727919](https://github.com/mihakrumpestar/panix/commit/172791901dac1f9ec28772b508709ab8c726c31d))
- Make flake URL accept uri|dir and make it optional, with default being '.' by @mihakrumpestar ([3ff73d3](https://github.com/mihakrumpestar/panix/commit/3ff73d357d67e6c2a6152f049fb157f2c0c9dc79))
- Improve workflow code by @mihakrumpestar ([7f1b5b5](https://github.com/mihakrumpestar/panix/commit/7f1b5b5ac730720433da19a4620c6d6d27954aa2))

### Miscellaneous

- Update deps by @mihakrumpestar ([11e16a8](https://github.com/mihakrumpestar/panix/commit/11e16a8c38f75e70b47a27fdc29342381a6f685d))
- Verify e2e tests by @mihakrumpestar ([ea76434](https://github.com/mihakrumpestar/panix/commit/ea76434d164df787a653f4c14b40fa7fc23f8c5b))

## [0.6.0](https://github.com/mihakrumpestar/panix/compare/v0.5.0..v0.6.0) - 2026-04-25

### Bug Fixes

- Properly format merge commits in changelog by @mihakrumpestar ([df3b31b](https://github.com/mihakrumpestar/panix/commit/df3b31b665d5e175f0941bb222a0e14ef54763ad))
- Fix description, license and maintainer in flake by @mihakrumpestar ([6014f9a](https://github.com/mihakrumpestar/panix/commit/6014f9ae6d3e857b6e9d1fcf32c257d7a1988ed5))
- Security: make kexec ssh use StrictKeyChecking and DisableAutoAddHostKey from parent instead of hardcoding them by @mihakrumpestar ([aef468b](https://github.com/mihakrumpestar/panix/commit/aef468bc4f6700452ae6f73b091b78bb09f5d0d0))
- Security: make KnownHostsFile customizable and enable strict key checking by @mihakrumpestar ([e4f7e85](https://github.com/mihakrumpestar/panix/commit/e4f7e8523a6cda571948cd0941886915c42d1374))

### Documentation

- Segment features and add internal/pkg readme by @mihakrumpestar ([885db2b](https://github.com/mihakrumpestar/panix/commit/885db2bd4e03cebf7cef31aa6df1b23572e5dad0))
- Make slogan consistent by @mihakrumpestar ([2aed414](https://github.com/mihakrumpestar/panix/commit/2aed414baf4bd14686eaed92715c344cd5b5b0d7))

### Features

- Add first tests by @mihakrumpestar ([ea20885](https://github.com/mihakrumpestar/panix/commit/ea20885648fb70570b5e3997929d935d68bd5c1f))
- Add new eval command, rename previous eval to template; extract commands into standalone/workflow packages; add validation subsystem for paths by @mihakrumpestar ([315ea1e](https://github.com/mihakrumpestar/panix/commit/315ea1e0ff48979a08dd5b6091fb5beefa976fd9))
- Add e2e tests by @mihakrumpestar ([4fc50b9](https://github.com/mihakrumpestar/panix/commit/4fc50b9008b21f49174befe3332251dfa1bb1559))
- Autogenerate loc badge by @mihakrumpestar ([a3c620b](https://github.com/mihakrumpestar/panix/commit/a3c620bf20b9056afcae00714a0321134e1c638d))

### Miscellaneous

- Update demo gif by @mihakrumpestar ([23b35a7](https://github.com/mihakrumpestar/panix/commit/23b35a7779dcea6ad12f42ecf15dce103864ef40))
- Update readme for prev commit by @mihakrumpestar ([2439d1e](https://github.com/mihakrumpestar/panix/commit/2439d1e7e689bad287a1e422b5ddc5437d4d9592))

## [0.5.0](https://github.com/mihakrumpestar/panix/compare/v0.4.0..v0.5.0) - 2026-04-19

### Bug Fixes

- Make main viewport not follow bottom by @mihakrumpestar ([ed98e61](https://github.com/mihakrumpestar/panix/commit/ed98e61b81fec1698993d28150706e3cd2c06b99))

### Features

- Snapshot feature refactor  by @mihakrumpestar ([08dce8c](https://github.com/mihakrumpestar/panix/commit/08dce8c9cffdda7ccf736263520111d82351a24a))
- Improve cache for command output, improve/update readme by @mihakrumpestar ([553bf28](https://github.com/mihakrumpestar/panix/commit/553bf28dc7677c02677a43d38afc7d4a42e0cbba))

## [0.4.0](https://github.com/mihakrumpestar/panix/compare/v0.3.0..v0.4.0) - 2026-04-09

### Bug Fixes

- Make rollback generation number an attribute instead of arg, since -1 gets detected as flag instead of value by @mihakrumpestar ([212c93b](https://github.com/mihakrumpestar/panix/commit/212c93b3adc407792d487016382855079c1b6d0f))

### Features

- Add alternative rendering modes besides TUI: console and json by @mihakrumpestar ([b0d8277](https://github.com/mihakrumpestar/panix/commit/b0d82774b1c37e97c9927d927aff4300588b7f30))
- Rename config element: root -> fleet by @mihakrumpestar ([247e8d3](https://github.com/mihakrumpestar/panix/commit/247e8d3bc9a04ce24b08e264bcf671db133ea389))
- Add init command, fix: rename references root -> fleet, chore: improve some readme sections by @mihakrumpestar ([001ffd1](https://github.com/mihakrumpestar/panix/commit/001ffd13e1afabffb0a47d3a35e882bae6781f0a))

## [0.3.0](https://github.com/mihakrumpestar/panix/compare/v0.2.0..v0.3.0) - 2026-04-07

### Bug Fixes

- Deploy command workflow description by @mihakrumpestar ([ccc9d74](https://github.com/mihakrumpestar/panix/commit/ccc9d74508a7cda5633ae1fe033cf5e5297a8f2d))
- Make Running color scheme more visible, make rollback standalone phase work by @mihakrumpestar ([fe85825](https://github.com/mihakrumpestar/panix/commit/fe858259b21ee8eb3fa992fe29a296f7fb9c7096))
- Proper global and subcommand flag separation by @mihakrumpestar ([f70d4f1](https://github.com/mihakrumpestar/panix/commit/f70d4f1f411899334d10c283baf8eb73bef4ea2e))
- Add gh check to release by @mihakrumpestar ([5996f6f](https://github.com/mihakrumpestar/panix/commit/5996f6f0a33585c15308251b35d4dd3b7594f94d))

### Documentation

- Improve docs by @mihakrumpestar ([0d133d0](https://github.com/mihakrumpestar/panix/commit/0d133d08fa4b46455bb5bdc03d8946e0ca9d1706))

### Features

- Added Golang template engine support, fix: golangci-lint, feat: improve CI workflow by @mihakrumpestar ([9e1b201](https://github.com/mihakrumpestar/panix/commit/9e1b20124aee2e5103094f6b18eb5ed6594d9267))
- Added support for references in yaml schema by @mihakrumpestar ([295ae16](https://github.com/mihakrumpestar/panix/commit/295ae16d0d4d17da737551442b0a86f2d02a5a22))
- Removed Bootstrap.DisableAuto flag, made SSH configs deterministic by @mihakrumpestar ([fc186f9](https://github.com/mihakrumpestar/panix/commit/fc186f97dedaad28b73a0b83feeb68321f18a658))
- Filter out unused phases (bootstrap, secrets) that are optional, chore: split loader into more smaller files by @mihakrumpestar ([cae23b6](https://github.com/mihakrumpestar/panix/commit/cae23b6382b02570be0c093af3d162f2e93c87d4))

### Miscellaneous

- Update deps, fix PhaseStateActive colors by @mihakrumpestar ([b9a77fd](https://github.com/mihakrumpestar/panix/commit/b9a77fdc215bd1c614b13f1420a840f6e4677db3))
- Updated demo by @mihakrumpestar ([b6294be](https://github.com/mihakrumpestar/panix/commit/b6294bed71453065adaf8867ebd3826eea15e5d2))
- Some testing with alternative builder by @mihakrumpestar ([f9f2115](https://github.com/mihakrumpestar/panix/commit/f9f21158a71792e5c9dbefb5e3e28e05ddc7a872))

## [0.2.0](https://github.com/mihakrumpestar/panix/compare/v0.1.3..v0.2.0) - 2026-03-31

### Bug Fixes

- Skip version bump commit from release logs by @mihakrumpestar ([c03cfaa](https://github.com/mihakrumpestar/panix/commit/c03cfaacedf05d4bc9fd7fc8ef5cd7bc8f58b62c))
- Make WaitForReconnect properly wait with WaitForReconnectCheckInterval by @mihakrumpestar ([9bc4f97](https://github.com/mihakrumpestar/panix/commit/9bc4f9736ede9235d9edae03b8399e77b9c94489))
- PhasesInOrder now does not contain rollback, correctly handle skipped phases by @mihakrumpestar ([cb7de7e](https://github.com/mihakrumpestar/panix/commit/cb7de7e2416b7483401e11a1817b5bfdd0e3ed69))

### Features

- Added more feature docs, kexec ssh port option and switching by @mihakrumpestar ([b2b02e9](https://github.com/mihakrumpestar/panix/commit/b2b02e9a8fa17dd7d091af9cc105ae15f4c5baf6))
- Improve pre-commit and generate workflows by @mihakrumpestar ([403a179](https://github.com/mihakrumpestar/panix/commit/403a17940fc50b214402f5d2c82e2f5ad58c0f18))
- Remove explicit bootstrap phase by @mihakrumpestar ([3a786cc](https://github.com/mihakrumpestar/panix/commit/3a786cca86d7d68a6ae57c07ec9369d634bdffc7))
- Make timout per command instead of per workflow by @mihakrumpestar ([6eac5e6](https://github.com/mihakrumpestar/panix/commit/6eac5e66ab2bbd4c9bfe078779266da6a71f7da3))
- Added more activation modes by @mihakrumpestar ([29247de](https://github.com/mihakrumpestar/panix/commit/29247de7bde86d29c769b0a0241c8819a6af1e5f))
- Added rollback command by @mihakrumpestar ([fbb46e6](https://github.com/mihakrumpestar/panix/commit/fbb46e6a5e9d3c4ae78bb1f5eae8d0dae05b0fd2))
- Added configuration options to specify nix command flags by @mihakrumpestar ([1e9832b](https://github.com/mihakrumpestar/panix/commit/1e9832bc57afdd3d88a11c51311013f73ea12a4b))

## [0.1.3](https://github.com/mihakrumpestar/panix/compare/v0.1.2..v0.1.3) - 2026-03-24

### Bug Fixes

- Allow nix experimental commands to run anywhere by enabling experimental features by @mihakrumpestar ([9ce7f07](https://github.com/mihakrumpestar/panix/commit/9ce7f079531e4cbd6e850ddebb0b7cc6eaaa50b8))
- Scrollbar to use wrapped content height, add missing zone marker for fullscreen viewport focus, remove fixed width of 3 for stats table symbol by @mihakrumpestar ([43187bb](https://github.com/mihakrumpestar/panix/commit/43187bba5e2b537c76a012ce2a54bb648f64196a))
- Revert phase status status icon back to fixed width by @mihakrumpestar ([8299f53](https://github.com/mihakrumpestar/panix/commit/8299f5353bfcc4fa43a88310fc23cc3dd34640be))

### Documentation

- Add new way of funding/sponsoring by @mihakrumpestar ([ae52b21](https://github.com/mihakrumpestar/panix/commit/ae52b21c6361ada515e7a47e32b7ebc9b78330f7))
- Add a detailed explanation of Secrets phase by @mihakrumpestar ([8bbe48a](https://github.com/mihakrumpestar/panix/commit/8bbe48a8921294c1d9deb22001265f596017655e))

### Miscellaneous

- Update deps by @mihakrumpestar ([f3d166d](https://github.com/mihakrumpestar/panix/commit/f3d166da45c1967938ef481da7598929c81620af))
- Update golang to 1.26.1, update flake nixpkgs, fix minor golangci issues by @mihakrumpestar ([935f86f](https://github.com/mihakrumpestar/panix/commit/935f86f830cc5a91b681bee8f16d6d54620a6487))

## [0.1.2](https://github.com/mihakrumpestar/panix/compare/v0.1.1..v0.1.2) - 2026-03-12

### Bug Fixes

- Add space before commit and PR links by @mihakrumpestar ([70a007e](https://github.com/mihakrumpestar/panix/commit/70a007ea348b237f7a84cfaa3f6688ca3226b1b3))
- Make remote SSH terminal not to allocate PTY which may cause Kexec to fail by @mihakrumpestar ([2679a70](https://github.com/mihakrumpestar/panix/commit/2679a7010e8c564ccc7cab4b507dff9661a3b02e))
- Revert back to full whitespace trim for command outputs by @mihakrumpestar ([0175378](https://github.com/mihakrumpestar/panix/commit/0175378973095b9765d6008ef1c31aeeb23cfa00))

### Documentation

- Add version badge by @mihakrumpestar ([893f3e0](https://github.com/mihakrumpestar/panix/commit/893f3e0821f242c3b61ce256b698a2d3ea22022c))
- Add more README badges by @mihakrumpestar ([410fcb5](https://github.com/mihakrumpestar/panix/commit/410fcb5eeb165777d1206990562b491afda2bcb9))
- Improve README, remove funding (since it has not yet been set up) by @mihakrumpestar ([482528a](https://github.com/mihakrumpestar/panix/commit/482528a35497f83142336b076acc63a87ef854be))
- Add bootstrap with kexec demo video by @mihakrumpestar ([f529f7c](https://github.com/mihakrumpestar/panix/commit/f529f7c999e0de80deeed1d6bcc2c47549601b0a))
- Fix kexec demo by @mihakrumpestar ([88ce4ff](https://github.com/mihakrumpestar/panix/commit/88ce4ff00a3286ec8c3924fd1af2c185322fd6d3))
- Fix kexec demo 2 by @mihakrumpestar ([7115a37](https://github.com/mihakrumpestar/panix/commit/7115a3788c2a6423733526d96335f9e05c1a10fa))
- Fix kexec demo 3 by @mihakrumpestar ([37636fa](https://github.com/mihakrumpestar/panix/commit/37636faaefe9bdabd2dfa5f3ce3280c7d605adaf))
- Update ffmpeg commands by @mihakrumpestar ([ee39500](https://github.com/mihakrumpestar/panix/commit/ee395009b7813c2ecfb011e69d20e16f2182936f))

### Features

- Add force_bootstrap and force_bootstrap_kexec options by @mihakrumpestar ([3c35b11](https://github.com/mihakrumpestar/panix/commit/3c35b11d5ea965f2242a618cd9305607b20f58cf))

### Miscellaneous

- Add new demo video and pic by @mihakrumpestar ([aeee087](https://github.com/mihakrumpestar/panix/commit/aeee0870c076dff00841ce459ce238e19e33c98b))

## [0.1.1](https://github.com/mihakrumpestar/panix/compare/v0.1.0..v0.1.1) - 2026-03-10

### Bug Fixes

- Make Cliff add links to commits and PRs by @mihakrumpestar ([24c14e7](https://github.com/mihakrumpestar/panix/commit/24c14e73d74d7d62ebeff1b56eddeba52d19949e))

## [0.1.0](https://github.com/mihakrumpestar/panix/compare/v0.0.3..v0.1.0) - 2026-03-10

### Bug Fixes

- Add missing permissions to secrets struct, fix: make secrets transefer not use SSH, fix: task release to go generate after new version is written instead of later by @mihakrumpestar ([3e5e7f5](https://github.com/mihakrumpestar/panix/commit/3e5e7f52c23933badebbca18c02723135090b642))
- Add context cancellation in PTY loop, make ActiveSSH thread-safe with atomic pointer, optimize slice appends and xpath building, and stream config loading by @mihakrumpestar ([6cef38c](https://github.com/mihakrumpestar/panix/commit/6cef38c9f8ef753f77a60bd9cae4db793dbea55d))
- Move animation state to PhaseStatus with atomic fields, limit worker pool to 1000 goroutines, and optimize string concatenation with strings.Builder by @mihakrumpestar ([5c191a2](https://github.com/mihakrumpestar/panix/commit/5c191a22fc43143b482297d544794c0f356aaf3a))
- Improve error handling with proper wrapping, context, and panic messages by @mihakrumpestar ([398e49c](https://github.com/mihakrumpestar/panix/commit/398e49c3d53c71cf73f0b69810a4a8c43ffe49db))
- Resource leaks, race conditions, and improve error handling by @mihakrumpestar ([02f5185](https://github.com/mihakrumpestar/panix/commit/02f51855fa258686b80a0589d9f178099b8cae97))
- Connection leak, infinite loop on shutdown, add bounds checks, and use type-safe omap by @mihakrumpestar ([13d5236](https://github.com/mihakrumpestar/panix/commit/13d52362a59ad8a670b30b917749053c07225694))
- Correct MachineCount to return count instead of last index, pass kexec-extra-flags as separate arguments to exec.Command, security: validate URLs have http/https scheme and host, fix: close CPU profile file after stopping profiler, refactor: remove unused Pty field from CommandLog by @mihakrumpestar ([7e34582](https://github.com/mihakrumpestar/panix/commit/7e34582df202deb9767f609ed32c4c7431e98665))
- Make command error be a viewport so it wraps if over-width by @mihakrumpestar ([4a3d80a](https://github.com/mihakrumpestar/panix/commit/4a3d80a643805589b9623207f0b6d2b650b8f459))
- Build logs right timers indentation and don't repeat machine labels by @mihakrumpestar ([07edc1d](https://github.com/mihakrumpestar/panix/commit/07edc1d9c12692a7c4dccc6dff24018809fc0eae))
- Filter out json output for drv paths from being rendered in build logs by @mihakrumpestar ([0cbe75e](https://github.com/mihakrumpestar/panix/commit/0cbe75e1d1db818519135d30e4519c481c29b941))
- Release in Taskfile by @mihakrumpestar ([870ffe4](https://github.com/mihakrumpestar/panix/commit/870ffe4dc26cd2aff51cb4fd766ffd145132ee12))

### Documentation

- Add DiskEncryptionKeys description in schema by @mihakrumpestar ([005d666](https://github.com/mihakrumpestar/panix/commit/005d666321d9a52c25680622ae6d19915b9f809c))
- Update docs by @mihakrumpestar ([444d164](https://github.com/mihakrumpestar/panix/commit/444d164ba1726752ec89519e70b81e0151f9d4ab))

### Features

- Add bootstrap SSH, post-bootstrap hooks, and rename SSH options, fix: copy to clipboard now copys entire content, not just the visible part of viewport by @mihakrumpestar ([c1539f6](https://github.com/mihakrumpestar/panix/commit/c1539f60cf33ac1ee7f44f4947787a30a6bae442))
- Make kexec part of bootstrap process instead of inspect by @mihakrumpestar ([9b8aa07](https://github.com/mihakrumpestar/panix/commit/9b8aa073af41af071c95a055d1b93ce17ebdd407))
- Migrate to bubbletea v2 and lipgloss v2: update View() to return tea.View, replace KeyMsg/MouseMsg with v2 types, change viewport fields to methods by @mihakrumpestar ([c6afeec](https://github.com/mihakrumpestar/panix/commit/c6afeec33a165fc55fab9d1c3b260b9ca0f21601))
- Add golangci by @mihakrumpestar ([f67c1f1](https://github.com/mihakrumpestar/panix/commit/f67c1f1528b4d0b287b9ad2c40b8b49e4a4b41f7))

### Miscellaneous

- Golangci wsl by @mihakrumpestar ([b2f5396](https://github.com/mihakrumpestar/panix/commit/b2f5396e77fa940f7ad129774bbeb02381addc8b))
- Golangci wrapcheck by @mihakrumpestar ([73e5033](https://github.com/mihakrumpestar/panix/commit/73e5033b064500366252395e25a12208c6e42b31))
- Golangci varnamelen by @mihakrumpestar ([eb55890](https://github.com/mihakrumpestar/panix/commit/eb558901a12c3641800e0f3b4150b9a240f8a833))
- Golangci staticcheck by @mihakrumpestar ([99be866](https://github.com/mihakrumpestar/panix/commit/99be8668bb5a059a2119a53c55fbb948092c9453))
- Golangci perfsprint by @mihakrumpestar ([709eaa7](https://github.com/mihakrumpestar/panix/commit/709eaa7974d8590e8bee413b081a4c7a4cdd7ba8))
- Golangci nlreturn by @mihakrumpestar ([558d2a6](https://github.com/mihakrumpestar/panix/commit/558d2a6fdd4a71dd878a78e94553742b644c1f04))
- Golangci nilaway by @mihakrumpestar ([e1abb5d](https://github.com/mihakrumpestar/panix/commit/e1abb5dcee8f7b5a4ab6245bc8e82e1bf4647e37))
- Golangci nestif by @mihakrumpestar ([f98eaab](https://github.com/mihakrumpestar/panix/commit/f98eaab972cbc70ba076e72a6bded67914260748))
- Golangci mnd by @mihakrumpestar ([17ccbcd](https://github.com/mihakrumpestar/panix/commit/17ccbcdd01c00746c8e51f28ffc3d08ace073f82))
- Golangci lll by @mihakrumpestar ([a71b039](https://github.com/mihakrumpestar/panix/commit/a71b0391af5d51f139d258fbc9244418d5c6e2a8))
- Golangci intrange by @mihakrumpestar ([2b6b58a](https://github.com/mihakrumpestar/panix/commit/2b6b58a07f84133e486730cb95a887c282461175))
- Golangci gosec by @mihakrumpestar ([d027b80](https://github.com/mihakrumpestar/panix/commit/d027b80971177cf976a109ea8d4bea3e7a8365e3))
- Golangci godot by @mihakrumpestar ([4f33b19](https://github.com/mihakrumpestar/panix/commit/4f33b19b1652d058c64d1da27d1d506315fb73a6))
- Golangci gocritic by @mihakrumpestar ([933c19f](https://github.com/mihakrumpestar/panix/commit/933c19f80c4d7c6297e94fe4d51178f855e98def))
- Golangci gocognit by @mihakrumpestar ([3341a93](https://github.com/mihakrumpestar/panix/commit/3341a93dec010d38dd12a93e7c460b2d6abe13d4))
- Golangci varnamelen by @mihakrumpestar ([4a79eab](https://github.com/mihakrumpestar/panix/commit/4a79eabf201df37f309b745e393e1594c71db34c))
- Golangci gochecknoinits by @mihakrumpestar ([98f9be4](https://github.com/mihakrumpestar/panix/commit/98f9be41587816947f773b3ebdbbc55838af97ba))
- Golangci funlen by @mihakrumpestar ([1841d08](https://github.com/mihakrumpestar/panix/commit/1841d08df773d64159678c76066ee52db737cdb0))
- Golangci forcetypeassert by @mihakrumpestar ([45f3fda](https://github.com/mihakrumpestar/panix/commit/45f3fda8ba859a05d2f8e4b7373cdabd7eeda97f))
- Golangci exhaustive by @mihakrumpestar ([6e411ac](https://github.com/mihakrumpestar/panix/commit/6e411ac436f24cc7f51e7e1d09a3aefcc6a0ce90))
- Golangci errorlint by @mihakrumpestar ([5888059](https://github.com/mihakrumpestar/panix/commit/58880598190c6ef26dd9c10d840e7e23bf737b9d))
- Golangci errcheck by @mihakrumpestar ([8759a5c](https://github.com/mihakrumpestar/panix/commit/8759a5c5e339b74c615261f9dbe9449ab46e0123))
- Golangci nilaway by @mihakrumpestar ([fea3c5b](https://github.com/mihakrumpestar/panix/commit/fea3c5b0a926af4ec00e627a1bbdd39a4e2470e7))
- Golangci err113 by @mihakrumpestar ([c24d21e](https://github.com/mihakrumpestar/panix/commit/c24d21eaed90428d3af030df48e55526e823e5ac))
- Golangci depguard by @mihakrumpestar ([e2b500c](https://github.com/mihakrumpestar/panix/commit/e2b500c94de41d4ae652d052fb0ad34544e98364))
- Golangci cyclop by @mihakrumpestar ([149ba26](https://github.com/mihakrumpestar/panix/commit/149ba260e5f42871e06098745ed13ce067d0e587))
- Updated deps and go by @mihakrumpestar ([2814abe](https://github.com/mihakrumpestar/panix/commit/2814abea9f0994300a0d5ad209ccf53573c74ab2))
- Golangci for prev commit by @mihakrumpestar ([f742d2d](https://github.com/mihakrumpestar/panix/commit/f742d2d9f69cf2b58cd638a67082cf8ffe5bc8ad))

### Performance

- Optimize buffer ops, time ops, scrollbar rendering, and spinner timeout by @mihakrumpestar ([3cd20a7](https://github.com/mihakrumpestar/panix/commit/3cd20a769fe8cd26d58aa1c630f1bd52aa4356ec))
- Add hash-based caching for stats table rendering, reduce CPU by 96.7%; this unfortunately removes spinners from stats table by @mihakrumpestar ([f0bdb7d](https://github.com/mihakrumpestar/panix/commit/f0bdb7d3f16557df45cbbe8c88eaf20ad32424a2))
- Add caching for footer, remove scroll percent by @mihakrumpestar ([4f4834a](https://github.com/mihakrumpestar/panix/commit/4f4834a9651564865c8c2dd1acc55c6331964e16))
- Add caching for viewports by @mihakrumpestar ([8357458](https://github.com/mihakrumpestar/panix/commit/8357458357741fffa954f5cf306be584927007f1))
- Add caching for phase status by @mihakrumpestar ([b5c638e](https://github.com/mihakrumpestar/panix/commit/b5c638ee2ec5f2916ba332579c6de2d1976d0b63))
- Improve performance in view_build_logs by @mihakrumpestar ([7609843](https://github.com/mihakrumpestar/panix/commit/7609843ac2f5f9144ae72e24cd5e65b47e4bdacc))

### Refactor

- Extract SIGINT handler setup into separate function with proper cleanup by @mihakrumpestar ([365c4b1](https://github.com/mihakrumpestar/panix/commit/365c4b16470064357a6621e56f96a406b530307d))
- Extract magic numbers to constants by @mihakrumpestar ([2e6cd65](https://github.com/mihakrumpestar/panix/commit/2e6cd65b6b690d3156e6f278a01e581edf35ad8e))
- Use PhaseRegistry as single source of truth for phase order/scope in build logs view by @mihakrumpestar ([45a2ddb](https://github.com/mihakrumpestar/panix/commit/45a2ddbfd1632461cc95b41d87dc1cdb88f77ce8))

### Security

- Replace os.Getenv(HOME) with os.UserHomeDir() by @mihakrumpestar ([ff92380](https://github.com/mihakrumpestar/panix/commit/ff92380693d8e85d6030fb303c5509adb5f149af))

## [0.0.3](https://github.com/mihakrumpestar/panix/compare/v0.0.2..v0.0.3) - 2026-03-01

### Bug Fixes

- Prevent logging because of default log file by @mihakrumpestar ([2774777](https://github.com/mihakrumpestar/panix/commit/2774777d52f6fa94d16f63d49477038d1fe46b05))
- Proper wait for kexec, add progress to kexec download and decompression by @mihakrumpestar ([69c6c5d](https://github.com/mihakrumpestar/panix/commit/69c6c5dbb3947d5d81f4edec8d46599905eff233))
- Git-cliff release by @mihakrumpestar ([d03c46c](https://github.com/mihakrumpestar/panix/commit/d03c46cd738158077bfd786567e896671554c631))
- Git-cliff release by @mihakrumpestar ([df81062](https://github.com/mihakrumpestar/panix/commit/df810625e9bbc92f64d081ed5eb077f38a9d7edd))

### Documentation

- Add assets by @mihakrumpestar ([bad2cfe](https://github.com/mihakrumpestar/panix/commit/bad2cfe53ce634c86acae1e521468e5862da0623))
- Devbox in CONTRIBUTIONG.md by @mihakrumpestar ([f1251ea](https://github.com/mihakrumpestar/panix/commit/f1251ead0120b61f4f2c36e0d46696a3581ae87e))
- Improve README and make flags help tags as descriptions in schema by @mihakrumpestar ([9fd1c05](https://github.com/mihakrumpestar/panix/commit/9fd1c051deb7206ef07648e644cc8cf9fa7b828e))
- Fix typos by @mihakrumpestar ([7bf207d](https://github.com/mihakrumpestar/panix/commit/7bf207dcc9e576196cafed0ea0cf00285d27a278))

### Features

- Improve README, fix: schema version parsing by @mihakrumpestar ([5355fa7](https://github.com/mihakrumpestar/panix/commit/5355fa7ec5ec6d196daea6f6b5c2034b98987485))
- Migrate back to devbox by @mihakrumpestar ([4fdba42](https://github.com/mihakrumpestar/panix/commit/4fdba42d7d91b5f19fcc90872fff91ec459c79d1))
- Add git-cliff for releases by @mihakrumpestar ([f3b4fd4](https://github.com/mihakrumpestar/panix/commit/f3b4fd459b55f261631d5e3c116f5bdf9e7f1817))

## [0.0.1](https://github.com/mihakrumpestar/panix/compare/v0.0.1) - 2026-02-22

### Bug Fixes

- Fix command output width by @mihakrumpestar ([f219f87](https://github.com/mihakrumpestar/panix/commit/f219f8796a7a279fba0ce35bead73fc1e810368a))

### MachineName

- String -> url.URL by @mihakrumpestar ([dcc72bc](https://github.com/mihakrumpestar/panix/commit/dcc72bcfaf08884ed584034297b5079bcbc6c4a0))
