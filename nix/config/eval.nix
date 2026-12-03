{
  lib,
  modules ? [ ],
  tagOverride ? null,
}:
let
  evaluated = lib.evalModules {
    class = "panix";
    modules = [ ./schema.nix ] ++ modules;
  };
  inherit (evaluated) config;

  # Invocation tags only affect the result, not what project modules see.
  tags = if tagOverride == null then config.flags.tags else tagOverride;

  # Resolve stock argv after module merging. An empty flag list is deliberate.
  commandDefaults = builtins.fromJSON (builtins.readFile ./command-defaults.json);
  withDefaults =
    defaults: values: values // lib.filterAttrs (name: _: values.${name} == null) defaults;

  # Encode named collections as sorted key/value pairs. A null result prunes a node.
  toPairs =
    project: attrs:
    builtins.filter (pair: pair.value != null) (
      map (key: {
        inherit key;
        value = project key attrs.${key};
      }) (builtins.attrNames attrs)
    );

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
    flakeName: outputType: attrName: machineName: machine:
    let
      keys = [
        flakeName
        outputType
        attrName
        machineName
      ];
      matches = tag: builtins.elem tag machine.tags || (tag != "" && builtins.elem tag keys);
      inherit (machine) bootstrap hardware_config;
    in
    if machine.disabled || (tags != [ ] && !builtins.any matches tags) then
      null
    else
      withDefaults commandDefaults.rsync (removeAttrs machine [ "disabled" ])
      // {
        secrets = map toTransferSource machine.secrets;
        hardware_config = hardware_config // {
          generate = withDefaults commandDefaults.generate hardware_config.generate;
        };
        bootstrap = bootstrap // {
          disk_encryption_keys = map toTransferSource bootstrap.disk_encryption_keys;
          kexec = withDefaults (commandDefaults.curl // commandDefaults.kexec) bootstrap.kexec;
          nix = withDefaults (commandDefaults.curl // commandDefaults.installer) bootstrap.nix;
        };
      };

  toInstallable =
    flakeName: outputType: attrName: installable:
    let
      machines = toPairs (toMachine flakeName outputType attrName) installable.machines;
    in
    if installable.disabled || machines == [ ] then
      null
    else
      removeAttrs installable [ "disabled" ]
      // {
        inherit machines;
        nix = withDefaults commandDefaults.nix installable.nix;
      };

  toOutputType =
    flakeName: outputType: outputs:
    let
      installables = toPairs (toInstallable flakeName outputType) outputs;
    in
    if installables == [ ] then null else installables;

  toFlake =
    flakeName: flake:
    let
      installables = toPairs (toOutputType flakeName) flake.installables;
    in
    if flake.disabled || installables == [ ] then
      null
    else
      removeAttrs flake [ "disabled" ] // { inherit installables; };
in
{
  inherit (evaluated) options;

  # Force every setting before filtering, including disabled nodes.
  # Leave options independent so documentation works without a project.
  result = builtins.deepSeq config (
    config
    // {
      flags = config.flags // {
        inherit tags;
      };
      fleet = config.fleet // {
        flakes = toPairs toFlake config.fleet.flakes;
      };
      output_types = toPairs (_: lib.id) config.output_types;
    }
  );
}
