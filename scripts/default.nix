{ pkgs, ... }:
{
  scripts = {
    p-fmt = {
      packages = [
        pkgs.git
        pkgs.findutils
        pkgs.nixfmt
        pkgs.go_1_27
      ];
      exec = builtins.readFile ./fmt.sh;
    };

    p-build.exec = ''
      set -euo pipefail

      go build -o bin/ "$@" ./cmd/...
    '';

    p-test = {
      packages = [
        pkgs.coreutils
        pkgs.gnugrep
      ];
      exec = builtins.readFile ./test.sh;
    };

    p-lint = {
      packages = [
        pkgs.findutils
        pkgs.gopls
        (pkgs.go-tools.override { buildGoModule = pkgs.buildGo127Module; })
      ];
      exec = builtins.readFile ./lint.sh;
    };

    p-deps = {
      packages = [
        pkgs.git
        pkgs.jq
        pkgs.coreutils
      ];
      exec = builtins.readFile ./checks/deps.sh;
    };

    p-layout = {
      packages = [ pkgs.git ];
      exec = builtins.readFile ./checks/layout.sh;
    };

    p-cmd = {
      packages = [ pkgs.git ];
      exec = builtins.readFile ./checks/cmd.sh;
    };

    p-ci = {
      packages = [
        pkgs.jq
        pkgs.coreutils
      ];
      exec = builtins.readFile ./ci.sh;
    };

    p-ci-report = {
      packages = [ pkgs.jq ];
      exec = ''
        exec jq -er -f ${pkgs.writeText "ci-report.jq" (builtins.readFile ./ci-report.jq)} "$@"
      '';
    };
  };
}
