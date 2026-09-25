{
  description = "Project-aware identities for AI coding agents";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-26.05";

  outputs =
    { self, nixpkgs }:
    let
      systems = [
        "aarch64-darwin"
        "aarch64-linux"
        "x86_64-darwin"
        "x86_64-linux"
      ];
      forAllSystems = nixpkgs.lib.genAttrs systems;
      version = "0.0.6";
    in
    {
      packages = forAllSystems (
        system:
        let
          pkgs = nixpkgs.legacyPackages.${system};
          agentenv = pkgs.buildGoModule {
            pname = "agentenv";
            inherit version;
            src = self;

            vendorHash = "sha256-VbxVTk9kvKmFGvg0pNj6KaQZuyE2ZsRwQ7xtmpRxWYI=";
            subPackages = [ "cmd/agentenv" ];

            env.CGO_ENABLED = 0;
            ldflags = [
              "-s"
              "-w"
              "-X github.com/flobilosaurus/agent-env/internal/cli.Version=v${version}"
            ];

            meta = {
              description = "Project-aware identities for AI coding agents";
              homepage = "https://github.com/flobilosaurus/agentenv";
              license = pkgs.lib.licenses.mit;
              mainProgram = "agentenv";
              platforms = pkgs.lib.platforms.unix;
            };
          };
        in
        {
          inherit agentenv;
          default = agentenv;
        }
      );

      apps = forAllSystems (system: {
        agentenv = {
          type = "app";
          program = "${self.packages.${system}.agentenv}/bin/agentenv";
        };
        default = self.apps.${system}.agentenv;
      });

      checks = forAllSystems (system: {
        inherit (self.packages.${system}) agentenv;
      });

      devShells = forAllSystems (
        system:
        let
          pkgs = nixpkgs.legacyPackages.${system};
        in
        {
          default = pkgs.mkShell {
            packages = [
              pkgs.go
              pkgs.gopls
              pkgs.mise
            ];
          };
        }
      );
    };
}
