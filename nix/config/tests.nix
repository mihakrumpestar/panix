{ lib, contextPath }:
let
  fixture = ./testdata/panix.nix;
  evaluate = modules: import ./eval.nix { inherit lib modules; };
  inherit ((evaluate [ fixture ]).result) flags fleet output_types;

  keys = map (entry: entry.key);
  firstValue = entries: (builtins.head entries).value;
  alpha = firstValue fleet.flakes;
  packages = firstValue alpha.installables;
  installable = firstValue packages;
  machine = firstValue installable.machines;

  withFixture = definitions: [
    fixture
    definitions
  ];
  onInstallable = definitions: withFixture (lib.setAttrByPath installablePath definitions);
  onDisabledMachine =
    definitions:
    withFixture (
      lib.setAttrByPath (
        installablePath
        ++ [
          "machines"
          "alpha"
        ]
      ) definitions
    );
  installablePath = [
    "fleet"
    "flakes"
    "alpha"
    "installables"
    "packages"
    "alpha"
  ];
  secretWithMode = permissions: {
    inherit permissions;
    remote_path = "/run/secrets/demo";
    command = "printf dummy";
  };
  invalidPermissions = permissions: onDisabledMachine { secrets = [ (secretWithMode permissions) ]; };

  invalid = {
    missing_fleet = [ ];
    empty_flakes = [ { fleet.flakes = { }; } ];
    empty_installables = [ { fleet.flakes.example.installables.packages = { }; } ];
    empty_machines = [ { fleet.flakes.example.installables.packages.example.machines = { }; } ];
    nested_typo_on_disabled_node = onDisabledMachine { bootstrap.ssh.hostnmae = "typo"; };
    wrong_port_type = onDisabledMachine { ssh.port = "2222"; };
    port_out_of_range = onDisabledMachine { bootstrap.kexec.ssh_port = 65536; };
    empty_command = onInstallable { nix.copy_command = [ ]; };
    empty_command_argument = onDisabledMachine { rsync_command = [ "" ]; };
    zero_permissions = invalidPermissions "0000";
    integer_permissions = invalidPermissions 384;
    runtime_nix_path = onDisabledMachine { hardware_config.path = ./testdata/targets.nix; };
    runtime_string_with_context = onDisabledMachine {
      # A synthetic store path exercises the string-context check without a build.
      ssh.identity_file = builtins.appendContext "./id" { ${contextPath}.path = true; };
    };
    missing_system_level = withFixture { output_types.invalid = { }; };
    invalid_bootstrap_mode = withFixture {
      output_types.invalid = {
        system_level = false;
        bootstrap_mode = "invalid";
      };
    };
    removed_preset = onInstallable { preset = { }; };
    removed_build_mode = onInstallable { nix.build_mode = "remote"; };
    removed_eval_command = onInstallable { nix.eval_command = [ "nix" ]; };
    removed_flake_metadata_command = onInstallable { nix.flake_metadata_command = [ "nix" ]; };
    removed_fleet_defaults = withFixture { fleet.ssh.username = "root"; };
    removed_flake_attributes = withFixture { fleet.flakes.alpha.tags = [ "old" ]; };
    removed_installable_attributes = onInstallable { ssh.username = "root"; };
    config_flag_is_invocation_only = withFixture { flags.config = "panix.nix"; };
    rollback_generation_is_invocation_only = withFixture { flags.rollback_generation = -1; };
    numeric_project_duration = withFixture { flags.runtime.disconnect_timeout = 5000000000; };
  };
