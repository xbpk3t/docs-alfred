{ buildGoModule }:
buildGoModule {
  pname = "docs-alfred";
  version = "unstable";

  src = ../.;

  # All CLIs live in one package. Per-machine selection happens in the
  # home-manager module (cli.<name>.enable), not by splitting derivations.
  subPackages = [
    "cmd/ccx"
    "cmd/data-cli"
    "cmd/devtools"
    "cmd/docs-cli"
    "cmd/dots"
    "cmd/gh-alfred"
    "cmd/linear2nl"
    "cmd/pwgen"
    "cmd/rss2nl"
    "cmd/skx"
    "cmd/xzb"
  ];

  vendorHash = "sha256-nSXkLvyqKuAj1tBVG+53q71eRECRLDcGqlPmrgobiTk=";

  # The Go toolchain writes telemetry to $HOME/.config/go. In a non-sandboxed
  # build HOME is /homeless-shelter, and Nix rejects the build afterwards
  # because that directory now exists. Point HOME at the build tmpdir instead.
  preBuild = ''
    export HOME=$TMPDIR
  '';

  meta = {
    description = "docs/data workspace CLIs";
    mainProgram = "docs-cli";
  };
}
