#!/bin/sh
# Builds the image of the landing page, runs it in a container of its own and checks its routes and
# metrics. It publishes no port and removes what it created, so it can run beside the solution.
# Usage: metrics.sh
# Needs docker and python3.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
exec python3 -B "$here/metrics_test.py"
