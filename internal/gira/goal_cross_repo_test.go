package gira

import (
	"strconv"
	"strings"
	"testing"
)

func goalCrossRepoSnapshot(number int, status string, state string, title string) string {
	return `{"data":{"repository":{"issue` + strconv.Itoa(number) + `":{"number":` + strconv.Itoa(number) + `,"title":"` + title + `","state":"` + state + `","body":"Work","labels":{"nodes":[{"name":"type:task"},{"name":"status:` + status + `"}]}}}}}`
}

func TestGoalStatusAndNextUseNativeCrossRepositoryChildRepositories(t *testing.T) {
	parent := RepoRef{Owner: "StatPan", Name: "backlog"}
	gira := RepoRef{Owner: "StatPan", Name: "gira"}
	agentree := RepoRef{Owner: "StatPan", Name: "agentree"}
	responses := map[string]string{
		"gh api repos/StatPan/backlog/issues/100":                  `{"number":100,"title":"Cross-repo goal","state":"open","body":"","labels":[{"name":"type:epic"},{"name":"status:ready"}]}`,
		"gh issue view 100 --repo StatPan/backlog --json comments": `{"comments":[]}`,
		"gh api repos/StatPan/backlog/issues/100/sub_issues -X GET -H Accept: application/vnd.github+json -H X-GitHub-Api-Version: 2026-03-10 -f per_page=100": `[{"number":201,"title":"Gira child","state":"open","html_url":"https://github.com/StatPan/gira/issues/201"},{"number":301,"title":"Agentree child","state":"closed","html_url":"https://github.com/StatPan/agentree/issues/301"}]`,
		// Parent-repository issues with the same numbers must never be used for the cross-repo children.
		"gh api repos/StatPan/backlog/issues/201": `{"number":201,"title":"Parent repo lookalike","state":"open","labels":[{"name":"type:task"},{"name":"status:blocked"}]}`,
		"gh api repos/StatPan/backlog/issues/301": `{"number":301,"title":"Parent repo lookalike closed","state":"closed","labels":[{"name":"type:task"},{"name":"status:done"}]}`,
	}
	runner := &goalStatusCountingRunner{
		responses: responses,
		graphql: map[string]string{
			gira.FullName():     goalCrossRepoSnapshot(201, "ready", "OPEN", "Gira child"),
			agentree.FullName(): goalCrossRepoSnapshot(301, "done", "CLOSED", "Agentree child"),
		},
	}
	report, err := BuildGoalStatusReport(GoalStatusInput{Repo: parent, Goal: 100}, runner)
	if err != nil {
		t.Fatalf("BuildGoalStatusReport error: %v", err)
	}
	if !report.DiscoveryComplete || !report.StatusComplete || report.Counts["total"] != 2 || report.Counts["known"] != 2 || report.Counts["ready"] != 1 || report.Counts["done"] != 1 {
		t.Fatalf("unexpected cross-repo goal status: counts=%+v failures=%+v blockers=%+v children=%+v", report.Counts, report.AcquisitionFailures, report.Blockers, report.Children)
	}
	if len(report.Children) != 2 {
		t.Fatalf("children = %+v", report.Children)
	}
	if report.Children[0].Repo != agentree.FullName() || report.Children[0].Number != 301 || report.Children[0].Category != "done" || report.Children[1].Repo != gira.FullName() || report.Children[1].Number != 201 || report.Children[1].Category != "ready" {
		t.Fatalf("cross-repo child identities or statuses were mixed: %+v", report.Children)
	}
	if got := runner.countPrefix("gh api graphql"); got != 2 {
		t.Fatalf("GraphQL snapshots = %d, want one per child repository; calls=%v", got, runner.calls)
	}
	if got := runner.countPrefix("gh api repos/StatPan/backlog/issues/20") + runner.countPrefix("gh api repos/StatPan/backlog/issues/30"); got != 0 {
		t.Fatalf("parent repository lookalike child issues were read: calls=%v", runner.calls)
	}

	next, err := BuildGoalNextReport(GoalNextInput{Repo: parent, Goal: 100}, runner)
	if err != nil {
		t.Fatalf("BuildGoalNextReport error: %v", err)
	}
	if next.SelectedTicket == nil || next.SelectedTicket.Repo != gira.FullName() || next.SelectedTicket.Number != 201 {
		t.Fatalf("goal next selected wrong child: %+v", next.SelectedTicket)
	}
	if !strings.Contains(next.NextStep, "--repo StatPan/gira") || !strings.Contains(next.NextStep, "201") {
		t.Fatalf("goal next command used wrong repository or number: %q", next.NextStep)
	}
}

