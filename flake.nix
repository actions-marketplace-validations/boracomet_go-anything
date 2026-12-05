{
  description = "Migrate your app to Go, one piece at a time, checked against the original's recorded behavior";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";

  outputs =
    { self, nixpkgs }:
    let
      systems = [
        "x86_64-linux"
        "aarch64-linux"
        "x86_64-darwin"
        "aarch64-darwin"
      ];
      forAllSystems = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
      # The latest release; a build from another commit says so with its revision.
      release = "0.2.0";
      version = if self ? rev then release else "${release}-dev";
    in
    {
      packages = forAllSystems (pkgs: {
        default = pkgs.buildGoModule {
          pname = "go-anything";
          inherit version;
          src = pkgs.lib.fileset.toSource {
            root = ./.;
            fileset = pkgs.lib.fileset.unions [
              ./go.mod
              ./go.sum
              ./cmd
              ./internal
              ./skills
            ];
          };
          # internal/pack's TestFlakeVendorHash fails, and prints the new value, when go.mod or
          # go.sum change and this goes stale.
          vendorHash = "sha256-o8Pq+f1bfmntdJFp90jgGCI0MZaIFnNSYiYZeIaOAG0=";
          subPackages = [ "cmd/go-anything" ];
          # tree-sitter is linked with cgo.
          env.CGO_ENABLED = "1";
          ldflags = [
            "-s"
            "-w"
            "-X github.com/boracomet/go-anything/internal/cli.Version=${version}"
          ];
          # The tests run other toolchains (Python, Node, ...) and the network; ci.yml runs them.
          doCheck = false;
          meta = {
            description = "Migrate your app to Go, one piece at a time, checked against the original's recorded behavior";
            homepage = "https://github.com/boracomet/go-anything";
            license = pkgs.lib.licenses.mit;
            mainProgram = "go-anything";
          };
        };
      });

      apps = forAllSystems (pkgs: {
        default = {
          type = "app";
          program = pkgs.lib.getExe self.packages.${pkgs.stdenv.hostPlatform.system}.default;
          meta.description = "Run go-anything";
        };
      });

      devShells = forAllSystems (pkgs: {
        default = pkgs.mkShell {
          inputsFrom = [ self.packages.${pkgs.stdenv.hostPlatform.system}.default ];
          packages = with pkgs; [
            gopls
            gotools
          ];
        };
      });
    };
}
