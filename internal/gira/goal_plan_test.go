package gira

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
)

func TestBuildGoalPlanReportValidPlan(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := goalPlanRunner(goalPlanGoalJSON(100, goalPlanBody("## Goal\nShip goal mode\n\n## Scope\nCLI goal planning\n\n## Goal Plan\n- Add goal plan JSON\n- Add goal plan text\n", ""), []string{"type:epic", "priority:p1", "area:backend", "status:ready"}), `[]`, `{"comments":[]}`, nil)

	report, err := BuildGoalPlanReport(GoalPlanInput{Repo: repo, Goal: 100, DryRun: true}, runner)
	if err != nil {
		t.Fatalf("BuildGoalPlanReport error: %v", err)
	}
	if report.SchemaVersion != GoalPlanSchemaVersion || len(report.ProposedTickets) != 2 || len(report.StopConditions) != 0 {
		t.Fatalf("unexpected plan report: %+v", report)
	}
	first := report.ProposedTickets[0]
	if first.TargetRepo != "StatPan/gira" || first.ParentGoal != 100 || !strings.Contains(first.Body, "Parent: #100") || len(first.Acceptance) == 0 || len(first.ExpectedEvidence) == 0 {
		t.Fatalf("proposed ticket is incomplete: %+v", first)
	}
	if first.TicketReadiness.Readiness != "ready" {
		t.Fatalf("ticket readiness = %+v", first.TicketReadiness)
	}
	if !strings.Contains(FormatGoalPlan(report), "proposed=2") {
		t.Fatalf("formatted report missing proposal count:\n%s", FormatGoalPlan(report))
	}
}

func TestBuildGoalPlanReportCrossRepoTargets(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "backlog"}
	runner := goalStatusFixtureRunner{responses: map[string]string{
		"gh api repos/StatPan/backlog/issues/100":                  goalPlanGoalJSONForRepo(100, "StatPan/backlog", goalPlanBody("## Goal\nShip cross repo goal\n\n## Scope\nCoordinate child work across repos\n\n## Goal Plan\n- StatPan/gira: Add goal status routing\n- target_repo: StatPan/agentree - Render worker run cards\n- Add same repo inbox docs\n", ""), []string{"type:epic", "priority:p1", "area:backend", "status:ready"}),
		"gh issue view 100 --repo StatPan/backlog --json comments": `{"comments":[]}`,
	}}

	report, err := BuildGoalPlanReport(GoalPlanInput{Repo: repo, Goal: 100, DryRun: true}, runner)
	if err != nil {
		t.Fatalf("BuildGoalPlanReport error: %v", err)
	}
	if len(report.ProposedTickets) != 3 {
		t.Fatalf("unexpected proposals: %+v", report.ProposedTickets)
	}
	wants := []string{"StatPan/gira", "StatPan/agentree", "StatPan/backlog"}
	for i, want := range wants {
		if report.ProposedTickets[i].TargetRepo != want || report.Actions[i].TargetRepo != want {
			t.Fatalf("proposal %d target = ticket:%q action:%q, want %q", i, report.ProposedTickets[i].TargetRepo, report.Actions[i].TargetRepo, want)
		}
	}
	if !strings.Contains(report.ProposedTickets[0].Body, "Parent: StatPan/backlog#100") {
		t.Fatalf("cross-repo child body missing qualified parent:\n%s", report.ProposedTickets[0].Body)
	}
	if report.ProposedTickets[0].Milestone != "" || report.ProposedTickets[1].Milestone != "" {
		t.Fatalf("cross-repo child tickets should not inherit parent repo milestone: %+v", report.ProposedTickets)
	}
	if !strings.Contains(report.ProposedTickets[2].Body, "Parent: #100") {
		t.Fatalf("same-repo child body should keep local parent ref:\n%s", report.ProposedTickets[2].Body)
	}
	if report.ProposedTickets[2].Milestone != "2.0 RC - Goal Mode" {
		t.Fatalf("same-repo child should inherit milestone, got %q", report.ProposedTickets[2].Milestone)
	}
}

