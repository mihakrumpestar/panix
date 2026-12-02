let
  keyPath = "/tmp/disko-encryption-password.txt";
  disk = "/dev/nvme0n1p2";

  encryptedMachine = name: hooks: {
    machines.${name}.bootstrap = {
      disk_encryption_keys = [
        {
          local_path = keyPath;
          remote_path = keyPath;
        }
      ];
      post_bootstrap_hooks = hooks;
    };
  };

  enrollTpm = device:
    ''systemd-cryptenroll --unlock-key-file=${keyPath} --tpm2-device=auto --tpm2-with-pin=no --tpm2-pcrs="" --wipe-slot=all ${device}'';
in
{
  flags = {
    timeout = "5500s";
    local_machine_hostname = "tmp";
  };

  fleet.flakes.infrastructure = {
    url = "../infrastructure";
    installables.nixosConfigurations = {
      # For the three personal/work machines, enroll FIDO2 interactively after reboot:
      # systemd-cryptenroll --fido2-device=auto --fido2-with-client-pin=no --fido2-with-user-presence=yes --wipe-slot=all /dev/nvme0n1p2
      personal-workstation = encryptedMachine "personal-workstation" [ ];
      personal-laptop = encryptedMachine "personal-laptop" [ ];
      mihakrumpestar-work-laptop = encryptedMachine "mihakrumpestar-work-laptop" [ ];

      vm-01.machines.vm-01 = { };

      personal-vps-02 = {
        nix.copy_flags = [ "--substitute-on-destination" ]; # Faster transfers on public instances.
        machines.personal-vps-02 = { };
      };

      kiosk = encryptedMachine "kiosk" [ (enrollTpm disk) ];
    };
  };
}
