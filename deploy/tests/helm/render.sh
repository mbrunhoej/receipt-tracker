#!/bin/sh
# Renders the Helm chart with different values and checks the result. Needs no cluster.
# Usage: [HELM=path/to/helm] render.sh [chart directory]
# The chart's dependencies must be downloaded first: helm dependency update deploy/helm
# Needs python3 with PyYAML.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
CHART=$(cd "${1:-$here/../../helm}" && pwd)
HELM=${HELM:-helm}
export CHART HELM
exec python3 -B "$here/render_test.py"
