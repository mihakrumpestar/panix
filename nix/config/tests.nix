{ lib, contextPath }:
let
  fixture = ./testdata/panix.nix;
  # Match the CLI's preset registry.
  builtinOutputTypes = [
    "darwinConfigurations"
    "homeConfigurations"
    "maidConfigurations"
    "nixOnDroidConfigurations"
    "nixosConfigurations"
    "packages"
    "systemConfigs"
  ];
  evaluate = modules: import ./eval.nix { inherit lib modules builtinOutputTypes; };
  rejects = modules: !(builtins.tryEval ((evaluate modules).result)).success;
  check =
    cases:
    builtins.all (name: cases.${name} || throw "Check failed: ${name}") (builtins.attrNames cases);
  inherit ((evaluate [ fixture ]).result) flags fleet output_types;

  keysEqual = entries: expected: map (entry: entry.key) entries == expected;
  firstValue = entries: (builtins.head entries).value;
  alpha = firstValue fleet.flakes;
  packages = firstValue alpha.installables;
  installable = firstValue packages;
  machine = firstValue installable.machines;

  withFixture = definitions: [
    fixture
    definitions
  ];
  onInstallable = definitions: withFixture { fleet.alpha.packages.alpha = definitions; };
  onDisabledMachine = definitions: onInstallable { machines.alpha = definitions; };
  webOutput = type: definitions: {
    fleet.example.${type}.web = definitions;
  };
  customType = {
    output_types.desktops = {
      system_level = false;
      output_type_attr = "desktopProfiles";
    };
  };
  secretWithMode = permissions: {
    inherit permissions;
    remote_path = "/run/secrets/demo";
    command = "printf dummy";
  };
  invalidPermissions = permissions: onDisabledMachine { secrets = [ (secretWithMode permissions) ]; };

  invalid = {
    missing_fleet = [ ];
    empty_flakes = [ { fleet = { }; } ];
    empty_installables = [ { fleet.example.packages = { }; } ];
    metadata_only_flake = [ { fleet.example.disabled = true; } ];
    empty_machines = [ { fleet.example.packages.example.machines = { }; } ];
    empty_default_machines = [
      customType
      (webOutput "desktops" { machines = lib.mkOptionDefault { }; })
    ];
    legacy_flakes_wrapper = [ { fleet.flakes.example.packages.tool.machines.host = { }; } ];
    legacy_installables_wrapper = [
      { fleet.example.installables.packages.tool.machines.host = { }; }
    ];
    unknown_empty_group = withFixture { fleet.alpha.urll = { }; };
    unknown_type_on_disabled_flake = withFixture {
      fleet.example = {
        disabled = true;
        undeclared.tool = { };
      };
    };
    reserved_url_type = withFixture { output_types.url.system_level = false; };
    reserved_disabled_type = withFixture { output_types.disabled.system_level = false; };
    empty_nixos_machines = [ (webOutput "nixosConfigurations" { machines = { }; }) ];
    mixed_nixos_machine_settings = [
      (webOutput "nixosConfigurations" { machines = lib.mkDefault { peer = { }; }; })
      (webOutput "nixosConfigurations" { ssh.hostname = "web.example.com"; })
    ];
    mixed_imported_machine_settings = onInstallable { ssh.username = "root"; };
    mixed_disabled_machine_settings = [
      customType
      (webOutput "desktops" { machines = lib.mkOptionDefault { peer = { }; }; })
      (webOutput "desktops" {
        disabled = true;
        tags = [ ];
      })
    ];
    invalid_disabled_inline_machine = [
      (webOutput "packages" {
        disabled = true;
        ssh.port = 65536;
      })
    ];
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
    removed_flake_attributes = withFixture { fleet.alpha.tags = [ "old" ]; };
    config_flag_is_invocation_only = withFixture { flags.config = "panix.nix"; };
    rollback_generation_is_invocation_only = withFixture { flags.rollback_generation = -1; };
    numeric_project_duration = withFixture { flags.runtime.disconnect_timeout = 5000000000; };
  };
