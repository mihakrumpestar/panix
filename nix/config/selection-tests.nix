{ lib, builtinOutputTypes }:
let
  fixture = {
    flags.tags = lib.mkDefault [ "canary" ];

    fleet = {
      zeta.packages.remote.machines.host = { };
      "lab/flake" = {
        packages = {
          other.machines.here = { };
          disabled-output = {
            disabled = true;
            machines.disabled-output-child.tags = [ "canary" ];
          };
        };
        nixosConfigurations = {
          zulu.machines.peer = { };
          cfg0.machines = {
            m1 = { };
            m0.tags = [ "canary" ];
            disabled-machine = {
              disabled = true;
              tags = [ "canary" ];
            };
          };
          empty-after-disable.machines.never-enabled.disabled = true;
        };
      };
      disabled-flake = {
        disabled = true;
        nixosConfigurations.cfg0.machines.disabled-flake-child.tags = [ "canary" ];
      };
    };
  };
  evaluate =
    tagOverride: modules:
    (import ./eval.nix {
      inherit lib tagOverride builtinOutputTypes;
      modules = [ fixture ] ++ modules;
    }).result;
  select = tagOverride: evaluate tagOverride [ ];

  keys = map (entry: entry.key);
  firstValue = entries: (builtins.head entries).value;
  only =
    key: pairs:
    assert keys pairs == [ key ];
    firstValue pairs;
  labOnly = result: (only "lab/flake" result.fleet.flakes).installables;
  nixosOnly = result: only "nixosConfigurations" (labOnly result);
  cfgMachines = result: (only "cfg0" (nixosOnly result)).machines;

  expectSelectedKeys =
    project: tags: expected:
    let
      actual = keys (project (select tags));
    in
    actual == expected
    || throw "Tags ${builtins.toJSON tags}: expected keys ${builtins.toJSON expected}, got ${builtins.toJSON actual}";

  labOutputTypeKeys = [
    "nixosConfigurations"
    "packages"
  ];
  nixosInstallableKeys = [
    "cfg0"
    "zulu"
  ];
  enabledCfgMachineKeys = [
    "m0"
    "m1"
  ];
in
{
  saved_default =
    let
      result = select null;
    in
    assert result.flags.tags == [ "canary" ];
    assert (only "m0" (cfgMachines result)).tags == [ "canary" ];
    true;

  saved_merge =
    let
      result = evaluate null [
        { flags.tags = lib.mkBefore [ "m1" ]; }
        { flags.tags = [ "m0" ]; }
      ];
    in
    assert
      result.flags.tags == [
        "m1"
        "m0"
      ];
    assert keys (cfgMachines result) == enabledCfgMachineKeys;
    true;

  exact_flake_key =
    assert expectSelectedKeys labOnly [ "lab/flake" ] labOutputTypeKeys;
    assert
      (select [
        "lab"
        "flake"
      ]).fleet.flakes == [ ];
    true;

  output_type_key = expectSelectedKeys nixosOnly [ "nixosConfigurations" ] nixosInstallableKeys;

  attr_key = expectSelectedKeys cfgMachines [ "cfg0" ] enabledCfgMachineKeys;

  invocation_override =
    let
      result = select [ "m1" ];
    in
    assert result.flags.tags == [ "m1" ];
    assert (only "m1" (cfgMachines result)).tags == [ ];
    true;

  explicit_or_implicit = expectSelectedKeys cfgMachines [
    "m1"
    "canary"
  ] enabledCfgMachineKeys;

  empty_key_is_not_an_implicit_tag =
    assert
      (evaluate
        [ "" ]
        [
          { fleet."".packages.output.machines.host = { }; }
        ]
      ).fleet.flakes == [ ];
    true;

  explicit_empty_keeps_all_enabled_in_order =
    let
      result = select [ ];
      lab = firstValue result.fleet.flakes;
      outputs = firstValue lab.installables;
      cfg = firstValue outputs;
    in
    assert result.flags.tags == [ ];
    assert
      keys result.fleet.flakes == [
        "lab/flake"
        "zeta"
      ];
    assert keys lab.installables == labOutputTypeKeys;
    assert keys outputs == nixosInstallableKeys;
    assert keys cfg.machines == enabledCfgMachineKeys;
    assert !(lab ? disabled) && !(cfg ? disabled);
    true;

  disabled_ancestors_and_leaves_do_not_match =
    assert
      (select [
        "disabled-flake-child"
        "disabled-output-child"
        "disabled-machine"
        "never-enabled"
      ]).fleet.flakes == [ ];
    true;

  invalid_excluded_node_is_rejected =
    assert
      !(builtins.tryEval (
        evaluate
          [ "m1" ]
          [
            {
              fleet."lab/flake".nixosConfigurations.cfg0.machines.m0.bootstrap.ssh.hostnmae = "typo";
            }
          ]
      )).success;
    true;

  invalid_excluded_inline_machine_is_rejected =
    assert
      !(builtins.tryEval (
        evaluate
          [ "m1" ]
          [
            {
              fleet."lab/flake".packages.bad.ssh.port = 65536;
            }
          ]
      )).success;
    true;
}
