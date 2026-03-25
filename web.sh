#!/usr/bin/env bash
set -euo pipefail

###############################################################################
# web.sh — Chain Lens web visualizer
#
# Starts the HTTP server for the Bitcoin transaction visualizer.
#
# Usage:
#   ./web.sh            # listens on default port 3000
#   PORT=8080 ./web.sh  # listens on port 8080
#
# Behavior:
#   - Prints exactly one line to stdout: http://127.0.0.1:<PORT>
#   - Keeps running until CTRL+C / SIGTERM
#   - Serves GET /api/health -> 200 { "ok": true }
#   - Serves POST /api/analyze -> transaction analysis
#   - Serves POST /api/analyze-block -> block analysis (multipart upload)
#   - Serves static UI from ui/
###############################################################################

PORT="${PORT:-3000}"
export PORT

# Change to the directory containing this script so relative paths work.
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR"

# Compile and run web.go together with all backend helper files.
# The "-tags web" flag activates the //go:build web constraint in web.go,
# which prevents it from conflicting with main.go during `go run .` (CLI builds).
# main.go is NOT listed here — web.go provides its own entry point.
exec go run -tags web \
  web.go \
  parser.go \
  script.go \
  address.go \
  hash.go \
  report.go \
  block.go \
  undo.go
