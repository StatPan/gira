package gira

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

type detailWorkspaceTestClient struct {
	fakeWorkspaceClient
	queues       map[string]WorkspaceQueueStatusSnapshot
	statusErr    map[string]error
	detailErr    map[string]error
	inboxErr     error
	detailDelay  time.Duration
	mu           sync.Mutex
	statusCalls  map[string]int
	detailCalls  map[string]int
	activeDetail int
	maxActive    int
}

func newDetailWorkspaceTestClient(status map[string]StatusSummary, queues map[string]WorkspaceQueueStatusSnapshot) *detailWorkspaceTestClient {
	return &detailWorkspaceTestClient{
		fakeWorkspaceClient: fakeWorkspaceClient{status: status},
		queues:              queues,
		statusErr:           map[string]error{},
		detailErr:           map[string]error{},
		statusCalls:         map[string]int{},
		detailCalls:         map[string]int{},
	}
}

func (c *detailWorkspaceTestClient) FetchInboxTickets(repo RepoRef) ([]PortfolioRawTicket, error) {
	if c.inboxErr != nil {
		return nil, c.inboxErr
	}
	return c.fakeWorkspaceClient.FetchInboxTickets(repo)
}

func (c *detailWorkspaceTestClient) FetchStatus(repo RepoRef, _ time.Time, _ int) (StatusSummary, error) {
	name := repo.FullName()
	c.mu.Lock()
	c.statusCalls[name]++
	err := c.statusErr[name]
	summary := c.status[name]
	c.mu.Unlock()
	return summary, err
}

func (c *detailWorkspaceTestClient) FetchQueueStatuses(repo RepoRef, _ StatusSummary, _ time.Time, _ int) (WorkspaceQueueStatusSnapshot, error) {
	name := repo.FullName()
	c.mu.Lock()
	c.detailCalls[name]++
	c.activeDetail++
	if c.activeDetail > c.maxActive {
		c.maxActive = c.activeDetail
	}
	delay := c.detailDelay
	err := c.detailErr[name]
	snapshot := c.queues[name]
	c.mu.Unlock()
	if delay > 0 {
		time.Sleep(delay)
	}
	c.mu.Lock()
	c.activeDetail--
	c.mu.Unlock()
	return snapshot, err
}

func (c *detailWorkspaceTestClient) statusCallCount(name string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.statusCalls[name]
}

func (c *detailWorkspaceTestClient) detailCallCount(name string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.detailCalls[name]
}

func (c *detailWorkspaceTestClient) maxDetailConcurrency() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.maxActive
}

func detailWorkspaceTestSummary(repo RepoRef) StatusSummary {
	return StatusSummary{
		Repo:   repo.FullName(),
		Counts: StatusCounts{Issues: IssueCounts{Open: 1}},
		Issues: StatusIssueLists{Open: []IssueStats{{
			Number: 11, Title: "Finishable", State: "open", Labels: []string{"status:in-review"},
		}}},
	}
}

func detailWorkspaceTestFinishStatus(repo RepoRef) WorkspaceQueueStatusSnapshot {
	return WorkspaceQueueStatusSnapshot{Statuses: []WorkStatusResult{{
		Repo:         repo.FullName(),
		Issue:        11,
		Title:        "Finishable",
		State:        "open",
		Status:       "In review",
		Labels:       []string{"status:in-review"},
		ChecksStatus: "passed",
		ReviewStatus: "approved",
		PullRequest:  &TicketStatusPullRequest{Available: true, Number: 101, State: "OPEN", ReviewDecision: "APPROVED"},
		PRReadiness:  &PRReadinessReport{SchemaVersion: PRReadinessSchemaVersion, PullRequest: 101, Readiness: "ready_for_finish", NextAction: "finish_ticket"},
	}}}
}

func detailWorkspaceTestConfig(repos ...RepoRef) WorkspaceConfigResolved {
	return WorkspaceConfigResolved{
		Name:      "personal",
		Owner:     "StatPan",
		InboxRepo: repos[0],
		Repos:     repos,
	}
}

func TestBuildWorkspaceStatusReportDefaultSkipsQueueDetail(t *testing.T) {
	repo := ParseRepoRefMust("StatPan/gira")
	client := newDetailWorkspaceTestClient(
		map[string]StatusSummary{repo.FullName(): detailWorkspaceTestSummary(repo)},
		map[string]WorkspaceQueueStatusSnapshot{repo.FullName(): detailWorkspaceTestFinishStatus(repo)},
	)
	report, err := BuildWorkspaceStatusReportWithOptions(detailWorkspaceTestConfig(repo), client, time.Date(2026, 5, 6, 1, 0, 0, 0, time.UTC), 14, WorkspaceStatusOptions{})
	if err != nil {
		t.Fatalf("BuildWorkspaceStatusReportWithOptions error: %v", err)
	}
	if calls := client.detailCallCount(repo.FullName()); calls != 0 {
		t.Fatalf("default workspace status fetched queue detail %d times, want 0", calls)
	}
	if len(report.Queues.Queues.FinishReady) != 0 {
		t.Fatalf("default workspace status should use summary evidence, got finish-ready=%+v", report.Queues.Queues.FinishReady)
	}
}

