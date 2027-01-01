package gira

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type detailWorkspaceTestClient struct {
	fakeWorkspaceClient
	queues          map[string]WorkspaceQueueStatusSnapshot
	statusErr       map[string]error
	detailErr       map[string]error
	inboxErr        error
	statusDelay     time.Duration
	detailDelay     time.Duration
	mu              sync.Mutex
	statusCalls     map[string]int
	detailCalls     map[string]int
	activeStatus    int
	maxActiveStatus int
	activeDetail    int
	maxActive       int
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
	c.activeStatus++
	if c.activeStatus > c.maxActiveStatus {
		c.maxActiveStatus = c.activeStatus
	}
	delay := c.statusDelay
	err := c.statusErr[name]
	summary := c.status[name]
	c.mu.Unlock()
	if delay > 0 {
		time.Sleep(delay)
	}
	c.mu.Lock()
	c.activeStatus--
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

func (c *detailWorkspaceTestClient) maxStatusConcurrency() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.maxActiveStatus
}

func detailWorkspaceTestSummaryFor(repo RepoRef, issue int, title string) StatusSummary {
	return StatusSummary{
		Repo:   repo.FullName(),
		Counts: StatusCounts{Issues: IssueCounts{Open: 1}},
		Issues: StatusIssueLists{Open: []IssueStats{{
			Number: issue, Title: title, State: "open", Labels: []string{"status:in-review"},
		}}},
	}
}

func detailWorkspaceTestSummary(repo RepoRef) StatusSummary {
	return detailWorkspaceTestSummaryFor(repo, 11, "Finishable")
}

func detailWorkspaceTestFinishStatusFor(repo RepoRef, issue int, title string) WorkspaceQueueStatusSnapshot {
	pullRequest := 100 + issue
	return WorkspaceQueueStatusSnapshot{Statuses: []WorkStatusResult{{
		Repo:         repo.FullName(),
		Issue:        issue,
		Title:        title,
		State:        "open",
		Status:       "In review",
		Labels:       []string{"status:in-review"},
		ChecksStatus: "passed",
		ReviewStatus: "approved",
		PullRequest:  &TicketStatusPullRequest{Available: true, Number: pullRequest, State: "OPEN", ReviewDecision: "APPROVED"},
		PRReadiness:  &PRReadinessReport{SchemaVersion: PRReadinessSchemaVersion, PullRequest: pullRequest, Readiness: "ready_for_finish", NextAction: "finish_ticket"},
	}}}
}

