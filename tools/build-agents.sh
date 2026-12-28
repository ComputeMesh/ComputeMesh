#!/bin/sh
# Builds the agent downloads that the API serves, and signs them so that
# installed agents update themselves. MESH_UPDATE_KEY names the signing key.
set -eu
cd "$(dirname "$0")/.."
key=${MESH_UPDATE_KEY:-$HOME/.computemesh/update.key}
mkdir -p "$(dirname "$key")"
public=$(go run ./cmd/sign -key "$key" -public)
version=$(date +%s)
for target in darwin/amd64 darwin/arm64 linux/amd64 linux/arm64; do
  GOOS=${target%/*} GOARCH=${target#*/} CGO_ENABLED=0 go build -trimpath -ldflags "-X main.version=$version -X main.updateKey=$public" -o "bin/dist/agent-${target%/*}-${target#*/}" ./cmd/agent
  GOOS=${target%/*} GOARCH=${target#*/} CGO_ENABLED=0 go build -trimpath -o "bin/dist/mcp-${target%/*}-${target#*/}" ./cmd/mcp
  GOOS=${target%/*} GOARCH=${target#*/} CGO_ENABLED=0 go build -trimpath -o "bin/dist/mesh-${target%/*}-${target#*/}" ./cmd/mesh
done
go run ./cmd/sign -key "$key" -version "$version" bin/dist/agent-*-amd64 bin/dist/agent-*-arm64
