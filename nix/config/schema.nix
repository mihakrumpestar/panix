{ lib, ... }:
let
  inherit (lib) mkOption types;

  required = type: description: mkOption { inherit type description; };
  field =
    type: default: description:
    mkOption { inherit type default description; };
  optional = type: field (types.nullOr type) null;

  text = types.addCheck types.str (value: !builtins.hasContext value) // {
    description = "string without Nix store context";
  };
  nonEmptyText = types.addCheck text (value: value != "") // {
    description = "non-empty string without Nix store context";
    referenceLabel = "non-empty string";
  };
  strings = types.listOf text;
  string = optional text;
  emptyText = field text "";
  boolean = field types.bool false;
  list = field strings [ ];
  args = optional strings;
  command = optional (
    types.nonEmptyListOf nonEmptyText
    // {
      referenceLabel = "command list";
    }
  );
  env = field (types.attrsOf text) { };
  port = optional (types.ints.between 1 65535);
  permissions =
    types.addCheck text (value: builtins.match "[0-7]{4}" value != null && value != "0000")
    // {
      description = ''non-zero four-digit octal string (e.g. "0600")'';
      referenceLabel = "non-zero four-digit octal string";
    };

  recordModule =
    module:
    types.addCheck (types.submoduleWith {
      class = "panix";
      shorthandOnlyDefinesConfig = true;
      modules = [ module ];
    }) builtins.isAttrs;
  record = options: recordModule { inherit options; };
  section = options: field (record options) { };
  named = options: types.attrsOf (record options);
  requireEntries =
    description: values:
    if values != { } then values else throw "${description} At least one entry is required.";

  transferSources = field (types.listOf (record {
    localPath = string "Local path of the file or directory to transfer.";
    command = string "Shell command whose stdout to transfer; can use $PANIX_SECRET_LOCAL_PATH.";
    remotePath =
      required nonEmptyText "Absolute destination path on the remote machine, as a quoted string."
      // {
        example = "/run/secrets/demo";
      };
    uid = optional types.ints.unsigned "Remote owner user ID (requires gid).";
    gid = optional types.ints.unsigned "Remote owner group ID (requires uid).";
    permissions =
      optional permissions "File mode in four octal digits; unset uses Panix's default."
      // {
        example = "0600";
      };
  })) [ ];

  ssh = {
    hostname =
      string "SSH hostname or IP address; regular SSH uses the machine key when unset. For SSH alias lookup, leave hostname, port, username, and identityFile unset."
      // {
        example = "web-01.example.com";
      };
    port = port "SSH port; unset leaves it to SSH resolution and Panix's fallback.";
    username = string "SSH username; unset leaves it to SSH resolution and Panix's fallback.";
    identityFile = string "Runtime path to the SSH private key.";
    disableStrictKeyChecking = boolean "Disable strict SSH host key checking.";
    disableAutoAddHostKey = boolean "Do not add StrictHostKeyChecking=accept-new to the SSH command.";
    knownHostsFile = string "Runtime path to the SSH known_hosts file.";
    extraFlags = list "Extra arguments for ssh.";
  };

  machine = {
    ssh = section ssh "SSH connection for the target machine.";
    tags = list "Additional tags for filtering; topology names are already implicit tags.";
    secrets = transferSources "Files, directories or command output to transfer to the target.";
    disabled = boolean "Disable this machine.";
    sudoProgram = string "Elevation program for non-root commands; unset uses sudo.";
    rsyncDefaultFlags = args "Base rsync flags; an empty list passes none.";
    rsyncCommand = command "Command prefix for file transfers.";
    autoRollback = boolean "Attempt to reactivate the generation found during Inspect if activation fails.";
    hardwareConfig = section {
      path = string "Local path where the generated hardware configuration is written.";
      generate = section {
        command = command "Command prefix to generate the hardware configuration on the target.";
        args = args "Arguments to the hardware configuration generator; an empty list passes none.";
      } "Hardware configuration generation command.";
    } "Hardware configuration generation settings.";
    activationHooks = section {
      pre = list "Shell commands or wait keywords to run before activation.";
      post = list "Shell commands or wait keywords to run after successful mutating activation.";
    } "Hooks around activation.";
    bootstrap = section {
      ssh = section ssh "Optional bootstrap SSH connection, enabled by setting its hostname.";
      diskEncryptionKeys = transferSources "Keys to transfer to their configured paths in the installer before disko runs.";
      postBootstrapHooks = list "Hooks after partitioning or after installing Nix.";
      postBootstrapInstallHooks = list "Hooks after nixos-install and before reboot.";
      postBootstrapProvisionedHooks = list "Hooks after reboot using regular SSH, or in the installer when automatic reboot is disabled.";
      kexec = section {
        image = string "HTTPS URL or local path of the kexec tarball; unset selects the built-in image.";
        extraFlags = list "Additional flags to pass to kexec.";
        sshPort = port "SSH port for the kexec installer.";
        curlDefaultFlags = args "Base curl flags for the tarball download; an empty list passes none.";
        curlCommand = command "Command prefix for the tarball download.";
        tarCommand = command "Command prefix to extract the kexec tarball.";
      } "Kexec installer settings.";
      nix = section {
        url = string "HTTPS URL or local path of the Nix installer.";
        args = args "Arguments to the Nix installer; an empty list passes none.";
        curlDefaultFlags = args "Base curl flags for downloading the Nix installer; an empty list passes none.";
        curlCommand = command "Command prefix for downloading the Nix installer.";
      } "Settings for installing Nix on a machine that lacks it.";
      disableNixInstall = boolean "Skip installing Nix on machines that lack it.";
      disableDisko = boolean "Skip building, transferring and running disko.";
      disableAutomaticReboot = boolean "Do not reboot automatically after nixos-install.";
      forceBootstrap = boolean "Bootstrap even on an existing NixOS installation; requires allowDestructiveActions.";
      forceBootstrapKexec = boolean "Force kexec during bootstrap; requires forceBootstrap and allowDestructiveActions.";
      allowDestructiveActions = boolean "Required for forced bootstrap. First-time disko can still repartition disks when this is false.";
    } "Initial provisioning settings.";
  };

  installable = {
    disabled = boolean "Disable this installable.";
    buildOn =
      optional nonEmptyText "Name of a machine in this output to build on; unset builds locally."
      // {
        example = "builder";
      };
    user = string "Activation identity override, separate from the SSH login.";
    activationMode = string "Activation mode override for this installable.";
    nix =
      section
        {
          experimentalFeatures = args "Arguments enabling Nix experimental features.";
          buildDefaultFlags = args "Base flags for nix build.";
          copyDefaultFlags = args "Base flags for nix copy; $PANIX_STORE_URL expands to the destination store.";
          nixosInstallDefaultFlags = args "Base flags for nixos-install; $PANIX_CLOSURE expands to the built system.";
          profileAddDefaultFlags = args "Base flags and operands for installing a package into a profile; supports $PANIX_CLOSURE.";
          nixEnvListGenerationsDefaultFlags = args "Base flags for listing generations; supports $PANIX_PROFILE_PATH.";
          nixEnvSetDefaultFlags = args "Base flags for setting the profile; supports $PANIX_PROFILE_PATH and $PANIX_CLOSURE.";
          buildCommand = command "Command prefix for builds.";
          copyCommand = command "Command prefix for closure copies.";
          nixosInstallCommand = command "Command prefix for the NixOS install.";
          nixEnvCommand = command "Command prefix for profile reads and generation switches.";
          profileAddCommand = command "Command prefix for package profile installs. When unset, Panix checks the target version and uses nix profile add on upstream Nix 2.30+ and Determinate Nix 3.3+, or nix profile install on Lix and older releases.";
          extraFlags = list "Extra flags applied to both nix build and nix copy.";
          buildFlags = list "Extra flags for nix build.";
          copyFlags = list "Extra flags for nix copy.";
          nixosInstallFlags = list "Extra flags for nixos-install.";
          env = env "Base environment for build, copy, nixos-install, and package profile install. Command-specific variables override these.";
          buildEnv = env "Environment overrides for nix build.";
          copyEnv = env "Environment overrides for nix copy.";
          nixosInstallEnv = env "Environment overrides for nixos-install.";
          profileAddEnv = env "Environment overrides for the package profile command and its target version check.";
        }
        "Nix command settings for this installable. Unset commands and base flags use Panix's defaults; an empty base flag list passes none.";
  };

  # In the single-machine form, `disabled` still belongs to the installable.
  inlineMachine = builtins.mapAttrs (_: option: removeAttrs option [ "default" ]) (
    removeAttrs machine [ "disabled" ]
  );
  installableModule =
    {
      config,
      name,
      options,
      ...
    }:
    let
      machineDescription = "Deployment targets keyed by machine name.";
      definedInline = lib.filterAttrs (_: option: option.isDefined) (
        builtins.intersectAttrs inlineMachine options
      );
      inferredMachine =
        (lib.evalModules {
          class = "panix";
          modules = [
            {
              options = machine;
              config = builtins.intersectAttrs definedInline config;
            }
          ];
        }).config;
    in
    {
      options =
        installable
        // inlineMachine
        // {
          machines =
            required (named machine) "${machineDescription} Omit to use the output name and any inline machine settings."
            // {
              apply =
                values:
                # Do not define a module default that could merge with a low-priority explicit map.
                if !options.machines.isDefined then
                  { ${name} = inferredMachine; }
                else if definedInline != { } then
                  throw "Use either `${lib.showOption options.machines.loc}` or inline machine settings, not both."
                else
                  requireEntries machineDescription values;
            };
        };
    };

  flakeMetadata = {
    url = field text "." "Target flake reference or runtime path.";
    disabled = boolean "Disable this flake.";
  };
  flake = recordModule {
    config._module.freeformType = types.attrsOf (types.attrsOf (recordModule installableModule));
    options = flakeMetadata;
  };
  stripInlineMachine = builtins.mapAttrs (
    key: value:
    if builtins.hasAttr key flakeMetadata then
      value
    else
      builtins.mapAttrs (_: output: removeAttrs output (builtins.attrNames inlineMachine)) value
  );
  fleetDescription = "Target flakes keyed by name. Define output types directly on each flake alongside its settings.";

  outputType = {
    systemLevel = required types.bool "Whether the output runs at system (root) level instead of user level.";
    outputTypeAttr = string "Top-level flake output attribute; unset uses the output type key." // {
      example = "desktopProfiles";
    };
    buildPath = string "Build attribute path within the flake output.";
    profilePath = string "Runtime path to the Nix profile.";
    activationPath = string "Relative path of the activation script in the closure.";
    setProfile = optional types.bool "Set the Nix profile before activation.";
    activationSupportedModes = list "Supported activation modes.";
    activationNonMutatingModes = list "Activation modes that do not change the target system.";
    activationProfileSkipModes = list "Activation modes that skip setting the profile before activation.";
    activationDefaultMode = string "Default activation mode.";
    bootstrapMode = field (types.enum [
      ""
      "nixos"
      "nix-install"
    ]) "" "Bootstrap mechanism; empty disables bootstrap.";
    omitTypeFromAttrPath = boolean "Resolve the output without including its type in the flake attribute path.";
  };

  # Concrete defaults also displayed in CLI help, keyed by long flag name.
  workflowDefaults = builtins.fromJSON (builtins.readFile ./workflow-defaults.json);
  workflowDefault = type: flag: field type workflowDefaults.${flag};
  workflowText = workflowDefault text;

  savedFlags = {
    output = field (types.enum [
      ""
      "tui"
      "console"
      "json"
    ]) "" "Output mode; empty chooses automatically based on the terminal.";
    tags = list "Filter targets by tags." // {
      example = [
        "production"
        "web"
      ];
    };
    skipPhases = list "Workflow phases to skip.";
    timeout = workflowText "timeout" "Per-command timeout as a Go duration string.";
    activationMode = section {
      allTypes = emptyText "Override the activation mode for all output types, taking precedence over perType.";
      perType = field (types.attrsOf text) { } "Activation-mode overrides by output type.";
    } "Saved activation mode overrides.";
    validate = section {
      flakes = boolean "Validate target flake references and configuration keys.";
      bootstrapSecrets = boolean "Validate that local bootstrap key paths exist.";
    } "Validation settings.";
    requireAllSuccess = boolean "Require all tasks to succeed; disable TUI retries and restarts.";
    exitOnComplete = boolean "Exit the TUI when the workflow completes.";
    localMachineHostname = emptyText "Local machine's hostname; empty uses the runtime hostname.";
    dryRun = boolean "Show planned actions without executing them.";
    dryRunWithInspect = boolean "Run Inspect, which can write hardware config, and preview the remaining phases.";
    outLinks = boolean "Create GC root outlinks for locally built installables.";
    outLinksDir = workflowText "out-links-dir" "Runtime directory for build outlinks.";
    logging = section {
      log = boolean "Enable logging to a file.";
      logFile = workflowText "log-file" "Runtime path for the log file; its name gains a timestamp.";
      debug = boolean "Enable debug logging.";
      progressInterval = workflowText "logging.progress-interval" "Go duration between console or JSON progress messages; 0s disables them.";
    } "Logging settings.";
    snapshot = section {
      dir = workflowText "snapshot.dir" "Runtime directory for snapshots.";
      onRetry = boolean "Save a snapshot before retrying.";
      onExit = boolean "Save a snapshot on exit.";
    } "Snapshot settings.";
    tui = section {
      showAllBuildLogs = boolean "Show all build logs in the TUI.";
      showActiveOnly = boolean "Only show active or failed build logs in the TUI.";
      showCommandsInLabels = boolean "Show raw commands in the TUI log labels.";
      commandOutputMaxHeight =
        workflowDefault types.int "tui.command-output-max-height"
          "Maximum TUI command label and output viewport height.";
      commandOutputMaxLines =
        workflowDefault types.ints.unsigned "tui.command-output-max-lines"
          "Maximum output lines to keep per command.";
      theme = workflowText "tui.theme" "TUI color theme name.";
      themesFile = emptyText "Runtime path to the local Nix themes file; empty discovers ./panix-themes.nix.";
    } "Terminal UI settings.";
    profile = section {
      cpu = emptyText "Runtime path for the CPU profile.";
      mem = emptyText "Runtime path for the memory profile.";
      block = emptyText "Runtime path for the block profile.";
      mutex = emptyText "Runtime path for the mutex profile.";
      goroutine = emptyText "Runtime path for the goroutine profile.";
    } "Runtime profile output paths.";
    runtime = section {
      maxConcurrency =
        workflowDefault types.ints.unsigned "runtime.max-concurrency"
          "Maximum concurrent workers; zero is unlimited.";
      disconnectTimeout = workflowText "runtime.disconnect-timeout" "Go duration to wait for SSH to go offline during reboot or in a waitForOffline hook.";
      reconnectTimeout = workflowText "runtime.reconnect-timeout" "Go duration to wait for SSH to come online after reboot or in a waitForOnline hook.";
      sshReachabilityTimeout = workflowText "runtime.ssh-reachability-timeout" "Go duration for the SSH reachability probe.";
      flakeValidationTimeout = workflowText "runtime.flake-validation-timeout" "Go duration for each target flake validation probe.";
    } "Runtime settings.";
  };
in
{
  options = {
    fleet = required (types.attrsOf flake) fleetDescription // {
      # Evaluated installables keep only the normalized machine map.
      apply = values: builtins.mapAttrs (_: stripInlineMachine) (requireEntries fleetDescription values);
    };
    flags = section savedFlags "Saved workflow flags; CLI flags and environment overrides take precedence.";
    outputTypes = field (named outputType) { } "Custom output type declarations keyed by type." // {
      apply =
        outputTypes:
        let
          reserved = builtins.attrNames (builtins.intersectAttrs flakeMetadata outputTypes);
        in
        if reserved == [ ] then
          outputTypes
        else
          throw "Custom output type '${builtins.head reserved}' is reserved for flake settings. Choose another type key and use 'outputTypeAttr' to point at the flake output.";
    };
  };
}
