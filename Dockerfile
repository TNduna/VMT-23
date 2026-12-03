# syntax=docker/dockerfile:1
#
# Runtime image (no compilation inside Docker): installs common tools and copies in
# the **precompiled single Linux binary**.
# The binary is cross-compiled by the CI `binaries` job (pure Go, no QEMU) and placed
# under dist/<TARGETARCH>/vmt-23 in the build context. That way multi-arch arm64 builds
# only emulate the apt layer instead of Next.js/Go compilation, making builds much faster.
#
# To build the image locally, prepare the binary first:
#   cd web && npm run build:static && cd ..
#   cp -r web/out server/webui/dist
#   CGO_ENABLED=0 GOARCH=amd64 go build -tags embedui -o dist/amd64/vmt-23 ./cmd/artex
#   docker build -t vmt23:local .
FROM python:3.12-slim-bookworm
ARG TARGETARCH
# Common utilities: ripgrep / curl / vim, plus standard recon tools (adjust as needed).
# Install Node 22.x from NodeSource to match the major version used for frontend builds.
RUN apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates ripgrep curl wget vim git jq unzip \
      tzdata \
      dnsutils iputils-ping netcat-openbsd inetutils-telnet whois nmap \
    && curl -fsSL https://deb.nodesource.com/setup_22.x | bash - \
    && apt-get install -y --no-install-recommends nodejs \
    && rm -rf /var/lib/apt/lists/*
# Preinstall Playwright MCP and CLI globally so npx does not download them at runtime.
# @playwright/mcp: browser MCP runs `npx @playwright/mcp` directly (already installed globally, no -y/@latest needed).
# @playwright/cli: provides playwright-cli; verify it runs with --help after install.
# Also install playwright (browser manager) and pre-provision Chromium with system deps via --with-deps,
# so MCP/CLI work out of the box on first startup without downloading browsers over the network.
RUN npm install -g @playwright/mcp@latest @playwright/cli@latest playwright@latest \
    && playwright-cli --help \
    && playwright install --with-deps chromium \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /app
ENV TZ=Asia/Shanghai
# Precompiled binary for the target architecture (dist/amd64/vmt-23 or dist/arm64/vmt-23)
COPY dist/${TARGETARCH}/vmt-23 /app/vmt-23
# Supervisor startup script: decides whether to relaunch based on exit code, enabling one-click UI updates.
# It also forwards SIGTERM to vmt-23 -- docker stop only signals PID 1,
# so without forwarding vmt-23 would miss graceful shutdown and get SIGKILLed after 10 seconds.
COPY start.sh /app/start.sh
RUN chmod +x /app/vmt-23 /app/start.sh
COPY skills/ /app/skills/
# Persistence mount point for data/ (SQLite + jwt.key)
VOLUME ["/app/data"]
EXPOSE 8787 8788
ENTRYPOINT ["/app/start.sh"]
CMD ["-addr", ":8787", "-proxy", ":8788"]