func TestGoalStatusReportsUnreadableNativeChildRepositoryURLAsDiscoveryFailure(t *testing.T) {
	parent := RepoRef{Owner: "StatPan", Name: "gira"}
	for _, tc := range []struct {
		name string
		row  string
	}{
		{name: "malformed", row: `{"number":101,"title":"Broken","state":"open","html_url":"u101"}`},
		{name: "missing", row: `{"number":101,"title":"Broken","state":"open"}`},
		{name: "wrong issue number", row: `{"number":101,"title":"Broken","state":"open","html_url":"https://github.com/StatPan/gira/issues/999"}`},
		{name: "conflicting URLs", row: `{"number":101,"title":"Broken","state":"open","html_url":"https://github.com/StatPan/gira/issues/101","repository_url":"https://api.github.com/repos/Other/repo"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := &goalStatusCountingRunner{responses: map[string]string{
				"gh api repos/StatPan/gira/issues/100":                  `{"number":100,"title":"Goal","state":"open","body":"","labels":[{"name":"type:epic"}]}`,
				"gh issue view 100 --repo StatPan/gira --json comments": `{"comments":[]}`,
				"gh api repos/StatPan/gira/issues/100/sub_issues -X GET -H Accept: application/vnd.github+json -H X-GitHub-Api-Version: 2026-03-10 -f per_page=100": `[` + tc.row + `]`,
			}}
			report, err := BuildGoalStatusReport(GoalStatusInput{Repo: parent, Goal: 100}, runner)
			if err != nil {
				t.Fatalf("BuildGoalStatusReport error: %v", err)
			}
			if report.DiscoveryComplete || report.Counts["total"] != 0 || !containsString(report.Blockers, "child_discovery_incomplete") {
				t.Fatalf("unreadable child URL did not fail discovery: %+v", report)
			}
			found := false
			for _, failure := range report.AcquisitionFailures {
				if failure.Source == "github_sub_issues" && failure.Stage == goalStatusFailureStageChildDiscovery && failure.Code == "invalid_repo_url" {
					found = true
				}
			}
			if !found {
				t.Fatalf("missing invalid_repo_url discovery failure: %+v", report.AcquisitionFailures)
			}
			next := BuildGoalNextReportFromStatus(parent, report)
			if next.SelectedTicket != nil || next.NextAction != "resolve_blockers" {
				t.Fatalf("goal next acted on incomplete discovery: %+v", next)
			}
		})
	}
}

func TestGoalStatusReadsRepositoryFromAPIURLWhenHTMLURLIsAbsent(t *testing.T) {
	parent := RepoRef{Owner: "StatPan", Name: "backlog"}
	gira := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := &goalStatusCountingRunner{
		responses: map[string]string{
			"gh api repos/StatPan/backlog/issues/100":                  `{"number":100,"title":"Goal","state":"open","body":"","labels":[{"name":"type:epic"}]}`,
			"gh issue view 100 --repo StatPan/backlog --json comments": `{"comments":[]}`,
			"gh api repos/StatPan/backlog/issues/100/sub_issues -X GET -H Accept: application/vnd.github+json -H X-GitHub-Api-Version: 2026-03-10 -f per_page=100": `[{"number":201,"title":"Child","state":"open","repository_url":"https://api.github.com/repos/StatPan/gira"}]`,
		},
		graphql: map[string]string{gira.FullName(): goalCrossRepoSnapshot(201, "ready", "OPEN", "Child")},
	}
	report, err := BuildGoalStatusReport(GoalStatusInput{Repo: parent, Goal: 100}, runner)
	if err != nil {
		t.Fatalf("BuildGoalStatusReport error: %v", err)
	}
	if !report.DiscoveryComplete || len(report.Children) != 1 || report.Children[0].Repo != gira.FullName() || report.Children[0].Number != 201 || report.Children[0].Category != "ready" {
		t.Fatalf("repository_url was not used: %+v", report)
	}
}

func TestEpicStatusPreservesNativeCrossRepositoryChildIdentity(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := &epicRunner{outputs: map[string][]byte{
		"gh api repos/StatPan/gira/issues/100":                                                    []byte(`{"number":100,"title":"[Epic] Cross repo","state":"open","body":"","labels":[{"name":"type:epic"}],"milestone":null,"html_url":"https://github.com/StatPan/gira/issues/100"}`),
		"gh api repos/StatPan/gira/issues --paginate --slurp -X GET -f state=all -f per_page=100": []byte(`[[{"number":100,"title":"[Epic] Cross repo","state":"open","body":"","labels":[{"name":"type:epic"}],"milestone":null,"html_url":"https://github.com/StatPan/gira/issues/100"},{"number":101,"title":"Parent repo lookalike","state":"open","labels":[{"name":"type:task"}],"milestone":null,"html_url":"https://github.com/StatPan/gira/issues/101"}]]`),
		"gh api repos/StatPan/gira/issues/100/sub_issues -X GET -H Accept: application/vnd.github+json -H X-GitHub-Api-Version: 2026-03-10 -f per_page=100": []byte(`[{"number":100,"title":"Cross repo child","state":"open","labels":[{"name":"type:task"}],"html_url":"https://github.com/StatPan/backlog/issues/100"},{"number":101,"title":"Cross repo child 101","state":"open","labels":[{"name":"type:task"}],"html_url":"https://github.com/StatPan/backlog/issues/101"}]`),
	}}
	report, err := BuildEpicStatusReport(EpicInput{Repo: repo, Ticket: 100}, runner)
	if err != nil {
		t.Fatalf("BuildEpicStatusReport error: %v", err)
	}
	if report.ChildCount.Total != 2 {
		t.Fatalf("child count = %+v, want two distinct cross-repo children; children=%+v", report.ChildCount, report.Children)
	}
	seen := map[string]bool{}
	for _, child := range report.Children {
		seen[child.Repo+"#"+strconv.Itoa(child.Number)] = true
	}
	if !seen["StatPan/backlog#100"] || !seen["StatPan/backlog#101"] || seen["#101"] {
		t.Fatalf("epic cross-repo children were lost or mixed with parent-repo issue: %+v", report.Children)
	}
}

func TestDiscoverGoalChildRefsMergesMixedCaseNativeAndTypedEvidence(t *testing.T) {
	repo := RepoRef{Owner: "statpan", Name: "gira"}
	runner := goalStatusFixtureRunner{responses: map[string]string{
		"gh api repos/statpan/gira/issues/100/sub_issues -X GET -H Accept: application/vnd.github+json -H X-GitHub-Api-Version: 2026-03-10 -f per_page=100": `[{"number":101,"title":"Native","state":"open","html_url":"https://github.com/StatPan/gira/issues/101"}]`,
		"gh issue view 100 --repo statpan/gira --json comments": `{"comments":[]}`,
	}}
	discovery := discoverGoalChildRefs(repo, devStartIssue{Number: 100, Body: "<!-- gira:goal-child-link/v1 repo=statpan/gira issue=101 -->\n<!-- gira:goal-child-link/v1 repo=statpan/gira issue=102 -->"}, runner)
	if !discovery.Complete || len(discovery.Refs) != 2 {
		t.Fatalf("mixed-case native/typed union = %+v, want two unique children", discovery)
	}
	byNumber := map[int]goalChildRef{}
	for _, ref := range discovery.Refs {
		if _, exists := byNumber[ref.Number]; exists {
			t.Fatalf("duplicate child number after case-insensitive merge: %+v", discovery.Refs)
		}
		byNumber[ref.Number] = ref
	}
	if ref := byNumber[101]; ref.Repo.FullName() != "StatPan/gira" || ref.RelationSource != GoalChildRelationSourceGitHubSubIssue {
		t.Fatalf("native precedence or canonical display casing was lost: %+v", ref)
	}
	if ref := byNumber[102]; ref.Repo.FullName() != "StatPan/gira" || ref.RelationSource != GoalChildRelationSourceGiraGoalChildLink {
		t.Fatalf("same-repo typed child casing was not normalized to repo identity: %+v", ref)
	}
	if blocker := goalStatusChildBlockerKey(ParseRepoRefMust("StatPan/gira"), ParseRepoRefMust("statpan/gira"), 101); blocker != "child_101" {
		t.Fatalf("same-repository blocker key was case-sensitive: %q", blocker)
	}
}

func TestGoalStatusKeepsCrossRepoChildNumberEqualToParentGoal(t *testing.T) {
	parent := RepoRef{Owner: "StatPan", Name: "gira"}
	other := RepoRef{Owner: "StatPan", Name: "backlog"}
	runner := &goalStatusCountingRunner{
		responses: map[string]string{
			"gh api repos/StatPan/gira/issues/100":                  `{"number":100,"title":"Goal","state":"open","body":"","labels":[{"name":"type:epic"}]}`,
			"gh issue view 100 --repo StatPan/gira --json comments": `{"comments":[]}`,
			"gh api repos/StatPan/gira/issues/100/sub_issues -X GET -H Accept: application/vnd.github+json -H X-GitHub-Api-Version: 2026-03-10 -f per_page=100": `[{"number":100,"title":"Cross repo same number","state":"open","html_url":"https://github.com/StatPan/backlog/issues/100"}]`,
		},
		graphql: map[string]string{other.FullName(): goalCrossRepoSnapshot(100, "ready", "OPEN", "Cross repo same number")},
	}
	report, err := BuildGoalStatusReport(GoalStatusInput{Repo: parent, Goal: 100}, runner)
	if err != nil {
		t.Fatalf("BuildGoalStatusReport error: %v", err)
	}
	if !report.DiscoveryComplete || len(report.Children) != 1 || report.Children[0].Repo != other.FullName() || report.Children[0].Number != 100 || report.Children[0].Category != "ready" {
		t.Fatalf("cross-repo child with parent goal number was skipped or mixed: %+v", report)
	}
}

func TestEpicStatusMergesMixedCaseNativeAndLegacyEvidence(t *testing.T) {
	repo := RepoRef{Owner: "statpan", Name: "gira"}
	runner := &epicRunner{outputs: map[string][]byte{
		"gh api repos/statpan/gira/issues/100":                                                    []byte(`{"number":100,"title":"[Epic] Case","state":"open","body":"Tracks #101","labels":[{"name":"type:epic"}],"milestone":null,"html_url":"https://github.com/StatPan/gira/issues/100"}`),
		"gh api repos/statpan/gira/issues --paginate --slurp -X GET -f state=all -f per_page=100": []byte(`[[{"number":100,"title":"[Epic] Case","state":"open","body":"Tracks #101","labels":[{"name":"type:epic"}],"milestone":null,"html_url":"https://github.com/StatPan/gira/issues/100"},{"number":101,"title":"Child","state":"open","labels":[{"name":"type:task"}],"milestone":null,"html_url":"https://github.com/StatPan/gira/issues/101"}]]`),
		"gh api repos/statpan/gira/issues/100/sub_issues -X GET -H Accept: application/vnd.github+json -H X-GitHub-Api-Version: 2026-03-10 -f per_page=100": []byte(`[{"number":101,"title":"Child","state":"open","labels":[{"name":"type:task"}],"html_url":"https://github.com/StatPan/gira/issues/101"}]`),
	}}
	report, err := BuildEpicStatusReport(EpicInput{Repo: repo, Ticket: 100}, runner)
	if err != nil {
		t.Fatalf("BuildEpicStatusReport error: %v", err)
	}
	if report.ChildCount.Total != 1 || len(report.Children) != 1 || report.Children[0].Number != 101 || !strings.Contains(report.Children[0].Source, "native") || !strings.Contains(report.Children[0].Source, "body") {
		t.Fatalf("mixed-case native and legacy evidence did not merge: children=%+v", report.Children)
	}
	if report.Children[0].Repo != "" {
		t.Fatalf("same-repository child should remain parent-repo scoped: %+v", report.Children[0])
	}
}
