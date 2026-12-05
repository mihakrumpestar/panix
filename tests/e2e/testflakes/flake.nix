{
  inputs = {
    nixpkgs.url = "https://flakehub.com/f/DeterminateSystems/nixpkgs-weekly/0.1";

    disko = {
      url = "github:nix-community/disko";
      inputs.nixpkgs.follows = "nixpkgs";
    };

    nixos-images = {
      url = "github:nix-community/nixos-images";
      inputs.nixos-unstable.follows = "nixpkgs";
    };

    home-manager = {
      url = "github:nix-community/home-manager";
      inputs.nixpkgs.follows = "nixpkgs";
    };

    nix-maid.url = "git+https://codeberg.org/viperML/nix-maid";

    system-manager = {
      url = "github:numtide/system-manager";
      inputs.nixpkgs.follows = "nixpkgs";
    };
  };

  outputs =
    {
      self,
      nixpkgs,
      disko,
      nixos-images,
      home-manager,
      nix-maid,
      system-manager,
    }:
    let
      system = "x86_64-linux";
      sshPubKey = builtins.readFile ./ssh.pub;
      pkgs = nixpkgs.legacyPackages.${system};
      lib = nixpkgs.lib;

      authorizedKeysModule = {
        users.users.root.openssh.authorizedKeys.keys = [ sshPubKey ];
        users.users.alice = {
          isSystemUser = true;
          home = "/home/alice";
          createHome = true;
          group = "users";
          shell = pkgs.bash;
        };
      };

      # The kexec-bootstrapped machine (nixosConfigurations.test-vm-kexec)
      # imports the hardware config panix generates right after kexec and
      # before the bootstrap build. Scope: only this configuration imports
      # it; the other machines in this flake do not set
      # hardware_config.path, so the file is never generated for them.
      generatedHardwareConfigModule = {
        imports = [ ./hardware-configuration.nix ];
      };
      substitutersModule = {
        nix.settings.substituters = lib.mkBefore [ "http://10.0.2.2:5000?priority=10" ];
        nix.settings.require-sigs = lib.mkOverride 1 false;
      };

      mkInstaller =
        installerModule: extraModules:
        (lib.nixosSystem {
          inherit system;
          modules = [
            installerModule
            nixos-images.nixosModules.noninteractive
            authorizedKeysModule
            {
              services.openssh.enable = true;
              services.openssh.settings.PermitRootLogin = "yes";
              systemd.network.wait-online.enable = false;
            }
            substitutersModule
          ]
          ++ extraModules;
        }).config.system.build;

      # Runtime seeds use already-baked images. They only need meta-data
      # (hostname and instance ID) and this minimal user-data.
      baseCloudConfig = ''
        #cloud-config
        disable_root: false
      '';

      mkBakeCloudConfig =
        { withNix ? false, createUser ? false }:
        let
          cloudInitList = lib.concatMapStrings (item: "  - ${item}\n");

          # Both bakes share the base package list. The nix-less VM receives
          # its pinned installer from panix, not from a download in the guest.
          packages = [
            "rsync"
            "curl"
            "ca-certificates"
          ]
          ++ lib.optionals withNix [
            # Provides the user D-Bus session for activations like nix-maid.
            "dbus-user-session"
            "xz-utils"
          ];

          # Match the nix-store that nix-maid uses during activation.
          installNix = builtins.concatStringsSep "\n    " [
            "|"
            "set -eu"
            "curl -fsSL https://releases.nixos.org/nix/nix-${pkgs.nix.version}/install -o /run/panix-e2e-install-nix"
            "HOME=/root NIX_EXTRA_CONF='extra-experimental-features = nix-command flakes' sh /run/panix-e2e-install-nix --daemon --yes --no-channel-add"
          ];
          commands = [
            "mkdir -p /root/.ssh"
            "chmod 700 /root/.ssh"
            "sed -i 's/^#*PermitRootLogin.*/PermitRootLogin yes/' /etc/ssh/sshd_config"
            "mkdir -p /etc/ssh/sshd_config.d && echo 'PermitRootLogin yes' > /etc/ssh/sshd_config.d/root-login.conf"
            "systemctl restart sshd"
            # Keep the root user bus and XDG_RUNTIME_DIR available for activations.
            "loginctl enable-linger root"
          ]
          ++ lib.optional withNix installNix
          ++ lib.optionals createUser [
            "useradd -m -s /bin/bash alice"
            "mkdir -p /home/alice/.ssh"
            "cp /root/.ssh/authorized_keys /home/alice/.ssh/authorized_keys"
            "chown -R alice:alice /home/alice/.ssh"
            "chmod 700 /home/alice/.ssh"
            "chmod 600 /home/alice/.ssh/authorized_keys"
          ]
          ++ [ "shutdown -h now" ];
        in
        baseCloudConfig
        + ''
          package_update: true
          packages:
        ''
        + cloudInitList packages
        + ''
          write_files:
            - path: /root/.ssh/authorized_keys
              content: '${sshPubKey}'
              owner: root:root
              permissions: '0600'
              defer: true
          runcmd:
        ''
        + cloudInitList commands;

      # Build a cloud-init NoCloud seed ISO via genisoimage (same approach as
      # nixpkgs cloud-init tests). Produces a store path that IS the ISO file.
      mkCloudInitSeed =
        {
          name,
          instanceId,
          hostname,
          cloudConfig ? baseCloudConfig,
        }:
        let
          metaData = pkgs.writeText "meta-data" ''
            instance-id: ${instanceId}
            local-hostname: ${hostname}
          '';
          userData = pkgs.writeText "user-data" cloudConfig;
        in
        pkgs.runCommand name
          {
            nativeBuildInputs = [ pkgs.cdrkit ];
          }
          ''
            tmpdir=$(mktemp -d)
            cp ${metaData} $tmpdir/meta-data
            cp ${userData} $tmpdir/user-data
            genisoimage -output $out -V cidata -r -J $tmpdir/meta-data $tmpdir/user-data
            rm -rf $tmpdir
          '';

      # Single system-manager config shared by both systemConfigs fixtures so
      # the nix-install bootstrap scenario activates the same profile as the
      # regular system-manager test.
      systemManagerConfig = system-manager.lib.makeSystemConfig {
        modules = [ ./system-manager-config.nix ];
      };

      mkGuestSystem =
        configuration: extraModules:
        lib.nixosSystem {
          inherit system;
          modules = [
            disko.nixosModules.disko
            configuration
            authorizedKeysModule
          ]
          ++ extraModules;
        };

      mkHome =
        username: homeDirectory:
        home-manager.lib.homeManagerConfiguration {
          inherit pkgs;
          modules = [
            {
              home = {
                inherit username homeDirectory;
                stateVersion = lib.trivial.release;
                file.".panix-home-test-marker".text = "panix-e2e-test-pass";
              };
            }
          ];
        };
    in
    {
      nixosConfigurations.test-vm = mkGuestSystem ./configuration.nix [ ];

      # The disko build fails if bootstrap has not generated this module after kexec.
      nixosConfigurations.test-vm-kexec = mkGuestSystem ./configuration.nix [
        generatedHardwareConfigModule
      ];
      nixosConfigurations.test-vm-remote = mkGuestSystem ./configuration.nix [ substitutersModule ];

      # Activation always fails after the profile switch, to exercise auto-rollback.
      nixosConfigurations.test-vm-failing = mkGuestSystem ./configuration-failing.nix [ ];

      homeConfigurations.test-home = mkHome "root" "/root";
      homeConfigurations.test-home-alice = mkHome "alice" "/home/alice";

      # system-manager config for non-NixOS Linux (the Debian VMs).
      # Manages system-level packages and /etc files via systemd.
      # Don't set nix.settings here: both Debian guests already have
      # /etc/nix/nix.conf from their installers, which system-manager should
      # not replace.
      systemConfigs.test-system-manager = systemManagerConfig;

      # Same system-manager config, separate output for the nix-install
      # bootstrap scenario: panix maps installable names to flake attribute
      # names, so the scenario needs its own attribute to be selectable by
      # tag (mirrors test-vm-failing).
      systemConfigs.test-system-manager-nixinstall = systemManagerConfig;

      packages.${system} = {
        installer-iso =
          (mkInstaller nixos-images.nixosModules.image-installer [
            {
              networking.wireless.enable = lib.mkForce false;
              environment.systemPackages = [ pkgs.rsync ];

              # Reduce bootloader countdown (default is 10s in iso-image.nix)
              # NOTE: 0 means "disabled/wait forever" in syslinux (BIOS boot), so use 1
              boot.loader.timeout = lib.mkForce 1;

              # Disable Tor hidden SSH service (not needed for automated installs, saves 30-90s)
              # Must also re-enable SSH since tor-ssh module was providing it
              tor-ssh.enable = lib.mkForce false;

              # Disable WiFi daemon (not needed in VMs)
              networking.wireless.iwd.enable = lib.mkForce false;

              # NetworkManager is redundant with systemd-networkd
              networking.networkmanager.enable = lib.mkForce false;

              # No RAID or full hardware scanning needed in VMs
              boot.swraid.enable = lib.mkForce false;
              hardware.enableAllHardware = lib.mkForce false;
            }
          ]).isoImage;

        # Pre-build is at URL: https://github.com/nix-community/nixos-images/releases/latest/download/nixos-kexec-installer-noninteractive-x86_64-linux.tar.gz
        # Repo also contains instructions on how to build and package it properly
        kexec-installer = (mkInstaller nixos-images.nixosModules.kexec-installer [ ]).kexecInstallerTarball;

        # Locked nix-installer release binary for the air-gapped nix-install
        # bootstrap scenario (systemConfigs.test-system-manager-nixinstall):
        # panix transfers it to the target as a local path (rsync), so the
        # deploy never downloads anything. The self-contained binary embeds
        # the Nix closure it installs, so the offline install works.
        # task update refreshes the release tag and published hashes together.
        nix-installer =
          let
            release = lib.importJSON ./nix-installer.lock.json;
            hostPlatform = pkgs.stdenv.hostPlatform.system;
            src = pkgs.fetchurl {
              url = "https://github.com/DeterminateSystems/nix-installer/releases/download/${release.version}/nix-installer-${hostPlatform}";
              sha256 =
                release.hashes.${hostPlatform}
                  or (throw "nix-installer: unsupported platform ${hostPlatform}, expected x86_64-linux or aarch64-linux");
            };
          in
          # fetchurl files are read-only (444); install mode 755 so the
          # output IS a plain executable file named nix-installer.
          pkgs.runCommand "nix-installer" { } ''
            install -Dm755 ${src} $out
          '';

        # Pin a dated Bookworm image. Verify the image against the dated
        # release's SHA512SUMS before updating the version and hash together.
        debian-cloud-image =
          let
            version = "20261117-2665";
            image = "debian-12-generic-amd64";
          in
          pkgs.fetchurl {
            name = "${image}.qcow2";
            url = "https://cloud.debian.org/images/cloud/bookworm/${version}/${image}-${version}.qcow2";
            hash = "sha256-M1EFr/bjNaVhlAziUidEn85agMKwxSAE9hfOL2jbGdw=";
          };

        # Cloud-init NoCloud seed ISOs, built via genisoimage (pkgs.cdrkit).
        # Each produces a store path that IS the ISO file, usable directly as
        # -cdrom /nix/store/.../<name>.
        seed-iso = mkCloudInitSeed {
          name = "seed.iso";
          instanceId = "panix-kexec-test";
          hostname = "kexec-vm";
        };

        seed-remote-iso = mkCloudInitSeed {
          name = "seed-remote.iso";
          instanceId = "panix-kexec-test-remote";
          hostname = "kexec-vm-remote";
        };

        seed-nix-iso = mkCloudInitSeed {
          name = "seed-nix.iso";
          instanceId = "debian-nix";
          hostname = "debian-nix-vm";
        };

        # Simple SSH-only seed for the nix-less Debian VM. The baked image
        # intentionally has no Nix: the panix deploy must install it through
        # the bootstrap nix-install step before build/transfer/activate.
        seed-nonix-iso = mkCloudInitSeed {
          name = "seed-nonix.iso";
          instanceId = "debian-nonix";
          hostname = "debian-nonix-vm";
        };

        # Bake seeds, used during Debian image baking, then VM shuts down.
        bake-seed-iso = mkCloudInitSeed {
          name = "bake-seed.iso";
          instanceId = "debian-bake";
          hostname = "bake-vm";
          cloudConfig = mkBakeCloudConfig { };
        };

        bake-seed-nix-iso = mkCloudInitSeed {
          name = "bake-seed-nix.iso";
          instanceId = "debian-bake-nix";
          hostname = "bake-vm-nix";
          cloudConfig = mkBakeCloudConfig {
            withNix = true;
            createUser = true;
          };
        };

        # Simple test package for E2E verification of `packages` deploy type.
        # When installed via `nix profile add`, places `panix-package-marker`
        # in the user's PATH. The E2E test verifies by running it and checking
        # the output.
        test-package = pkgs.runCommand "panix-test-package" { } ''
          mkdir -p $out/bin
          cat > $out/bin/panix-package-marker << 'EOF'
          #!/bin/sh
          echo "panix-e2e-test-pass"
          EOF
          chmod +x $out/bin/panix-package-marker
        '';
      };

      # Real nix-maid fixture for E2E verification of the `maidConfigurations` deploy
      # type. Uses the actual nix-maid module system to produce a bundle with
      # bin/activate. After activation, the declared file exists as a symlink
      # at ~/.panix-maid-test-marker pointing into the nix store.
      maidConfigurations.test-maid = nix-maid pkgs {
        file.home.".panix-maid-test-marker".text = "panix-e2e-test-pass";
      };
    };
}
