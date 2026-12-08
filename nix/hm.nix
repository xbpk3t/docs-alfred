{ config, lib, pkgs, ... }:

let
  cfg = config.modules.devops.docs-alfred;

  # One switch per CLI. Default false: a host opts in to exactly what it needs.
  cliNames = [
    "ccx"
    "data-cli"
    "devtools"
    "docs-cli"
    "dots"
    "gh-alfred"
    "linear2nl"
    "pwgen"
    "rss2nl"
    "skx"
    "xzb"
  ];

  enabled = lib.filter (name: cfg.cli.${name}.enable) cliNames;

  # The package contains every binary. linkFarm exposes only the selected
  # ones so a host does not get the whole tool suite on PATH by accident.
  selected = pkgs.linkFarm "docs-alfred-selected" (
    map (name: {
      # linkFarm entries are relative to the output root. Home-manager links
      # the whole output into the profile, but only ~/.nix-profile/bin is on
      # PATH, so the binary must live under bin/.
      name = "bin/${name}";
      path = "${cfg.package}/bin/${name}";
    }) enabled
  );
in
{
  options.modules.devops.docs-alfred = {
    enable = lib.mkEnableOption "docs-alfred CLIs";

    package = lib.mkOption {
      type = lib.types.package;
      description = "docs-alfred package, normally inputs.docs-alfred.packages.<system>.default";
    };

    cli = lib.mkOption {
      type = lib.types.submodule {
        options = lib.genAttrs cliNames (name: {
          enable = lib.mkOption {
            type = lib.types.bool;
            default = false;
            description = "Install ${name}";
          };
        });
      };
      default = { };
    };
  };

  config = lib.mkIf cfg.enable {
    home.packages = lib.optional (enabled != [ ]) selected;
  };
}