func TestBuildGoalPlanReportMissingDirectionStops(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := goalPlanRunner(goalPlanGoalJSON(100, "## Goal\nShip goal mode\n", []string{"type:epic", "status:ready"}), `[]`, `{"comments":[]}`, nil)

	report, err := BuildGoalPlanReport(GoalPlanInput{Repo: repo, Goal: 100, DryRun: true}, runner)
	if err != nil {
		t.Fatalf("BuildGoalPlanReport error: %v", err)
	}
	for _, want := range []string{"missing_scope", "missing_decomposition_notes"} {
		if !containsString(report.StopConditions, want) {
			t.Fatalf("stop conditions missing %s: %+v", want, report.StopConditions)
		}
	}
	if report.NextAction != "ask_human" || len(report.ProposedTickets) != 0 {
		t.Fatalf("unexpected missing-direction report: %+v", report)
	}
}

func TestBuildGoalPlanReportDoesNotProposeFromUnavailableChildStatus(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := &goalStatusCountingRunner{responses: map[string]string{
		"gh api repos/StatPan/gira/issues/100":                  `{"number":100,"title":"Goal","state":"open","body":"<!-- gira:goal-child-link/v1 repo=StatPan/gira issue=201 -->","labels":[{"name":"type:epic"}]}`,
		"gh issue view 100 --repo StatPan/gira --json comments": `{"comments":[]}`,
	}}
	report, err := BuildGoalPlanReport(GoalPlanInput{Repo: repo, Goal: 100, DryRun: true}, runner)
	if err != nil {
		t.Fatalf("BuildGoalPlanReport: %v", err)
	}
	if report.DiscoveryComplete != true || report.StatusComplete || report.NextAction != "resolve_blockers" || len(report.ProposedTickets) != 0 || len(report.ExistingChildren) != 1 {
		t.Fatalf("goal plan proposed work from an unavailable child snapshot: %+v", report)
	}
	if got := runner.countPrefix("gh issue create"); got != 0 {
		t.Fatalf("plan created a child despite unavailable status: %d calls", got)
	}
	formatted := FormatGoalPlan(report)
	if !strings.Contains(formatted, "discovery_complete=true status_complete=false") || !strings.Contains(formatted, "acquisition failure:") || strings.Contains(formatted, "- [") {
		t.Fatalf("text goal plan lost unknown-state evidence or exposed proposals: %s", formatted)
	}
}

func TestBuildGoalPlanReportDedupesExistingChildren(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := goalPlanRunner(
		goalPlanGoalJSON(100, goalPlanBody("## Goal\nShip goal mode\n\n## Scope\nCLI goal planning\n\n## Goal Plan\n- Add API\n- Add CLI\n- State-aware ticket resolver hardening\n", ""), []string{"type:epic", "status:ready"}),
		`[{"number":101,"html_url":"https://github.com/StatPan/gira/issues/101"},{"number":102,"html_url":"https://github.com/StatPan/gira/issues/102"}]`,
		`{"comments":[]}`,
		map[string]string{
			"gh api repos/StatPan/gira/issues/101": `{"number":101,"title":"[Task] Add API","state":"open","body":"## Goal\nAdd API\n\n## Scope\nAPI\n\n## Acceptance Criteria\n- done","labels":[{"name":"type:task"},{"name":"status:ready"}]}`,
			"gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 101 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20": `[]`,
			"gh api repos/StatPan/gira/issues/102": `{"number":102,"title":"[Task] Harden state-aware ticket and PR resolver","state":"closed","body":"## Goal\nResolver\n\n## Scope\nState aware ticket resolver\n\n## Acceptance Criteria\n- done","labels":[{"name":"type:task"},{"name":"status:done"}]}`,
			"gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 102 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20": `[]`,
		},
	)

	report, err := BuildGoalPlanReport(GoalPlanInput{Repo: repo, Goal: 100, DryRun: true}, runner)
	if err != nil {
		t.Fatalf("BuildGoalPlanReport error: %v", err)
	}
	if len(report.ProposedTickets) != 1 || report.ProposedTickets[0].Title != "[Task] Add CLI" {
		t.Fatalf("unexpected proposals: %+v", report.ProposedTickets)
	}
	if len(report.SkippedCandidates) != 2 || report.SkippedCandidates[0].DuplicateOf != 101 || report.SkippedCandidates[1].DuplicateOf != 102 {
		t.Fatalf("unexpected skipped candidates: %+v", report.SkippedCandidates)
	}
}

