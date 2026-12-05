{
  inputs.fixture.url = "path:./input";
  outputs = { self, fixture }: { nixosConfigurations.web.config.system.build.toplevel = true; };
}
