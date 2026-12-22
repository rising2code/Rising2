#!/usr/bin/env bash
# Extract an MSI into its final install layout (files/) plus one combined registry.reg.
# Usage: ./extract_msi.sh <setup.msi> [-o OUTDIR] [--wow64] [--force]
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
if command -v python >/dev/null 2>&1; then py=(python)
elif command -v py >/dev/null 2>&1; then py=(py -3)
else echo "Python 3 not found" >&2; exit 1; fi
exec "${py[@]}" -I "$here/extract_msi.py" "$@"