func TestBuildWorkspaceStatusReportQueueDetailIsBoundedParallelAndCached(t *testing.T) {
	repos := []RepoRef{
		ParseRepoRefMust("StatPan/app-a"),
		ParseRepoRefMust("StatPan/app-b"),
		ParseRepoRefMust("StatPan/app-c"),
		ParseRepoRefMust("StatPan/app-d"),
	}
	statuses := map[string]StatusSummary{}
	queues := map[string]WorkspaceQueueStatusSnapshot{}
	for _, repo := range repos {
		statuses[repo.FullName()] = detailWorkspaceTestSummary(repo)
		queues[repo.FullName()] = detailWorkspaceTestFinishStatus(repo)
	}
	client := newDetailWorkspaceTestClient(statuses, queues)
	client.detailDelay = 60 * time.Millisecond
	options := WorkspaceStatusOptions{
		IncludeQueueDetail: true,
		MaxConcurrency:     2,
		CacheRoot:          t.TempDir(),
		CacheTTL:           time.Hour,
	}
	now := time.Date(2026, 5, 6, 1, 0, 0, 0, time.UTC)

	first, err := BuildWorkspaceStatusReportWithOptions(detailWorkspaceTestConfig(repos...), client, now, 14, options)
	if err != nil {
		t.Fatalf("first BuildWorkspaceStatusReportWithOptions error: %v", err)
	}
	for _, repo := range repos {
		if got := client.detailCallCount(repo.FullName()); got != 1 {
			t.Fatalf("first detail calls for %s = %d, want 1", repo.FullName(), got)
		}
	}
	if got := client.maxDetailConcurrency(); got != 2 {
		t.Fatalf("max concurrent detail fetches = %d, want bounded concurrency 2", got)
	}
	if first.Queues.Counts.FinishReady != len(repos) {
		t.Fatalf("first finish-ready count = %d, want %d", first.Queues.Counts.FinishReady, len(repos))
	}
	if first.Cache.Writes < len(repos)*2 {
		t.Fatalf("first cache writes = %d, want summary and detail writes", first.Cache.Writes)
	}

	second, err := BuildWorkspaceStatusReportWithOptions(detailWorkspaceTestConfig(repos...), client, now.Add(time.Minute), 14, options)
	if err != nil {
		t.Fatalf("second BuildWorkspaceStatusReportWithOptions error: %v", err)
	}
	for _, repo := range repos {
		if got := client.detailCallCount(repo.FullName()); got != 1 {
			t.Fatalf("second detail calls for %s = %d, want cached reuse", repo.FullName(), got)
		}
		if got := client.statusCallCount(repo.FullName()); got != 1 {
			t.Fatalf("second status calls for %s = %d, want cached reuse", repo.FullName(), got)
		}
	}
	if second.Queues.Counts.FinishReady != len(repos) {
		t.Fatalf("cached finish-ready count = %d, want %d", second.Queues.Counts.FinishReady, len(repos))
	}
	if second.Cache.Hits < len(repos)*2 {
		t.Fatalf("second cache hits = %d, want summary and detail hits", second.Cache.Hits)
	}

	options.Refresh = true
	_, err = BuildWorkspaceStatusReportWithOptions(detailWorkspaceTestConfig(repos...), client, now.Add(2*time.Minute), 14, options)
	if err != nil {
		t.Fatalf("refresh BuildWorkspaceStatusReportWithOptions error: %v", err)
	}
	for _, repo := range repos {
		if got := client.detailCallCount(repo.FullName()); got != 2 {
			t.Fatalf("refresh detail calls for %s = %d, want 2", repo.FullName(), got)
		}
	}
}