func TestBuildGoalPlanReportDedupesNativeChildren(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := goalPlanRunner(
		goalPlanGoalJSON(100, goalPlanBody("## Goal\nShip goal mode\n\n## Scope\nCLI goal planning\n\n## Goal Plan\n- Add API\n- Add CLI\n", ""), []string{"type:epic", "status:ready"}),
		`[]`,
		`{"comments":[]}`,
		map[string]string{
			"gh api repos/StatPan/gira/issues/100/sub_issues -X GET -H Accept: application/vnd.github+json -H X-GitHub-Api-Version: 2026-03-10 -f per_page=100": `[{"number":101,"title":"[Task] Add API","state":"closed","html_url":"https://github.com/StatPan/gira/issues/101"}]`,
			"gh api repos/StatPan/gira/issues/101": `{"number":101,"title":"[Task] Add API","state":"closed","body":"## Goal\nAdd API\n\n## Scope\nAPI\n\n## Acceptance Criteria\n- done","labels":[{"name":"type:task"},{"name":"status:done"}]}`,
			"gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 101 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20": `[]`,
		},
	)

	report, err := BuildGoalPlanReport(GoalPlanInput{Repo: repo, Goal: 100, DryRun: true}, runner)
	if err != nil {
		t.Fatalf("BuildGoalPlanReport error: %v", err)
	}
	if len(report.ProposedTickets) != 1 || report.ProposedTickets[0].Title != "[Task] Add CLI" {
		t.Fatalf("native child should be skipped from proposals: %+v", report)
	}
	if len(report.SkippedCandidates) != 1 || report.SkippedCandidates[0].DuplicateOf != 101 {
		t.Fatalf("native child skip was not reported: %+v", report.SkippedCandidates)
	}
}

func TestGoalPlanDuplicateChildNumberDoesNotMatchSharedGoalModeWords(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	children := []GoalStatusChild{{Repo: repo.FullName(), Number: 101, Title: "[Task] Unify Goal Plan native child discovery"}}

	if got := goalPlanDuplicateChildNumber("[Task] Add end-to-end Goal Mode fixtures and operator documentation", repo, children); got != 0 {
		t.Fatalf("shared goal words should not suppress distinct work, got duplicate #%d", got)
	}
}

func TestBuildGoalPlanReportBlockedHumanDecision(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	body := goalPlanBody("## Goal\nShip goal mode\n\n## Scope\nCLI goal planning\n\n## Goal Plan\n- Add API\n\n## Human Decision\nChoose provider policy first\n", "")
	runner := goalPlanRunner(goalPlanGoalJSON(100, body, []string{"type:epic", "status:ready"}), `[]`, `{"comments":[]}`, nil)

	report, err := BuildGoalPlanReport(GoalPlanInput{Repo: repo, Goal: 100, DryRun: true}, runner)
	if err != nil {
		t.Fatalf("BuildGoalPlanReport error: %v", err)
	}
	if !containsString(report.StopConditions, "human_decision_required") || report.NextAction != "ask_human" {
		t.Fatalf("unexpected human decision report: %+v", report)
	}
}

func TestBuildGoalPlanReportAmbiguousTargetRepo(t *testing.T) {
	report, err := BuildGoalPlanReport(GoalPlanInput{Goal: 100, DryRun: true}, onboardFakeRunner{})
	if err != nil {
		t.Fatalf("BuildGoalPlanReport error: %v", err)
	}
	if !containsString(report.StopConditions, "ambiguous_target_repo") || report.NextStep != "rerun with --repo OWNER/REPO" {
		t.Fatalf("unexpected ambiguous repo report: %+v", report)
	}
}

