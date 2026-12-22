#!/usr/bin/env sh
set -eu

root="${1:-.}"

(
	cd "${root}"
	if [ ! -x node_modules/.bin/vitepress ]; then
		npm ci
	fi
	go run ./scripts/refresh-docs-contract.go .
	sh scripts/check-generated-docs.sh .
	go test ./internal/gira -run 'Test(CommandReferenceDocsSiteIsGeneratedFromRegistry|CommandCapabilitiesDocsSiteIsGeneratedFromRegistry|AgentOperatorDocsSiteIsGeneratedFromRegistry|AgentSkillManagedBlockIsGeneratedFromRegistry|AgentSkillManagedBlockIsUnique|AgentGuidanceExplainsReadyPolicyModes|AgentContextBudgetBaseline|PMOperatingPolicyIsCanonicalAndReferenced|PMOperatingPolicyCoverageMapNamesCurrentContracts|GoalOperatingModelUsesDecompositionFirstEscalation|WorkflowModelDocExampleValidates)$'
	node scripts/check-docs-links.mjs docs-site
	node scripts/test-docs-analytics.mjs
	sh scripts/build-docs-site.sh docs-site site
	node scripts/check-docs-analytics.mjs site
)
