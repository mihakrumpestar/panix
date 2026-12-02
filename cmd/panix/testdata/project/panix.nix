{
  imports = [ ./common.nix ];

  fleet.flakes.local.installables.nixosConfigurations = {
    web = {
      build_on = "z-builder";
      nix.build_command = [
        "sh"
        "-c"
        "touch unexpected-build; exit 7"
      ];
      machines = {
        a-peer.ssh = {
          hostname = "127.0.0.2";
          port = 1;
        };
        z-builder.ssh = {
          hostname = "127.0.0.1";
          port = 1;
        };
      };
    };

    excluded.machines.excluded.ssh = {
      hostname = "127.0.0.3";
      port = 1;
    };
  };
}
