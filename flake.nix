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

      optionGroups = [
        "Flakes"
        "Outputs"
        "Machines"
        "NixOS shorthand"
        "Custom output types"
        "Workflow flags"
      ];
      optionReference =
        let
          publicOptions = builtins.filter (
            option: option.visible && !option.internal && !(builtins.elem "_module" option.loc)
          ) (lib.optionAttrSetToDocList options);
          byName = builtins.listToAttrs (
            map (option: {
              inherit (option) name;
              value = option;
            }) publicOptions
          );
          fleetSlots = {
            "1" = "<flake>";
            "2" = "<type>";
            "3" = "<output>";
            "5" = "<machine>";
          };
          details = option: {
            inherit (option) description type;
            default = option.default.text or null;
            example = option.example.text or null;
          };
          entry =
            option:
            let
              inherit (option) loc;
              scope = builtins.head loc;
              depth = builtins.length loc;
              nixos = scope == "fleet" && depth >= 3 && builtins.elemAt loc 2 == "nixosConfigurations";
              field = if depth >= 5 then builtins.elemAt loc 4 else null;
              genericPath = lib.showOption (lib.imap0 (i: part: if i == 2 then "<name>" else part) loc);
              shared = byName.${genericPath} or null;
              pathPart =
                i: part:
                if part == "*" then
                  "<item>"
                else if part == "<name>" && scope == "fleet" then
                  fleetSlots.${toString i} or part
                else if part == "<name>" && scope == "output_types" then
                  "<type>"
                else
                  part;
            in
            # The generic output and machine paths already cover inherited NixOS options.
            if nixos && shared != null && details option == details shared then
              null
            else
              details option
              // {
                name = lib.showOption (lib.imap0 pathPart loc);
                # Inline fields and the NixOS machine map have no declared defaults,
                # but neither form is required.
                required = !(option ? default) && !(nixos && depth == 5);
                group =
                  if scope == "flags" then
                    "Workflow flags"
                  else if scope == "output_types" then
                    "Custom output types"
                  else if nixos && depth >= 5 then
                    "NixOS shorthand"
                  else if field == "machines" && depth > 5 then
                    "Machines"
                  else if depth >= 4 then
                    "Outputs"
                  else
                    "Flakes";
              };
          byGroup = builtins.groupBy (option: option.group) (
            builtins.filter (option: option != null) (map entry publicOptions)
          );
        in
        lib.concatMap (group: byGroup.${group} or [ ]) optionGroups;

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
      {
        packages = {
          options-reference = pkgs.writeText "panix-options.md" (
            ''
              # Panix project options

              Names in angle brackets stand for keys you choose. `<item>` is an entry in a list.
              Machine settings go under `machines.<machine>`, or directly on a single-machine NixOS output.

            ''
            + lib.concatMapStrings (
              group:
              "## ${group}\n\n"
              + lib.concatMapStrings (
                option:
                ''
                  ### `${option.name}`

                  ${option.description}

                  - Type: ${option.type}
                ''
                + lib.optionalString (option.default != null) "- Default: `${option.default}`\n"
                + lib.optionalString option.required "- Required\n"
                + lib.optionalString (option.example != null) "\nExample:\n\n```nix\n${option.example}\n```\n"
                + "\n"
              ) (builtins.filter (option: option.group == group) optionReference)
            ) optionGroups
          );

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
              platforms = platforms.all;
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
      lib = { inherit options optionReference; };
    };
}