func TestBuildGoalPlanReportApplyCreatesChildren(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := &goalPlanApplyRunner{
		responses: map[string]string{
			"gh api repos/StatPan/gira/issues/100": goalPlanGoalJSON(100, goalPlanBody("## Goal\nShip goal mode\n\n## Scope\nCLI goal planning\n\n## Goal Plan\n- Add goal plan JSON\n- Add goal plan text\n", ""), []string{"type:epic", "priority:p1", "area:backend", "status:ready"}),
			"gh api repos/StatPan/gira/issues/100/sub_issues -X GET -H Accept: application/vnd.github+json -H X-GitHub-Api-Version: 2026-03-10 -f per_page=100": `[]`,
			"gh issue view 100 --repo StatPan/gira --json comments":      `{"comments":[]}`,
			"gh label list --repo StatPan/gira --json name --limit 1000": goalPlanLabelListJSON("type:task", "status:ready", "priority:p1", "area:backend"),
		},
	}

	report, err := BuildGoalPlanReport(GoalPlanInput{Repo: repo, Goal: 100, Apply: true}, runner)
	if err != nil {
		t.Fatalf("BuildGoalPlanReport apply error: %v", err)
	}
	if !report.Apply || report.DryRun || len(report.CreatedChildren) != 2 || len(runner.creates) != 2 {
		t.Fatalf("unexpected apply report=%+v creates=%d", report, len(runner.creates))
	}
	if report.CreatedChildren[0].Number != 700 || report.Actions[0].Status != "applied" || report.NextAction != "inspect_goal" {
		t.Fatalf("unexpected created/action state: report=%+v", report)
	}
	firstCreate := strings.Join(runner.creates[0], "\x00")
	for _, want := range []string{"--title\x00[Task] Add goal plan JSON", "--body\x00## Goal\nAdd goal plan JSON\n\nParent: #100", "--label\x00type:task", "--label\x00status:ready", "--label\x00priority:p1", "--label\x00area:backend", "--milestone\x002.0 RC - Goal Mode"} {
		if !strings.Contains(firstCreate, want) {
			t.Fatalf("created issue args missing %q:\n%q", want, firstCreate)
		}
	}
	text := FormatGoalPlan(report)
	for _, want := range []string{"created=2", "- created #700 [Task] Add goal plan JSON", "next step: gira goal status --repo StatPan/gira --goal 100 --json"} {
		if !strings.Contains(text, want) {
			t.Fatalf("formatted apply report missing %q:\n%s", want, text)
		}
	}
}

func TestBuildGoalPlanReportApplyCreatesCrossRepoChildrenAndLinksParent(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "backlog"}
	runner := &goalPlanApplyRunner{
		responses: map[string]string{
			"gh api repos/StatPan/backlog/issues/100": goalPlanGoalJSONForRepo(100, "StatPan/backlog", goalPlanBody("## Goal\nShip cross repo goal\n\n## Scope\nCoordinate repos\n\n## Goal Plan\n- StatPan/gira: Add goal status routing\n- Add inbox docs\n", ""), []string{"type:epic", "priority:p1", "area:backend", "status:ready"}),
			"gh api repos/StatPan/backlog/issues/100/sub_issues -X GET -H Accept: application/vnd.github+json -H X-GitHub-Api-Version: 2026-03-10 -f per_page=100": `[]`,
			"gh issue view 100 --repo StatPan/backlog --json comments":      `{"comments":[]}`,
			"gh label list --repo StatPan/gira --json name --limit 1000":    goalPlanLabelListJSON("type:task", "status:ready", "priority:p1", "area:backend"),
			"gh label list --repo StatPan/backlog --json name --limit 1000": goalPlanLabelListJSON("type:task", "status:ready", "priority:p1", "area:backend"),
		},
	}

	report, err := BuildGoalPlanReport(GoalPlanInput{Repo: repo, Goal: 100, Apply: true}, runner)
	if err != nil {
		t.Fatalf("BuildGoalPlanReport apply error: %v", err)
	}
	if len(report.CreatedChildren) != 2 || report.CreatedChildren[0].Repo != "StatPan/gira" || report.CreatedChildren[1].Repo != "StatPan/backlog" {
		t.Fatalf("unexpected created children: %+v", report.CreatedChildren)
	}
	if len(runner.creates) != 2 || !containsCreateRepo(runner.creates, "StatPan/gira") || !containsCreateRepo(runner.creates, "StatPan/backlog") {
		t.Fatalf("unexpected create calls: %+v", runner.creates)
	}
	crossCreate := strings.Join(createCallForRepo(runner.creates, "StatPan/gira"), "\x00")
	if strings.Contains(crossCreate, "--milestone\x00") {
		t.Fatalf("cross-repo create should not pass parent milestone: %q", crossCreate)
	}
	sameRepoCreate := strings.Join(createCallForRepo(runner.creates, "StatPan/backlog"), "\x00")
	if !strings.Contains(sameRepoCreate, "--milestone\x002.0 RC - Goal Mode") {
		t.Fatalf("same-repo create should pass parent milestone: %q", sameRepoCreate)
	}
	if len(runner.comments) != 1 {
		t.Fatalf("expected parent link comment, got %+v", runner.comments)
	}
	comment := strings.Join(runner.comments[0], "\x00")
	if !strings.Contains(comment, "StatPan/gira#700") || !strings.Contains(comment, "#701") {
		t.Fatalf("parent comment missing child refs: %q", comment)
	}
	for _, want := range []string{"<!-- gira:goal-child-link/v1 repo=StatPan/gira issue=700 -->", "<!-- gira:goal-child-link/v1 repo=StatPan/backlog issue=701 -->"} {
		if !strings.Contains(comment, want) {
			t.Fatalf("parent comment missing typed child link %q:\n%s", want, comment)
		}
	}
}

