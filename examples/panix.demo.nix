# panix init writes this example to panix.nix. Edit the names to match your flake and machines.
{
  fleet.my-infra = {
    # The flake URL defaults to "." (the directory where you run Panix).
    nixosConfigurations = {
      workstation = { }; # One machine, using the SSH alias "workstation".

      # Build nixosConfigurations.servers once and deploy it to both machines.
      servers.machines = {
        server-eu = { };
        server-us.ssh.hostname = "server-us.example.com";
      };

      vps.ssh = {
        hostname = "10.0.0.100";
        port = 2222;
      };
    };

    # The same machine can receive more than one installable.
    homeConfigurations.dev.machines.workstation = { };
  };
}