func TestBuildWorkspaceStatusReportKeepsPartialResultsAndReportsFailedRepos(t *testing.T) {
	repos := []RepoRef{
		ParseRepoRefMust("StatPan/app-a"),
		ParseRepoRefMust("StatPan/app-b"),
		ParseRepoRefMust("StatPan/app-c"),
	}
	statuses := map[string]StatusSummary{}
	queues := map[string]WorkspaceQueueStatusSnapshot{}
	for _, repo := range repos {
		statuses[repo.FullName()] = detailWorkspaceTestSummary(repo)
		queues[repo.FullName()] = detailWorkspaceTestFinishStatus(repo)
	}
	client := newDetailWorkspaceTestClient(statuses, queues)
	client.statusErr[repos[1].FullName()] = errors.New("boom")

	report, err := BuildWorkspaceStatusReportWithOptions(detailWorkspaceTestConfig(repos...), client, time.Date(2026, 5, 6, 1, 0, 0, 0, time.UTC), 14, WorkspaceStatusOptions{IncludeQueueDetail: true})
	if err != nil {
		t.Fatalf("BuildWorkspaceStatusReportWithOptions error: %v", err)
	}
	if len(report.Repos) != 2 || report.Repos[0].Repo != repos[0].FullName() || report.Repos[1].Repo != repos[2].FullName() {
		t.Fatalf("partial repos = %+v, want app-a and app-c", report.Repos)
	}
	if report.Counts.RepoOpen != 2 {
		t.Fatalf("partial repo open count = %d, want 2", report.Counts.RepoOpen)
	}
	if len(report.FailedRepos) != 1 || report.FailedRepos[0].Repo != repos[1].FullName() || !strings.Contains(report.FailedRepos[0].Error, "boom") {
		t.Fatalf("failed repos = %+v, want app-b with boom error", report.FailedRepos)
	}
	if !containsSubstring(report.Warnings, "workspace status unavailable for StatPan/app-b: boom") {
		t.Fatalf("missing partial failure warning: %+v", report.Warnings)
	}
	if got := client.detailCallCount(repos[1].FullName()); got != 0 {
		t.Fatalf("failed repo detail calls = %d, want 0", got)
	}
	if got := client.detailCallCount(repos[0].FullName()); got != 1 {
		t.Fatalf("healthy repo detail calls = %d, want 1", got)
	}
	if report.Queues.Counts.FinishReady != 2 {
		t.Fatalf("partial finish-ready count = %d, want 2", report.Queues.Counts.FinishReady)
	}
	text := FormatWorkspaceReport(report)
	for _, want := range []string{"failed repos:", "StatPan/app-b: boom", "StatPan/app-a open=1", "StatPan/app-c open=1"} {
		if !strings.Contains(text, want) {
			t.Fatalf("formatted partial report missing %q:\n%s", want, text)
		}
	}
}

func TestBuildWorkspaceStatusReportKeepsReposWhenInboxReadFails(t *testing.T) {
	inbox := ParseRepoRefMust("StatPan/backlog")
	app := ParseRepoRefMust("StatPan/app-a")
	config := WorkspaceConfigResolved{Name: "personal", Owner: "StatPan", InboxRepo: inbox, Repos: []RepoRef{app}}
	client := newDetailWorkspaceTestClient(map[string]StatusSummary{app.FullName(): detailWorkspaceTestSummary(app)}, map[string]WorkspaceQueueStatusSnapshot{})
	client.inboxErr = errors.New("inbox boom")

	report, err := BuildWorkspaceStatusReportWithOptions(config, client, time.Date(2026, 5, 6, 1, 0, 0, 0, time.UTC), 14, WorkspaceStatusOptions{})
	if err != nil {
		t.Fatalf("BuildWorkspaceStatusReportWithOptions error: %v", err)
	}
	if len(report.Repos) != 1 || report.Repos[0].Repo != app.FullName() {
		t.Fatalf("execution repos were dropped after inbox failure: %+v", report.Repos)
	}
	if len(report.FailedRepos) != 1 || report.FailedRepos[0].Repo != inbox.FullName() || !strings.Contains(report.FailedRepos[0].Error, "inbox boom") {
		t.Fatalf("failed inbox repo not reported: %+v", report.FailedRepos)
	}
	if !containsSubstring(report.Warnings, "workspace status unavailable for StatPan/backlog: inbox boom") {
		t.Fatalf("missing inbox failure warning: %+v", report.Warnings)
	}
}

func TestBuildWorkspaceStatusReportQueueDetailFailureKeepsOtherRepos(t *testing.T) {
	repos := []RepoRef{
		ParseRepoRefMust("StatPan/app-a"),
		ParseRepoRefMust("StatPan/app-b"),
		ParseRepoRefMust("StatPan/app-c"),
	}
	statuses := map[string]StatusSummary{}
	queues := map[string]WorkspaceQueueStatusSnapshot{}
	for _, repo := range repos {
		statuses[repo.FullName()] = detailWorkspaceTestSummary(repo)
		queues[repo.FullName()] = detailWorkspaceTestFinishStatus(repo)
	}
	client := newDetailWorkspaceTestClient(statuses, queues)
	client.detailErr[repos[1].FullName()] = errors.New("detail boom")

	report, err := BuildWorkspaceStatusReportWithOptions(detailWorkspaceTestConfig(repos...), client, time.Date(2026, 5, 6, 1, 0, 0, 0, time.UTC), 14, WorkspaceStatusOptions{IncludeQueueDetail: true})
	if err != nil {
		t.Fatalf("BuildWorkspaceStatusReportWithOptions error: %v", err)
	}
	if len(report.Repos) != len(repos) {
		t.Fatalf("repos = %+v, want all summaries retained", report.Repos)
	}
	if len(report.FailedRepos) != 0 {
		t.Fatalf("detail failure should not drop repo summary: %+v", report.FailedRepos)
	}
	if !containsSubstring(report.Warnings, "workspace queue detail unavailable for StatPan/app-b: detail boom") {
		t.Fatalf("missing detail failure warning: %+v", report.Warnings)
	}
	if report.Queues.Counts.FinishReady != 2 {
		t.Fatalf("finish-ready count = %d, want healthy repos preserved", report.Queues.Counts.FinishReady)
	}
}