func TestBuildGoalPlanReportApplyStopsWithoutMutation(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := &goalPlanApplyRunner{
		responses: map[string]string{
			"gh api repos/StatPan/gira/issues/100": goalPlanGoalJSON(100, "## Goal\nShip goal mode\n", []string{"type:epic", "status:ready"}),
			"gh api repos/StatPan/gira/issues/100/sub_issues -X GET -H Accept: application/vnd.github+json -H X-GitHub-Api-Version: 2026-03-10 -f per_page=100": `[]`,
			"gh issue view 100 --repo StatPan/gira --json comments": `{"comments":[]}`,
		},
	}

	report, err := BuildGoalPlanReport(GoalPlanInput{Repo: repo, Goal: 100, Apply: true}, runner)
	if err != nil {
		t.Fatalf("BuildGoalPlanReport apply stop error: %v", err)
	}
	if len(runner.creates) != 0 || !containsString(report.StopConditions, "missing_scope") || !containsString(report.StopConditions, "missing_decomposition_notes") {
		t.Fatalf("apply should stop without mutation: report=%+v creates=%d", report, len(runner.creates))
	}
}

func TestBuildGoalPlanReportApplySkipsDuplicateChildren(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	runner := &goalPlanApplyRunner{
		responses: map[string]string{
			"gh api repos/StatPan/gira/issues/100": goalPlanGoalJSON(100, goalPlanBody("## Goal\nShip goal mode\n\n## Scope\nCLI goal planning\n\n## Goal Plan\n- Add API\n- Add CLI\n", ""), []string{"type:epic", "priority:p1", "area:backend", "status:ready"}),
			"gh api repos/StatPan/gira/issues/100/sub_issues -X GET -H Accept: application/vnd.github+json -H X-GitHub-Api-Version: 2026-03-10 -f per_page=100": `[{
"number":101,"html_url":"https://github.com/StatPan/gira/issues/101"}]`,
			"gh issue view 100 --repo StatPan/gira --json comments": `{"comments":[]}`,
			"gh api repos/StatPan/gira/issues/101":                  `{"number":101,"title":"[Task] Add API","state":"open","body":"## Goal\nAdd API\n\n## Scope\nAPI\n\n## Acceptance Criteria\n- done","labels":[{"name":"type:task"},{"name":"status:ready"}]}`,
			"gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 101 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20": `[]`,
			"gh label list --repo StatPan/gira --json name --limit 1000": goalPlanLabelListJSON("type:task", "status:ready", "priority:p1", "area:backend"),
		},
	}

	report, err := BuildGoalPlanReport(GoalPlanInput{Repo: repo, Goal: 100, Apply: true}, runner)
	if err != nil {
		t.Fatalf("BuildGoalPlanReport apply error: %v", err)
	}
	if len(runner.creates) != 1 || len(report.CreatedChildren) != 1 || report.CreatedChildren[0].Title != "[Task] Add CLI" {
		t.Fatalf("apply should create only non-duplicates: report=%+v creates=%d", report, len(runner.creates))
	}
	if len(report.SkippedCandidates) != 1 || report.SkippedCandidates[0].DuplicateOf != 101 {
		t.Fatalf("duplicate child was not reported: %+v", report.SkippedCandidates)
	}
	if report.Actions[0].Status != "skipped" || report.Actions[1].Status != "applied" {
		t.Fatalf("unexpected duplicate/apply actions: %+v", report.Actions)
	}
}

