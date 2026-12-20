{
  lib,
  buildGo127Module,
}:
let
  version = lib.removeSuffix "\n" (builtins.readFile ../VERSION);
in
buildGo127Module {
  inherit version;

  pname = "gsc-mcp";
  src = lib.cleanSourceWith {
    src = ../.;
    filter =
      path: type:
      let
        base = baseNameOf (toString path);
      in
      lib.cleanSourceFilter path type
      && !(builtins.elem base [
        ".devenv"
        "bin"
        "result"
      ]);
  };
  vendorHash = "sha256-OSvuuHaEn95cRw4mngplzpEB7jVeozkKywqP8ayEb78=";
  env.CGO_ENABLED = "0";
  ldflags = [
    "-s"
    "-w"
    "-X forge.alexghr.me/codex/gsc-mcp/internal/config.Version=${version}"
  ];
  subPackages = [
    "cmd/gsc-mcp"
  ];

  checkPhase = ''
    runHook preCheck
    go vet ./...
    go test ./...
    runHook postCheck
  '';

  meta = {
    description = "Read-only Google Search Console MCP server over Streamable HTTP";
    homepage = "https://forge.alexghr.me/codex/gsc-mcp";
    license = lib.licenses.asl20;
    mainProgram = "gsc-mcp";
  };
}
