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
    local_path = string "Local path of the file or directory to transfer.";
    command = string "Shell command whose stdout to transfer; can use $PANIX_SECRET_LOCAL_PATH.";
    remote_path =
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
      string "SSH hostname or IP address; regular SSH uses the machine key when unset. For SSH alias lookup, leave hostname, port, username, and identity_file unset."
      // {
        example = "web-01.example.com";
      };
    port = port "SSH port; unset leaves it to SSH resolution and Panix's fallback.";
    username = string "SSH username; unset leaves it to SSH resolution and Panix's fallback.";
    identity_file = string "Runtime path to the SSH private key.";
    disable_strict_key_checking = boolean "Disable strict SSH host key checking.";
    disable_auto_add_host_key = boolean "Do not add StrictHostKeyChecking=accept-new to the SSH command.";
    known_hosts_file = string "Runtime path to the SSH known_hosts file.";
    extra_flags = list "Extra arguments for ssh.";
  };

  machine = {
    ssh = section ssh "SSH connection for the target machine.";
    tags = list "Additional tags for filtering; topology names are already implicit tags.";
    secrets = transferSources "Files, directories or command output to transfer to the target.";
    disabled = boolean "Disable this machine.";
    sudo_program = string "Elevation program for non-root commands; unset uses sudo.";
    rsync_default_flags = args "Base rsync flags; an empty list passes none.";
    rsync_command = command "Command prefix for file transfers.";
    auto_rollback = boolean "Attempt to reactivate the generation found during Inspect if activation fails.";
    hardware_config = section {
      path = string "Local path where the generated hardware configuration is written.";
      generate = section {
        command = command "Command prefix to generate the hardware configuration on the target.";
        args = args "Arguments to the hardware configuration generator; an empty list passes none.";
      } "Hardware configuration generation command.";
    } "Hardware configuration generation settings.";
    activation_hooks = section {
      pre = list "Shell commands or wait keywords to run before activation.";
      post = list "Shell commands or wait keywords to run after successful mutating activation.";
    } "Hooks around activation.";
    bootstrap = section {
      ssh = section ssh "Optional bootstrap SSH connection, enabled by setting its hostname.";
      disk_encryption_keys = transferSources "Keys to transfer to their configured paths in the installer before disko runs.";
      post_bootstrap_hooks = list "Hooks after partitioning or after installing Nix.";
      post_bootstrap_install_hooks = list "Hooks after nixos-install and before reboot.";
      post_bootstrap_provisioned_hooks = list "Hooks after reboot using regular SSH, or in the installer when automatic reboot is disabled.";
      kexec = section {
        image = string "HTTPS URL or local path of the kexec tarball; unset selects the built-in image.";
        extra_flags = list "Additional flags to pass to kexec.";
        ssh_port = port "SSH port for the kexec installer.";
        curl_default_flags = args "Base curl flags for the tarball download; an empty list passes none.";
        curl_command = command "Command prefix for the tarball download.";
        tar_command = command "Command prefix to extract the kexec tarball.";
      } "Kexec installer settings.";
      nix = section {
        url = string "HTTPS URL or local path of the Nix installer.";
        args = args "Arguments to the Nix installer; an empty list passes none.";
        curl_default_flags = args "Base curl flags for downloading the Nix installer; an empty list passes none.";
        curl_command = command "Command prefix for downloading the Nix installer.";
      } "Settings for installing Nix on a machine that lacks it.";
      disable_nix_install = boolean "Skip installing Nix on machines that lack it.";
      disable_disko = boolean "Skip building, transferring and running disko.";
      disable_automatic_reboot = boolean "Do not reboot automatically after nixos-install.";
      force_bootstrap = boolean "Bootstrap even on an existing NixOS installation; requires allow_destructive_actions.";
      force_bootstrap_kexec = boolean "Force kexec during bootstrap; requires force_bootstrap and allow_destructive_actions.";
      allow_destructive_actions = boolean "Required for forced bootstrap. First-time disko can still repartition disks when this is false.";
    } "Initial provisioning settings.";
  };

  installable = {
    disabled = boolean "Disable this installable.";
    build_on =
      optional nonEmptyText "Name of a machine in this output to build on; unset builds locally."
      // {
        example = "builder";
      };
    user = string "Activation identity override, separate from the SSH login.";
    activation_mode = string "Activation mode override for this installable.";
    nix =
      section
        {
          experimental_features = args "Arguments enabling Nix experimental features.";
          build_default_flags = args "Base flags for nix build.";
          copy_default_flags = args "Base flags for nix copy; $PANIX_STORE_URL expands to the destination store.";
          nixos_install_default_flags = args "Base flags for nixos-install; $PANIX_CLOSURE expands to the built system.";
          profile_add_default_flags = args "Base flags and operands for installing a package into a profile; supports $PANIX_CLOSURE.";
          nix_env_list_generations_default_flags = args "Base flags for listing generations; supports $PANIX_PROFILE_PATH.";
          nix_env_set_default_flags = args "Base flags for setting the profile; supports $PANIX_PROFILE_PATH and $PANIX_CLOSURE.";
          build_command = command "Command prefix for builds.";
          copy_command = command "Command prefix for closure copies.";
          nixos_install_command = command "Command prefix for the NixOS install.";
          nix_env_command = command "Command prefix for profile reads and generation switches.";
          profile_add_command = command "Command prefix for package profile installs. When unset, Panix checks the target version and uses nix profile add on upstream Nix 2.30+ and Determinate Nix 3.3+, or nix profile install on Lix and older releases.";
          extra_flags = list "Extra flags applied to both nix build and nix copy.";
          build_flags = list "Extra flags for nix build.";
          copy_flags = list "Extra flags for nix copy.";
          nixos_install_flags = list "Extra flags for nixos-install.";
          env = env "Base environment for build, copy, nixos-install, and package profile install. Command-specific variables override these.";
          build_env = env "Environment overrides for nix build.";
          copy_env = env "Environment overrides for nix copy.";
          nixos_install_env = env "Environment overrides for nixos-install.";
          profile_add_env = env "Environment overrides for the package profile command and its target version check.";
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
    system_level = required types.bool "Whether the output runs at system (root) level instead of user level.";
    output_type_attr = string "Top-level flake output attribute; unset uses the output type key." // {
      example = "desktopProfiles";
    };
    build_path = string "Build attribute path within the flake output.";
    profile_path = string "Runtime path to the Nix profile.";
    activation_path = string "Relative path of the activation script in the closure.";
    set_profile = optional types.bool "Set the Nix profile before activation.";
    activation_supported_modes = list "Supported activation modes.";
    activation_non_mutating_modes = list "Activation modes that do not change the target system.";
    activation_profile_skip_modes = list "Activation modes that skip setting the profile before activation.";
    activation_default_mode = string "Default activation mode.";
    bootstrap_mode = field (types.enum [
      ""
      "nixos"
      "nix-install"
    ]) "" "Bootstrap mechanism; empty disables bootstrap.";
    omit_type_from_attr_path = boolean "Resolve the output without including its type in the flake attribute path.";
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
    skip_phases = list "Workflow phases to skip.";
    timeout = workflowText "timeout" "Per-command timeout as a Go duration string.";
    activation_mode = section {
      alltypes = emptyText "Override the activation mode for all output types, taking precedence over pertype.";
      pertype = field (types.attrsOf text) { } "Activation-mode overrides by output type.";
    } "Saved activation mode overrides.";
    validate = section {
      flakes = boolean "Validate target flake references and configuration keys.";
      bootstrap_secrets = boolean "Validate that local bootstrap key paths exist.";
    } "Validation settings.";
    require_all_success = boolean "Require all tasks to succeed; disable TUI retries and restarts.";
    exit_on_complete = boolean "Exit the TUI when the workflow completes.";
    local_machine_hostname = emptyText "Local machine's hostname; empty uses the runtime hostname.";
    dry_run = boolean "Show planned actions without executing them.";
    dry_run_with_inspect = boolean "Run Inspect, which can write hardware config, and preview the remaining phases.";
    out_links = boolean "Create GC root outlinks for locally built installables.";
    out_links_dir = workflowText "out-links-dir" "Runtime directory for build outlinks.";
    logging = section {
      log = boolean "Enable logging to a file.";
      log_file = workflowText "log-file" "Runtime path for the log file; its name gains a timestamp.";
      debug = boolean "Enable debug logging.";
      progress_interval = workflowText "logging.progress-interval" "Go duration between console or JSON progress messages; 0s disables them.";
    } "Logging settings.";
    snapshot = section {
      dir = workflowText "snapshot.dir" "Runtime directory for snapshots.";
      on_retry = boolean "Save a snapshot before retrying.";
      on_exit = boolean "Save a snapshot on exit.";
    } "Snapshot settings.";
    tui = section {
      show_all_build_logs = boolean "Show all build logs in the TUI.";
      show_active_only = boolean "Only show active or failed build logs in the TUI.";
      show_commands_in_labels = boolean "Show raw commands in the TUI log labels.";
      command_output_max_height =
        workflowDefault types.int "tui.command-output-max-height"
          "Maximum TUI command label and output viewport height.";
      command_output_max_lines =
        workflowDefault types.ints.unsigned "tui.command-output-max-lines"
          "Maximum output lines to keep per command.";
      theme = workflowText "tui.theme" "TUI color theme name.";
      themes_file = emptyText "Runtime path to the local Nix themes file; empty discovers ./panix-themes.nix.";
    } "Terminal UI settings.";
    profile = section {
      cpu = emptyText "Runtime path for the CPU profile.";
      mem = emptyText "Runtime path for the memory profile.";
      block = emptyText "Runtime path for the block profile.";
      mutex = emptyText "Runtime path for the mutex profile.";
      goroutine = emptyText "Runtime path for the goroutine profile.";
    } "Runtime profile output paths.";
    runtime = section {
      max_concurrency =
        workflowDefault types.ints.unsigned "runtime.max-concurrency"
          "Maximum concurrent workers; zero is unlimited.";
      disconnect_timeout = workflowText "runtime.disconnect-timeout" "Go duration to wait for SSH to go offline during reboot or in a waitForOffline hook.";
      reconnect_timeout = workflowText "runtime.reconnect-timeout" "Go duration to wait for SSH to come online after reboot or in a waitForOnline hook.";
      ssh_reachability_timeout = workflowText "runtime.ssh-reachability-timeout" "Go duration for the SSH reachability probe.";
      flake_validation_timeout = workflowText "runtime.flake-validation-timeout" "Go duration for each target flake validation probe.";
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
    output_types = field (named outputType) { } "Custom output type declarations keyed by type." // {
      apply =
        outputTypes:
        let
          reserved = builtins.attrNames (builtins.intersectAttrs flakeMetadata outputTypes);
        in
        if reserved == [ ] then
          outputTypes
        else
          throw "Custom output type '${builtins.head reserved}' is reserved for flake settings. Choose another type key and use 'output_type_attr' to point at the flake output.";
    };
  };
}
