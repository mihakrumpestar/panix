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
  inherit ((evaluate [ fixture ]).result) flags fleet outputTypes;

  keysEqual = attrs: expected: builtins.attrNames attrs == expected;
  alpha = fleet.flakes.alpha;
  packages = alpha.installables.packages;
  installable = packages.alpha;
  machine = installable.machines.zulu;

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
    outputTypes.desktops = {
      systemLevel = false;
      outputTypeAttr = "desktopProfiles";
    };
  };
  secretWithMode = permissions: {
    inherit permissions;
    remotePath = "/run/secrets/demo";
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
    legacy_output_types = withFixture { output_types.legacy.systemLevel = false; };
    legacy_build_on = [ (webOutput "packages" { build_on = "web"; }) ];
    legacy_ssh_port = onDisabledMachine { bootstrap.kexec.ssh_port = 2222; };
    legacy_activation_mode = withFixture { flags.activation_mode.perType.zLegacy = "test"; };
    legacy_alltypes = withFixture { flags.activationMode.alltypes = "test"; };
    legacy_pertype = withFixture { flags.activationMode.pertype.zLegacy = "test"; };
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
    reserved_url_type = withFixture { outputTypes.url.systemLevel = false; };
    reserved_disabled_type = withFixture { outputTypes.disabled.systemLevel = false; };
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
    port_out_of_range = onDisabledMachine { bootstrap.kexec.sshPort = 65536; };
    empty_command = onInstallable { nix.copyCommand = [ ]; };
    empty_command_argument = onDisabledMachine { rsyncCommand = [ "" ]; };
    zero_permissions = invalidPermissions "0000";
    integer_permissions = invalidPermissions 384;
    runtime_nix_path = onDisabledMachine { hardwareConfig.path = ./testdata/targets.nix; };
    runtime_string_with_context = onDisabledMachine {
      # A synthetic store path exercises the string-context check without a build.
      ssh.identityFile = builtins.appendContext "./id" { ${contextPath}.path = true; };
    };
    missing_system_level = withFixture { outputTypes.invalid = { }; };
    invalid_bootstrap_mode = withFixture {
      outputTypes.invalid = {
        systemLevel = false;
        bootstrapMode = "invalid";
      };
    };
    removed_preset = onInstallable { preset = { }; };
    removed_build_mode = onInstallable { nix.buildMode = "remote"; };
    removed_eval_command = onInstallable { nix.evalCommand = [ "nix" ]; };
    removed_flake_metadata_command = onInstallable { nix.flakeMetadataCommand = [ "nix" ]; };
    removed_fleet_defaults = withFixture { fleet.ssh.username = "root"; };
    removed_flake_attributes = withFixture { fleet.alpha.tags = [ "old" ]; };
    config_flag_is_invocation_only = withFixture { flags.config = "panix.nix"; };
    rollback_generation_is_invocation_only = withFixture { flags.rollbackGeneration = -1; };
    numeric_project_duration = withFixture { flags.runtime.disconnectTimeout = 5000000000; };
  };
