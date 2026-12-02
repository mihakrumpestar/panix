{
  lib,
  modules ? [ ],
}:
let
  evaluated = lib.evalModules {
    class = "panix";
    modules = [ ./schema.nix ] ++ modules;
  };

  # attrNames is sorted; the Go ordered maps take key/value pairs, not objects.
  toPairs =
    project: attrs:
    map (key: {
      inherit key;
      value = project attrs.${key};
    }) (builtins.attrNames attrs);

  toTransferSource =
    source:
    source
    // {
      permissions =
        if source.permissions == null then
          null
        else
          builtins.foldl' (mode: digit: 8 * mode + builtins.fromJSON digit) 0 (
            lib.stringToCharacters source.permissions
          );
    };
  toMachine =
    machine:
    machine
    // {
      secrets = map toTransferSource machine.secrets;
      bootstrap = machine.bootstrap // {
        disk_encryption_keys = map toTransferSource machine.bootstrap.disk_encryption_keys;
      };
    };
  toInstallable = installable: installable // { machines = toPairs toMachine installable.machines; };
  toFlake = flake: flake // { installables = toPairs (toPairs toInstallable) flake.installables; };

  inherit (evaluated) config;
in
{
  inherit (evaluated) options;

  # Force every setting before returning a project, including disabled nodes.
  # Leave options independent so documentation works without a project.
  result = builtins.deepSeq config (
    config
    // {
      fleet = config.fleet // {
        flakes = toPairs toFlake config.fleet.flakes;
      };
      output_types = toPairs lib.id config.output_types;
    }
  );
}
