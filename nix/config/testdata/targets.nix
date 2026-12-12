{
  fleet.alpha = {
    zCustom.example.machines.target = { };
    packages = {
      zulu.machines.here = { };
      alpha = {
        buildOn = "zulu";
        nix = {
          buildCommand = [
            "nom"
            "build"
          ];
          buildDefaultFlags = [ ];
          copyDefaultFlags = null;
          nixosInstallFlags = [ "--no-channel-copy" ];
          env.NIX_CONF_DIR = "./nix";
        };

        machines = {
          zulu = {
            ssh.port = 2222;
            rsyncDefaultFlags = [ ];
            secrets = [
              {
                localPath = "./demo-secret";
                remotePath = "/run/secrets/demo";
                uid = 0;
                gid = 0;
                permissions = "0600";
              }
              {
                command = "printf dummy";
                remotePath = "/run/secrets/other";
              }
            ];
            bootstrap.ssh.identityFile = "./installer-key";
            bootstrap.kexec.sshPort = 2223;
            bootstrap.diskEncryptionKeys = [
              {
                localPath = "./demo-key";
                remotePath = "/test-key";
                permissions = "1777";
              }
            ];
          };
          alpha = {
            disabled = true;
            tags = [ "canary" ];
          };
        };
      };
    };
  };

  outputTypes.aCustom.systemLevel = true;
}
