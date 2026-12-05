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
  result = builtins.deepSeq config (
    projectFields {
      flags = flags: flags // { inherit tags; };
      fleet = projectFields { flakes = selectPairs toFlake [ ]; };
      output_types = lib.mapAttrsToList pair;
    } config
  );
}
