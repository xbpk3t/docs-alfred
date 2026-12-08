{
  description = "docs-alfred CLIs";

  inputs = {
    nixpkgs.url = "github:nixos/nixpkgs/nixos-unstable";
    flake-parts.url = "github:hercules-ci/flake-parts";
    flake-parts.inputs.nixpkgs-lib.follows = "nixpkgs";

    gomod2nix = {
      url = "github:nix-community/gomod2nix";
      inputs.nixpkgs.follows = "nixpkgs";
    };
  };

  outputs =
    inputs@{ flake-parts, ... }:
    flake-parts.lib.mkFlake { inherit inputs; } {
      # Keep this list aligned with the systems the dotfiles fleet evaluates.
      # dotfiles currently supports aarch64-darwin + x86_64-linux.
      systems = [
        "x86_64-linux"
        "aarch64-darwin"
      ];

      perSystem =
        { pkgs, system, ... }:
        let
          buildGoApplication =
            inputs.gomod2nix.legacyPackages.${system}.buildGoApplication;
          docsAlfred = pkgs.callPackage ./nix/package.nix { inherit buildGoApplication; };
        in
        {
          packages.default = docsAlfred;
          packages.docs-alfred = docsAlfred;
          checks.docs-alfred = docsAlfred;

          devShells.default = pkgs.mkShell {
            packages = [
              pkgs.go
              inputs.gomod2nix.packages.${system}.default
            ];
          };
        };

      flake.homeManagerModules.default = ./nix/hm.nix;
    };
}