func goalPlanRunner(goalJSON string, childrenJSON string, commentsJSON string, extra map[string]string) goalStatusFixtureRunner {
	responses := map[string]string{
		"gh api repos/StatPan/gira/issues/100": goalJSON,
		"gh api repos/StatPan/gira/issues/100/sub_issues -X GET -H Accept: application/vnd.github+json -H X-GitHub-Api-Version: 2026-03-10 -f per_page=100": childrenJSON,
		"gh issue view 100 --repo StatPan/gira --json comments": commentsJSON,
	}
	for key, value := range extra {
		responses[key] = value
	}
	return goalStatusFixtureRunner{responses: responses}
}

type goalPlanApplyRunner struct {
	responses map[string]string
	creates   [][]string
	comments  [][]string
}

func (r *goalPlanApplyRunner) Run(name string, args ...string) ([]byte, error) {
	if name == "gh" && len(args) >= 2 && args[0] == "issue" && args[1] == "create" {
		r.creates = append(r.creates, append([]string{}, args...))
		createRepo := "StatPan/gira"
		for i := 0; i+1 < len(args); i++ {
			if args[i] == "--repo" {
				createRepo = args[i+1]
				break
			}
		}
		return []byte(fmt.Sprintf("https://github.com/%s/issues/%d\n", createRepo, 699+len(r.creates))), nil
	}
	key := strings.TrimSpace(name + " " + strings.Join(args, " "))
	if strings.HasPrefix(key, "gh api graphql ") {
		return (goalStatusFixtureRunner{responses: r.responses}).Run(name, args...)
	}
	if name == "gh" && len(args) >= 2 && args[0] == "issue" && args[1] == "comment" {
		r.comments = append(r.comments, append([]string{}, args...))
		return []byte("https://github.com/StatPan/gira/issues/100#issuecomment-1\n"), nil
	}
	response, ok := r.responses[key]
	if !ok {
		return nil, fmt.Errorf("unexpected command: %s", key)
	}
	return []byte(response), nil
}

func goalPlanGoalJSON(number int, body string, labels []string) string {
	return goalPlanGoalJSONForRepo(number, "StatPan/gira", body, labels)
}

func goalPlanGoalJSONForRepo(number int, repo string, body string, labels []string) string {
	labelJSON := []string{}
	for _, label := range labels {
		labelJSON = append(labelJSON, `{"name":"`+label+`"}`)
	}
	bodyJSON, _ := json.Marshal(body)
	return `{"number":` + strconv.Itoa(number) + `,"title":"Goal mode","state":"open","body":` + string(bodyJSON) + `,"labels":[` + strings.Join(labelJSON, ",") + `],"milestone":{"title":"2.0 RC - Goal Mode"}}`
}

func goalPlanBody(body string, suffix string) string {
	return body + suffix
}

func goalPlanLabelListJSON(labels ...string) string {
	parts := make([]string, 0, len(labels))
	for _, label := range labels {
		parts = append(parts, `{"name":"`+label+`"}`)
	}
	return "[" + strings.Join(parts, ",") + "]"
}

func containsCreateRepo(calls [][]string, repo string) bool {
	return len(createCallForRepo(calls, repo)) > 0
}

func createCallForRepo(calls [][]string, repo string) []string {
	for _, call := range calls {
		for i := 0; i+1 < len(call); i++ {
			if call[i] == "--repo" && call[i+1] == repo {
				return call
			}
		}
	}
	return nil
}
