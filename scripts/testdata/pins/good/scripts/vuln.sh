#!/usr/bin/env bash
# A script with pinned tools only: the pin check must pass it.
set -euo pipefail
go tool -modfile=tools/go.mod govulncheck ./...