func detailWorkspaceTestFinishStatus(repo RepoRef) WorkspaceQueueStatusSnapshot {
	return detailWorkspaceTestFinishStatusFor(repo, 11, "Finishable")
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

func TestBuildWorkspaceStatusReportQueueDetailCacheMatchesSummaryOnlyRefresh(t *testing.T) {
	repo := ParseRepoRefMust("StatPan/gira")
	client := newDetailWorkspaceTestClient(
		map[string]StatusSummary{repo.FullName(): detailWorkspaceTestSummary(repo)},
		map[string]WorkspaceQueueStatusSnapshot{repo.FullName(): detailWorkspaceTestFinishStatus(repo)},
	)
	options := WorkspaceStatusOptions{IncludeQueueDetail: true, CacheRoot: t.TempDir(), CacheTTL: time.Hour, MaxConcurrency: 1}
	now := time.Date(2026, 5, 6, 1, 0, 0, 0, time.UTC)
	refreshSummaryOnly := func(at time.Time) WorkspaceReport {
		refreshOptions := options
		refreshOptions.IncludeQueueDetail = false
		refreshOptions.Refresh = true
		report, err := BuildWorkspaceStatusReportWithOptions(detailWorkspaceTestConfig(repo), client, at, 14, refreshOptions)
		if err != nil {
			t.Fatalf("summary-only refresh error: %v", err)
		}
		return report
	}

	first, err := BuildWorkspaceStatusReportWithOptions(detailWorkspaceTestConfig(repo), client, now, 14, options)
	if err != nil {
		t.Fatalf("first BuildWorkspaceStatusReportWithOptions error: %v", err)
	}
	if first.Queues.Counts.FinishReady != 1 || client.detailCallCount(repo.FullName()) != 1 {
		t.Fatalf("first report should use detailed queue: finish-ready=%d detail-calls=%d", first.Queues.Counts.FinishReady, client.detailCallCount(repo.FullName()))
	}

	// Removal: a default summary-only refresh drops the ticket, then queue detail must invalidate.
	client.mu.Lock()
	client.status[repo.FullName()] = StatusSummary{Repo: repo.FullName()}
	client.queues[repo.FullName()] = WorkspaceQueueStatusSnapshot{}
	client.mu.Unlock()
	refreshed := refreshSummaryOnly(now.Add(time.Minute))
	if refreshed.Queues.Counts.FinishReady != 0 || client.detailCallCount(repo.FullName()) != 1 {
		t.Fatalf("summary-only refresh should not call detail: finish-ready=%d detail-calls=%d", refreshed.Queues.Counts.FinishReady, client.detailCallCount(repo.FullName()))
	}
	removed, err := BuildWorkspaceStatusReportWithOptions(detailWorkspaceTestConfig(repo), client, now.Add(2*time.Minute), 14, options)
	if err != nil {
		t.Fatalf("removal detailed read error: %v", err)
	}
	if removed.Queues.Counts.FinishReady != 0 || client.detailCallCount(repo.FullName()) != 2 {
		t.Fatalf("summary-only removal left stale detail cache: finish-ready=%d detail-calls=%d", removed.Queues.Counts.FinishReady, client.detailCallCount(repo.FullName()))
	}
	removedCached, err := BuildWorkspaceStatusReportWithOptions(detailWorkspaceTestConfig(repo), client, now.Add(3*time.Minute), 14, options)
	if err != nil {
		t.Fatalf("removal cached read error: %v", err)
	}
	if removedCached.Queues.Counts.FinishReady != 0 || client.detailCallCount(repo.FullName()) != 2 {
		t.Fatalf("updated empty detail cache was not reused: finish-ready=%d detail-calls=%d", removedCached.Queues.Counts.FinishReady, client.detailCallCount(repo.FullName()))
	}

	// Addition: a newly opened ticket appears after summary-only refresh and gets fresh detail.
	client.mu.Lock()
	client.status[repo.FullName()] = detailWorkspaceTestSummaryFor(repo, 12, "Newfinishable")
	client.queues[repo.FullName()] = detailWorkspaceTestFinishStatusFor(repo, 12, "Newfinishable")
	client.mu.Unlock()
	_ = refreshSummaryOnly(now.Add(4 * time.Minute))
	added, err := BuildWorkspaceStatusReportWithOptions(detailWorkspaceTestConfig(repo), client, now.Add(5*time.Minute), 14, options)
	if err != nil {
		t.Fatalf("addition detailed read error: %v", err)
	}
	if added.Queues.Counts.FinishReady != 1 || len(added.Queues.Queues.FinishReady) != 1 || added.Queues.Queues.FinishReady[0].Issue != 12 || client.detailCallCount(repo.FullName()) != 3 {
		t.Fatalf("new ticket was omitted after summary-only refresh: finish-ready=%+v detail-calls=%d", added.Queues.Queues.FinishReady, client.detailCallCount(repo.FullName()))
	}

	// Metadata: a title change invalidates detail even when membership is unchanged.
	client.mu.Lock()
	client.status[repo.FullName()] = detailWorkspaceTestSummaryFor(repo, 12, "Renamed")
	client.queues[repo.FullName()] = detailWorkspaceTestFinishStatusFor(repo, 12, "Renamed")
	client.mu.Unlock()
	_ = refreshSummaryOnly(now.Add(6 * time.Minute))
	renamed, err := BuildWorkspaceStatusReportWithOptions(detailWorkspaceTestConfig(repo), client, now.Add(7*time.Minute), 14, options)
	if err != nil {
		t.Fatalf("metadata detailed read error: %v", err)
	}
	if len(renamed.Queues.Queues.FinishReady) != 1 || renamed.Queues.Queues.FinishReady[0].Title != "Renamed" || client.detailCallCount(repo.FullName()) != 4 {
		t.Fatalf("metadata change kept stale detail cache: finish-ready=%+v detail-calls=%d", renamed.Queues.Queues.FinishReady, client.detailCallCount(repo.FullName()))
	}
}

func TestBuildWorkspaceStatusReportQueueDetailCacheEntriesExpireIndependently(t *testing.T) {
	repo := ParseRepoRefMust("StatPan/gira")
	client := newDetailWorkspaceTestClient(
		map[string]StatusSummary{repo.FullName(): detailWorkspaceTestSummary(repo)},
		map[string]WorkspaceQueueStatusSnapshot{repo.FullName(): detailWorkspaceTestFinishStatus(repo)},
	)
	cacheRoot := t.TempDir()
	options := WorkspaceStatusOptions{IncludeQueueDetail: true, CacheRoot: cacheRoot, CacheTTL: time.Hour, MaxConcurrency: 1}
	now := time.Date(2026, 5, 6, 1, 0, 0, 0, time.UTC)
	if _, err := BuildWorkspaceStatusReportWithOptions(detailWorkspaceTestConfig(repo), client, now, 14, options); err != nil {
		t.Fatalf("first BuildWorkspaceStatusReportWithOptions error: %v", err)
	}

	old := now.Add(-2 * time.Hour)
	summaryPath := filepath.Join(cacheRoot, repo.Owner, repo.Name+".json")
	if err := os.Chtimes(summaryPath, old, old); err != nil {
		t.Fatalf("age summary cache: %v", err)
	}
	second, err := BuildWorkspaceStatusReportWithOptions(detailWorkspaceTestConfig(repo), client, now.Add(time.Minute), 14, options)
	if err != nil {
		t.Fatalf("second BuildWorkspaceStatusReportWithOptions error: %v", err)
	}
	if second.Queues.Counts.FinishReady != 1 || client.statusCallCount(repo.FullName()) != 2 || client.detailCallCount(repo.FullName()) != 1 {
		t.Fatalf("summary refresh should reuse matching detail cache: finish-ready=%d status-calls=%d detail-calls=%d", second.Queues.Counts.FinishReady, client.statusCallCount(repo.FullName()), client.detailCallCount(repo.FullName()))
	}

	detailPath := filepath.Join(cacheRoot, "queue-detail", repo.Owner, repo.Name+".json")
	if err := os.Chtimes(detailPath, old, old); err != nil {
		t.Fatalf("age detail cache: %v", err)
	}
	third, err := BuildWorkspaceStatusReportWithOptions(detailWorkspaceTestConfig(repo), client, now.Add(2*time.Minute), 14, options)
	if err != nil {
		t.Fatalf("third BuildWorkspaceStatusReportWithOptions error: %v", err)
	}
	if third.Queues.Counts.FinishReady != 1 || client.statusCallCount(repo.FullName()) != 2 || client.detailCallCount(repo.FullName()) != 2 {
		t.Fatalf("expired detail cache should refetch while summary stays cached: finish-ready=%d status-calls=%d detail-calls=%d", third.Queues.Counts.FinishReady, client.statusCallCount(repo.FullName()), client.detailCallCount(repo.FullName()))
	}
}

func TestBuildWorkspaceStatusReportScaleSkipsDetailAtDefaultConcurrency(t *testing.T) {
	repos := make([]RepoRef, 0, 40)
	statuses := map[string]StatusSummary{}
	for i := 0; i < 40; i++ {
		repo := RepoRef{Owner: "StatPan", Name: "app-" + string(rune('a'+i/26)) + string(rune('a'+i%26))}
		repos = append(repos, repo)
		statuses[repo.FullName()] = detailWorkspaceTestSummary(repo)
	}
	client := newDetailWorkspaceTestClient(statuses, map[string]WorkspaceQueueStatusSnapshot{})
	client.statusDelay = 10 * time.Millisecond
	client.detailDelay = 100 * time.Millisecond
	options := WorkspaceStatusOptions{CacheRoot: t.TempDir(), CacheTTL: time.Hour}
	now := time.Date(2026, 5, 6, 1, 0, 0, 0, time.UTC)
	start := time.Now()
	report, err := BuildWorkspaceStatusReportWithOptions(detailWorkspaceTestConfig(repos...), client, now, 14, options)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("BuildWorkspaceStatusReportWithOptions error: %v", err)
	}
	if len(report.Repos) != len(repos) || report.Counts.RepoOpen != len(repos) {
		t.Fatalf("scale report lost repos: repos=%d open=%d", len(report.Repos), report.Counts.RepoOpen)
	}
	if elapsed >= 15*time.Second {
		t.Fatalf("default scale status took %s, want under 15s", elapsed)
	}
	if got := client.maxStatusConcurrency(); got != 8 {
		t.Fatalf("default max status concurrency = %d, want 8", got)
	}
	for _, repo := range repos {
		if got := client.detailCallCount(repo.FullName()); got != 0 {
			t.Fatalf("default scale status fetched detail for %s %d times", repo.FullName(), got)
		}
	}

	if _, err := BuildWorkspaceStatusReportWithOptions(detailWorkspaceTestConfig(repos...), client, now.Add(time.Minute), 14, options); err != nil {
		t.Fatalf("warm BuildWorkspaceStatusReportWithOptions error: %v", err)
	}
	for _, repo := range repos {
		if got := client.statusCallCount(repo.FullName()); got != 1 {
			t.Fatalf("warm status calls for %s = %d, want cache reuse", repo.FullName(), got)
		}
	}
}

