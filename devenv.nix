{
  config,
  pkgs,
  ...
}:
{
  imports = [ ./scripts ];

  profiles = {
    dev.module =
      { pkgs, ... }:
      {
        packages = [
          pkgs.go_1_27
          pkgs.gopls
          pkgs.git
        ];
        env.GOTOOLCHAIN = "local";

        git-hooks.hooks = {
          format = {
            enable = true;
            name = "Check formatting";
            entry = "${config.scripts.p-fmt.scriptPackage}/bin/p-fmt --check";
            files = "\\.(nix|go)$";
            pass_filenames = false;
          };
        };
      };

    ci.module =
      { pkgs, ... }:
      {
        packages = [
          pkgs.go_1_27
        ];
        env.GOTOOLCHAIN = "local";
      };
  };

  outputs = {
    gsc-mcp = pkgs.callPackage ./nix/package.nix { };
  };
}
