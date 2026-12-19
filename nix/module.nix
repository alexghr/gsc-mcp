{
  config,
  lib,
  pkgs,
  ...
}:
let
  cfg = config.services.gsc-mcp;

  credentials =
    lib.optional (cfg.credentialsFile != null) "google-credentials.json:${cfg.credentialsFile}"
    ++ lib.optional (cfg.tokenFile != null) "mcp-token:${cfg.tokenFile}";

  execArgs = [
    (lib.getExe cfg.package)
    "--listen"
    (lib.escapeShellArg cfg.listenAddress)
  ]
  ++ lib.optionals (cfg.credentialsFile != null) [
    "--credentials-file"
    "%d/google-credentials.json"
  ]
  ++ lib.optionals (cfg.tokenFile != null) [
    "--token-file"
    "%d/mcp-token"
  ];
in
{
  options.services.gsc-mcp = {
    enable = lib.mkEnableOption "gsc-mcp";

    package = lib.mkOption {
      type = lib.types.package;
      default = pkgs.callPackage ./package.nix { };
      description = "The gsc-mcp package to run.";
    };

    listenAddress = lib.mkOption {
      type = lib.types.str;
      default = "127.0.0.1:7825";
      description = "HTTP listen address for the MCP server (loopback recommended).";
    };

    credentialsFile = lib.mkOption {
      type = lib.types.nullOr lib.types.str;
      default = null;
      description = "Path to Google credentials JSON (service_account or authorized_user), loaded via systemd LoadCredential.";
    };

    tokenFile = lib.mkOption {
      type = lib.types.nullOr lib.types.str;
      default = null;
      description = "Path to a file containing the MCP bearer token, loaded via systemd LoadCredential.";
    };

    environment = lib.mkOption {
      type = lib.types.attrsOf lib.types.str;
      default = { };
      description = "Environment variables for the service. Use credentialsFile, tokenFile, or environmentFile for sensitive values.";
    };

    environmentFile = lib.mkOption {
      type = lib.types.nullOr lib.types.str;
      default = null;
      description = "Path to a runtime environment file.";
    };
  };

  config = lib.mkIf cfg.enable {
    systemd.services.gsc-mcp = {
      description = "Google Search Console MCP server (read-only)";
      wantedBy = [ "multi-user.target" ];
      after = [ "network-online.target" ];
      wants = [ "network-online.target" ];

      environment = cfg.environment // {
        GSC_MCP_LISTEN = cfg.listenAddress;
      };

      serviceConfig = {
        ExecStart = lib.concatStringsSep " " execArgs;
        DynamicUser = true;
        Restart = "on-failure";
        RestartSec = "5s";
        TimeoutStopSec = "10s";

        NoNewPrivileges = true;
        ProtectSystem = "strict";
        ProtectHome = true;
        PrivateTmp = true;
        PrivateDevices = true;
        ProtectKernelTunables = true;
        ProtectKernelModules = true;
        ProtectControlGroups = true;
        LockPersonality = true;
        RestrictSUIDSGID = true;
        MemoryDenyWriteExecute = true;
        CapabilityBoundingSet = "";
        AmbientCapabilities = "";
        RestrictAddressFamilies = [
          "AF_INET"
          "AF_INET6"
          "AF_UNIX"
        ];
        SystemCallArchitectures = "native";
      }
      // lib.optionalAttrs (credentials != [ ]) {
        LoadCredential = credentials;
      }
      // lib.optionalAttrs (cfg.environmentFile != null) {
        EnvironmentFile = cfg.environmentFile;
      };
    };
  };
}
