<div align="center">

<img src="./docs/public/icon.svg" alt="Panix" width="128" height="128">

# Panix

**Universal Nix Deployment Orchestrator**

*Stateless, phase-oriented deployment of Nix installables with real-time visibility across multi-flake fleets*

[![Version](https://img.shields.io/github/v/release/mihakrumpestar/panix?label=version&color=5277C3)](https://github.com/mihakrumpestar/panix/releases)
[![License: AGPL-3.0](https://img.shields.io/badge/License-AGPL--3.0-blue)](https://github.com/mihakrumpestar/panix/blob/main/LICENSE)
[![Go Version](https://img.shields.io/github/go-mod/go-version/mihakrumpestar/panix)](https://go.dev/)
[![Go Reference](https://pkg.go.dev/badge/github.com/mihakrumpestar/panix/pkg.svg)](https://pkg.go.dev/github.com/mihakrumpestar/panix/pkg)
[![CI](https://img.shields.io/github/actions/workflow/status/mihakrumpestar/panix/ci.yml?label=CI&branch=main)](https://github.com/mihakrumpestar/panix/actions/workflows/ci.yml)
[![Zero CGO](https://img.shields.io/badge/CGO-none-success)](https://github.com/mihakrumpestar/panix)
![GitHub last commit](https://img.shields.io/github/last-commit/mihakrumpestar/panix)
[![Code lines](./gen/loc.svg)](https://github.com/boyter/scc/)
[![Coverage](./gen/coverage.svg)](https://github.com/vladopajic/go-test-coverage)
[![E2E](./gen/e2e.svg)](https://github.com/mihakrumpestar/panix/tree/main/tests/e2e)
[![NixOS](https://img.shields.io/badge/NIX-5277C3.svg?style=flat&logo=NixOS&logoColor=white)](https://nixos.org)
![GitHub Repo stars](https://img.shields.io/github/stars/mihakrumpestar/panix)

**[Documentation](https://panix.xyz)**

</div>

---

## Demo

![Panix deployment demo](https://github.com/user-attachments/assets/eb1a5539-65f0-4a75-b5de-5a7988e89036)

Screenshot:

![Panix TUI showing each target's current phase and command output](./docs/src/assets/images/tui.png)

---

## The Problem

Deploying Nix installables today means stitching together separate tools: one for bootstrapping bare metal, another for rebuilding single machines, a third for orchestrating fleets, another for CI. Panix replaces that mix with one binary, one config file, and a single observable pipeline from bare metal to running systems. See the [overview](https://panix.xyz/concepts/overview/) for the full picture.

## What Panix Does

Panix is a stateless deployment orchestrator for Nix flake installables. A deploy runs one ordered pipeline, Inspect → Bootstrap → Build → Transfer → Secrets → Activate: bootstrap and secrets only run for machines that need them, and rollback is available as a standalone command. Each phase is detailed in the [phases reference](https://panix.xyz/concepts/phases/).

- **[Real-time TUI](https://panix.xyz/tui/keybinds/)**: per-machine, per-phase progress, single-key retry of failed phases, snapshot and replay.
- **[Build once, deploy many](https://panix.xyz/concepts/configuration-model/)**: one build per installable shared by every machine using it, optional [remote builds](https://panix.xyz/configuration/build-modes/) and [GC-rooted outlinks](https://panix.xyz/configuration/nix-flags/).
- **[Multi-flake](https://panix.xyz/concepts/multi-flake/) fleets with [tag filtering](https://panix.xyz/configuration/tag-filtering/)**: deploy across repositories and subsets like `panix deploy --tags production`.
- **[Secrets](https://panix.xyz/guides/secrets/) and [bootstrap hooks](https://panix.xyz/guides/bootstrap/hooks/)**: files stay outside the Nix store with configurable ownership, hooks including `waitForOnline`/`waitForOffline`.
- **Safety nets**: opt-in [auto rollback](https://panix.xyz/guides/auto-rollback/) and [dry-run modes](https://panix.xyz/cli/deploy/).
- **[Themes](https://panix.xyz/configuration/themes/)**: built-in themes with their own glyphs, icons, spinner and border style; select one with `flags.tui.theme` or `--tui.theme`, preview with `ctrl+t`, or define your own in `panix-themes.nix`.
- **[Custom output types](https://panix.xyz/configuration/output-types/)**: deploy any flake output with your own build and activation semantics, no flake modifications required.

## Output Types

Deploy systems, user configurations, and packages in the same fleet. Each preset tells Panix where to find the build output and how to activate it. See the [output types reference](https://panix.xyz/configuration/output-types/) to use or extend the presets.

<!-- OUTPUT_TYPES_START -->
| Type | Deploys | Activation |
|------|---------|------------|
| `nixosConfigurations` | [NixOS](https://nixos.org/manual/nixos/stable/) system | `switch-to-configuration` (only built-in type that supports NixOS bootstrap) |
| `darwinConfigurations` | [nix-darwin](https://github.com/nix-darwin/nix-darwin) (macOS) | `activate` script |
| `systemConfigs` | [system-manager](https://github.com/numtide/system-manager) | `bin/activate` |
| `homeConfigurations` | [home-manager](https://github.com/nix-community/home-manager) | `activationPackage/activate` |
| `nixOnDroidConfigurations` | [Nix-on-Droid](https://github.com/nix-community/nix-on-droid) | `activate` script |
| `packages` | [Arbitrary packages](https://panix.xyz/guides/packages/) | `nix profile add` or `nix profile install` (target-dependent) |
| `maidConfigurations` | [nix-maid](https://codeberg.org/viperML/nix-maid) | `bin/activate` |
<!-- OUTPUT_TYPES_END -->

---

## At a Glance

Run `panix init` next to `flake.nix`, or save this as `panix.nix` there. Two servers share a NixOS build, the VPS uses a custom SSH port, and the workstation gets both NixOS and Home Manager. Replace the output names and SSH targets with yours:

<!-- PANIX_NIX_START -->
```nix
# panix init writes this example to panix.nix. Edit the names to match your flake and machines.
{
  fleet.my-infra = {
    # The flake URL defaults to "." (the directory where you run Panix).
    nixosConfigurations = {
      workstation = { }; # One machine, using the SSH alias "workstation".

      # Build nixosConfigurations.servers once and deploy it to both machines.
      servers.machines = {
        server-eu = { };
        server-us.ssh.hostname = "server-us.example.com";
      };

      vps.ssh = {
        hostname = "10.0.0.100";
        port = 2222;
      };
    };

    # The same machine can receive more than one installable.
    homeConfigurations.dev.machines.workstation = { };
  };
}
```
<!-- PANIX_NIX_END -->

From that directory, validate the config with `nix run github:mihakrumpestar/panix -- config eval`. Once you've confirmed the targets and SSH permissions, deploy:

```sh
nix run github:mihakrumpestar/panix -- deploy
```

For one machine, follow the [Quick Start](https://panix.xyz/getting-started/). See the [installation docs](https://panix.xyz/getting-started/installation/) for prebuilt binaries and the binary cache.

Choose another config with `-c` or `PANIX_CONFIG`. Only evaluate configuration you trust: `panix.nix` is Nix code. See the [configuration reference](https://panix.xyz/configuration/reference/) and [Nix schema](nix/config/schema.nix).

---

## Documentation

At [panix.xyz](https://panix.xyz), follow the [Quick Start](https://panix.xyz/getting-started/), look up a setting in [Options](https://panix.xyz/configuration/options/), or consult the [CLI reference](https://panix.xyz/cli/). The source is in the [docs directory](docs/src/content/docs).

---

## Contributing

Bug reports, feature requests, and pull requests are welcome. See [CONTRIBUTING.md](CONTRIBUTING.md).

---

## License

Panix is licensed under [AGPL-3.0](LICENSE). Packages under `pkg` are licensed under [MIT](pkg/README.md).

For more details about licenses, see [choosingalicense.com/licenses](https://www.choosingalicense.com/licenses).

---

<div align="center">

*If Panix has improved your deployment workflow, consider giving it a star.*

</div>
