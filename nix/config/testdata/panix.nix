{
  imports = [ ./targets.nix ];

  flags = {
    activationMode.perType = {
      packages = "switch";
      zCustom = "test";
    };
    outLinks = true;
    profile.cpu = "./panix.cpu";
    snapshot.onRetry = true;
    tui.themesFile = "./panix-themes.nix";
  };

  fleet.zeta = {
    url = "path:../target";
    packages.tool.machines.host = { };
  };

  outputTypes.zCustom = {
    systemLevel = false;
    bootstrapMode = "nix-install";
    setProfile = false;
  };
}
