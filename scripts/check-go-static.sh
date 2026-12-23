#!/usr/bin/env sh
set -eu

root="${1:-.}"
cd "$root"

if ! git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
	echo "check-go-static: $root is not a git work tree" >&2
	exit 2
fi

go_version="$(awk '$1 == "go" {print $2; exit}' go.mod)"
if [ -z "$go_version" ]; then
	echo "check-go-static: go.mod has no go directive" >&2
	exit 2
fi

current="$(go env GOVERSION)"
run_go="go"
case "$current" in
	"go$go_version" | "go$go_version".*) ;;
	*)
		toolchain="go$go_version.0"
		if ! GOTOOLCHAIN="$toolchain" go version >/dev/null 2>&1; then
			echo "check-go-static: cannot resolve Go toolchain $toolchain (go.mod requires $go_version, local is $current)" >&2
			exit 2
		fi
		run_go="env GOTOOLCHAIN=$toolchain go"
		;;
esac

gofmt_path="$($run_go env GOROOT)/bin/gofmt"
unformatted="$(git ls-files -z '*.go' | xargs -0 -r "$gofmt_path" -l)"
if [ -n "$unformatted" ]; then
	echo "Go files need gofmt ($($run_go version)):" >&2
	printf '%s\n' "$unformatted" >&2
	exit 1
fi

$run_go vet ./...
echo "Go static checks passed: gofmt clean, go vet clean ($($run_go version))."
