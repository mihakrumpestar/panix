{
  fleet.flakes.alpha.installables = {
    zCustom.example.machines.target = { };
    packages = {
      zulu.machines.here = { };
      alpha = {
        build_on = "zulu";
        nix = {
          build_command = [
            "nom"
            "build"
          ];
          build_default_flags = [ ];
          copy_default_flags = null;
          env.NIX_CONF_DIR = "./nix";
        };

        machines = {
          zulu = {
            ssh.port = 2222;
            rsync_default_flags = [ ];
            secrets = [
              {
                local_path = "./demo-secret";
                remote_path = "/run/secrets/demo";
                uid = 0;
                gid = 0;
                permissions = "0600";
              }
              {
                command = "printf dummy";
                remote_path = "/run/secrets/other";
              }
            ];
            bootstrap.disk_encryption_keys = [
              {
                local_path = "./demo-key";
                remote_path = "/test-key";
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

  output_types.aCustom.system_level = true;
}
