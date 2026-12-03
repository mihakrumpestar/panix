{ lib }:
let
  fixture = {
    flags.tags = lib.mkDefault [ "canary" ];

    fleet.flakes = {
      zeta.installables.packages.remote.machines.host = { };
      "lab/flake".installables = {
        packages.other.machines.here = { };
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
        pruned.disabled-output = {
          disabled = true;
          machines.disabled-output-child.tags = [ "canary" ];
        };
      };
      disabled-flake = {
        disabled = true;
        installables.nixosConfigurations.cfg0.machines.disabled-flake-child.tags = [ "canary" ];
      };
    };
  };
  evaluate =
    tagOverride: modules:
    (import ./eval.nix {
      inherit lib tagOverride;
      modules = [ fixture ] ++ modules;
    }).result;
  select = tagOverride: evaluate tagOverride [ ];

  keys = map (entry: entry.key);
  only =
    key: pairs:
    assert keys pairs == [ key ];
    (builtins.head pairs).value;
  labOnly = result: (only "lab/flake" result.fleet.flakes).installables;
  cfgMachines = result: (only "cfg0" (only "nixosConfigurations" (labOnly result))).machines;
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
    assert
      keys (cfgMachines result) == [
        "m0"
        "m1"
      ];
    true;

  exact_flake_key =
    assert
      keys (labOnly (select [ "lab/flake" ])) == [
        "nixosConfigurations"
        "packages"
      ];
    assert
      (select [
        "lab"
        "flake"
      ]).fleet.flakes == [ ];
    true;

  output_type_key =
    assert
      keys (only "nixosConfigurations" (labOnly (select [ "nixosConfigurations" ]))) == [
        "cfg0"
        "zulu"
      ];
    true;

  attr_key =
    assert
      keys (cfgMachines (select [ "cfg0" ])) == [
        "m0"
        "m1"
      ];
    true;

  invocation_override =
    let
      result = select [ "m1" ];
    in
    assert result.flags.tags == [ "m1" ];
    assert (only "m1" (cfgMachines result)).tags == [ ];
    true;

  explicit_or_implicit =
    assert
      keys (
        cfgMachines (select [
          "m1"
          "canary"
        ])
      ) == [
        "m0"
        "m1"
      ];
    true;

  empty_key_is_not_an_implicit_tag =
    assert
      (evaluate
        [ "" ]
        [
          { fleet.flakes."".installables.packages.output.machines.host = { }; }
        ]
      ).fleet.flakes == [ ];
    true;

  explicit_empty_keeps_all_enabled_in_order =
    let
      result = select [ ];
      lab = (builtins.head result.fleet.flakes).value;
      outputs = (builtins.head lab.installables).value;
      cfg = (builtins.head outputs).value;
    in
    assert result.flags.tags == [ ];
    assert
      keys result.fleet.flakes == [
        "lab/flake"
        "zeta"
      ];
    assert
      keys lab.installables == [
        "nixosConfigurations"
        "packages"
      ];
    assert
      keys outputs == [
        "cfg0"
        "zulu"
      ];
    assert
      keys cfg.machines == [
        "m0"
        "m1"
      ];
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
              fleet.flakes."lab/flake".installables.nixosConfigurations.cfg0.machines.m0.bootstrap.ssh.hostnmae =
                "typo";
            }
          ]
      )).success;
    true;
}