in
{
  options_without_project =
    let
      docs = lib.optionAttrSetToDocList (evaluate [ ]).options;
      documented =
        name: builtins.any (option: lib.last option.loc == name && option.description != null) docs;
    in
    assert documented "build_on" && documented "permissions" && documented "system_level";
    true;

  valid_imports_and_wire_values =
    assert
      keys fleet.flakes == [
        "alpha"
        "zeta"
      ];
    assert alpha.url == ".";
    assert (builtins.elemAt fleet.flakes 1).value.url == "path:../target";
    assert
      keys alpha.installables == [
        "packages"
        "zCustom"
      ];
    assert
      keys packages == [
        "alpha"
        "zulu"
      ];
    assert keys installable.machines == [ "zulu" ];
    assert
      keys output_types == [
        "aCustom"
        "zCustom"
      ];
    assert !(builtins.elemAt output_types 1).value.set_profile;
    assert installable.build_on == "zulu";
    assert (builtins.elemAt packages 1).value.build_on == null;
    assert
      installable.nix.build_command == [
        "nom"
        "build"
      ];
    assert installable.nix.build_default_flags == [ ];
    assert
      installable.nix.copy_default_flags == [
        "--to"
        "$PANIX_STORE_URL"
        "--no-check-sigs"
      ];
    assert installable.nix.profile_add_command == null;
    assert installable.nix.env == { NIX_CONF_DIR = "./nix"; };
    assert !(machine ? disabled);
    assert machine.ssh.port == 2222;
    assert machine.ssh.username == null;
    assert machine.bootstrap.ssh.hostname == null;
    assert machine.bootstrap.kexec.image == null;
    assert machine.rsync_default_flags == [ ];
    assert machine.rsync_command == [ "rsync" ];
    assert machine.hardware_config.generate.command == [ "nixos-generate-config" ];
    assert machine.bootstrap.nix.curl_command == [ "curl" ];
    assert machine.bootstrap.kexec.tar_command == [ "tar" ];
    assert (builtins.head machine.secrets).local_path == "./demo-secret";
    assert (builtins.head machine.secrets).permissions == 384;
    assert (builtins.elemAt machine.secrets 1).permissions == null;
    assert (builtins.head machine.bootstrap.disk_encryption_keys).permissions == 1023;
    true;

  saved_flags =
    assert flags.output == "";
    assert flags.timeout == "2h";
    assert flags.out_links_dir == ".panix";
    assert flags.local_machine_hostname == "";
    assert
      flags.activation_mode == {
        alltypes = "";
        pertype.packages = "switch";
      };
    assert flags.logging.log_file == "panix.log";
    assert flags.logging.progress_interval == "10s";
    assert flags.profile.cpu == "./panix.cpu";
    assert flags.snapshot.dir == "." && flags.snapshot.on_retry;
    assert flags.tui.theme == "panix";
    assert flags.tui.themes_file == "./panix-themes.nix";
    assert flags.tui.command_output_max_height == 8;
    assert flags.tui.command_output_max_lines == 10000;
    assert
      flags.runtime == {
        max_concurrency = 0;
        disconnect_timeout = "5m";
        reconnect_timeout = "10m";
        ssh_reachability_timeout = "2s";
        flake_validation_timeout = "60s";
      };
    true;

  selection = import ./selection-tests.nix { inherit lib; };

  permission_modes =
    let
      # The schema accepts strings; the Go wire format uses numeric bits.
      modes = {
        "0001" = 1;
        "0010" = 8;
        "0100" = 64;
        "0600" = 384;
        "0640" = 416;
        "0700" = 448;
        "0755" = 493;
        "1777" = 1023;
        "4755" = 2541;
        "7777" = 4095;
      };
      projected =
        (evaluate (onInstallable {
          machines.zulu.secrets = lib.mkForce (map secretWithMode (builtins.attrNames modes));
        })).result;
      selectedFlake = firstValue projected.fleet.flakes;
      selectedOutput = firstValue (firstValue selectedFlake.installables);
      sources = (firstValue selectedOutput.machines).secrets;
      rejects = value: !(builtins.tryEval (evaluate (invalidPermissions value)).result).success;
    in
    assert map (source: source.permissions) sources == builtins.attrValues modes;
    assert builtins.all rejects [
      ""
      "-600"
      "0O600"
      "0o10000"
      "0o600"
      "0o999"
      "10000"
      "409"
      "448"
      "600"
      "800"
      "999"
      "abc"
    ];
    true;

  rejected = builtins.mapAttrs (
    name: modules:
    if (builtins.tryEval ((evaluate modules).result)).success then
      throw "Invalid project configuration was accepted: ${name}"
    else
      true
  ) invalid;
}
