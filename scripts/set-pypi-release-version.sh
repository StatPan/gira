#!/usr/bin/env bash
set -euo pipefail
version=${1:?release version required}
[[ "$version" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]
file=packages/pypi/pyproject.toml
grep -qxF 'version = "0.0.0.dev0"' "$file"
sed -i "s/^version = \"0\.0\.0\.dev0\"$/version = \"${version#v}\"/" "$file"
grep -qxF "version = \"${version#v}\"" "$file"
