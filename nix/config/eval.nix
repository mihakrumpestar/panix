{
  lib,
  modules ? [ ],
  tagOverride ? null,
  # Supplied by the CLI from its preset registry; not needed by options consumers.
  builtinOutputTypes ? [ ],
}:
let
  evaluated = lib.evalModules {
    class = "panix";
    modules = [ ./schema.nix ] ++ modules;
  };
  inherit (evaluated) config;

  normalizeFlake =
    name: flake:
    let
      metadata = { inherit (flake) url disabled; };
      installables = removeAttrs flake (builtins.attrNames metadata);
      optionPath = [
        "fleet"
        name
      ];
      unknown = builtins.filter (
        type: !(builtins.elem type builtinOutputTypes || builtins.hasAttr type config.outputTypes)
      ) (builtins.attrNames installables);
    in
    if unknown != [ ] then
      let
        type = builtins.head unknown;
        path = lib.showOption (optionPath ++ [ type ]);
      in
      throw "${path}: unknown output type '${type}'. Declare custom output types under 'outputTypes'."
    else if !builtins.any (byName: byName != { }) (builtins.attrValues installables) then
      throw "${lib.showOption optionPath}: at least one installable is required."
    else
      metadata // { inherit installables; };

  # Normalize only the result. Project modules see the flat configuration.
  project = config // {
    fleet.flakes = builtins.mapAttrs normalizeFlake config.fleet;
  };

  # Invocation tags only affect the result, not what project modules see.
  tags = if tagOverride == null then config.flags.tags else tagOverride;

  # Apply stock argv only to unset fields. An empty flag list is deliberate.
  commandDefaults = builtins.fromJSON (builtins.readFile ./command-defaults.json);
  withDefaults =
    defaults: values: values // lib.filterAttrs (name: _: values.${name} == null) defaults;

  # Carry the exact topology path to each leaf. Drop absent records and empty groups.
  selectAttrs =
    project: path: attrs:
    lib.filterAttrs (_: value: value != null && value != { }) (
      builtins.mapAttrs (name: value: project (path ++ [ name ]) value) attrs
    );

  selectBranch =
    field: project: path: node:
    let
      children = selectAttrs project path node.${field};
    in
    if node.disabled || children == { } then
      null
    else
      removeAttrs node [ "disabled" ] // { ${field} = children; };

  octalMode =
    digits:
    builtins.foldl' (mode: digit: 8 * mode + builtins.fromJSON digit) 0 (lib.stringToCharacters digits);

  toTransferSources = map (
    source: source // { permissions = lib.mapNullable octalMode source.permissions; }
  );

  toMachine =
    path: machine:
    let
      inherit (machine) bootstrap hardwareConfig;
      matches = tag: builtins.elem tag machine.tags || (tag != "" && builtins.elem tag path);
    in
    if machine.disabled || (tags != [ ] && !builtins.any matches tags) then
      null
    else
      withDefaults commandDefaults.rsync (
        removeAttrs machine [ "disabled" ]
        // {
          secrets = toTransferSources machine.secrets;
          hardwareConfig = hardwareConfig // {
            generate = withDefaults commandDefaults.generate hardwareConfig.generate;
          };
          bootstrap = bootstrap // {
            diskEncryptionKeys = toTransferSources bootstrap.diskEncryptionKeys;
            kexec = withDefaults (commandDefaults.curl // commandDefaults.kexec) bootstrap.kexec;
            nix = withDefaults (commandDefaults.curl // commandDefaults.installer) bootstrap.nix;
          };
        }
      );

  toInstallable =
    path: installable:
    selectBranch "machines" toMachine path (
      installable // { nix = withDefaults commandDefaults.nix installable.nix; }
    );

  toFlake = selectBranch "installables" (selectAttrs toInstallable);
in
{
  inherit (evaluated) options;

  # Force every setting before filtering, including disabled nodes.
  # Leave options independent so documentation works without a project.
  result = builtins.deepSeq project (
    project
    // {
      flags = project.flags // { inherit tags; };
      fleet.flakes = selectAttrs toFlake [ ] project.fleet.flakes;
    }
  );
}