in
{
  options_without_project =
    let
      docs = lib.optionAttrSetToDocList (evaluate [ ]).options;
      output = "fleet.<name>.<name>.<name>";
      documented = name: builtins.any (option: option.name == name && option.description != null) docs;
      paths = [
        "${output}.buildOn"
        "${output}.machines"
        "${output}.ssh.hostname"
        "${output}.machines.<name>.bootstrap.kexec.sshPort"
        "${output}.machines.<name>.secrets.*.permissions"
        "flags.activationMode.allTypes"
        "flags.activationMode.perType"
        "outputTypes.<name>.systemLevel"
      ];
    in
    check (lib.genAttrs paths documented);

  valid_imports_and_projected_values = check {
    flake_keys = keysEqual fleet.flakes [
      "alpha"
      "zeta"
    ];
    alpha_url = alpha.url == ".";
    zeta_url = fleet.flakes.zeta.url == "path:../target";
    installable_type_keys = keysEqual alpha.installables [
      "packages"
      "zCustom"
    ];
    package_keys = keysEqual packages [
      "alpha"
      "zulu"
    ];
    enabled_machines = keysEqual installable.machines [ "zulu" ];
    output_type_keys = keysEqual outputTypes [
      "aCustom"
      "zCustom"
    ];
    custom_profile_disabled = !outputTypes.zCustom.setProfile;
    build_on_override = installable.buildOn == "zulu";
    build_on_default = packages.zulu.buildOn == null;
    build_command =
      installable.nix.buildCommand == [
        "nom"
        "build"
      ];
    build_default_flags = installable.nix.buildDefaultFlags == [ ];
    copy_default_flags =
      installable.nix.copyDefaultFlags == [
        "--to"
        "$PANIX_STORE_URL"
        "--no-check-sigs"
      ];
    profile_add_command = installable.nix.profileAddCommand == null;
    nix_env = installable.nix.env == { NIX_CONF_DIR = "./nix"; };
    disabled_flag_omitted = !(machine ? disabled);
    ssh = machine.ssh.port == 2222 && machine.ssh.username == null;
    bootstrap_ssh_hostname = machine.bootstrap.ssh.hostname == null;
    kexec_image = machine.bootstrap.kexec.image == null;
    rsync = machine.rsyncDefaultFlags == [ ] && machine.rsyncCommand == [ "rsync" ];
    generate_command = machine.hardwareConfig.generate.command == [ "nixos-generate-config" ];
    curl_command = machine.bootstrap.nix.curlCommand == [ "curl" ];
    tar_command = machine.bootstrap.kexec.tarCommand == [ "tar" ];
    secret_path = (builtins.head machine.secrets).localPath == "./demo-secret";
    secret_permissions = (builtins.head machine.secrets).permissions == 384;
    default_secret_permissions = (builtins.elemAt machine.secrets 1).permissions == null;
    disk_key_permissions = (builtins.head machine.bootstrap.diskEncryptionKeys).permissions == 1023;
  };

  extension_option_names_are_preserved =
    let
      result =
        (evaluate (withFixture {
          options = lib.genAttrs [
            "extraInfo"
            "extra_info"
            "output_types"
          ] (_: lib.mkOption { type = lib.types.str; });
          config = {
            extraInfo = "camel";
            extra_info = "snake";
            output_types = "marker";
          };
        })).result;
    in
    assert result.extraInfo == "camel";
    assert result.extra_info == "snake";
    assert keysEqual result.outputTypes [ "aCustom" "zCustom" ];
    assert result.output_types == "marker";
    true;

  wrapper_names_are_not_reserved =
    let
      result =
        (evaluate [
          {
            fleet."flakes"."installables"."Tool.beta".machines."Host/01" = { };
            outputTypes.installables = {
              systemLevel = false;
              outputTypeAttr = "customOutput";
            };
          }
        ]).result;
      installables = result.fleet.flakes.flakes.installables;
    in
    assert keysEqual result.fleet.flakes [ "flakes" ];
    assert keysEqual installables [ "installables" ];
    assert keysEqual installables.installables [ "Tool.beta" ];
    assert keysEqual installables.installables."Tool.beta".machines [ "Host/01" ];
    assert keysEqual result.outputTypes [ "installables" ];
    assert result.outputTypes.installables.outputTypeAttr == "customOutput";
    true;

  saved_flags = check {
    output = flags.output == "";
    timeout = flags.timeout == "2h";
    out_links_dir = flags.outLinksDir == ".panix";
    local_machine_hostname = flags.localMachineHostname == "";
    activation_mode =
      flags.activationMode == {
        allTypes = "";
        perType.packages = "switch";
        perType.zCustom = "test";
      };
    activation_mode_all_types =
      (evaluate (withFixture { flags.activationMode.allTypes = "test"; })).result.flags.activationMode.allTypes
      == "test";
    log_file = flags.logging.logFile == "panix.log";
    progress_interval = flags.logging.progressInterval == "10s";
    profile_cpu = flags.profile.cpu == "./panix.cpu";
    snapshot = flags.snapshot.dir == "." && flags.snapshot.onRetry;
    theme = flags.tui.theme == "panix";
    themes_file = flags.tui.themesFile == "./panix-themes.nix";
    command_output_max_height = flags.tui.commandOutputMaxHeight == 8;
    command_output_max_lines = flags.tui.commandOutputMaxLines == 10000;
    runtime =
      flags.runtime == {
        maxConcurrency = 0;
        disconnectTimeout = "5m";
        reconnectTimeout = "10m";
        sshReachabilityTimeout = "2s";
        flakeValidationTimeout = "60s";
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
        activationHooks.post = [ "printf ready" ];
      };
      installableSettings = {
        buildOn = "web";
        nix.copyFlags = [ "--substitute-on-destination" ];
      };
      shorthand = [
        { imports = [ (web (installableSettings // settings)) ]; }
        (web {
          hardwareConfig.path = "./web-hardware.nix";
          ssh.hostname = lib.mkDefault "default.example.com";
          tags = lib.mkBefore [ "deployment" ];
        })
      ];
      explicit = [
        (web (
          installableSettings
          // {
            machines.web = settings // {
              hardwareConfig.path = "./web-hardware.nix";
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
      bareInstallable = bareOutput.fleet.flakes.example.installables.${type}.web;
      readModule =
        { config, ... }:
        {
          flags.localMachineHostname = config.fleet.example.${type}.web.machines.web.ssh.hostname;
        };
    in
    check {
      bare_output_uses_its_name =
        keysEqual bareInstallable.machines [ "web" ]
        && bareOutput == select [ ] [ (web { machines.web = { }; }) ];
      same_projected_fields_and_values = select [ "canary" ] shorthand == select [ "canary" ] explicit;
      explicit_default_does_not_infer_a_machine =
        (select [ ] [ (web { machines = lib.mkOptionDefault { peer = { }; }; }) ])
        == (select [ ] [ (web { machines.peer = { }; }) ]);
      conditional_machine_map_can_be_absent =
        select [ ] [ (web { machines = lib.mkIf false { peer = { }; }; }) ] == bareOutput;
      modules_see_flat_topology =
        (select [ ] (shorthand ++ [ readModule ])).flags.localMachineHostname == "web.example.com";
      custom_output_types =
        if type == "desktops" then
          keysEqual bareOutput.outputTypes [ "desktops" ]
          && bareOutput.outputTypes.desktops.outputTypeAttr == "desktopProfiles"
        else
          bareOutput.outputTypes == { };
      output_name_is_a_tag = (select [ "web" ] shorthand).fleet == (select [ ] explicit).fleet;
      unmatched_machine_is_omitted = (select [ "missing" ] shorthand).fleet.flakes == { };
      disabled_installable_is_omitted =
        (select [ ] (shorthand ++ [ (web { disabled = true; }) ])).fleet.flakes == { };
    }
  );

  permission_modes =
    let
      # The schema accepts strings; the projected result uses numeric bits.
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
      sources = projected.fleet.flakes.alpha.installables.packages.alpha.machines.zulu.secrets;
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
