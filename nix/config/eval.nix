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
        type: !(builtins.elem type builtinOutputTypes || builtins.hasAttr type config.output_types)
      ) (builtins.attrNames installables);
    in
    if unknown != [ ] then
      let
        type = builtins.head unknown;
        path = lib.showOption (optionPath ++ [ type ]);
      in
      throw "${path}: unknown output type '${type}'. Declare custom output types under 'output_types'."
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

  # Resolve stock argv after module merging. An empty flag list is deliberate.
  commandDefaults = builtins.fromJSON (builtins.readFile ./command-defaults.json);
  withDefaults =
    defaults: values: values // lib.filterAttrs (name: _: values.${name} == null) defaults;

  projectFields =
    fields: record: record // builtins.mapAttrs (name: project: project record.${name}) fields;

  pair = key: value: { inherit key value; };

  # Carry the exact topology path to each leaf. Drop absent records and empty groups.
  selectPairs =
    project: path: attrs:
    builtins.filter (entry: entry.value != null && entry.value != [ ]) (
      lib.mapAttrsToList (key: value: pair key (project (path ++ [ key ]) value)) attrs
    );

  selectBranch =
    field: project: path: node:
    let
      children = selectPairs project path node.${field};
    in
    if node.disabled || children == [ ] then
      null
    else
      removeAttrs node [ "disabled" ] // { ${field} = children; };

  octalMode =
    digits:
    builtins.foldl' (mode: digit: 8 * mode + builtins.fromJSON digit) 0 (lib.stringToCharacters digits);

  toTransferSources = map (projectFields {
    permissions = lib.mapNullable octalMode;
  });

  toMachine =
    path: machine:
    let
      matches = tag: builtins.elem tag machine.tags || (tag != "" && builtins.elem tag path);
    in
    if machine.disabled || (tags != [ ] && !builtins.any matches tags) then
      null
    else
      projectFields {
        secrets = toTransferSources;
        hardware_config = projectFields { generate = withDefaults commandDefaults.generate; };
        bootstrap = projectFields {
          disk_encryption_keys = toTransferSources;
          kexec = withDefaults (commandDefaults.curl // commandDefaults.kexec);
          nix = withDefaults (commandDefaults.curl // commandDefaults.installer);
        };
      } (withDefaults commandDefaults.rsync (removeAttrs machine [ "disabled" ]));

  toInstallable =
    path: installable:
    selectBranch "machines" toMachine path (
      projectFields { nix = withDefaults commandDefaults.nix; } installable
    );

  toFlake = selectBranch "installables" (selectPairs toInstallable);
in
{
  inherit (evaluated) options;

  # Force every setting before filtering, including disabled nodes.
  # Leave options independent so documentation works without a project.
  result = builtins.deepSeq project (
    projectFields {
      flags = flags: flags // { inherit tags; };
      fleet = projectFields { flakes = selectPairs toFlake [ ]; };
      output_types = lib.mapAttrsToList pair;
    } project
  );
}
