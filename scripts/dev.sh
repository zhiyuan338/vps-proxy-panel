#!/bin/sh
# Local preview: builds everything, seeds demo data in a temp dir and runs the
# panel on http://127.0.0.1:8765/panel/ (password: localtest-password).
set -e
cd "$(dirname "$0")/.."
(cd web && npm run build >/dev/null)
make build >/dev/null
DATA=$(mktemp -d)
VPSP_ADMIN_PASSWORD=localtest-password ./dist/vpsp demo --data "$DATA" >/dev/null
exec ./dist/vpsp run --dev --data "$DATA"
