{
  description = "Panix - Universal Nix Deployment Orchestrator";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    flake-utils.url = "github:numtide/flake-utils";
  };

  outputs =
    {
      self,
      nixpkgs,
      flake-utils,
    }:
    let
      inherit (nixpkgs) lib;
      schema = ./nix/config;
      inherit (import (schema + "/eval.nix") { lib = import (nixpkgs + "/lib"); }) options;
      optionDocs = import ./nix/options-reference.nix { inherit lib options; };

      inherit (flake-utils.lib) defaultSystems;

      # Keep just the library and its license in Panix's runtime closure.
      nixpkgsRoot = nixpkgs.outPath;
      nixpkgsLib = builtins.path {
        path = nixpkgsRoot;
        name = "panix-nixpkgs-lib";
        filter =
          path: _:
          path == "${nixpkgsRoot}/COPYING"
          || path == "${nixpkgsRoot}/lib"
          || nixpkgs.lib.hasPrefix "${nixpkgsRoot}/lib/" path;
      };
    in
    flake-utils.lib.eachDefaultSystem (
      system:
      let
        pkgs = nixpkgs.legacyPackages.${system};
        inherit (pkgs) lib;

        version = lib.fileContents ./gen/VERSION;

        # Completion generation runs the built binary, which only works when
        # the build platform can execute binaries for the host platform.
        canRunOnHost = pkgs.stdenv.buildPlatform.canExecute pkgs.stdenv.hostPlatform;
      in
      # eachDefaultSystem may append the host system under --impure.
      nixpkgs.lib.optionalAttrs (builtins.elem system defaultSystems) {
        packages = {
          options-reference = pkgs.writeText "panix-options.md" optionDocs.markdown;

          default = pkgs.buildGoModule {
            pname = "panix";
            inherit version;

            src = ./.;
            subPackages = [ "cmd/panix" ];

            flags = [ "-trimpath" ];
            ldflags = [
              "-s"
              "-w"
              "-X github.com/mihakrumpestar/panix/nix/config.packagedLibDir=${nixpkgsLib}/lib"
            ];

            env.CGO_ENABLED = 0; # Disable CGO

            doCheck = false; # Tests run in CI with race detection and coverage

            vendorHash = "sha256-HO9IztCImHgv9nt5gI51pMkWOErBZ9i/1z2/bZQyzuM=";

            # Install shell completions so that NixOS / Home Manager users get
            # tab completion automatically via programs.{bash,zsh,fish}.enable
            # instead of having to manually source completion scripts.
            nativeBuildInputs = lib.optionals canRunOnHost [ pkgs.installShellFiles ];

            postInstall = lib.optionalString canRunOnHost ''
              installShellCompletion --cmd panix \
                --bash <($out/bin/panix completion -c bash) \
                --fish <($out/bin/panix completion -c fish) \
                --zsh <($out/bin/panix completion -c zsh)
            '';

            meta = with lib; {
              description = "Universal Nix Deployment Orchestrator";
              homepage = "https://github.com/mihakrumpestar/panix";
              changelog = "https://github.com/mihakrumpestar/panix/releases/tag/v${version}";
              license = licenses.agpl3Only;
              maintainers = [
                {
                  name = "Miha Krumpestar";
                  github = "mihakrumpestar";
                  githubId = 70652456;
                }
              ];
              platforms = defaultSystems;
              mainProgram = "panix";
            };
          };
        };

        apps = {
          default = flake-utils.lib.mkApp {
            drv = self.packages.${system}.default;
            name = "panix";
          };
        };
      }
    )
    // {
      lib = {
        inherit options;
        optionReference = optionDocs.catalog;
      };
    };
}