in
{
  options_without_project =
    let
      docs = lib.optionAttrSetToDocList (evaluate [ ]).options;
      output = "fleet.<name>.<name>.<name>";
      documented = name: builtins.any (option: option.name == name && option.description != null) docs;
      paths = [
        "${output}.build_on"
        "${output}.machines"
        "${output}.ssh.hostname"
        "${output}.machines.<name>.secrets.*.permissions"
        "output_types.<name>.system_level"
      ];
    in
    check (lib.genAttrs paths documented);

  valid_imports_and_wire_values = check {
    flake_order = keysEqual fleet.flakes [
      "alpha"
      "zeta"
    ];
    alpha_url = alpha.url == ".";
    zeta_url = (builtins.elemAt fleet.flakes 1).value.url == "path:../target";
    installable_type_order = keysEqual alpha.installables [
      "packages"
      "zCustom"
    ];
    package_order = keysEqual packages [
      "alpha"
      "zulu"
    ];
    enabled_machines = keysEqual installable.machines [ "zulu" ];
    output_type_order = keysEqual output_types [
      "aCustom"
      "zCustom"
    ];
    custom_profile_disabled = !(builtins.elemAt output_types 1).value.set_profile;
    build_on_override = installable.build_on == "zulu";
    build_on_default = (builtins.elemAt packages 1).value.build_on == null;
    build_command =
      installable.nix.build_command == [
        "nom"
        "build"
      ];
    build_default_flags = installable.nix.build_default_flags == [ ];
    copy_default_flags =
      installable.nix.copy_default_flags == [
        "--to"
        "$PANIX_STORE_URL"
        "--no-check-sigs"
      ];
    profile_add_command = installable.nix.profile_add_command == null;
    nix_env = installable.nix.env == { NIX_CONF_DIR = "./nix"; };
    disabled_flag_omitted = !(machine ? disabled);
    ssh = machine.ssh.port == 2222 && machine.ssh.username == null;
    bootstrap_ssh_hostname = machine.bootstrap.ssh.hostname == null;
    kexec_image = machine.bootstrap.kexec.image == null;
    rsync = machine.rsync_default_flags == [ ] && machine.rsync_command == [ "rsync" ];
    generate_command = machine.hardware_config.generate.command == [ "nixos-generate-config" ];
    curl_command = machine.bootstrap.nix.curl_command == [ "curl" ];
    tar_command = machine.bootstrap.kexec.tar_command == [ "tar" ];
    secret_path = (builtins.head machine.secrets).local_path == "./demo-secret";
    secret_permissions = (builtins.head machine.secrets).permissions == 384;
    default_secret_permissions = (builtins.elemAt machine.secrets 1).permissions == null;
    disk_key_permissions = (builtins.head machine.bootstrap.disk_encryption_keys).permissions == 1023;
  };

  wrapper_names_are_not_reserved =
    let
      result =
        (evaluate [
          {
            fleet."flakes"."installables".tool.machines.host = { };
            output_types.installables.system_level = false;
          }
        ]).result;
    in
    assert keysEqual result.fleet.flakes [ "flakes" ];
    assert keysEqual (firstValue result.fleet.flakes).installables [ "installables" ];
    true;

  saved_flags = check {
    output = flags.output == "";
    timeout = flags.timeout == "2h";
    out_links_dir = flags.out_links_dir == ".panix";
    local_machine_hostname = flags.local_machine_hostname == "";
    activation_mode =
      flags.activation_mode == {
        alltypes = "";
        pertype.packages = "switch";
      };
    log_file = flags.logging.log_file == "panix.log";
    progress_interval = flags.logging.progress_interval == "10s";
    profile_cpu = flags.profile.cpu == "./panix.cpu";
    snapshot = flags.snapshot.dir == "." && flags.snapshot.on_retry;
    theme = flags.tui.theme == "panix";
    themes_file = flags.tui.themes_file == "./panix-themes.nix";
    command_output_max_height = flags.tui.command_output_max_height == 8;
    command_output_max_lines = flags.tui.command_output_max_lines == 10000;
    runtime =
      flags.runtime == {
        max_concurrency = 0;
        disconnect_timeout = "5m";
        reconnect_timeout = "10m";
        ssh_reachability_timeout = "2s";
        flake_validation_timeout = "60s";
      };
  };

  selection = import ./selection-tests.nix { inherit lib builtinOutputTypes; };

  single_machine = lib.genAttrs (builtinOutputTypes ++ [ "desktops" ]) (
    type:
    let
      web = webOutput type;
      settings = {
        ssh.hostname = "web.example.com";
        ssh.port = 2222;
        tags = [ "canary" ];
        secrets = [ (secretWithMode "0600") ];
        bootstrap.ssh.hostname = "installer.example.com";
        activation_hooks.post = [ "printf ready" ];
      };
      installableSettings = {
        build_on = "web";
        nix.copy_flags = [ "--substitute-on-destination" ];
      };
      shorthand = [
        { imports = [ (web (installableSettings // settings)) ]; }
        (web {
          hardware_config.path = "./web-hardware.nix";
          ssh.hostname = lib.mkDefault "default.example.com";
          tags = lib.mkBefore [ "deployment" ];
        })
      ];
      explicit = [
        (web (
          installableSettings
          // {
            machines.web = settings // {
              hardware_config.path = "./web-hardware.nix";
              tags = [
                "deployment"
                "canary"
              ];
            };
          }
        ))
      ];
      select =
        tags: modules:
        (import ./eval.nix {
          inherit lib builtinOutputTypes;
          modules = lib.optional (type == "desktops") customType ++ modules;
          tagOverride = tags;
        }).result;
      bareOutput = select [ ] [ (web { }) ];
      bareFlake = firstValue bareOutput.fleet.flakes;
      bareInstallable = firstValue (firstValue bareFlake.installables);
      readModule =
        { config, ... }:
        {
          flags.local_machine_hostname = config.fleet.example.${type}.web.machines.web.ssh.hostname;
        };
    in
    check {
      bare_output_uses_its_name =
        keysEqual bareInstallable.machines [ "web" ]
        && bareOutput == select [ ] [ (web { machines.web = { }; }) ];
      same_wire_fields_and_values = select [ "canary" ] shorthand == select [ "canary" ] explicit;
      explicit_default_does_not_infer_a_machine =
        (select [ ] [ (web { machines = lib.mkOptionDefault { peer = { }; }; }) ])
        == (select [ ] [ (web { machines.peer = { }; }) ]);
      conditional_machine_map_can_be_absent =
        select [ ] [ (web { machines = lib.mkIf false { peer = { }; }; }) ] == bareOutput;
      modules_see_flat_topology =
        (select [ ] (shorthand ++ [ readModule ])).flags.local_machine_hostname == "web.example.com";
      custom_output_type_attr =
        type != "desktops" || (firstValue bareOutput.output_types).output_type_attr == "desktopProfiles";
      output_name_is_a_tag = (select [ "web" ] shorthand).fleet == (select [ ] explicit).fleet;
      unmatched_machine_is_omitted = (select [ "missing" ] shorthand).fleet.flakes == [ ];
      disabled_installable_is_omitted =
        (select [ ] (shorthand ++ [ (web { disabled = true; }) ])).fleet.flakes == [ ];
    }
  );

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
    in
    assert map (source: source.permissions) sources == builtins.attrValues modes;
    assert builtins.all (permissions: rejects (invalidPermissions permissions)) [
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
    if rejects modules then true else throw "Invalid project configuration was accepted: ${name}"
  ) invalid;
}
