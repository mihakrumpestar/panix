# The harness stages this embedded module beside fixture-input.json. Restricted
# eval reads only that sidecar; runtime paths are strings, not Nix imports.
{ lib, ... }:

let
  inputs = builtins.fromJSON (builtins.readFile ./fixture-input.json);
  isBootstrap = inputs.phase == "bootstrap";
  isLocal = inputs.scope == "local" || inputs.scope == "both";
  isRemote = inputs.scope == "remote" || inputs.scope == "both";
  isLocalDeploy = isLocal && !isBootstrap;

  testflakesDir = "${inputs.e2eDir}/testflakes";
  cacheDir = "${inputs.e2eDir}/.cache";
  profileDir = "${inputs.e2eDir}/profile";

  buildNix = {
    build_flags = [
      "--option"
      "eval-cache"
      "false"
      "--offline"
    ];
  };

  ssh = builtins.mapAttrs (_: port: {
    inherit port;
    hostname = "127.0.0.1";
    username = "root";
    identity_file = inputs.keyPath;
    disable_strict_key_checking = true;
  }) inputs.ports;

  mkInstallable = machines: {
    nix = buildNix;
    inherit machines;
  };

  isoAndDebianNix = mkInstallable {
    nixos-iso-vm.ssh = ssh.nixos-iso-vm;
    debian-nix-vm.ssh = ssh.debian-nix-vm;
  };
  rootInstallable = isoAndDebianNix // {
    user = "root";
  };

  mkInstallerMachine =
    connection:
    {
      kexec ? false,
      hooks ? [ ],
      hardwareConfigPath ? null,
    }:
    {
      ssh = connection;
    }
    // lib.optionalAttrs (!kexec) { inherit secrets; }
    // lib.optionalAttrs isBootstrap (
      {
        bootstrap = {
          ssh = connection;
          post_bootstrap_provisioned_hooks = [ "waitForOnline" ] ++ hooks;
        }
        // lib.optionalAttrs kexec {
          kexec = {
            image = inputs.kexecInstallerPath;
            ssh_port = connection.port;
          };
        };
      }
      // lib.optionalAttrs (hardwareConfigPath != null) {
        hardware_config.path = hardwareConfigPath;
      }
    );

  # The ISO machines transfer the same sources. The identity and ciphertext
  # are generated in .cache; evaluation doesn't read any source or key.
  ageKeyArg = lib.escapeShellArg "${cacheDir}/age.key";
  secrets = [
    {
      local_path = "${testflakesDir}/secret-fixture.txt";
      remote_path = "/var/lib/panix-e2e/local-path";
      uid = 0;
      gid = 0;
      permissions = "0640";
    }
    {
      command = "printf 'panix-e2e-command-secret\\n'";
      remote_path = "/var/lib/panix-e2e/command";
      permissions = "0600";
    }
    {
      local_path = "${testflakesDir}/secret-fixture.txt";
      command = ''cat "$PANIX_SECRET_LOCAL_PATH"'';
      remote_path = "/var/lib/panix-e2e/command-local-path";
      permissions = "0600";
    }
    {
      command = "age -d -i ${ageKeyArg} ${lib.escapeShellArg "${cacheDir}/secret.age"}";
      remote_path = "/var/lib/panix-e2e/age";
      permissions = "0600";
    }
    {
      command = "SOPS_AGE_KEY_FILE=${ageKeyArg} sops -d ${lib.escapeShellArg "${cacheDir}/secret.sops.yaml"}";
      remote_path = "/var/lib/panix-e2e/sops";
      permissions = "0600";
    }
  ];
in
{
  flags = {
    timeout = "600s";
    require_all_success = true;
    local_machine_hostname = "not-this-host";
    snapshot = {
      on_exit = true;
      dir = "${inputs.e2eDir}/log";
    };
  }
  // lib.optionalAttrs isBootstrap {
    profile = {
      cpu = "${profileDir}/cpu.prof";
      mem = "${profileDir}/mem.prof";
      block = "${profileDir}/block.prof";
      mutex = "${profileDir}/mutex.prof";
      goroutine = "${profileDir}/goroutine.prof";
    };
  };

  fleet.flakes.test = {
    url = "path:${testflakesDir}";
    installables = {
      nixosConfigurations =
        lib.optionalAttrs isLocal {
          test-vm = mkInstallable {
            nixos-iso-vm = mkInstallerMachine ssh.nixos-iso-vm {
              # Inspect in the installer generates this on the runner.
              hardwareConfigPath = inputs.isoHardwareConfigPath;
            };
          };

          test-vm-kexec = mkInstallable {
            kexec-vm = mkInstallerMachine ssh.kexec-vm {
              # The target flake imports this file from its own source tree;
              # generate it after kexec and before the disko build.
              hardwareConfigPath = inputs.kexecHardwareConfigPath;
              kexec = true;
              hooks = [ "touch /tmp/e2e-hook-ran" ];
            };
          };
        }
        // lib.optionalAttrs isRemote {
          test-vm-remote =
            mkInstallable {
              nixos-iso-vm-remote = mkInstallerMachine ssh.nixos-iso-vm-remote { };
              kexec-vm-remote = mkInstallerMachine ssh.kexec-vm-remote { kexec = true; };
            }
            // {
              build_on = "nixos-iso-vm-remote";
            };
        }
        // lib.optionalAttrs isLocalDeploy {
          test-vm-failing = mkInstallable {
            nixos-iso-vm-failing = {
              ssh = ssh.nixos-iso-vm;
              auto_rollback = true;
            };
          };
        };
    }
    // lib.optionalAttrs isLocalDeploy {
      homeConfigurations = {
        test-home = isoAndDebianNix;
        test-home-alice = isoAndDebianNix // {
          user = "alice";
        };
      };

      # Use root's login shell to source /etc/profile.d/nix.sh on Debian.
      packages.test-package = rootInstallable;

      # Run with root's home so verification finds the marker there.
      maidConfigurations.test-maid = rootInstallable;

      systemConfigs = {
        test-system-manager = mkInstallable {
          debian-nix-vm.ssh = ssh.debian-nix-vm;
        };

        # Separate tag for deploying to the Debian VM without preinstalled Nix.
        test-system-manager-nixinstall = mkInstallable {
          debian-nonix-vm = {
            ssh = ssh.debian-nonix-vm;
            bootstrap.nix = {
              # Transfer a pre-built installer rather than downloading it.
              url = inputs.nixInstallerPath;
              args = [
                "install"
                "--no-confirm"
                "--diagnostic-endpoint="
              ];
            };
            # Nix-install bootstrap writes this to the live root, not /mnt.
            secrets = [
              {
                local_path = "${testflakesDir}/secret-nixinstall-fixture.txt";
                remote_path = "/etc/panix-e2e-secret-nixinstall";
                uid = 0;
                gid = 0;
                permissions = "0600";
              }
            ];
          };
        };
      };
    };
  };
}
