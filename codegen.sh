#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
(cd idl && protoc *.proto --go_out=. --go-grpc_out=.)
pnpm --dir www generate:types
