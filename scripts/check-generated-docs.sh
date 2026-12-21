#!/usr/bin/env sh
# Verify refreshed generated docs outputs stayed tracked and unchanged.
set -eu

root="${1:-.}"

(
	cd "${root}"
	generated="docs-site/command-reference.md docs-site/command-capabilities.md docs-site/agent-operator-skill.md docs/skills/gira-agent-operator.md"
	for file in $generated; do
		if ! git ls-files --error-unmatch -- "$file" >/dev/null 2>&1; then
			printf 'generated docs file is not tracked: %s\n' "$file" >&2
			exit 1
		fi
	done
	untracked="$(git ls-files --others --exclude-standard -- $generated)"
	if [ -n "$untracked" ]; then
		printf 'generated docs file is untracked after refresh:\n%s\n' "$untracked" >&2
		exit 1
	fi
	git diff --exit-code -- $generated
)
