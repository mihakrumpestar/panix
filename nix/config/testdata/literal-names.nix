{
  outputTypes = {
    __toString.systemLevel = false;
    outPath.systemLevel = true;
  };
  flags.activationMode.perType.outPath = "test";

  fleet = {
    __toString.packages.tool = { };
    outPath = {
      outPath.peer = { };
      __toString = {
        __toString.ssh.hostname = "app.example.com";
        outPath = {
          nix.env = {
            __toString = "literal";
            outPath = "not a path";
          };
          machines = {
            __toString.ssh.hostname = "web.example.com";
            outPath = { };
            "peer/\"quoted\"".ssh.hostname = "peer.example.com";
          };
        };
      };
    };
  };
}
