# The harness stages this embedded module beside fixture-input.json. Restricted
# eval reads only that sidecar; runtime paths are strings, not Nix imports.
{ lib, ... }:

let
  inputs = builtins.fromJSON (builtins.readFile ./fixture-input.json);
  isBootstrap = inputs.phase == "bootstrap";
  inScope = scope: inputs.scope == scope || inputs.scope == "both";
  isLocalDeploy = inScope "local" && !isBootstrap;

  testflakesDir = "${inputs.e2eDir}/testflakes";
  cacheDir = "${inputs.e2eDir}/.cache";
  profileDir = "${inputs.e2eDir}/profile";

  mkInstallable = machines: {
    inherit machines;
    nix.buildFlags = [
      "--option"
      "eval-cache"
      "false"
      "--offline"
    ];
  };

  sshMachines = builtins.mapAttrs (_: port: {
    ssh = {
      inherit port;
      hostname = "127.0.0.1";
      username = "root";
      identityFile = inputs.keyPath;
      disableStrictKeyChecking = true;
    };
  }) inputs.ports;

  isoAndDebianNix = mkInstallable {
    inherit (sshMachines) nixos-iso-vm debian-nix-vm;
  };
  rootInstallable = isoAndDebianNix // {
    user = "root";
  };

  mkInstallerMachine =
    machine:
    {
      kexec ? false,
      hooks ? [ ],
      hardwareConfigPath ? null,
    }:
    machine
    // lib.optionalAttrs (!kexec) { inherit secrets; }
    // lib.optionalAttrs isBootstrap {
      bootstrap = {
        inherit (machine) ssh;
        postBootstrapProvisionedHooks = [ "waitForOnline" ] ++ hooks;
      }
      // lib.optionalAttrs kexec {
        kexec = {
          image = inputs.kexecInstallerPath;
          sshPort = machine.ssh.port;
        };
      };
    }
    // lib.optionalAttrs (isBootstrap && hardwareConfigPath != null) {
      hardwareConfig.path = hardwareConfigPath;
    };

  rootFileSecret = localPath: remotePath: permissions: {
    inherit localPath remotePath permissions;
    uid = 0;
    gid = 0;
  };
  isoSecretDir = "/var/lib/panix-e2e";
  commandSecret = name: command: {
    inherit command;
    remotePath = "${isoSecretDir}/${name}";
    permissions = "0600";
  };

  # The ISO machines transfer the same sources. The identity and ciphertext
  # are generated in .cache; evaluation doesn't read any source or key.
  ageKeyArg = lib.escapeShellArg "${cacheDir}/age.key";
  fixtureSecretPath = "${testflakesDir}/secret-fixture.txt";
  secrets = [
    (rootFileSecret fixtureSecretPath "${isoSecretDir}/local-path" "0640")
    (commandSecret "command" "printf 'panix-e2e-command-secret\\n'")
    (
      commandSecret "command-local-path" ''cat "$PANIX_SECRET_LOCAL_PATH"''
      // { localPath = fixtureSecretPath; }
    )
    (commandSecret "age" "age -d -i ${ageKeyArg} ${lib.escapeShellArg "${cacheDir}/secret.age"}")
    (commandSecret "sops" "SOPS_AGE_KEY_FILE=${ageKeyArg} sops -d ${lib.escapeShellArg "${cacheDir}/secret.sops.yaml"}")
  ];
in
{
  flags = {
    timeout = "600s";
    requireAllSuccess = true;
    localMachineHostname = "not-this-host";
    snapshot = {
      onExit = true;
      dir = "${inputs.e2eDir}/log";
    };
  }
  // lib.optionalAttrs isBootstrap {
    profile = lib.genAttrs [
      "cpu"
      "mem"
      "block"
      "mutex"
      "goroutine"
    ] (name: "${profileDir}/${name}.prof");
  };

  fleet.test = {
    url = "path:${testflakesDir}";
    nixosConfigurations =
      lib.optionalAttrs (inScope "local") {
        test-vm = mkInstallable {
          nixos-iso-vm = mkInstallerMachine sshMachines.nixos-iso-vm {
            # Inspect in the installer generates this on the runner.
            hardwareConfigPath = inputs.isoHardwareConfigPath;
          };
        };

        test-vm-kexec =
          let
            installable = mkInstallable {
              kexec-vm = mkInstallerMachine sshMachines.kexec-vm {
                # The target flake imports this file from its own source tree;
                # generate it after kexec and before the disko build.
                hardwareConfigPath = inputs.kexecHardwareConfigPath;
                kexec = true;
                hooks = [ "touch /tmp/e2e-hook-ran" ];
              };
            };
          in
          installable
          // lib.optionalAttrs isBootstrap {
            nix = installable.nix // {
              buildCommand = [
                "sh"
                "${inputs.e2eDir}/testdata/prebuild-kexec.sh"
                "${cacheDir}/test-vm-kexec-prebuilt"
              ];
            };
          };
      }
      // lib.optionalAttrs (inScope "remote") {
        test-vm-remote =
          mkInstallable {
            nixos-iso-vm-remote = mkInstallerMachine sshMachines.nixos-iso-vm-remote { };
            kexec-vm-remote = mkInstallerMachine sshMachines.kexec-vm-remote { kexec = true; };
          }
          // {
            buildOn = "nixos-iso-vm-remote";
          };
      }
      // lib.optionalAttrs isLocalDeploy {
        test-vm-failing = mkInstallable {
          nixos-iso-vm-failing = sshMachines.nixos-iso-vm // {
            autoRollback = true;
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
        inherit (sshMachines) debian-nix-vm;
      };

      # Separate tag for deploying to the Debian VM without preinstalled Nix.
      test-system-manager-nixinstall = mkInstallable {
        debian-nonix-vm = sshMachines.debian-nonix-vm // {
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
            (rootFileSecret "${testflakesDir}/secret-nixinstall-fixture.txt" "/etc/panix-e2e-secret-nixinstall" "0600")
          ];
        };
      };
    };
  };
}
