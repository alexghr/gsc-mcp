{
  description = "Read-only Google Search Console MCP server over Streamable HTTP";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-26.05";
  };

  outputs =
    { self, nixpkgs }:
    let
      systems = [
        "x86_64-linux"
        "aarch64-linux"
        "aarch64-darwin"
        "x86_64-darwin"
      ];
      forAllSystems = nixpkgs.lib.genAttrs systems;
    in
    {
      packages = forAllSystems (
        system:
        let
          pkgs = import nixpkgs { inherit system; };
          gsc-mcp = pkgs.callPackage ./nix/package.nix { };
        in
        {
          inherit gsc-mcp;
          default = gsc-mcp;
        }
      );

      nixosModules = {
        gsc-mcp = import ./nix/module.nix;
        default = self.nixosModules.gsc-mcp;
      };

      checks = forAllSystems (system: {
        gsc-mcp = self.packages.${system}.gsc-mcp;
      });
    };
}
