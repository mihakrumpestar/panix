{ lib, options }:
let
  optionGroups = [
    "Flakes"
    "Outputs"
    "Machines"
    "Single-target shorthand"
    "Custom output types"
    "Workflow flags"
  ];

  typeLabel =
    type:
    let
      element = type.nestedTypes.elemType;
      collectionLabel = labels: labels.${element.name} or type.description;
      labels = {
        str = "string";
        int = "integer";
        unsignedInt = "non-negative integer";
        intBetween = lib.removeSuffix " (both inclusive)" type.description;
        submodule = "attribute set";
        attrsOf = collectionLabel {
          str = "attribute set of strings";
          submodule = "attribute set of named entries";
        };
        listOf = collectionLabel {
          str = "list of strings";
          submodule = "list of attribute sets";
        };
        nullOr = "${typeLabel element} or null";
      };
    in
    type.referenceLabel or labels.${type.name} or type.description;

  # Translate the documentation view only. Validation keeps the original types.
  forDocs = lib.mapAttrs (
    _: option:
    if lib.isOption option then
      option
      // {
        type = option.type // {
          description = typeLabel option.type;
          getSubOptions = loc: forDocs (option.type.getSubOptions loc);
        };
      }
    else
      forDocs option
  );
  publicOptions = builtins.filter (
    option: option.visible && !option.internal && !(builtins.elem "_module" option.loc)
  ) (lib.optionAttrSetToDocList (forDocs options));
  byName = lib.genAttrs (map (option: option.name) publicOptions) (_: true);
  fleetSlots = {
    "1" = "<flake>";
    "2" = "<type>";
    "3" = "<output>";
    "5" = "<machine>";
  };
  entry =
    option:
    let
      inherit (option) loc;
      scope = builtins.head loc;
      depth = builtins.length loc;
      field = if depth >= 5 then builtins.elemAt loc 4 else null;
      # Inline machine fields have an explicit counterpart under machines.<name>.
      inline =
        scope == "fleet"
        && field != null
        && field != "disabled"
        && builtins.hasAttr "fleet.<name>.<name>.<name>.machines.<name>.${field}" byName;
      pathPart =
        i: part:
        if part == "*" then
          "<item>"
        else if part == "<name>" && scope == "fleet" then
          fleetSlots.${toString i} or part
        else if part == "<name>" && scope == "output_types" then
          "<type>"
        else
          part;
    in
    {
      inherit (option) description type;
      name = lib.showOption (lib.imap0 pathPart loc);
      default = option.default.text or null;
      example = option.example.text or null;
      # Neither form is required; fields inside each form may still be required.
      required =
        !(option ? default) && !(scope == "fleet" && depth == 5 && (inline || field == "machines"));
      group =
        if scope == "flags" then
          "Workflow flags"
        else if scope == "output_types" then
          "Custom output types"
        else if inline then
          "Single-target shorthand"
        else if field == "machines" && depth > 5 then
          "Machines"
        else if depth >= 4 then
          "Outputs"
        else
          "Flakes";
    };
  byGroup = builtins.groupBy (option: option.group) (map entry publicOptions);
  catalog = lib.concatMap (group: byGroup.${group} or [ ]) optionGroups;
in
{
  inherit catalog;

  markdown = ''
    # Panix project options

    Names in angle brackets stand for keys you choose. `<item>` is an entry in a list.
    Machine settings go under `machines.<machine>`, or directly on an output of any type when you omit `machines`.
    The shorthand uses the output name as the machine key.

    Write paths Panix uses at runtime as quoted strings, such as `"./keys/id_ed25519"`, not `./keys/id_ed25519`.
    Don't interpolate Nix paths or packages into option strings; that can attach a Nix store dependency.

    A command list starts with the executable, for example `[ "nix" "build" ]`, and cannot be empty or contain empty strings.

  ''
  + lib.concatMapStrings (
    group:
    "## ${group}\n\n"
    + lib.concatMapStrings (
      option:
      ''
        ### `${option.name}`

        ${option.description}

        - Type: ${option.type}
      ''
      + lib.optionalString (option.default != null) "- Default: `${option.default}`\n"
      + lib.optionalString option.required "- Required\n"
      + lib.optionalString (option.example != null) "\nExample:\n\n```nix\n${option.example}\n```\n"
      + "\n"
    ) (byGroup.${group} or [ ])
  ) optionGroups;
}
