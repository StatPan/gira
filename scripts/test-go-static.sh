#!/usr/bin/env sh
set -eu

dir="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

make_repo() {
	target="$1"
	mkdir -p "$target"
	(
		cd "$target"
		git init -q
		printf 'module example.test/staticgate\n\ngo 1.26\n' >go.mod
		printf 'package main\n\nfunc main() {}\n' >main.go
		git add go.mod main.go
	)
}

clean="$tmp/clean"
make_repo "$clean"
if ! sh "$dir/check-go-static.sh" "$clean" >/dev/null; then
	echo "static gate rejected a clean repository" >&2
	exit 1
fi

unformatted="$tmp/unformatted"
make_repo "$unformatted"
printf 'package main\n\nfunc helper() { }\n' >"$unformatted/helper.go"
(
	cd "$unformatted"
	git add helper.go
)
if sh "$dir/check-go-static.sh" "$unformatted" >/dev/null 2>&1; then
	echo "static gate accepted an unformatted file" >&2
	exit 1
fi

echo "Go static gate negative controls passed"
