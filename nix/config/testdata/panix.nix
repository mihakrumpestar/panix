{
  imports = [ ./targets.nix ];

  flags = {
    activation_mode.pertype.packages = "switch";
    profile.cpu = "./panix.cpu";
    snapshot.on_retry = true;
    tui.themes_file = "./panix-themes.nix";
  };

  fleet.zeta = {
    url = "path:../target";
    packages.tool.machines.host = { };
  };

  output_types.zCustom = {
    system_level = false;
    bootstrap_mode = "nix-install";
    set_profile = false;
  };
}
