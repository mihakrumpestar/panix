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
  };
  strings = types.listOf text;
  string = optional text;
  boolean = field types.bool false;
  list = field strings [ ];
  args = optional strings;
  command = optional (types.nonEmptyListOf nonEmptyText);
  env = field (types.attrsOf text) { };
  port = optional (types.ints.between 1 65535);
  permissions =
    types.addCheck text (value: builtins.match "[0-7]{4}" value != null && value != "0000")
    // {
      description = ''non-zero four-digit octal string (e.g. "0600")'';
    };

  record =
    options:
    types.addCheck (types.submoduleWith {
      class = "panix";
      shorthandOnlyDefinesConfig = true;
      modules = [ { inherit options; } ];
    }) builtins.isAttrs;
  section = options: field (record options) { };
  named = options: types.attrsOf (record options);
  nonEmpty =
    type: hasEntries: description:
    required type description
    // {
      apply =
        values:
        if hasEntries values then values else throw "${description} At least one entry is required.";
    };

  transferSources = field (types.listOf (record {
    local_path = string "Local path of the file or directory to transfer.";
    command = string "Shell command whose stdout to transfer; can use $PANIX_SECRET_LOCAL_PATH.";
    remote_path = required nonEmptyText "Absolute destination path on the remote machine.";
    uid = optional types.ints.unsigned "Remote owner user ID (requires gid).";
    gid = optional types.ints.unsigned "Remote owner group ID (requires uid).";
    permissions = optional permissions "File mode in four octal digits; unset uses Panix's default.";
  })) [ ];

  ssh = {
    hostname = string "SSH hostname or IP address; unset regular SSH uses the machine key as its alias.";
    port = port "SSH port; unset leaves it to SSH resolution and Panix's fallback.";
    username = string "SSH username; unset leaves it to SSH resolution and Panix's fallback.";
    identity_file = string "Runtime path to the SSH private key.";
    disable_strict_key_checking = boolean "Disable strict SSH host key checking.";
    disable_auto_add_host_key = boolean "Disable adding host keys to known_hosts on first connection.";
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
    auto_rollback = boolean "Roll back to the previous generation if activation fails.";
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
      disk_encryption_keys = transferSources "Keys to transfer to the installer; use /mnt for the final system.";
      post_bootstrap_hooks = list "Hooks after partitioning or after installing Nix.";
      post_bootstrap_install_hooks = list "Hooks after nixos-install and before reboot.";
      post_bootstrap_provisioned_hooks = list "Hooks after reboot, using regular SSH.";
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
      allow_destructive_actions = boolean "Explicitly allow destructive bootstrap operations.";
    } "Initial provisioning settings.";
  };

  installable = {
    machines = nonEmpty (named machine) (
      values: values != { }
    ) "Deployment targets keyed by machine name.";
    disabled = boolean "Disable this installable.";
    build_on = optional nonEmptyText "Machine key to build on; unset builds locally.";
    user = string "Target user for activation; unset uses the SSH username.";
    activation_mode = string "Activation mode override for this installable.";
    nix =
      section
        {
          experimental_features = args "Arguments enabling Nix experimental features.";
          build_default_flags = args "Base flags for nix build.";
          copy_default_flags = args "Base flags for nix copy; $PANIX_STORE_URL expands to the destination store.";
          nixos_install_default_flags = args "Base flags for nixos-install; $PANIX_CLOSURE expands to the built system.";
          profile_add_default_flags = args "Base flags and operands for nix profile add; supports $PANIX_CLOSURE.";
          nix_env_list_generations_default_flags = args "Base flags for listing generations; supports $PANIX_PROFILE_PATH.";
          nix_env_set_default_flags = args "Base flags for setting the profile; supports $PANIX_PROFILE_PATH and $PANIX_CLOSURE.";
          build_command = command "Command prefix for builds.";
          copy_command = command "Command prefix for closure copies.";
          nixos_install_command = command "Command prefix for the NixOS install.";
          nix_env_command = command "Command prefix for profile reads and generation switches.";
          profile_add_command = command "Command prefix for package profile installs; unset chooses the form for Nix or Lix.";
          extra_flags = list "Extra flags applied to both nix build and nix copy.";
          build_flags = list "Extra flags for nix build.";
          copy_flags = list "Extra flags for nix copy.";
          nixos_install_flags = list "Extra flags for nixos-install.";
          env = env "Environment variables for all Nix commands; command-specific variables override these.";
          build_env = env "Environment overrides for nix build.";
          copy_env = env "Environment overrides for nix copy.";
          nixos_install_env = env "Environment overrides for nixos-install.";
          profile_add_env = env "Environment overrides for nix profile add.";
        }
        "Nix command settings for this installable. Unset commands and base flags use Panix's defaults; an empty base flag list passes none.";
  };

  flake = {
    url = field text "." "Target flake reference or runtime path.";
    disabled = boolean "Disable this flake.";
    installables = nonEmpty (types.attrsOf (named installable)) (
      values: builtins.any (byName: byName != { }) (builtins.attrValues values)
    ) "Installables keyed by output type, then by attribute name.";
  };

  outputType = {
    system_level = required types.bool "Whether the output runs at system (root) level instead of user level.";
    output_type_attr = string "Top-level flake output attribute; unset uses the output type key.";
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

  savedFlags = {
    output = field (types.enum [
      ""
      "tui"
      "console"
      "json"
    ]) "" "Output mode; empty chooses automatically based on the terminal.";
    tags = list "Filter targets by tags.";
    skip_phases = list "Workflow phases to skip.";
    timeout = workflowDefault text "timeout" "Per-command timeout as a Go duration string.";
    activation_mode = section {
      alltypes =
        field text ""
          "Override the activation mode for all output types, taking precedence over pertype.";
      pertype = field (types.attrsOf text) { } "Activation-mode overrides by output type.";
    } "Saved activation mode overrides.";
    validate = section {
      flakes = boolean "Validate target flake references and configuration keys.";
      bootstrap_secrets = boolean "Validate that local bootstrap key paths exist.";
    } "Validation settings.";
    require_all_success = boolean "Require all tasks to succeed; disable TUI retries and restarts.";
    exit_on_complete = boolean "Exit the TUI when the workflow completes.";
    local_machine_hostname = field text "" "Local machine's hostname; empty uses the runtime hostname.";
    dry_run = boolean "Show planned actions without executing them.";
    dry_run_with_inspect = boolean "Show planned actions but run real inspection queries.";
    out_links = boolean "Create GC root outlinks for locally built installables.";
    out_links_dir = workflowDefault text "out-links-dir" "Runtime directory for build outlinks.";
    logging = section {
      log = boolean "Enable logging to a file.";
      log_file =
        workflowDefault text "log-file"
          "Runtime path for the log file; its name gains a timestamp.";
      debug = boolean "Enable debug logging.";
      progress_interval =
        workflowDefault text "logging.progress-interval"
          "Go duration between console or JSON progress messages; 0s disables them.";
    } "Logging settings.";
    snapshot = section {
      dir = workflowDefault text "snapshot.dir" "Runtime directory for snapshots.";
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
      theme = workflowDefault text "tui.theme" "TUI color theme name.";
      themes_file =
        field text ""
          "Runtime path to the local Nix themes file; empty discovers ./panix-themes.nix.";
    } "Terminal UI settings.";
    profile = section {
      cpu = field text "" "Runtime path for the CPU profile.";
      mem = field text "" "Runtime path for the memory profile.";
      block = field text "" "Runtime path for the block profile.";
      mutex = field text "" "Runtime path for the mutex profile.";
      goroutine = field text "" "Runtime path for the goroutine profile.";
    } "Runtime profile output paths.";
    runtime = section {
      max_concurrency =
        workflowDefault types.ints.unsigned "runtime.max-concurrency"
          "Maximum concurrent workers; zero is unlimited.";
      disconnect_timeout =
        workflowDefault text "runtime.disconnect-timeout"
          "Go duration to wait for a host to disconnect on reboot.";
      reconnect_timeout =
        workflowDefault text "runtime.reconnect-timeout"
          "Go duration to wait for a host to reconnect after reboot.";
      ssh_reachability_timeout =
        workflowDefault text "runtime.ssh-reachability-timeout"
          "Go duration for the SSH reachability probe.";
      flake_validation_timeout =
        workflowDefault text "runtime.flake-validation-timeout"
          "Go duration for each target flake validation probe.";
    } "Runtime settings.";
  };
in
{
  options = {
    fleet = required (record {
      flakes = nonEmpty (named flake) (values: values != { }) "Target flakes keyed by name.";
    }) "Fleet topology.";
    flags = section savedFlags "Saved workflow flags; CLI flags and environment overrides take precedence.";
    output_types = field (named outputType) { } "Custom output type declarations keyed by type.";
  };
}
