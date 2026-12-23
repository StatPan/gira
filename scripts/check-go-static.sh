#!/usr/bin/env sh
set -eu

root="${1:-.}"
cd "$root"

if ! git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
	echo "check-go-static: $root is not a git work tree" >&2
	exit 2
fi

unformatted="$(git ls-files -z '*.go' | xargs -0 -r gofmt -l)"
if [ -n "$unformatted" ]; then
	echo "Go files need gofmt:" >&2
	printf '%s\n' "$unformatted" >&2
	exit 1
fi

go vet ./...
echo "Go static checks passed: gofmt clean, go vet clean."
