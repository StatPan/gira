package gira

import (
	"fmt"
	"strings"
	"testing"
)

type versionCheckTestRunner struct {
	outputs map[string][]byte
	errs    map[string]error
	calls   []string
}

func (r *versionCheckTestRunner) Run(name string, args ...string) ([]byte, error) {
	key := name + " " + strings.Join(args, " ")
	r.calls = append(r.calls, key)
	if err, ok := r.errs[key]; ok {
		return nil, err
	}
	if out, ok := r.outputs[key]; ok {
		return out, nil
	}
	return nil, fmt.Errorf("unexpected call: %s", key)
}

func TestVersionCheckComparesBuildWithRepoHead(t *testing.T) {
	const (
		head    = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		build   = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		repoArg = "StatPan/gira"
	)
	branchKey := "gh repo view " + repoArg + " --json defaultBranchRef --jq .defaultBranchRef.name"
	headKey := "gh api repos/" + repoArg + "/commits/main --jq {sha:.sha,date:.commit.committer.date}"
	compareKey := "gh api repos/" + repoArg + "/compare/" + head + "..." + build + " --jq {status:.status,ahead_by:.ahead_by,behind_by:.behind_by}"
	binary := VersionInfo{Version: "dev-test", Commit: build, Date: "2026-12-23T00:00:00Z"}

	tests := []struct {
		name       string
		compare    string
		compareErr error
		wantOK     bool
		wantRel    string
		wantWarn   string
	}{
		{name: "behind", compare: `{"status":"behind","ahead_by":0,"behind_by":4}`, wantOK: false, wantRel: "behind", wantWarn: "4 commit(s) behind main"},
		{name: "ahead", compare: `{"status":"ahead","ahead_by":2,"behind_by":0}`, wantOK: true, wantRel: "ahead", wantWarn: "includes commits not on main"},
		{name: "diverged", compare: `{"status":"diverged","ahead_by":2,"behind_by":3}`, wantOK: false, wantRel: "diverged", wantWarn: "diverges from main"},
		{name: "unknown commit", compareErr: fmt.Errorf("HTTP 404: Not Found"), wantOK: false, wantRel: "unknown", wantWarn: "not on StatPan/gira"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &versionCheckTestRunner{outputs: map[string][]byte{
				branchKey: []byte("main\n"),
				headKey:   []byte(`{"sha":"` + head + `","date":"2026-12-23T00:00:00Z"}`),
			}, errs: map[string]error{}}
			if tt.compareErr != nil {
				runner.errs[compareKey] = tt.compareErr
			} else {
				runner.outputs[compareKey] = []byte(tt.compare)
			}
			report, err := BuildVersionCheckReport(VersionCheckInput{Repo: RepoRef{Owner: "StatPan", Name: "gira"}, Binary: &binary}, runner)
			if err != nil {
				t.Fatal(err)
			}
			if report.OK != tt.wantOK || report.Relation != tt.wantRel {
				t.Fatalf("ok=%t relation=%q, want ok=%t relation=%q (%+v)", report.OK, report.Relation, tt.wantOK, tt.wantRel, report)
			}
			if !strings.Contains(report.Warning, tt.wantWarn) {
				t.Fatalf("warning %q missing %q", report.Warning, tt.wantWarn)
			}
			if !report.OK && report.NextStep == "" {
				t.Fatalf("stale build must include a next step: %+v", report)
			}
			if report.Branch != "main" || report.BranchSHA != head {
				t.Fatalf("repo head was not recorded: %+v", report)
			}
		})
	}
}

func TestVersionCheckIdenticalSkipsComparison(t *testing.T) {
	const head = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	repoArg := "StatPan/gira"
	runner := &versionCheckTestRunner{outputs: map[string][]byte{
		"gh repo view " + repoArg + " --json defaultBranchRef --jq .defaultBranchRef.name":      []byte("main\n"),
		"gh api repos/" + repoArg + "/commits/main --jq {sha:.sha,date:.commit.committer.date}": []byte(`{"sha":"` + head + `","date":"2026-12-23T00:00:00Z"}`),
	}, errs: map[string]error{}}
	binary := VersionInfo{Version: "dev-test", Commit: head, Date: "2026-12-23T00:00:00Z"}
	report, err := BuildVersionCheckReport(VersionCheckInput{Repo: RepoRef{Owner: "StatPan", Name: "gira"}, Binary: &binary}, runner)
	if err != nil {
		t.Fatal(err)
	}
	if !report.OK || report.Relation != "identical" {
		t.Fatalf("identical build must be current: %+v", report)
	}
	for _, call := range runner.calls {
		if strings.Contains(call, "/compare/") {
			t.Fatalf("identical commits must not need a comparison: %v", runner.calls)
		}
	}
}

func TestVersionCheckRejectsUnstampedBuild(t *testing.T) {
	runner := &versionCheckTestRunner{outputs: map[string][]byte{}, errs: map[string]error{}}
	binary := VersionInfo{Version: "dev", Commit: "unknown", Date: "unknown"}
	report, err := BuildVersionCheckReport(VersionCheckInput{Repo: RepoRef{Owner: "StatPan", Name: "gira"}, Binary: &binary}, runner)
	if err != nil {
		t.Fatal(err)
	}
	if report.OK || report.Relation != "unknown" || len(runner.calls) != 0 {
		t.Fatalf("an unstamped build must fail before any API call: %+v calls=%v", report, runner.calls)
	}
}

func TestVersionCheckDefaultsToGiraSourceRepo(t *testing.T) {
	const head = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const build = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	headKey := "gh api repos/StatPan/gira/commits/main --jq {sha:.sha,date:.commit.committer.date}"
	compareKey := "gh api repos/StatPan/gira/compare/" + head + "..." + build + " --jq {status:.status,ahead_by:.ahead_by,behind_by:.behind_by}"
	runner := &versionCheckTestRunner{outputs: map[string][]byte{
		"gh repo view StatPan/gira --json defaultBranchRef --jq .defaultBranchRef.name": []byte("main\n"),
		headKey:    []byte(`{"sha":"` + head + `","date":"2026-12-23T00:00:00Z"}`),
		compareKey: []byte(`{"status":"behind","ahead_by":0,"behind_by":7}`),
	}, errs: map[string]error{}}
	binary := VersionInfo{Version: "dev-test", Commit: build, Date: "2026-12-23T00:00:00Z"}
	report, err := BuildVersionCheckReport(VersionCheckInput{Binary: &binary}, runner)
	if err != nil {
		t.Fatal(err)
	}
	if report.Repo != GiraSourceRepo || report.OK || report.Relation != "behind" {
		t.Fatalf("empty repo must default to the gira source repo: %+v", report)
	}
}
