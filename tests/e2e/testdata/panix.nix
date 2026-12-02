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

  mkSSH = port: {
    inherit port;
    hostname = "127.0.0.1";
    username = "root";
    identity_file = inputs.keyPath;
    disable_strict_key_checking = true;
  };
  isoSSH = mkSSH 10022;
  kexecSSH = mkSSH 10023;
  remoteISOSSH = mkSSH 10025;
  remoteKexecSSH = mkSSH 10026;
  debianNixSSH = mkSSH 10027;
  debianNonixSSH = mkSSH 10028;

  isoAndDebianNixMachines = {
    nixos-iso-vm.ssh = isoSSH;
    debian-nix-vm.ssh = debianNixSSH;
  };

  mkBootstrap = ssh: hooks: {
    inherit ssh;
    post_bootstrap_provisioned_hooks = [ "waitForOnline" ] ++ hooks;
  };

  mkKexecBootstrap =
    ssh: hooks:
    mkBootstrap ssh hooks
    // {
      kexec = {
        image = inputs.kexecInstallerPath;
        ssh_port = ssh.port;
      };
    };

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
          test-vm = {
            nix = buildNix;
            machines.nixos-iso-vm = {
              inherit secrets;
              ssh = isoSSH;
            }
            // lib.optionalAttrs isBootstrap {
              # Inspect in the installer generates this on the runner.
              hardware_config.path = inputs.isoHardwareConfigPath;
              bootstrap = mkBootstrap isoSSH [ ];
            };
          };

          test-vm-kexec = {
            nix = buildNix;
            machines.kexec-vm = {
              ssh = kexecSSH;
            }
            // lib.optionalAttrs isBootstrap {
              # The target flake imports this file from its own source tree;
              # generate it after kexec and before the disko build.
              hardware_config.path = inputs.kexecHardwareConfigPath;
              bootstrap = mkKexecBootstrap kexecSSH [ "touch /tmp/e2e-hook-ran" ];
            };
          };
        }
        // lib.optionalAttrs isRemote {
          test-vm-remote = {
            nix = buildNix;
            build_on = "nixos-iso-vm-remote";
            machines = {
              nixos-iso-vm-remote = {
                inherit secrets;
                ssh = remoteISOSSH;
              }
              // lib.optionalAttrs isBootstrap {
                bootstrap = mkBootstrap remoteISOSSH [ ];
              };

              kexec-vm-remote = {
                ssh = remoteKexecSSH;
              }
              // lib.optionalAttrs isBootstrap {
                bootstrap = mkKexecBootstrap remoteKexecSSH [ ];
              };
            };
          };
        }
        // lib.optionalAttrs isLocalDeploy {
          test-vm-failing = {
            nix = buildNix;
            machines.nixos-iso-vm-failing = {
              ssh = isoSSH;
              auto_rollback = true;
            };
          };
        };
    }
    // lib.optionalAttrs isLocalDeploy {
      homeConfigurations = {
        test-home = {
          nix = buildNix;
          machines = isoAndDebianNixMachines;
        };
        test-home-alice = {
          nix = buildNix;
          user = "alice";
          machines = isoAndDebianNixMachines;
        };
      };

      packages.test-package = {
        nix = buildNix;
        # Use a login shell that sources /etc/profile.d/nix.sh on Debian.
        user = "root";
        machines = isoAndDebianNixMachines;
      };

      maidConfigurations.test-maid = {
        nix = buildNix;
        # Run with root's home so verification finds the marker there.
        user = "root";
        machines = isoAndDebianNixMachines;
      };

      systemConfigs = {
        test-system-manager = {
          nix = buildNix;
          machines.debian-nix-vm.ssh = debianNixSSH;
        };

        # Separate tag for deploying to the Debian VM without preinstalled Nix.
        test-system-manager-nixinstall = {
          nix = buildNix;
          machines.debian-nonix-vm = {
            ssh = debianNonixSSH;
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
