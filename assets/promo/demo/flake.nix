{
  description = "Panix promo fleet";

  inputs.nixpkgs.url = "nixpkgs";

  outputs = { self, nixpkgs }: let
    system = "x86_64-linux";
    pkgs = nixpkgs.legacyPackages.${system};

    # A NixOS system as a real build: Nix's own phases, a closure with
    # bin/switch-to-configuration, and an activation that prints what systemd
    # switching prints. The version carries builtins.currentTime so every deploy
    # builds instead of reusing a cached closure, which is what puts build logs
    # on screen; the demo config passes --impure to allow it.
    host = name: cfg: pkgs.stdenv.mkDerivation {
      pname = "nixos-system-${name}";
      version = "26.11.20261101.${toString (builtins.currentTime / 60)}";
      dontUnpack = true;

      buildPhase = ''
        echo "evaluating module set for ${name}"
        sleep 0.4
        echo "  hosts/${name}/hardware-configuration.nix"
        echo "  hosts/${name}/default.nix"
        echo "  modules/services/${cfg.service}.nix"
        sleep 0.4
        echo "building ${toString cfg.derivations} derivations"
        sleep 0.5
        echo "  building /nix/store/…-etc.drv"
        echo "  building /nix/store/…-system-units.drv"
        echo "  building /nix/store/…-unit-${cfg.unit}.drv"
        sleep 0.5
      '';

      installPhase = ''
        mkdir -p $out/bin
        cat > $out/bin/switch-to-configuration <<'SH'
        #!/bin/sh
        set -eu
        mode=''${1:-switch}

        if [ "$mode" = dry-activate ]; then
          echo "would restart: ${cfg.unit}"
          exit 0
        fi

        ${cfg.fail}

        echo "activating the configuration..."
        sleep 0.4
        echo "setting up /etc..."
        sleep 0.4
        echo "restarting the following units: ${cfg.unit}"
        sleep 0.4
        echo "starting the following units: ${cfg.service}.timer"
        sleep 0.3
        echo "reloading user units for alice..."
        SH
        chmod +x $out/bin/switch-to-configuration
      '';
    };

    # A home-manager generation, entered through activate like the real one.
    home = user: cfg: pkgs.stdenv.mkDerivation {
      pname = "home-manager-generation";
      version = cfg.generation;
      dontUnpack = true;

      buildPhase = ''
        echo "building home-manager generation ${cfg.generation} for ${user}"
        sleep 0.4
        echo "  linking ${cfg.packages} packages into the profile"
        sleep 0.3
        echo "  writing activation script"
      '';

      installPhase = ''
        mkdir -p $out
        cat > $out/activate <<'SH'
        #!/bin/sh
        set -eu

        echo "Starting home-manager activation"
        sleep 0.5
        echo "reloading profile ${user}"
        echo "linking dotfiles into ~/.config"
        sleep 0.5
        echo "checking ${cfg.packages} installed packages"
        sleep 0.4
        echo "Finished home-manager activation"
        SH
        chmod +x $out/activate
      '';
    };
  in {
    nixosConfigurations = {
      edge-01 = host "edge-01" { service = "edge-proxy"; unit = "nginx.service"; derivations = 61; fail = ""; };
      edge-02 = host "edge-02" { service = "edge-proxy"; unit = "nginx.service"; derivations = 61; fail = ""; };
      edge-03 = host "edge-03" { service = "edge-proxy"; unit = "nginx.service"; derivations = 61; fail = ""; };

      metrics-01 = host "metrics-01" { service = "telemetry"; unit = "telegraf.service"; derivations = 58; fail = ""; };
      metrics-02 = host "metrics-02" { service = "telemetry"; unit = "telegraf.service"; derivations = 58; fail = ""; };

      api-01 = host "api-01" { service = "payments"; unit = "payments-api.service"; derivations = 64; fail = ""; };
      api-02 = host "api-02" { service = "payments"; unit = "payments-api.service"; derivations = 64; fail = ""; };
      api-03 = host "api-03" { service = "payments"; unit = "payments-api.service"; derivations = 64; fail = ""; };

      worker-01 = host "worker-01" { service = "workers"; unit = "worker-pool.service"; derivations = 57; fail = ""; };
      worker-02 = host "worker-02" { service = "workers"; unit = "worker-pool.service"; derivations = 57; fail = ""; };
      worker-03 = host "worker-03" { service = "workers"; unit = "worker-pool.service"; derivations = 57; fail = ""; };
      worker-04 = host "worker-04" { service = "workers"; unit = "worker-pool.service"; derivations = 57; fail = ""; };

      # cache-01 fails its first activation, so the retry clip has a real
      # failure to recover. cut.sh clears the marker before every recording.
      cache-01 = host "cache-01" {
        service = "session-store"; unit = "redis.service"; derivations = 55;
        fail = ''
          if [ ! -f /tmp/demo/.retried ]; then
            touch /tmp/demo/.retried
            echo "error: failed to start redis.service: timed out after 5s" >&2
            exit 1
          fi
        '';
      };
      cache-02 = host "cache-02" { service = "session-store"; unit = "redis.service"; derivations = 55; fail = ""; };

      auth-01 = host "auth-01" { service = "auth"; unit = "auth-service.service"; derivations = 59; fail = ""; };
      auth-02 = host "auth-02" { service = "auth"; unit = "auth-service.service"; derivations = 59; fail = ""; };

      search-01 = host "search-01" { service = "search"; unit = "search-index.service"; derivations = 63; fail = ""; };
      backup-01 = host "backup-01" { service = "backup"; unit = "backup-agent.service"; derivations = 52; fail = ""; };
    };

    homeConfigurations = {
      alice.activationPackage = home "alice" { generation = "88"; packages = "148"; };
      bob.activationPackage = home "bob" { generation = "41"; packages = "62"; };
    };
  };
}