func TestBuildWorkspaceStatusReportDetailFailureIsStructuredAndCached(t *testing.T) {
	repo := ParseRepoRefMust("StatPan/gira")
	summary := detailWorkspaceTestSummary(repo)
	warning := "workspace queue detail unavailable for StatPan/gira#11: ticket boom"
	client := newDetailWorkspaceTestClient(
		map[string]StatusSummary{repo.FullName(): summary},
		map[string]WorkspaceQueueStatusSnapshot{repo.FullName(): {
			Statuses: []WorkStatusResult{workspaceQueueStatusFromIssue(repo.FullName(), summary.Issues.Open[0])},
			Warnings: []string{warning},
		}},
	)
	options := WorkspaceStatusOptions{IncludeQueueDetail: true, CacheRoot: t.TempDir(), CacheTTL: time.Hour, MaxConcurrency: 1}
	now := time.Date(2026, 5, 6, 1, 0, 0, 0, time.UTC)
	first, err := BuildWorkspaceStatusReportWithOptions(detailWorkspaceTestConfig(repo), client, now, 14, options)
	if err != nil {
		t.Fatalf("first BuildWorkspaceStatusReportWithOptions error: %v", err)
	}
	if !first.HasPartialRead() || len(first.DetailFailures) != 1 || first.DetailFailures[0].Repo != repo.FullName() || !strings.Contains(first.DetailFailures[0].Warning, warning) {
		t.Fatalf("detail failure was not structured: partial=%v failures=%+v", first.HasPartialRead(), first.DetailFailures)
	}
	if !containsSubstring(first.Warnings, warning) || first.Queues.Counts.FinishReady != 0 {
		t.Fatalf("detail failure warnings/queues = %+v finish-ready=%d", first.Warnings, first.Queues.Counts.FinishReady)
	}
	second, err := BuildWorkspaceStatusReportWithOptions(detailWorkspaceTestConfig(repo), client, now.Add(time.Minute), 14, options)
	if err != nil {
		t.Fatalf("second BuildWorkspaceStatusReportWithOptions error: %v", err)
	}
	if client.detailCallCount(repo.FullName()) != 1 {
		t.Fatalf("cached partial detail snapshot was refetched: calls=%d", client.detailCallCount(repo.FullName()))
	}
	if !second.HasPartialRead() || len(second.DetailFailures) != 1 || !strings.Contains(second.DetailFailures[0].Warning, warning) || !containsSubstring(second.Warnings, warning) {
		t.Fatalf("cached partial detail snapshot lost structured failure: partial=%v failures=%+v warnings=%+v", second.HasPartialRead(), second.DetailFailures, second.Warnings)
	}
}

func TestBuildWorkspaceStatusReportDetailProviderErrorIsStructured(t *testing.T) {
	repo := ParseRepoRefMust("StatPan/gira")
	client := newDetailWorkspaceTestClient(map[string]StatusSummary{repo.FullName(): detailWorkspaceTestSummary(repo)}, map[string]WorkspaceQueueStatusSnapshot{})
	client.detailErr[repo.FullName()] = errors.New("detail boom")
	report, err := BuildWorkspaceStatusReportWithOptions(detailWorkspaceTestConfig(repo), client, time.Date(2026, 5, 6, 1, 0, 0, 0, time.UTC), 14, WorkspaceStatusOptions{IncludeQueueDetail: true})
	if err != nil {
		t.Fatalf("BuildWorkspaceStatusReportWithOptions error: %v", err)
	}
	if !report.HasPartialRead() || len(report.DetailFailures) != 1 || !strings.Contains(report.DetailFailures[0].Warning, "detail boom") || !containsSubstring(report.Warnings, "workspace queue detail unavailable for StatPan/gira: detail boom") {
		t.Fatalf("provider detail failure was not structured: partial=%v failures=%+v warnings=%+v", report.HasPartialRead(), report.DetailFailures, report.Warnings)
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
