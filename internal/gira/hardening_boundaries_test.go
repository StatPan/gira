package gira

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestRecordedTicketBaseRejectsBranchesOutsideRepositoryPolicy(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	repo := ParseRepoRefMust("StatPan/gira")
	states := []TicketLifecycleState{
		{
			BaseBranch:       "release/2.0",
			BaseSource:       "branch_policy.release",
			BranchPolicyMode: BranchPolicyModeReleaseTrain,
			Target:           "release",
		},
		{
			BaseBranch:       "release/2.0",
			BaseSource:       "explicit --base",
			BranchPolicyMode: BranchPolicyModeReleaseTrain,
			Target:           "override",
		},
	}
	for _, state := range states {
		issue := devStartIssue{Number: 126, Title: "Work command", Body: RenderTicketLifecycleBlock(state)}
		if _, err := resolveTicketStartBase(repo, issue, "", &workRunner{}); err == nil || !strings.Contains(err.Error(), "not allowed by repository branch policy") {
			t.Fatalf("start accepted recorded base outside policy for state %+v: err=%v", state, err)
		}
		if _, err := resolveTicketPRBase(repo, issue, &workRunner{}); err == nil || !strings.Contains(err.Error(), "not allowed by repository branch policy") {
			t.Fatalf("PR resolution accepted recorded base outside policy for state %+v: err=%v", state, err)
		}
	}
}

func TestRecordedTicketBaseRejectsPolicyTargetMismatch(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".gira", "config.yaml"), "repo: StatPan/gira\nbranch_policy:\n  mode: git-flow\n  default_target: dev\n  targets:\n    dev: develop\n    production: main\nprofiles:\n  default:\n    labels: []\n")
	t.Chdir(root)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	repo := ParseRepoRefMust("StatPan/gira")
	issue := devStartIssue{Number: 126, Title: "Work command", Body: RenderTicketLifecycleBlock(TicketLifecycleState{
		BaseBranch: "main", BaseSource: "branch_policy.production", BranchPolicyMode: BranchPolicyModeGitFlow, Target: "dev",
	})}
	for name, resolve := range map[string]func() error{
		"start": func() error {
			_, err := resolveTicketStartBase(repo, issue, "", &workRunner{})
			return err
		},
		"pr": func() error {
			_, err := resolveTicketPRBase(repo, issue, &workRunner{})
			return err
		},
	} {
		if err := resolve(); err == nil || !strings.Contains(err.Error(), `does not match branch policy target "dev"`) {
			t.Fatalf("%s accepted recorded base with a mismatched target: err=%v", name, err)
		}
	}
}

func TestRecordedTicketBaseAcceptsPolicyTargetsAndPatterns(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".gira", "config.yaml"), "repo: StatPan/gira\nbranch_policy:\n  mode: git-flow\n  default_target: dev\n  release_branch_pattern: release/*\n  targets:\n    dev: develop\n    production: main\nprofiles:\n  default:\n    labels: []\n")
	t.Chdir(root)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	repo := ParseRepoRefMust("StatPan/gira")
	for _, state := range []TicketLifecycleState{
		{BaseBranch: "develop", BaseSource: "branch_policy.dev", BranchPolicyMode: BranchPolicyModeGitFlow, Target: "dev"},
		{BaseBranch: "release/2.0", BaseSource: "branch_policy.release", BranchPolicyMode: BranchPolicyModeGitFlow, Target: "release"},
		{BaseBranch: "hotfix/urgent-fix", BaseSource: "branch_policy.hotfix", BranchPolicyMode: BranchPolicyModeGitFlow, Target: "hotfix"},
	} {
		issue := devStartIssue{Number: 126, Title: "Work command", Body: RenderTicketLifecycleBlock(state)}
		start, err := resolveTicketStartBase(repo, issue, "", &workRunner{})
		if err != nil || start.BaseBranch != state.BaseBranch {
			t.Fatalf("start rejected policy-allowed base %q: result=%+v err=%v", state.BaseBranch, start, err)
		}
		pr, err := resolveTicketPRBase(repo, issue, &workRunner{})
		if err != nil || pr.BaseBranch != state.BaseBranch {
			t.Fatalf("PR resolution rejected policy-allowed base %q: result=%+v err=%v", state.BaseBranch, pr, err)
		}
	}
}

func TestOpenWorkPRRejectsRecordedBaseOutsidePolicyBeforeMutation(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	repo := ParseRepoRefMust("StatPan/gira")
	body := RenderTicketLifecycleBlock(TicketLifecycleState{
		BaseBranch: "release/2.0", BaseSource: "explicit --base", BranchPolicyMode: BranchPolicyModeReleaseTrain, Target: "override",
	})
	runner := &workRunner{outputs: map[string][]byte{
		"gh api repos/StatPan/gira/issues/126": []byte(`{"number":126,"title":"Work command","state":"open","body":` + strconv.Quote(body) + `,"labels":[{"name":"status:in-progress"}]}`),
	}}
	_, err := OpenWorkPR(repo, 126, false, false, runner)
	if err == nil || !strings.Contains(err.Error(), "not allowed by repository branch policy") {
		t.Fatalf("expected recorded base policy rejection, got %v", err)
	}
	for _, call := range runner.calls {
		if strings.HasPrefix(call, "git push ") || strings.HasPrefix(call, "gh pr create ") || strings.Contains(call, "/labels") {
			t.Fatalf("disallowed recorded base must fail before mutation: %v", runner.calls)
		}
	}
}

func TestPrepareWorkPRBranchPushPreservesAppliedDetailsWhenUpstreamConfigurationFails(t *testing.T) {
	repo := ParseRepoRefMust("StatPan/gira")
	runner := &workRunner{
		outputs: map[string][]byte{
			"git branch --show-current":                                []byte("issue-126-work-command\n"),
			"git remote get-url origin":                                []byte("https://github.com/StatPan/gira.git\n"),
			"git remote get-url --push --all origin":                   []byte("https://github.com/StatPan/gira.git\n"),
			"git rev-parse --verify refs/heads/issue-126-work-command": []byte("abc123\n"),
			"git push --no-follow-tags https://github.com/StatPan/gira.git abc123:refs/heads/issue-126-work-command": nil,
		},
		errs: map[string]error{
			"git rev-parse --abbrev-ref --symbolic-full-name @{u}":                 errors.New("fatal: no upstream configured"),
			"git config --replace-all branch.issue-126-work-command.remote origin": errors.New("config write failed"),
		},
	}
	push, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, runner)
	if err == nil || !strings.Contains(err.Error(), "configure upstream remote") {
		t.Fatalf("expected upstream configuration error, got %v", err)
	}
	if push.Status != "applied" || push.Branch != "issue-126-work-command" || push.Commit != "abc123" || push.Remote != "origin" {
		t.Fatalf("applied push details were lost after configuration failure: %+v", push)
	}
}

func TestPrepareWorkPRBranchPushRejectsOriginDriftAfterInitialValidation(t *testing.T) {
	repo := ParseRepoRefMust("StatPan/gira")
	for _, tc := range []struct {
		name      string
		originSeq []string
		pushSeq   []string
	}{
		{
			name:      "fetch URL drift",
			originSeq: []string{"https://github.com/StatPan/gira.git\n", "https://github.com/Other/repo.git\n"},
			pushSeq:   []string{"https://github.com/StatPan/gira.git\n", "https://github.com/StatPan/gira.git\n"},
		},
		{
			name:      "push URL drift",
			originSeq: []string{"https://github.com/StatPan/gira.git\n", "https://github.com/StatPan/gira.git\n"},
			pushSeq:   []string{"https://github.com/StatPan/gira.git\n", "https://github.com/Other/repo.git\n"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := &workRunner{
				queues: map[string][][]byte{
					"git remote get-url origin":              {[]byte(tc.originSeq[0]), []byte(tc.originSeq[1])},
					"git remote get-url --push --all origin": {[]byte(tc.pushSeq[0]), []byte(tc.pushSeq[1])},
				},
				outputs: map[string][]byte{
					"git branch --show-current":                                []byte("issue-126-work-command\n"),
					"git rev-parse --verify refs/heads/issue-126-work-command": []byte("abc123\n"),
				},
				errs: map[string]error{
					"git rev-parse --abbrev-ref --symbolic-full-name @{u}": errors.New("fatal: no upstream configured"),
				},
			}
			_, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, runner)
			if err == nil || (!strings.Contains(err.Error(), "changed after validation") && !strings.Contains(err.Error(), "cannot push ticket branch")) {
				t.Fatalf("expected origin drift rejection, got %v", err)
			}
			for _, call := range runner.calls {
				if strings.HasPrefix(call, "git push ") {
					t.Fatalf("origin drift reached git push: %v", runner.calls)
				}
			}
		})
	}
}

func TestPrepareWorkPRBranchPushRejectsOriginMismatchOrNonGitHubURL(t *testing.T) {
	repo := ParseRepoRefMust("StatPan/gira")
	for _, origin := range []string{
		"git@github.com:Other/repo.git\n",
		"https://github.com/Other/repo.git\n",
		"file:///tmp/local-hook-repo.git\n",
		"/tmp/local-hook-repo.git\n",
	} {
		runner := &workRunner{outputs: map[string][]byte{
			"git branch --show-current": []byte("issue-126-work-command\n"),
			"git remote get-url origin": []byte(origin),
		}}
		_, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, runner)
		if err == nil {
			t.Fatalf("origin %q was accepted for target %s", origin, repo.FullName())
		}
		for _, call := range runner.calls {
			if strings.HasPrefix(call, "git push ") {
				t.Fatalf("origin %q reached git push: %v", origin, runner.calls)
			}
		}
	}
}

func TestPrepareWorkPRBranchPushVerifiesMatchingOriginBeforePush(t *testing.T) {
	repo := ParseRepoRefMust("StatPan/gira")
	runner := &workRunner{
		outputs: map[string][]byte{
			"git branch --show-current":                                []byte("issue-126-work-command\n"),
			"git remote get-url origin":                                []byte("https://github.com/StatPan/gira.git\n"),
			"git remote get-url --push --all origin":                   []byte("https://github.com/StatPan/gira.git\n"),
			"git rev-parse --verify refs/heads/issue-126-work-command": []byte("abc123\n"),
			"git push --no-follow-tags https://github.com/StatPan/gira.git abc123:refs/heads/issue-126-work-command": nil,
			"git config --replace-all branch.issue-126-work-command.remote origin":                                   nil,
			"git config --replace-all branch.issue-126-work-command.merge refs/heads/issue-126-work-command":         nil,
		},
		errs: map[string]error{
			"git rev-parse --abbrev-ref --symbolic-full-name @{u}": errors.New("fatal: no upstream configured"),
		},
	}
	push, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, runner)
	if err != nil || push.Status != "applied" {
		t.Fatalf("matching origin should allow push: push=%+v err=%v", push, err)
	}
	originIndex := callIndex(runner.calls, "git remote get-url origin")
	pushURLIndex := callIndex(runner.calls, "git remote get-url --push --all origin")
	pushIndex := callIndex(runner.calls, "git push --no-follow-tags https://github.com/StatPan/gira.git abc123:refs/heads/issue-126-work-command")
	if originIndex < 0 || pushURLIndex < 0 || pushIndex < 0 || originIndex > pushIndex || pushURLIndex > pushIndex {
		t.Fatalf("origin and push URL must be verified before push, calls=%v", runner.calls)
	}
}

func TestPrepareWorkPRBranchPushRejectsAnyEffectivePushURLOutsideTargetRepo(t *testing.T) {
	repo := ParseRepoRefMust("StatPan/gira")
	for _, pushURLs := range []string{
		"git@github.com:Other/repo.git\n",
		"https://github.com/StatPan/gira.git\nhttps://github.com/Other/repo.git\n",
		"file://github.com/StatPan/gira.git\n",
	} {
		runner := &workRunner{outputs: map[string][]byte{
			"git branch --show-current":              []byte("issue-126-work-command\n"),
			"git remote get-url origin":              []byte("https://github.com/StatPan/gira.git\n"),
			"git remote get-url --push --all origin": []byte(pushURLs),
		}}
		_, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, runner)
		if err == nil || !strings.Contains(err.Error(), "cannot push ticket branch from local origin push URL") && !strings.Contains(err.Error(), "origin push URL must be a GitHub repository URL") {
			t.Fatalf("push URLs %q were accepted or wrong error: %v", pushURLs, err)
		}
		for _, call := range runner.calls {
			if strings.HasPrefix(call, "git push ") {
				t.Fatalf("mismatched push URL %q reached git push: %v", pushURLs, runner.calls)
			}
		}
	}
}

func TestStartWorkRejectsExplicitBaseOutsidePolicyBeforeMutation(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	repo := ParseRepoRefMust("StatPan/gira")
	runner := &workRunner{outputs: map[string][]byte{
		"gh api repos/StatPan/gira/issues/126": []byte(`{"number":126,"title":"Work command","state":"open","labels":[{"name":"status:ready"}]}`),
	}}
	_, err := StartWorkWithOptions(repo, 126, WorkStartOptions{BaseOverride: "release/2.0"}, runner)
	if err == nil || !strings.Contains(err.Error(), "explicit base branch \"release/2.0\" is not allowed by repository branch policy") {
		t.Fatalf("expected explicit base policy rejection, got %v", err)
	}
	for _, call := range runner.calls {
		if strings.HasPrefix(call, "git checkout ") || strings.HasPrefix(call, "git switch ") || strings.HasPrefix(call, "git push ") || strings.Contains(call, "/labels") || strings.Contains(call, "-X PATCH -f body=") {
			t.Fatalf("disallowed explicit base must fail before mutation: %v", runner.calls)
		}
	}
}

func TestOpenWorkPRApplyRejectsOriginMismatchBeforeRemoteOrPush(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	repo := ParseRepoRefMust("StatPan/gira")
	runner := &workRunner{outputs: map[string][]byte{
		"gh api repos/StatPan/gira/issues/126":                     []byte(`{"number":126,"title":"Work command","state":"open","labels":[{"name":"status:in-progress"}]}`),
		"gh api repos/StatPan/gira/issues/126/timeline --paginate": workTimelineEmpty(),
		"gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 126 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20": []byte(`[]`),
		"git branch --show-current": []byte("issue-126-work-command\n"),
		"git remote get-url origin": []byte("git@github.com:Other/repo.git\n"),
	}}
	_, err := OpenWorkPR(repo, 126, false, false, runner)
	if err == nil || !strings.Contains(err.Error(), "cannot push ticket branch") {
		t.Fatalf("expected origin mismatch rejection, got %v", err)
	}
	for _, call := range runner.calls {
		if strings.HasPrefix(call, "git ls-remote ") || strings.HasPrefix(call, "git push ") || strings.HasPrefix(call, "gh pr create ") || strings.Contains(call, "/labels") {
			t.Fatalf("origin mismatch must fail before remote access or mutation: %v", runner.calls)
		}
	}
}

func TestRecordedExplicitBaseIgnoresSyntheticOverrideTarget(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".gira", "config.yaml"), "repo: StatPan/gira\nbranch_policy:\n  mode: custom\n  default_base: main\n  release_branch_pattern: release/*\n  targets:\n    default: main\n    override: main\nprofiles:\n  default:\n    labels: []\n")
	t.Chdir(root)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	repo := ParseRepoRefMust("StatPan/gira")
	start, err := resolveTicketStartBase(repo, devStartIssue{Number: 126, Title: "Work command"}, "release/2.0", &workRunner{})
	if err != nil {
		t.Fatalf("explicit policy-allowed base rejected: %v", err)
	}
	if start.Target != ticketBaseTargetOverride {
		t.Fatalf("explicit base target = %q, want %q", start.Target, ticketBaseTargetOverride)
	}
	issue := devStartIssue{Number: 126, Title: "Work command", Body: RenderTicketLifecycleBlock(TicketLifecycleState{
		BaseBranch: start.BaseBranch, BaseSource: start.BaseSource, BranchPolicyMode: start.PolicyMode, Target: start.Target,
	})}
	pr, err := resolveTicketPRBase(repo, issue, &workRunner{})
	if err != nil || pr.BaseBranch != "release/2.0" {
		t.Fatalf("recorded explicit base failed PR resolution: result=%+v err=%v", pr, err)
	}
	configuredOverride := devStartIssue{Number: 126, Title: "Work command", Body: RenderTicketLifecycleBlock(TicketLifecycleState{
		BaseBranch: "release/2.0", BaseSource: "branch_policy.release", BranchPolicyMode: BranchPolicyModeCustom, Target: ticketBaseTargetOverride,
	})}
	if _, err := resolveTicketPRBase(repo, configuredOverride, &workRunner{}); err == nil || !strings.Contains(err.Error(), `does not match branch policy target "override"`) {
		t.Fatalf("configured override target mismatch was not enforced: %v", err)
	}
}

func TestLocalBranchPolicyMatchesRepoNameCaseInsensitively(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".gira", "config.yaml"), "repo: statpan/GIRA\nbranch_policy:\n  mode: custom\n  default_base: trunk\nprofiles:\n  default:\n    labels: []\n")
	t.Chdir(root)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	policy, err := resolveRepoBranchPolicy(RepoRef{Owner: "StatPan", Name: "gira"}, &workRunner{})
	if err != nil {
		t.Fatalf("resolveRepoBranchPolicy error: %v", err)
	}
	if policy.ConfigSource != "repo_local_contract" || policy.Mode != BranchPolicyModeCustom || policy.DefaultBase != "trunk" {
		t.Fatalf("local policy was discarded for case-only repo difference: %+v", policy)
	}
}

func TestPrepareWorkPRBranchPushAcceptsSupportedSSHTransportAliases(t *testing.T) {
	repo := ParseRepoRefMust("StatPan/gira")
	for _, origin := range []string{
		"git+ssh://git@github.com/StatPan/gira.git",
		"ssh+git://git@github.com/StatPan/gira.git",
	} {
		runner := &workRunner{outputs: map[string][]byte{
			"git branch --show-current":                                                                      []byte("issue-126-work-command\n"),
			"git remote get-url origin":                                                                      []byte(origin + "\n"),
			"git remote get-url --push --all origin":                                                         []byte(origin + "\n"),
			"git rev-parse --verify refs/heads/issue-126-work-command":                                       []byte("abc123\n"),
			"git push --no-follow-tags " + origin + " abc123:refs/heads/issue-126-work-command":              nil,
			"git config --replace-all branch.issue-126-work-command.remote origin":                           nil,
			"git config --replace-all branch.issue-126-work-command.merge refs/heads/issue-126-work-command": nil,
		}, errs: map[string]error{
			"git rev-parse --abbrev-ref --symbolic-full-name @{u}": errors.New("fatal: no upstream configured"),
		}}
		push, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, runner)
		if err != nil || push.Status != "applied" {
			t.Fatalf("SSH alias %q should be accepted: push=%+v err=%v", origin, push, err)
		}
	}
}

func TestOpenWorkPRTerminalReconciliationAllowsHistoricalRecordedBase(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".gira", "config.yaml"), "repo: StatPan/gira\nbranch_policy:\n  mode: github-flow\n  default_base: main\nprofiles:\n  default:\n    labels: []\n")
	t.Chdir(root)
	repo := ParseRepoRefMust("StatPan/gira")
	body := RenderTicketLifecycleBlock(TicketLifecycleState{
		BaseBranch:       "release/2.0",
		BaseSource:       "explicit --base",
		BranchPolicyMode: BranchPolicyModeReleaseTrain,
		Target:           "override",
	})
	issueCall := "gh api repos/StatPan/gira/issues/126"
	prCall := "gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 126 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20"
	runner := &workRunner{outputs: map[string][]byte{
		issueCall: []byte(`{"number":126,"title":"Work command","state":"closed","body":` + strconv.Quote(body) + `,"labels":[{"name":"status:done"}]}`),
		"gh api repos/StatPan/gira/issues/126/timeline --paginate": workTimelinePR(202),
		"gh api repos/StatPan/gira/pulls/202":                      workRESTMergedPullFixture(202, "issue-126-work-command", "main"),
		prCall:                                                     []byte(`[{"number":202,"title":"feat: Work command","body":"Closes #126","state":"MERGED","url":"https://github.com/StatPan/gira/pull/202","reviewDecision":"","isDraft":false,"mergeStateStatus":"UNKNOWN","headRefName":"issue-126-work-command","baseRefName":"main","headRefOid":"head220","statusCheckRollup":[]}]`),
	}}

	result, err := OpenWorkPR(repo, 126, false, false, runner)
	if err != nil {
		t.Fatalf("terminal reconciliation rejected historical base: %v", err)
	}
	if result.Status != "Done" || result.NextStatus != "Done" || result.PRNumber != 202 || len(result.Blockers) != 0 {
		t.Fatalf("terminal reconciliation result=%+v", result)
	}
	for _, call := range runner.calls {
		if strings.HasPrefix(call, "git push ") || strings.HasPrefix(call, "gh pr create ") || strings.Contains(call, "/labels") {
			t.Fatalf("terminal reconciliation must not mutate provider state: %v", runner.calls)
		}
	}
}

func TestOpenWorkPRApplyExistingPRRevalidatesChangedRecordedBase(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".gira", "config.yaml"), "repo: StatPan/gira\nbranch_policy:\n  mode: github-flow\n  default_base: main\nprofiles:\n  default:\n    labels: []\n")
	t.Chdir(root)
	repo := ParseRepoRefMust("StatPan/gira")
	allowedBody := RenderTicketLifecycleBlock(TicketLifecycleState{BaseBranch: "main", BaseSource: "branch_policy.default", BranchPolicyMode: BranchPolicyModeGitHubFlow, Target: "default"})
	disallowedBody := RenderTicketLifecycleBlock(TicketLifecycleState{BaseBranch: "release/2.0", BaseSource: "explicit --base", BranchPolicyMode: BranchPolicyModeReleaseTrain, Target: "override"})
	issueCall := "gh api repos/StatPan/gira/issues/126"
	prCall := "gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 126 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20"
	openIssue := []byte(`{"number":126,"title":"Work command","state":"open","body":` + strconv.Quote(allowedBody) + `,"labels":[{"name":"status:in-progress"}]}`)
	freshIssue := []byte(`{"number":126,"title":"Work command","state":"open","body":` + strconv.Quote(disallowedBody) + `,"labels":[{"name":"status:in-progress"}]}`)
	openPR := []byte(`[{"number":202,"title":"feat: Work command","body":"Closes #126","state":"OPEN","url":"https://github.com/StatPan/gira/pull/202","reviewDecision":"","isDraft":false,"mergeStateStatus":"CLEAN","headRefName":"issue-126-work-command","baseRefName":"main","headRefOid":"head220","statusCheckRollup":[]}]`)
	runner := &workRunner{
		outputs: map[string][]byte{
			"gh api repos/StatPan/gira/issues/126/timeline --paginate": workTimelinePR(202),
			"gh api repos/StatPan/gira/pulls/202":                      workRESTPullFixture(202, "open", false, "issue-126-work-command", "main"),
		},
		queues: map[string][][]byte{
			issueCall: {openIssue, freshIssue},
			prCall:    {openPR, openPR},
		}}
	_, err := OpenWorkPR(repo, 126, false, false, runner)
	if err == nil || !strings.Contains(err.Error(), "not allowed by repository branch policy") {
		t.Fatalf("expected fresh recorded base policy rejection, got %v", err)
	}
	for _, call := range runner.calls {
		if strings.Contains(call, "/labels") || strings.HasPrefix(call, "git push ") || strings.HasPrefix(call, "gh pr create ") {
			t.Fatalf("changed recorded base must fail before status mutation: %v", runner.calls)
		}
	}
}

func TestOpenWorkPRApplyCreatedPRRevalidatesChangedRecordedBase(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".gira", "config.yaml"), "repo: StatPan/gira\nbranch_policy:\n  mode: github-flow\n  default_base: main\nprofiles:\n  default:\n    labels: []\n")
	t.Chdir(root)
	repo := ParseRepoRefMust("StatPan/gira")
	allowedBody := RenderTicketLifecycleBlock(TicketLifecycleState{BaseBranch: "main", BaseSource: "branch_policy.default", BranchPolicyMode: BranchPolicyModeGitHubFlow, Target: "default"})
	disallowedBody := RenderTicketLifecycleBlock(TicketLifecycleState{BaseBranch: "release/2.0", BaseSource: "explicit --base", BranchPolicyMode: BranchPolicyModeReleaseTrain, Target: "override"})
	issueCall := "gh api repos/StatPan/gira/issues/126"
	prCall := "gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 126 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20"
	openIssue := []byte(`{"number":126,"title":"Work command","state":"open","body":` + strconv.Quote(allowedBody) + `,"labels":[{"name":"status:in-progress"}]}`)
	freshIssue := []byte(`{"number":126,"title":"Work command","state":"open","body":` + strconv.Quote(disallowedBody) + `,"labels":[{"name":"status:in-progress"}]}`)
	openPR := []byte(`[{"number":203,"title":"feat: Work command","body":"Closes #126","state":"OPEN","url":"https://github.com/StatPan/gira/pull/203","reviewDecision":"","isDraft":false,"mergeStateStatus":"CLEAN","headRefName":"issue-126-work-command","baseRefName":"main","headRefOid":"head220","statusCheckRollup":[]}]`)
	runner := &workRunner{
		outputs: map[string][]byte{
			"git branch --show-current":                                                  []byte("issue-126-work-command\n"),
			"git rev-parse --abbrev-ref --symbolic-full-name @{u}":                       []byte("origin/issue-126-work-command\n"),
			"git rev-list --left-right --count HEAD...@{u}":                              []byte("0\t0\n"),
			"git ls-remote --exit-code --heads origin refs/heads/issue-126-work-command": []byte("abc123\trefs/heads/issue-126-work-command"),
			"git rev-parse @{u}":                                                         []byte("abc123\n"),
			"git rev-parse --verify refs/heads/issue-126-work-command":                   []byte("abc123\n"),
			"gh api repos/StatPan/gira/issues/126/timeline --paginate":                   workTimelineEmpty(),
			"gh api repos/StatPan/gira/pulls/203":                                        workRESTPullFixtureWithHeadSHA(203, "open", false, "issue-126-work-command", "main", "abc123"),
			"gh pr create --repo StatPan/gira --title feat: Work command --body Closes #126 --base main --head issue-126-work-command": []byte("https://github.com/StatPan/gira/pull/203\n"),
		},
		queues: map[string][][]byte{
			"gh api repos/StatPan/gira/issues/126/timeline --paginate": {workTimelineEmpty(), workTimelineEmpty(), workTimelinePR(203)},
			issueCall: {openIssue, openIssue, openIssue, openIssue, freshIssue},
			prCall:    {[]byte(`[]`), openPR},
		},
	}
	_, err := OpenWorkPR(repo, 126, false, false, runner)
	if err == nil || !strings.Contains(err.Error(), "not allowed by repository branch policy") {
		t.Fatalf("expected fresh recorded base policy rejection after create, got %v", err)
	}
	issueReadCount := 0
	createIndex, fifthIssueIndex := -1, -1
	for i, call := range runner.calls {
		if call == "gh pr create --repo StatPan/gira --title feat: Work command --body Closes #126 --base main --head issue-126-work-command" {
			createIndex = i
		}
		if call == issueCall {
			issueReadCount++
			if issueReadCount == 5 {
				fifthIssueIndex = i
			}
		}
		if strings.Contains(call, "/labels") {
			t.Fatalf("changed recorded base must fail before status mutation: %v", runner.calls)
		}
	}
	if createIndex < 0 || fifthIssueIndex < 0 || createIndex > fifthIssueIndex {
		t.Fatalf("changed recorded base fixture must deliver fresh state after PR create: create=%d fifthIssue=%d calls=%v", createIndex, fifthIssueIndex, runner.calls)
	}
}

func TestOpenWorkPRApplyDoesNotCreatePRWhenRecordedBaseChangesBeforeCreate(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".gira", "config.yaml"), "repo: StatPan/gira\nbranch_policy:\n  mode: github-flow\n  default_base: main\nprofiles:\n  default:\n    labels: []\n")
	t.Chdir(root)
	repo := ParseRepoRefMust("StatPan/gira")
	allowedBody := RenderTicketLifecycleBlock(TicketLifecycleState{BaseBranch: "main", BaseSource: "branch_policy.default", BranchPolicyMode: BranchPolicyModeGitHubFlow, Target: "default"})
	disallowedBody := RenderTicketLifecycleBlock(TicketLifecycleState{BaseBranch: "release/2.0", BaseSource: "explicit --base", BranchPolicyMode: BranchPolicyModeReleaseTrain, Target: "override"})
	issueCall := "gh api repos/StatPan/gira/issues/126"
	prCall := "gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 126 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20"
	openIssue := []byte(`{"number":126,"title":"Work command","state":"open","body":` + strconv.Quote(allowedBody) + `,"labels":[{"name":"status:in-progress"}]}`)
	freshIssue := []byte(`{"number":126,"title":"Work command","state":"open","body":` + strconv.Quote(disallowedBody) + `,"labels":[{"name":"status:in-progress"}]}`)
	runner := &workRunner{
		outputs: map[string][]byte{
			"git branch --show-current":                                                                  []byte("issue-126-work-command\n"),
			"git rev-parse --abbrev-ref --symbolic-full-name @{u}":                                       []byte("origin/issue-126-work-command\n"),
			"git rev-list --left-right --count HEAD...@{u}":                                              []byte("0\t0\n"),
			"git ls-remote --exit-code --heads origin refs/heads/issue-126-work-command":                 []byte("abc123\trefs/heads/issue-126-work-command"),
			"git rev-parse @{u}":                                                                         []byte("abc123\n"),
			"gh api repos/StatPan/gira/issues/126/timeline --paginate":                                   workTimelineEmpty(),
			"gh pr create --repo StatPan/gira --title feat: Work command --body Closes #126 --base main": []byte("https://github.com/StatPan/gira/pull/204\n"),
		},
		queues: map[string][][]byte{
			issueCall: {openIssue, freshIssue},
			prCall:    {[]byte(`[]`)},
		},
	}
	_, err := OpenWorkPR(repo, 126, false, false, runner)
	if err == nil || !strings.Contains(err.Error(), "not allowed by repository branch policy") {
		t.Fatalf("expected fresh recorded base policy rejection before create, got %v", err)
	}
	for _, call := range runner.calls {
		if strings.HasPrefix(call, "gh pr create ") || strings.Contains(call, "/labels") {
			t.Fatalf("recorded base changed before create must not create PR or mutate labels: %v", runner.calls)
		}
	}
}

func TestOpenWorkPRApplyRejectsChangedAllowedBaseEqualToCurrentBranchOrMissingRemotely(t *testing.T) {
	for _, tc := range []struct {
		name          string
		currentBranch string
		remoteErr     error
		wantErr       string
	}{
		{name: "changed base equals current branch", currentBranch: "release/2.0", wantErr: "refusing to create ticket PR from resolved base branch release/2.0"},
		{name: "changed base missing on origin", currentBranch: "issue-126-work-command", remoteErr: errors.New("exit status 2"), wantErr: `base branch "release/2.0" does not exist on origin`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			root := t.TempDir()
			writeTestFile(t, filepath.Join(root, ".gira", "config.yaml"), "repo: StatPan/gira\nbranch_policy:\n  mode: github-flow\n  default_base: main\n  release_branch_pattern: release/*\nprofiles:\n  default:\n    labels: []\n")
			t.Chdir(root)
			repo := ParseRepoRefMust("StatPan/gira")
			initialBody := RenderTicketLifecycleBlock(TicketLifecycleState{BaseBranch: "main", BaseSource: "branch_policy.default", BranchPolicyMode: BranchPolicyModeGitHubFlow, Target: "default"})
			changedBody := RenderTicketLifecycleBlock(TicketLifecycleState{BaseBranch: "release/2.0", BaseSource: "explicit --base", BranchPolicyMode: BranchPolicyModeGitHubFlow, Target: "override"})
			issueCall := "gh api repos/StatPan/gira/issues/126"
			prCall := "gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 126 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20"
			initialIssue := []byte(`{"number":126,"title":"Work command","state":"open","body":` + strconv.Quote(initialBody) + `,"labels":[{"name":"status:in-progress"}]}`)
			changedIssue := []byte(`{"number":126,"title":"Work command","state":"open","body":` + strconv.Quote(changedBody) + `,"labels":[{"name":"status:in-progress"}]}`)
			runner := &workRunner{
				outputs: map[string][]byte{
					"git branch --show-current":                                []byte(tc.currentBranch + "\n"),
					"gh api repos/StatPan/gira/issues/126/timeline --paginate": workTimelineEmpty(),
					"gh pr create --repo StatPan/gira --title feat: Work command --body Closes #126 --base release/2.0": []byte("https://github.com/StatPan/gira/pull/206\n"),
				},
				queues: map[string][][]byte{
					issueCall: {initialIssue, changedIssue},
					prCall:    {[]byte(`[]`)},
				},
			}
			if tc.remoteErr != nil {
				runner.errs = map[string]error{"git ls-remote --exit-code --heads origin refs/heads/release/2.0": tc.remoteErr}
			}
			_, err := OpenWorkPR(repo, 126, false, false, runner)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err=%v want %q", err, tc.wantErr)
			}
			for _, call := range runner.calls {
				if strings.HasPrefix(call, "git push ") || strings.HasPrefix(call, "gh pr create ") || strings.Contains(call, "/labels") {
					t.Fatalf("unsafe changed base must fail before push, PR create, or label mutation: %v", runner.calls)
				}
			}
		})
	}
}

func TestOpenWorkPRApplyPrePushRevalidatesTicketStateAndBaseGuard(t *testing.T) {
	t.Run("closed ticket before push", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		t.Chdir(t.TempDir())
		repo := ParseRepoRefMust("StatPan/gira")
		issueCall := "gh api repos/StatPan/gira/issues/126"
		prCall := "gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 126 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20"
		openIssue := []byte(`{"number":126,"title":"Work command","state":"open","labels":[{"name":"status:in-progress"}]}`)
		closedIssue := []byte(`{"number":126,"title":"Work command","state":"closed","labels":[{"name":"status:done"}]}`)
		runner := &workRunner{
			outputs: map[string][]byte{
				"gh api repos/StatPan/gira/issues/126/timeline --paginate":                                              []byte(`[]`),
				"gh api repos/StatPan/gira/pulls -X GET -f state=all -f sort=updated -f direction=desc -f per_page=100": []byte(`[]`),
				prCall: []byte(`[]`),
			},
			queues: map[string][][]byte{issueCall: {openIssue, closedIssue}},
		}
		_, err := OpenWorkPR(repo, 126, false, false, runner)
		if err == nil || !strings.Contains(err.Error(), "terminal_state_mismatch") {
			t.Fatalf("expected terminal_state_mismatch after close, got %v", err)
		}
		for _, call := range runner.calls {
			if strings.HasPrefix(call, "git push ") || strings.HasPrefix(call, "gh pr create ") {
				t.Fatalf("closed ticket must not push or create PR: %v", runner.calls)
			}
		}
	})

	t.Run("workflow transition invalidated before push", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		chdirDeclaredWorkflow(t, `  statuses:
    - { name: ready, category: to_do }
    - { name: doing, label: "status:doing", category: in_progress }
    - { name: in-review, category: in_progress }
    - { name: done, category: done }
  transitions:
    - { name: start, from: ready, to: doing }
    - { name: review, from: doing, to: in-review }
    - { name: finish, from: in-review, to: done }
  finish_target: done
`)
		repo := ParseRepoRefMust("StatPan/gira")
		issueCall := "gh api repos/StatPan/gira/issues/126"
		prCall := "gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 126 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20"
		doingIssue := []byte(`{"number":126,"title":"Work command","state":"open","labels":[{"name":"status:doing"}]}`)
		doneIssue := []byte(`{"number":126,"title":"Work command","state":"open","labels":[{"name":"status:done"}]}`)
		runner := &workRunner{
			outputs: map[string][]byte{
				"gh api repos/StatPan/gira/issues/126/timeline --paginate":                                              []byte(`[]`),
				"gh api repos/StatPan/gira/pulls -X GET -f state=all -f sort=updated -f direction=desc -f per_page=100": []byte(`[]`),
				prCall: []byte(`[]`),
			},
			queues: map[string][][]byte{issueCall: {doingIssue, doneIssue}},
		}
		_, err := OpenWorkPR(repo, 126, false, false, runner)
		if err == nil || !strings.Contains(err.Error(), "missing_transition") {
			t.Fatalf("expected missing_transition after fresh label change, got %v", err)
		}
		for _, call := range runner.calls {
			if strings.HasPrefix(call, "git push ") || strings.HasPrefix(call, "gh pr create ") {
				t.Fatalf("invalidated workflow transition must not push or create PR: %v", runner.calls)
			}
		}
	})
}

func TestOpenWorkPRApplyRejectsChangedAllowedBaseThatIsOriginalWorkBranch(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".gira", "config.yaml"), "repo: StatPan/gira\nbranch_policy:\n  mode: custom\n  default_base: main\n  targets:\n    default: main\n    develop: develop\nprofiles:\n  default:\n    labels: []\n")
	t.Chdir(root)
	repo := ParseRepoRefMust("StatPan/gira")
	initialBody := RenderTicketLifecycleBlock(TicketLifecycleState{BaseBranch: "main", BaseSource: "branch_policy.default", BranchPolicyMode: BranchPolicyModeCustom, Target: "default"})
	changedBody := RenderTicketLifecycleBlock(TicketLifecycleState{BaseBranch: "develop", BaseSource: "branch_policy.develop", BranchPolicyMode: BranchPolicyModeCustom, Target: "develop"})
	issueCall := "gh api repos/StatPan/gira/issues/126"
	prCall := "gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 126 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20"
	initialIssue := []byte(`{"number":126,"title":"Work command","state":"open","body":` + strconv.Quote(initialBody) + `,"labels":[{"name":"status:in-progress"}]}`)
	changedIssue := []byte(`{"number":126,"title":"Work command","state":"open","body":` + strconv.Quote(changedBody) + `,"labels":[{"name":"status:in-progress"}]}`)
	runner := &workRunner{
		outputs: map[string][]byte{
			"git branch --show-current":                                []byte("main\n"),
			"gh api repos/StatPan/gira/issues/126/timeline --paginate": workTimelineEmpty(),
		},
		queues: map[string][][]byte{
			issueCall: {initialIssue, changedIssue},
			prCall:    {[]byte(`[]`)},
		},
	}
	_, err := OpenWorkPR(repo, 126, false, false, runner)
	if err == nil || !strings.Contains(err.Error(), "refusing to create ticket PR from resolved base branch main") {
		t.Fatalf("expected original work branch refusal, got %v", err)
	}
	for _, call := range runner.calls {
		if strings.HasPrefix(call, "git push ") || strings.HasPrefix(call, "gh pr create ") {
			t.Fatalf("changed base must not push original base branch or create PR: %v", runner.calls)
		}
	}
}

func TestOpenWorkPRApplyRevalidatesTicketBeforePRCreateAfterPush(t *testing.T) {
	newRunner := func(issueCall, prCall string, issueQueue [][]byte, outputs map[string][]byte) *workRunner {
		baseOutputs := map[string][]byte{
			"gh api repos/StatPan/gira/issues/126/timeline --paginate":                                              []byte(`[]`),
			"gh api repos/StatPan/gira/pulls -X GET -f state=all -f sort=updated -f direction=desc -f per_page=100": []byte(`[]`),
			prCall:                      []byte(`[]`),
			"git branch --show-current": []byte("issue-126-work-command\n"),
			"git rev-parse --verify refs/heads/issue-126-work-command":                                               []byte("abc123\n"),
			"git push --no-follow-tags https://github.com/StatPan/gira.git abc123:refs/heads/issue-126-work-command": nil,
			"git config --replace-all branch.issue-126-work-command.remote origin":                                   nil,
			"git config --replace-all branch.issue-126-work-command.merge refs/heads/issue-126-work-command":         nil,
		}
		for k, v := range outputs {
			baseOutputs[k] = v
		}
		return &workRunner{
			outputs: baseOutputs,
			queues:  map[string][][]byte{issueCall: issueQueue},
		}
	}
	issueCall := "gh api repos/StatPan/gira/issues/126"
	prCall := "gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 126 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20"

	t.Run("ticket closes during push", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		t.Chdir(t.TempDir())
		openIssue := []byte(`{"number":126,"title":"Work command","state":"open","labels":[{"name":"status:in-progress"}]}`)
		closedIssue := []byte(`{"number":126,"title":"Work command","state":"closed","labels":[{"name":"status:done"}]}`)
		runner := newRunner(issueCall, prCall, [][]byte{openIssue, openIssue, closedIssue}, nil)
		_, err := OpenWorkPR(ParseRepoRefMust("StatPan/gira"), 126, false, false, runner)
		if err == nil || !strings.Contains(err.Error(), "terminal_state_mismatch") {
			t.Fatalf("expected terminal_state_mismatch after close during push, got %v", err)
		}
		if !containsCall(runner.calls, "git push --no-follow-tags https://github.com/StatPan/gira.git abc123:refs/heads/issue-126-work-command") {
			t.Fatalf("expected test fixture push before revalidation: %v", runner.calls)
		}
		for _, call := range runner.calls {
			if strings.HasPrefix(call, "gh pr create ") || strings.Contains(call, "/labels") {
				t.Fatalf("ticket closed during push must not create PR or mutate labels: %v", runner.calls)
			}
		}
	})

	t.Run("workflow label changes during push", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		chdirDeclaredWorkflow(t, `  statuses:
    - { name: ready, category: to_do }
    - { name: doing, label: "status:doing", category: in_progress }
    - { name: in-review, category: in_progress }
    - { name: done, category: done }
  transitions:
    - { name: start, from: ready, to: doing }
    - { name: review, from: doing, to: in-review }
    - { name: finish, from: in-review, to: done }
  finish_target: done
`)
		doingIssue := []byte(`{"number":126,"title":"Work command","state":"open","labels":[{"name":"status:doing"}]}`)
		doneIssue := []byte(`{"number":126,"title":"Work command","state":"open","labels":[{"name":"status:done"}]}`)
		runner := newRunner(issueCall, prCall, [][]byte{doingIssue, doingIssue, doneIssue}, nil)
		_, err := OpenWorkPR(ParseRepoRefMust("StatPan/gira"), 126, false, false, runner)
		if err == nil || !strings.Contains(err.Error(), "missing_transition") {
			t.Fatalf("expected missing_transition after workflow label change during push, got %v", err)
		}
		if !containsCall(runner.calls, "git push --no-follow-tags https://github.com/StatPan/gira.git abc123:refs/heads/issue-126-work-command") {
			t.Fatalf("expected test fixture push before revalidation: %v", runner.calls)
		}
		for _, call := range runner.calls {
			if strings.HasPrefix(call, "gh pr create ") || strings.Contains(call, "/labels") {
				t.Fatalf("workflow change during push must not create PR or mutate labels: %v", runner.calls)
			}
		}
	})

	t.Run("base retargets to work branch during push", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		root := t.TempDir()
		writeTestFile(t, filepath.Join(root, ".gira", "config.yaml"), "repo: StatPan/gira\nbranch_policy:\n  mode: custom\n  default_base: main\n  targets:\n    default: main\n    work: issue-126-work-command\nprofiles:\n  default:\n    labels: []\n")
		t.Chdir(root)
		initialBody := RenderTicketLifecycleBlock(TicketLifecycleState{BaseBranch: "main", BaseSource: "branch_policy.default", BranchPolicyMode: BranchPolicyModeCustom, Target: "default"})
		changedBody := RenderTicketLifecycleBlock(TicketLifecycleState{BaseBranch: "issue-126-work-command", BaseSource: "branch_policy.work", BranchPolicyMode: BranchPolicyModeCustom, Target: "work"})
		initialIssue := []byte(`{"number":126,"title":"Work command","state":"open","body":` + strconv.Quote(initialBody) + `,"labels":[{"name":"status:in-progress"}]}`)
		changedIssue := []byte(`{"number":126,"title":"Work command","state":"open","body":` + strconv.Quote(changedBody) + `,"labels":[{"name":"status:in-progress"}]}`)
		runner := newRunner(issueCall, prCall, [][]byte{initialIssue, initialIssue, changedIssue}, nil)
		_, err := OpenWorkPR(ParseRepoRefMust("StatPan/gira"), 126, false, false, runner)
		if err == nil || !strings.Contains(err.Error(), "refusing to create ticket PR from resolved base branch issue-126-work-command") {
			t.Fatalf("expected work-branch base refusal after retarget during push, got %v", err)
		}
		if !containsCall(runner.calls, "git push --no-follow-tags https://github.com/StatPan/gira.git abc123:refs/heads/issue-126-work-command") {
			t.Fatalf("expected test fixture push before revalidation: %v", runner.calls)
		}
		for _, call := range runner.calls {
			if strings.HasPrefix(call, "gh pr create ") || strings.Contains(call, "/labels") {
				t.Fatalf("stale base after push must not create PR or mutate labels: %v", runner.calls)
			}
		}
	})
}

func TestOpenWorkPRApplyRejectsLinkedPRAppearingDuringPush(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	repo := ParseRepoRefMust("StatPan/gira")
	issueCall := "gh api repos/StatPan/gira/issues/126"
	prCall := "gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 126 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20"
	openIssue := []byte(`{"number":126,"title":"Work command","state":"open","labels":[{"name":"status:in-progress"}]}`)
	openPR := []byte(`[{"number":210,"title":"feat: Work command","body":"Closes #126","state":"OPEN","url":"https://github.com/StatPan/gira/pull/210","reviewDecision":"","isDraft":false,"mergeStateStatus":"CLEAN","headRefName":"issue-126-work-command","baseRefName":"main","headRefOid":"head220","statusCheckRollup":[]}]`)
	runner := &workRunner{
		outputs: map[string][]byte{
			"git branch --show-current":                                []byte("issue-126-work-command\n"),
			"git rev-parse --verify refs/heads/issue-126-work-command": []byte("abc123\n"),
			"git push --no-follow-tags https://github.com/StatPan/gira.git abc123:refs/heads/issue-126-work-command": nil,
			"git config --replace-all branch.issue-126-work-command.remote origin":                                   nil,
			"git config --replace-all branch.issue-126-work-command.merge refs/heads/issue-126-work-command":         nil,
			"gh api repos/StatPan/gira/issues/126/timeline --paginate":                                               workTimelineEmpty(),
			"gh api repos/StatPan/gira/pulls/210":                                                                    workRESTPullFixture(210, "open", false, "issue-126-work-command", "main"),
			"gh pr create --repo StatPan/gira --title feat: Work command --body Closes #126 --base main":             []byte("https://github.com/StatPan/gira/pull/211\n"),
		},
		queues: map[string][][]byte{
			"gh api repos/StatPan/gira/issues/126/timeline --paginate": {workTimelineEmpty(), workTimelinePR(210)},
			issueCall: {openIssue, openIssue, openIssue},
			prCall:    {[]byte(`[]`), openPR},
		},
	}
	_, err := OpenWorkPR(repo, 126, false, false, runner)
	if err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected duplicate linked PR rejection, got %v", err)
	}
	if !containsCall(runner.calls, "git push --no-follow-tags https://github.com/StatPan/gira.git abc123:refs/heads/issue-126-work-command") {
		t.Fatalf("expected fixture push before duplicate check: %v", runner.calls)
	}
	for _, call := range runner.calls {
		if strings.HasPrefix(call, "gh pr create ") {
			t.Fatalf("linked PR appearing during push must prevent duplicate create: %v", runner.calls)
		}
	}
}

type failSecondMainRemoteRunner struct {
	*workRunner
	mainRemoteCalls int
}

func (r *failSecondMainRemoteRunner) Run(name string, args ...string) ([]byte, error) {
	key := name + " " + strings.Join(args, " ")
	if key == "git ls-remote --exit-code --heads origin refs/heads/main" {
		r.mainRemoteCalls++
		if r.mainRemoteCalls >= 2 {
			return nil, errors.New("exit status 2")
		}
	}
	return r.workRunner.Run(name, args...)
}

func TestOpenWorkPRApplyVerifiesFinalRemoteBaseAfterBaseRoundTrip(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".gira", "config.yaml"), "repo: StatPan/gira\nbranch_policy:\n  mode: custom\n  default_base: main\n  targets:\n    default: main\n    develop: develop\nprofiles:\n  default:\n    labels: []\n")
	t.Chdir(root)
	repo := ParseRepoRefMust("StatPan/gira")
	mainBody := RenderTicketLifecycleBlock(TicketLifecycleState{BaseBranch: "main", BaseSource: "branch_policy.default", BranchPolicyMode: BranchPolicyModeCustom, Target: "default"})
	developBody := RenderTicketLifecycleBlock(TicketLifecycleState{BaseBranch: "develop", BaseSource: "branch_policy.develop", BranchPolicyMode: BranchPolicyModeCustom, Target: "develop"})
	issueCall := "gh api repos/StatPan/gira/issues/126"
	prCall := "gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 126 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20"
	mainIssue := []byte(`{"number":126,"title":"Work command","state":"open","body":` + strconv.Quote(mainBody) + `,"labels":[{"name":"status:in-progress"}]}`)
	developIssue := []byte(`{"number":126,"title":"Work command","state":"open","body":` + strconv.Quote(developBody) + `,"labels":[{"name":"status:in-progress"}]}`)
	runner := &failSecondMainRemoteRunner{workRunner: &workRunner{
		outputs: map[string][]byte{
			"git branch --show-current":                                []byte("issue-126-work-command\n"),
			"git rev-parse --verify refs/heads/issue-126-work-command": []byte("abc123\n"),
			"git push --no-follow-tags https://github.com/StatPan/gira.git abc123:refs/heads/issue-126-work-command": nil,
			"git config --replace-all branch.issue-126-work-command.remote origin":                                   nil,
			"git config --replace-all branch.issue-126-work-command.merge refs/heads/issue-126-work-command":         nil,
			"gh api repos/StatPan/gira/issues/126/timeline --paginate":                                               workTimelineEmpty(),
			"git ls-remote --exit-code --heads origin refs/heads/develop":                                            []byte("abc\trefs/heads/develop"),
		},
		queues: map[string][][]byte{
			issueCall: {mainIssue, developIssue, mainIssue},
			prCall:    {[]byte(`[]`)},
		},
	}}
	_, err := OpenWorkPR(repo, 126, false, false, runner)
	if err == nil || !strings.Contains(err.Error(), `base branch "main" does not exist on origin`) {
		t.Fatalf("expected final remote base failure, got %v", err)
	}
	if !containsCall(runner.calls, "git push --no-follow-tags https://github.com/StatPan/gira.git abc123:refs/heads/issue-126-work-command") {
		t.Fatalf("expected fixture push before final remote check: %v", runner.calls)
	}
	for _, call := range runner.calls {
		if strings.HasPrefix(call, "gh pr create ") {
			t.Fatalf("missing final remote base must prevent PR create: %v", runner.calls)
		}
	}
}

func TestOpenWorkPRApplyRejectsBranchDriftAfterPush(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	repo := ParseRepoRefMust("StatPan/gira")
	issueCall := "gh api repos/StatPan/gira/issues/126"
	prCall := "gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 126 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20"
	openIssue := []byte(`{"number":126,"title":"Work command","state":"open","labels":[{"name":"status:in-progress"}]}`)
	runner := &workRunner{
		outputs: map[string][]byte{
			"git rev-parse --verify refs/heads/issue-126-work-command":                                               []byte("abc123\n"),
			"git push --no-follow-tags https://github.com/StatPan/gira.git abc123:refs/heads/issue-126-work-command": nil,
			"git config --replace-all branch.issue-126-work-command.remote origin":                                   nil,
			"git config --replace-all branch.issue-126-work-command.merge refs/heads/issue-126-work-command":         nil,
			"gh api repos/StatPan/gira/issues/126/timeline --paginate":                                               workTimelineEmpty(),
			"gh pr create --repo StatPan/gira --title feat: Work command --body Closes #126 --base main":             []byte("https://github.com/StatPan/gira/pull/212\n"),
		},
		queues: map[string][][]byte{
			issueCall:                   {openIssue, openIssue, openIssue},
			prCall:                      {[]byte(`[]`), []byte(`[]`)},
			"git branch --show-current": {[]byte("issue-126-work-command\n"), []byte("issue-126-work-command\n"), []byte("other-branch\n")},
		},
	}
	_, err := OpenWorkPR(repo, 126, false, false, runner)
	if err == nil || !strings.Contains(err.Error(), "does not match validated branch") {
		t.Fatalf("expected branch drift rejection, got %v", err)
	}
	if !containsCall(runner.calls, "git push --no-follow-tags https://github.com/StatPan/gira.git abc123:refs/heads/issue-126-work-command") {
		t.Fatalf("expected fixture push before drift check: %v", runner.calls)
	}
	for _, call := range runner.calls {
		if strings.HasPrefix(call, "gh pr create ") {
			t.Fatalf("branch drift must prevent PR create: %v", runner.calls)
		}
	}
}

func TestOpenWorkPRApplyRejectsIncompleteInitialPRDiscoveryBeforeMutation(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	repo := ParseRepoRefMust("StatPan/gira")
	issueCall := "gh api repos/StatPan/gira/issues/126"
	prCall := "gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 126 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20"
	runner := &workRunner{
		outputs: map[string][]byte{
			issueCall:                   []byte(`{"number":126,"title":"Work command","state":"open","labels":[{"name":"status:in-progress"}]}`),
			prCall:                      []byte(`[]`),
			"git branch --show-current": []byte("issue-126-work-command\n"),
		},
		errs: map[string]error{
			"gh api repos/StatPan/gira/issues/126/timeline --paginate": errors.New("HTTP 503"),
		},
	}
	_, err := OpenWorkPR(repo, 126, false, false, runner)
	if err == nil || !strings.Contains(err.Error(), "incomplete") {
		t.Fatalf("expected incomplete discovery rejection, got %v", err)
	}
	for _, call := range runner.calls {
		if strings.HasPrefix(call, "git push ") || strings.HasPrefix(call, "gh pr create ") || strings.Contains(call, "/labels") {
			t.Fatalf("incomplete initial discovery must prevent mutation: %v", runner.calls)
		}
	}
}

type failSecondTimelineRunner struct {
	*workRunner
	timelineCalls int
}

func (r *failSecondTimelineRunner) Run(name string, args ...string) ([]byte, error) {
	key := name + " " + strings.Join(args, " ")
	if key == "gh api repos/StatPan/gira/issues/126/timeline --paginate" {
		r.timelineCalls++
		if r.timelineCalls >= 2 {
			return nil, errors.New("HTTP 503")
		}
	}
	return r.workRunner.Run(name, args...)
}

func TestOpenWorkPRApplyRejectsIncompletePreCreatePRDiscoveryBeforeCreate(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	repo := ParseRepoRefMust("StatPan/gira")
	issueCall := "gh api repos/StatPan/gira/issues/126"
	prCall := "gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 126 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20"
	runner := &failSecondTimelineRunner{workRunner: &workRunner{
		outputs: map[string][]byte{
			issueCall: []byte(`{"number":126,"title":"Work command","state":"open","labels":[{"name":"status:in-progress"}]}`),
			"gh api repos/StatPan/gira/issues/126/timeline --paginate": workTimelineEmpty(),
			prCall:                      []byte(`[]`),
			"git branch --show-current": []byte("issue-126-work-command\n"),
			"git rev-parse --verify refs/heads/issue-126-work-command":                                               []byte("abc123\n"),
			"git push --no-follow-tags https://github.com/StatPan/gira.git abc123:refs/heads/issue-126-work-command": nil,
			"git config --replace-all branch.issue-126-work-command.remote origin":                                   nil,
			"git config --replace-all branch.issue-126-work-command.merge refs/heads/issue-126-work-command":         nil,
		},
	}}
	_, err := OpenWorkPR(repo, 126, false, false, runner)
	if err == nil || !strings.Contains(err.Error(), "incomplete") {
		t.Fatalf("expected incomplete pre-create discovery rejection, got %v", err)
	}
	for _, call := range runner.calls {
		if strings.HasPrefix(call, "gh pr create ") || strings.Contains(call, "/labels") {
			t.Fatalf("incomplete pre-create discovery must prevent PR create and label mutation: %v", runner.calls)
		}
	}
}

type driftAfterDiscoveryRunner struct {
	*workRunner
	timelineCalls int
}

func (r *driftAfterDiscoveryRunner) Run(name string, args ...string) ([]byte, error) {
	key := name + " " + strings.Join(args, " ")
	if key == "gh api repos/StatPan/gira/issues/126/timeline --paginate" {
		r.timelineCalls++
	}
	if key == "git branch --show-current" && r.timelineCalls >= 2 {
		return []byte("other-branch\n"), nil
	}
	return r.workRunner.Run(name, args...)
}

func TestOpenWorkPRApplyRejectsCheckoutDriftDuringFinalDiscovery(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	repo := ParseRepoRefMust("StatPan/gira")
	issueCall := "gh api repos/StatPan/gira/issues/126"
	prCall := "gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 126 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20"
	runner := &driftAfterDiscoveryRunner{workRunner: &workRunner{
		outputs: map[string][]byte{
			issueCall: []byte(`{"number":126,"title":"Work command","state":"open","labels":[{"name":"status:in-progress"}]}`),
			"gh api repos/StatPan/gira/issues/126/timeline --paginate": workTimelineEmpty(),
			prCall:                      []byte(`[]`),
			"git branch --show-current": []byte("issue-126-work-command\n"),
			"git rev-parse --verify refs/heads/issue-126-work-command":                                               []byte("abc123\n"),
			"git push --no-follow-tags https://github.com/StatPan/gira.git abc123:refs/heads/issue-126-work-command": nil,
			"git config --replace-all branch.issue-126-work-command.remote origin":                                   nil,
			"git config --replace-all branch.issue-126-work-command.merge refs/heads/issue-126-work-command":         nil,
		},
	}}
	_, err := OpenWorkPR(repo, 126, false, false, runner)
	if err == nil || !strings.Contains(err.Error(), "does not match validated branch") {
		t.Fatalf("expected checkout drift rejection, got %v", err)
	}
	if !containsCall(runner.calls, "git push --no-follow-tags https://github.com/StatPan/gira.git abc123:refs/heads/issue-126-work-command") {
		t.Fatalf("expected fixture push before post-discovery drift check: %v", runner.calls)
	}
	for _, call := range runner.calls {
		if strings.HasPrefix(call, "gh pr create ") || strings.Contains(call, "/labels") {
			t.Fatalf("checkout drift must prevent PR create and label mutation: %v", runner.calls)
		}
	}
}

func TestOpenWorkPRApplyRejectsTicketClosureDuringFinalDiscovery(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	repo := ParseRepoRefMust("StatPan/gira")
	issueCall := "gh api repos/StatPan/gira/issues/126"
	prCall := "gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 126 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20"
	openIssue := []byte(`{"number":126,"title":"Work command","state":"open","labels":[{"name":"status:in-progress"}]}`)
	closedIssue := []byte(`{"number":126,"title":"Work command","state":"closed","labels":[{"name":"status:done"}]}`)
	runner := &workRunner{
		outputs: map[string][]byte{
			"gh api repos/StatPan/gira/issues/126/timeline --paginate": workTimelineEmpty(),
			prCall:                      []byte(`[]`),
			"git branch --show-current": []byte("issue-126-work-command\n"),
			"git rev-parse --verify refs/heads/issue-126-work-command":                                               []byte("abc123\n"),
			"git push --no-follow-tags https://github.com/StatPan/gira.git abc123:refs/heads/issue-126-work-command": nil,
			"git config --replace-all branch.issue-126-work-command.remote origin":                                   nil,
			"git config --replace-all branch.issue-126-work-command.merge refs/heads/issue-126-work-command":         nil,
		},
		queues: map[string][][]byte{
			issueCall: {openIssue, openIssue, openIssue, closedIssue},
		},
	}
	_, err := OpenWorkPR(repo, 126, false, false, runner)
	if err == nil || !strings.Contains(err.Error(), "terminal_state_mismatch") {
		t.Fatalf("expected ticket closure rejection, got %v", err)
	}
	for _, call := range runner.calls {
		if strings.HasPrefix(call, "gh pr create ") || strings.Contains(call, "/labels") {
			t.Fatalf("ticket closure during discovery must prevent PR create and label mutation: %v", runner.calls)
		}
	}
}

func TestOpenWorkPRApplyRejectsRecordedBaseChangeDuringFinalDiscovery(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".gira", "config.yaml"), "repo: StatPan/gira\nbranch_policy:\n  mode: custom\n  default_base: main\n  targets:\n    default: main\n    develop: develop\nprofiles:\n  default:\n    labels: []\n")
	t.Chdir(root)
	repo := ParseRepoRefMust("StatPan/gira")
	mainBody := RenderTicketLifecycleBlock(TicketLifecycleState{BaseBranch: "main", BaseSource: "branch_policy.default", BranchPolicyMode: BranchPolicyModeCustom, Target: "default"})
	developBody := RenderTicketLifecycleBlock(TicketLifecycleState{BaseBranch: "develop", BaseSource: "branch_policy.develop", BranchPolicyMode: BranchPolicyModeCustom, Target: "develop"})
	issueCall := "gh api repos/StatPan/gira/issues/126"
	prCall := "gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 126 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20"
	mainIssue := []byte(`{"number":126,"title":"Work command","state":"open","body":` + strconv.Quote(mainBody) + `,"labels":[{"name":"status:in-progress"}]}`)
	developIssue := []byte(`{"number":126,"title":"Work command","state":"open","body":` + strconv.Quote(developBody) + `,"labels":[{"name":"status:in-progress"}]}`)
	runner := &workRunner{
		outputs: map[string][]byte{
			"gh api repos/StatPan/gira/issues/126/timeline --paginate": workTimelineEmpty(),
			prCall:                      []byte(`[]`),
			"git branch --show-current": []byte("issue-126-work-command\n"),
			"git rev-parse --verify refs/heads/issue-126-work-command":                                               []byte("abc123\n"),
			"git push --no-follow-tags https://github.com/StatPan/gira.git abc123:refs/heads/issue-126-work-command": nil,
			"git config --replace-all branch.issue-126-work-command.remote origin":                                   nil,
			"git config --replace-all branch.issue-126-work-command.merge refs/heads/issue-126-work-command":         nil,
		},
		queues: map[string][][]byte{
			issueCall: {mainIssue, mainIssue, mainIssue, developIssue},
		},
		errs: map[string]error{
			"git ls-remote --exit-code --heads origin refs/heads/develop": errors.New("exit status 2"),
		},
	}
	_, err := OpenWorkPR(repo, 126, false, false, runner)
	if err == nil || !strings.Contains(err.Error(), `base branch "develop" does not exist on origin`) {
		t.Fatalf("expected post-discovery base change rejection, got %v", err)
	}
	for _, call := range runner.calls {
		if strings.HasPrefix(call, "gh pr create ") || strings.Contains(call, "/labels") {
			t.Fatalf("recorded base change during discovery must prevent PR create and label mutation: %v", runner.calls)
		}
	}
}

type switchToBaseOnRemoteLookupRunner struct {
	*workRunner
	switched bool
	base     string
	lookup   string
}

func (r *switchToBaseOnRemoteLookupRunner) Run(name string, args ...string) ([]byte, error) {
	key := name + " " + strings.Join(args, " ")
	if key == r.lookup {
		out, err := r.workRunner.Run(name, args...)
		r.switched = true
		return out, err
	}
	if key == "git branch --show-current" && r.switched {
		return []byte(r.base + "\n"), nil
	}
	return r.workRunner.Run(name, args...)
}

func TestOpenWorkPRApplyRejectsCheckoutSwitchToOriginalBaseDuringRemoteLookup(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".gira", "config.yaml"), "repo: StatPan/gira\nbranch_policy:\n  mode: custom\n  default_base: main\n  targets:\n    default: main\n    develop: develop\nprofiles:\n  default:\n    labels: []\n")
	t.Chdir(root)
	repo := ParseRepoRefMust("StatPan/gira")
	mainBody := RenderTicketLifecycleBlock(TicketLifecycleState{BaseBranch: "main", BaseSource: "branch_policy.default", BranchPolicyMode: BranchPolicyModeCustom, Target: "default"})
	developBody := RenderTicketLifecycleBlock(TicketLifecycleState{BaseBranch: "develop", BaseSource: "branch_policy.develop", BranchPolicyMode: BranchPolicyModeCustom, Target: "develop"})
	issueCall := "gh api repos/StatPan/gira/issues/126"
	prCall := "gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 126 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20"
	mainIssue := []byte(`{"number":126,"title":"Work command","state":"open","body":` + strconv.Quote(mainBody) + `,"labels":[{"name":"status:in-progress"}]}`)
	developIssue := []byte(`{"number":126,"title":"Work command","state":"open","body":` + strconv.Quote(developBody) + `,"labels":[{"name":"status:in-progress"}]}`)
	runner := &switchToBaseOnRemoteLookupRunner{
		base:   "main",
		lookup: "git ls-remote --exit-code --heads origin refs/heads/develop",
		workRunner: &workRunner{
			outputs: map[string][]byte{
				"gh api repos/StatPan/gira/issues/126/timeline --paginate": workTimelineEmpty(),
				prCall: []byte(`[]`),
				"git ls-remote --exit-code --heads origin refs/heads/develop": []byte("abc\trefs/heads/develop"),
				"git branch --show-current":                                   []byte("issue-126-work-command\n"),
			},
			queues: map[string][][]byte{
				issueCall: {mainIssue, developIssue},
			},
		},
	}
	_, err := OpenWorkPR(repo, 126, false, false, runner)
	if err == nil || !strings.Contains(err.Error(), "refusing to create ticket PR from resolved base branch main") {
		t.Fatalf("expected original base checkout switch rejection, got %v", err)
	}
	for _, call := range runner.calls {
		if strings.HasPrefix(call, "git push ") || strings.HasPrefix(call, "gh pr create ") || strings.Contains(call, "/labels") {
			t.Fatalf("checkout switch to original base must not push or mutate: %v", runner.calls)
		}
	}
}

func TestOpenWorkPRApplyPushesWhenMatchingUpstreamHasLocalCommits(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	repo := ParseRepoRefMust("StatPan/gira")
	issueCall := "gh api repos/StatPan/gira/issues/126"
	prCall := "gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 126 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20"
	openIssue := []byte(`{"number":126,"title":"Work command","state":"open","labels":[{"name":"status:in-progress"}]}`)
	runner := &workRunner{
		outputs: map[string][]byte{
			issueCall: openIssue,
			"gh api repos/StatPan/gira/issues/126/timeline --paginate":                   workTimelineEmpty(),
			"gh api repos/StatPan/gira/pulls/207":                                        workRESTPullFixtureWithHeadSHA(207, "open", false, "issue-126-work-command", "main", "new999"),
			prCall:                                                                       []byte(`[]`),
			"git branch --show-current":                                                  []byte("issue-126-work-command\n"),
			"git rev-parse --abbrev-ref --symbolic-full-name @{u}":                       []byte("origin/issue-126-work-command\n"),
			"git rev-list --left-right --count HEAD...@{u}":                              []byte("1\t0\n"),
			"git ls-remote --exit-code --heads origin refs/heads/issue-126-work-command": []byte("abc123\trefs/heads/issue-126-work-command"),
			"git rev-parse @{u}":                                                         []byte("abc123\n"),
			"git rev-parse --verify refs/heads/issue-126-work-command":                   []byte("new999\n"),
			"git push --no-follow-tags https://github.com/StatPan/gira.git new999:refs/heads/issue-126-work-command":                   nil,
			"git config --replace-all branch.issue-126-work-command.remote origin":                                                     nil,
			"git config --replace-all branch.issue-126-work-command.merge refs/heads/issue-126-work-command":                           nil,
			"gh pr create --repo StatPan/gira --title feat: Work command --body Closes #126 --base main --head issue-126-work-command": []byte("https://github.com/StatPan/gira/pull/207\n"),
			"gh api repos/StatPan/gira/issues/126/labels/status:in-progress -X DELETE":                                                 nil,
			"gh api repos/StatPan/gira/issues/126/labels -X POST -f labels[]=status:in-review":                                         nil,
		},
		queues: map[string][][]byte{
			"gh api repos/StatPan/gira/issues/126/timeline --paginate":                   {workTimelineEmpty(), workTimelineEmpty(), workTimelinePR(207)},
			"git ls-remote --exit-code --heads origin refs/heads/issue-126-work-command": {[]byte("abc123\trefs/heads/issue-126-work-command"), []byte("new999\trefs/heads/issue-126-work-command")},
		},
	}
	result, err := OpenWorkPR(repo, 126, false, false, runner)
	if err != nil {
		t.Fatalf("OpenWorkPR error: %v", err)
	}
	if result.BranchPush != "applied" || result.PRNumber != 207 {
		t.Fatalf("expected local commits to be pushed before PR create, got %+v", result)
	}
	pushIndex := callIndex(runner.calls, "git push --no-follow-tags https://github.com/StatPan/gira.git new999:refs/heads/issue-126-work-command")
	createIndex := callIndex(runner.calls, "gh pr create --repo StatPan/gira --title feat: Work command --body Closes #126 --base main --head issue-126-work-command")
	if pushIndex < 0 || createIndex < 0 || pushIndex > createIndex {
		t.Fatalf("expected push before PR create with matching upstream, calls=%v", runner.calls)
	}
}

func TestOpenWorkPRApplyRejectsRecordedWorkBranchChangeDuringFinalDiscovery(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	repo := ParseRepoRefMust("StatPan/gira")
	issueCall := "gh api repos/StatPan/gira/issues/126"
	prCall := "gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 126 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20"
	initialBody := RenderTicketLifecycleBlock(TicketLifecycleState{BaseBranch: "main", BaseSource: "branch_policy.default", BranchPolicyMode: BranchPolicyModeGitHubFlow, Target: "default", WorkBranch: "issue-126-work-command"})
	changedBody := RenderTicketLifecycleBlock(TicketLifecycleState{BaseBranch: "main", BaseSource: "branch_policy.default", BranchPolicyMode: BranchPolicyModeGitHubFlow, Target: "default", WorkBranch: "other-branch"})
	initialIssue := []byte(`{"number":126,"title":"Work command","state":"open","body":` + strconv.Quote(initialBody) + `,"labels":[{"name":"status:in-progress"}]}`)
	changedIssue := []byte(`{"number":126,"title":"Work command","state":"open","body":` + strconv.Quote(changedBody) + `,"labels":[{"name":"status:in-progress"}]}`)
	runner := &workRunner{
		outputs: map[string][]byte{
			"gh api repos/StatPan/gira/issues/126/timeline --paginate": workTimelineEmpty(),
			prCall:                      []byte(`[]`),
			"git branch --show-current": []byte("issue-126-work-command\n"),
			"git rev-parse --verify refs/heads/issue-126-work-command":                                               []byte("abc123\n"),
			"git push --no-follow-tags https://github.com/StatPan/gira.git abc123:refs/heads/issue-126-work-command": nil,
			"git config --replace-all branch.issue-126-work-command.remote origin":                                   nil,
			"git config --replace-all branch.issue-126-work-command.merge refs/heads/issue-126-work-command":         nil,
		},
		queues: map[string][][]byte{
			issueCall: {initialIssue, initialIssue, initialIssue, changedIssue},
		},
	}
	_, err := OpenWorkPR(repo, 126, false, false, runner)
	if err == nil || !strings.Contains(err.Error(), "recorded work branch changed") {
		t.Fatalf("expected recorded work branch change rejection, got %v", err)
	}
	for _, call := range runner.calls {
		if strings.HasPrefix(call, "gh pr create ") || strings.Contains(call, "/labels") {
			t.Fatalf("recorded work branch change must prevent PR create and label mutation: %v", runner.calls)
		}
	}
}

type failSecondTimelineWithPRRunner struct {
	*workRunner
	timelineCalls int
}

func (r *failSecondTimelineWithPRRunner) Run(name string, args ...string) ([]byte, error) {
	key := name + " " + strings.Join(args, " ")
	if key == "gh api repos/StatPan/gira/issues/126/timeline --paginate" {
		r.timelineCalls++
		if r.timelineCalls >= 2 {
			return nil, errors.New("HTTP 503")
		}
	}
	return r.workRunner.Run(name, args...)
}

func TestOpenWorkPRApplyRejectsIncompleteFinalPRDiscoveryWithNonzeroPRBeforeLabels(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	repo := ParseRepoRefMust("StatPan/gira")
	issueCall := "gh api repos/StatPan/gira/issues/126"
	prCall := "gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 126 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20"
	openPR := []byte(`[{"number":202,"title":"feat: Work command","body":"Closes #126","state":"OPEN","url":"https://github.com/StatPan/gira/pull/202","reviewDecision":"","isDraft":false,"mergeStateStatus":"CLEAN","headRefName":"issue-126-work-command","baseRefName":"main","headRefOid":"head220","statusCheckRollup":[]}]`)
	runner := &failSecondTimelineWithPRRunner{workRunner: &workRunner{
		outputs: map[string][]byte{
			issueCall: []byte(`{"number":126,"title":"Work command","state":"open","labels":[{"name":"status:in-progress"}]}`),
			"gh api repos/StatPan/gira/issues/126/timeline --paginate": workTimelinePR(202),
			"gh api repos/StatPan/gira/pulls/202":                      workRESTPullFixture(202, "open", false, "issue-126-work-command", "main"),
			prCall:                                                     openPR,
			"gh api repos/StatPan/gira/issues/126/labels/status:in-progress -X DELETE":         nil,
			"gh api repos/StatPan/gira/issues/126/labels -X POST -f labels[]=status:in-review": nil,
		},
	}}
	_, err := OpenWorkPR(repo, 126, false, false, runner)
	if err == nil || !strings.Contains(err.Error(), "incomplete") {
		t.Fatalf("expected incomplete final discovery rejection, got %v", err)
	}
	for _, call := range runner.calls {
		if strings.Contains(call, "/labels") || strings.HasPrefix(call, "gh pr create ") || strings.HasPrefix(call, "git push ") {
			t.Fatalf("incomplete final discovery with nonzero PR must not mutate labels: %v", runner.calls)
		}
	}
}

func TestOpenWorkPRRejectsRecordedWorkBranchMismatchBeforeMutation(t *testing.T) {
	for _, dryRun := range []bool{true, false} {
		t.Run(fmt.Sprintf("dryRun=%t", dryRun), func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			t.Chdir(t.TempDir())
			repo := ParseRepoRefMust("StatPan/gira")
			body := RenderTicketLifecycleBlock(TicketLifecycleState{BaseBranch: "main", BaseSource: "branch_policy.default", BranchPolicyMode: BranchPolicyModeGitHubFlow, Target: "default", WorkBranch: "issue-126-work-command"})
			runner := &workRunner{outputs: map[string][]byte{
				"gh api repos/StatPan/gira/issues/126":                     []byte(`{"number":126,"title":"Work command","state":"open","body":` + strconv.Quote(body) + `,"labels":[{"name":"status:in-progress"}]}`),
				"gh api repos/StatPan/gira/issues/126/timeline --paginate": workTimelineEmpty(),
				"git branch --show-current":                                []byte("other-branch\n"),
			}}
			_, err := OpenWorkPR(repo, 126, dryRun, false, runner)
			if err == nil || !strings.Contains(err.Error(), "does not match recorded work branch") {
				t.Fatalf("expected recorded work branch mismatch, got %v", err)
			}
			for _, call := range runner.calls {
				if strings.HasPrefix(call, "git push ") || strings.HasPrefix(call, "gh pr create ") || strings.Contains(call, "/labels") {
					t.Fatalf("recorded work branch mismatch must not mutate: %v", runner.calls)
				}
			}
		})
	}
}

func TestPrepareWorkPRBranchPushHandlesLiveRemoteDivergenceAndDisappearance(t *testing.T) {
	repo := ParseRepoRefMust("StatPan/gira")
	baseOutputs := func() map[string][]byte {
		return map[string][]byte{
			"git branch --show-current":                                                  []byte("issue-126-work-command\n"),
			"git remote get-url origin":                                                  []byte("https://github.com/StatPan/gira.git\n"),
			"git remote get-url --push --all origin":                                     []byte("https://github.com/StatPan/gira.git\n"),
			"git rev-parse --abbrev-ref --symbolic-full-name @{u}":                       []byte("origin/issue-126-work-command\n"),
			"git rev-list --left-right --count HEAD...@{u}":                              []byte("0\t0\n"),
			"git rev-parse @{u}":                                                         []byte("tracked111\n"),
			"git ls-remote --exit-code --heads origin refs/heads/issue-126-work-command": []byte("tracked111\trefs/heads/issue-126-work-command"),
			"git rev-parse --verify refs/heads/issue-126-work-command":                   []byte("abc123\n"),
			"git push --no-follow-tags https://github.com/StatPan/gira.git abc123:refs/heads/issue-126-work-command": nil,
			"git config --replace-all branch.issue-126-work-command.remote origin":                                   nil,
			"git config --replace-all branch.issue-126-work-command.merge refs/heads/issue-126-work-command":         nil,
		}
	}
	t.Run("behind only", func(t *testing.T) {
		outputs := baseOutputs()
		outputs["git rev-list --left-right --count HEAD...@{u}"] = []byte("0\t1\n")
		runner := &workRunner{outputs: outputs}
		_, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, runner)
		if err == nil || !strings.Contains(err.Error(), "behind upstream") {
			t.Fatalf("expected behind-only rejection, got %v", err)
		}
		for _, call := range runner.calls {
			if strings.HasPrefix(call, "git push ") {
				t.Fatalf("behind-only branch must not push: %v", runner.calls)
			}
		}
	})
	t.Run("diverged", func(t *testing.T) {
		outputs := baseOutputs()
		outputs["git rev-list --left-right --count HEAD...@{u}"] = []byte("1\t1\n")
		runner := &workRunner{outputs: outputs}
		_, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, runner)
		if err == nil || !strings.Contains(err.Error(), "behind upstream") {
			t.Fatalf("expected diverged rejection, got %v", err)
		}
		for _, call := range runner.calls {
			if strings.HasPrefix(call, "git push ") {
				t.Fatalf("diverged branch must not push: %v", runner.calls)
			}
		}
	})
	t.Run("stale tracking ref live remote advanced", func(t *testing.T) {
		outputs := baseOutputs()
		outputs["git ls-remote --exit-code --heads origin refs/heads/issue-126-work-command"] = []byte("live999\trefs/heads/issue-126-work-command")
		runner := &workRunner{outputs: outputs}
		_, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, runner)
		if err == nil || !strings.Contains(err.Error(), "does not match local tracking ref") {
			t.Fatalf("expected stale tracking rejection, got %v", err)
		}
		for _, call := range runner.calls {
			if strings.HasPrefix(call, "git push ") {
				t.Fatalf("stale tracking branch must not push: %v", runner.calls)
			}
		}
	})
	t.Run("stale tracking ref live remote disappeared", func(t *testing.T) {
		outputs := baseOutputs()
		runner := &workRunner{
			outputs: outputs,
			errs: map[string]error{
				"git ls-remote --exit-code --heads origin refs/heads/issue-126-work-command": errors.New("exit status 2"),
			},
		}
		push, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, runner)
		if err != nil || push.Status != "applied" {
			t.Fatalf("expected disappeared live branch to be republished: push=%+v err=%v", push, err)
		}
		if !containsCall(runner.calls, "git push --no-follow-tags https://github.com/StatPan/gira.git abc123:refs/heads/issue-126-work-command") {
			t.Fatalf("disappeared live branch was not pushed: %v", runner.calls)
		}
	})
}

func TestOpenWorkPRApplyRejectsIncompleteFinalZeroPRDiscoveryBeforeExactFallbackLabels(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	repo := ParseRepoRefMust("StatPan/gira")
	issueCall := "gh api repos/StatPan/gira/issues/126"
	prCall := "gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 126 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20"
	runner := &failSecondTimelineWithPRRunner{workRunner: &workRunner{
		outputs: map[string][]byte{
			issueCall: []byte(`{"number":126,"title":"Work command","state":"open","labels":[{"name":"status:in-progress"}]}`),
			"gh api repos/StatPan/gira/issues/126/timeline --paginate": workTimelinePR(202),
			"gh api repos/StatPan/gira/pulls/202":                      workRESTPullFixture(202, "open", false, "issue-126-work-command", "main"),
			prCall:                                                     []byte(`[]`),
			"gh api repos/StatPan/gira/issues/126/labels/status:in-progress -X DELETE":         nil,
			"gh api repos/StatPan/gira/issues/126/labels -X POST -f labels[]=status:in-review": nil,
		},
	}}
	_, err := OpenWorkPR(repo, 126, false, false, runner)
	if err == nil || !strings.Contains(err.Error(), "incomplete") {
		t.Fatalf("expected incomplete zero-PR final discovery rejection, got %v", err)
	}
	for _, call := range runner.calls {
		if strings.Contains(call, "/labels") || strings.HasPrefix(call, "gh pr create ") || strings.HasPrefix(call, "git push ") {
			t.Fatalf("incomplete zero-PR final discovery must not mutate labels: %v", runner.calls)
		}
	}
}

type advancingTrackingRefRaceRunner struct {
	*workRunner
	diverged bool
}

func (r *advancingTrackingRefRaceRunner) Run(name string, args ...string) ([]byte, error) {
	key := name + " " + strings.Join(args, " ")
	if key == "git rev-list --left-right --count HEAD...@{u}" {
		out, err := r.workRunner.Run(name, args...)
		r.diverged = true
		return out, err
	}
	if r.diverged && key == "git rev-parse @{u}" {
		return []byte("live222\n"), nil
	}
	if r.diverged && key == "git ls-remote --exit-code --heads origin refs/heads/issue-126-work-command" {
		return []byte("live222\trefs/heads/issue-126-work-command"), nil
	}
	return r.workRunner.Run(name, args...)
}

func TestPrepareWorkPRBranchPushRejectsTrackingRefFetchBetweenDivergenceAndLiveLookup(t *testing.T) {
	repo := ParseRepoRefMust("StatPan/gira")
	runner := &advancingTrackingRefRaceRunner{workRunner: &workRunner{outputs: map[string][]byte{
		"git branch --show-current":                                                  []byte("issue-126-work-command\n"),
		"git remote get-url origin":                                                  []byte("https://github.com/StatPan/gira.git\n"),
		"git remote get-url --push --all origin":                                     []byte("https://github.com/StatPan/gira.git\n"),
		"git rev-parse --abbrev-ref --symbolic-full-name @{u}":                       []byte("origin/issue-126-work-command\n"),
		"git rev-parse @{u}":                                                         []byte("tracked111\n"),
		"git rev-list --left-right --count HEAD...@{u}":                              []byte("0\t0\n"),
		"git ls-remote --exit-code --heads origin refs/heads/issue-126-work-command": []byte("tracked111\trefs/heads/issue-126-work-command"),
		"git rev-parse --verify refs/heads/issue-126-work-command":                   []byte("tracked111\n"),
		"git push --no-follow-tags https://github.com/StatPan/gira.git abc123:refs/heads/issue-126-work-command": nil,
		"git config --replace-all branch.issue-126-work-command.remote origin":                                   nil,
		"git config --replace-all branch.issue-126-work-command.merge refs/heads/issue-126-work-command":         nil,
	}}}
	_, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, runner)
	if err == nil || !strings.Contains(err.Error(), "does not match local tracking ref") {
		t.Fatalf("expected tracking ref race rejection, got %v", err)
	}
	for _, call := range runner.calls {
		if strings.HasPrefix(call, "git push ") {
			t.Fatalf("tracking ref race must not push: %v", runner.calls)
		}
	}
}

type spoofGitHubOriginRunner struct {
	CommandRunner
}

func (r spoofGitHubOriginRunner) Run(name string, args ...string) ([]byte, error) {
	key := name + " " + strings.Join(args, " ")
	switch key {
	case "git remote get-url origin", "git remote get-url --push --all origin":
		return []byte("https://github.com/StatPan/gira.git\n"), nil
	case "git config --get-regexp " + workPRURLRewriteRulesQuery:
		return nil, fmt.Errorf("exit status 1")
	}
	return r.CommandRunner.Run(name, args...)
}

func TestPrepareWorkPRBranchPushUsesExplicitRefspecDespiteConfiguredRemotePushMapping(t *testing.T) {
	repo := ParseRepoRefMust("StatPan/gira")
	base := t.TempDir()
	remote := filepath.Join(base, "remote.git")
	local := filepath.Join(base, "local")
	if err := os.MkdirAll(local, 0o755); err != nil {
		t.Fatalf("mkdir local: %v", err)
	}
	if err := os.MkdirAll(remote, 0o755); err != nil {
		t.Fatalf("mkdir remote: %v", err)
	}
	if err := runGitCommand(remote, "init", "--bare"); err != nil {
		t.Fatalf("git init bare: %v", err)
	}
	if err := runGitCommand(local, "init"); err != nil {
		t.Fatalf("git init local: %v", err)
	}
	for key, value := range map[string]string{"user.name": "Gira Test", "user.email": "gira-test@example.invalid"} {
		if err := runGitCommand(local, "config", key, value); err != nil {
			t.Fatalf("git config %s: %v", key, err)
		}
	}
	if err := os.WriteFile(filepath.Join(local, "README.md"), []byte("test\n"), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}
	if err := runGitCommand(local, "add", "README.md"); err != nil {
		t.Fatalf("git add: %v", err)
	}
	if err := runGitCommand(local, "commit", "-m", "init"); err != nil {
		t.Fatalf("git commit: %v", err)
	}
	if err := runGitCommand(local, "checkout", "-b", "issue-126-work-command"); err != nil {
		t.Fatalf("git checkout: %v", err)
	}
	if err := runGitCommand(local, "remote", "add", "origin", remote); err != nil {
		t.Fatalf("git remote add: %v", err)
	}
	pinTestRemoteToGitHubURL(t, local, remote)
	if err := runGitCommand(local, "config", "remote.origin.push", "refs/heads/issue-126-work-command:refs/heads/integration"); err != nil {
		t.Fatalf("git config push mapping: %v", err)
	}
	t.Chdir(local)
	push, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, spoofGitHubOriginRunner{CommandRunner: ExecCommandRunner{}})
	if err != nil || push.Status != "applied" {
		t.Fatalf("explicit refspec push failed: push=%+v err=%v", push, err)
	}
	featureHead, err := exec.Command("git", "--git-dir", remote, "rev-parse", "refs/heads/issue-126-work-command").Output()
	if err != nil {
		t.Fatalf("feature branch was not pushed: %v", err)
	}
	localHead, err := exec.Command("git", "-C", local, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatalf("read local head: %v", err)
	}
	if strings.TrimSpace(string(featureHead)) != strings.TrimSpace(string(localHead)) {
		t.Fatalf("feature branch head %q != local head %q", strings.TrimSpace(string(featureHead)), strings.TrimSpace(string(localHead)))
	}
	if err := exec.Command("git", "--git-dir", remote, "rev-parse", "--verify", "--quiet", "refs/heads/integration").Run(); err == nil {
		t.Fatalf("configured remote push mapping unexpectedly updated integration branch")
	}
}

func TestOpenWorkPRApplyRejectsRemoteAdvanceAfterPushDuringDiscovery(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	repo := ParseRepoRefMust("StatPan/gira")
	issueCall := "gh api repos/StatPan/gira/issues/126"
	prCall := "gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 126 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20"
	runner := &workRunner{outputs: map[string][]byte{
		issueCall: []byte(`{"number":126,"title":"Work command","state":"open","labels":[{"name":"status:in-progress"}]}`),
		"gh api repos/StatPan/gira/issues/126/timeline --paginate": workTimelineEmpty(),
		prCall:                      []byte(`[]`),
		"git branch --show-current": []byte("issue-126-work-command\n"),
		"git rev-parse --verify refs/heads/issue-126-work-command":                                               []byte("abc123\n"),
		"git push --no-follow-tags https://github.com/StatPan/gira.git abc123:refs/heads/issue-126-work-command": nil,
		"git config --replace-all branch.issue-126-work-command.remote origin":                                   nil,
		"git config --replace-all branch.issue-126-work-command.merge refs/heads/issue-126-work-command":         nil,
		"git ls-remote --exit-code --heads origin refs/heads/issue-126-work-command":                             []byte("advanced999\trefs/heads/issue-126-work-command"),
	}}
	_, err := OpenWorkPR(repo, 126, false, false, runner)
	if err == nil || !strings.Contains(err.Error(), "no longer matches validated commit") {
		t.Fatalf("expected post-push remote advance rejection, got %v", err)
	}
	if !containsCall(runner.calls, "git push --no-follow-tags https://github.com/StatPan/gira.git abc123:refs/heads/issue-126-work-command") {
		t.Fatalf("expected fixture push before final remote verification: %v", runner.calls)
	}
	for _, call := range runner.calls {
		if strings.HasPrefix(call, "gh pr create ") || strings.Contains(call, "/labels") {
			t.Fatalf("remote advance during discovery must prevent PR create and label mutation: %v", runner.calls)
		}
	}
}

func TestOpenWorkPRApplyRejectsRecordedWorkBranchChangeBeforeBranchPublication(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
	}{
		{
			name: "removed",
			body: RenderTicketLifecycleBlock(TicketLifecycleState{BaseBranch: "main", BaseSource: "branch_policy.default", BranchPolicyMode: BranchPolicyModeGitHubFlow, Target: "default"}),
		},
		{
			name: "replaced",
			body: RenderTicketLifecycleBlock(TicketLifecycleState{BaseBranch: "main", BaseSource: "branch_policy.default", BranchPolicyMode: BranchPolicyModeGitHubFlow, Target: "default", WorkBranch: "other-branch"}),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			t.Chdir(t.TempDir())
			repo := ParseRepoRefMust("StatPan/gira")
			initialBody := RenderTicketLifecycleBlock(TicketLifecycleState{BaseBranch: "main", BaseSource: "branch_policy.default", BranchPolicyMode: BranchPolicyModeGitHubFlow, Target: "default", WorkBranch: "issue-126-work-command"})
			initialIssue := []byte(`{"number":126,"title":"Work command","state":"open","body":` + strconv.Quote(initialBody) + `,"labels":[{"name":"status:in-progress"}]}`)
			changedIssue := []byte(`{"number":126,"title":"Work command","state":"open","body":` + strconv.Quote(tc.body) + `,"labels":[{"name":"status:in-progress"}]}`)
			issueCall := "gh api repos/StatPan/gira/issues/126"
			prCall := "gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 126 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20"
			runner := &workRunner{
				outputs: map[string][]byte{
					"gh api repos/StatPan/gira/issues/126/timeline --paginate": workTimelineEmpty(),
					prCall:                      []byte(`[]`),
					"git branch --show-current": []byte("issue-126-work-command\n"),
				},
				queues: map[string][][]byte{
					issueCall: {initialIssue, changedIssue},
				},
			}
			_, err := OpenWorkPR(repo, 126, false, false, runner)
			if err == nil || !strings.Contains(err.Error(), "before branch publication") {
				t.Fatalf("expected pre-publication recorded work branch rejection, got %v", err)
			}
			for _, call := range runner.calls {
				if strings.HasPrefix(call, "git push ") || strings.HasPrefix(call, "gh pr create ") || strings.Contains(call, "/labels") {
					t.Fatalf("recorded work branch change must prevent branch publication and PR create: %v", runner.calls)
				}
			}
		})
	}
}

func initRealPushTestRepositories(t *testing.T) (string, string) {
	t.Helper()
	base := t.TempDir()
	remote := filepath.Join(base, "remote.git")
	local := filepath.Join(base, "local")
	for _, dir := range []string{remote, local} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}
	if err := runGitCommand(remote, "init", "--bare"); err != nil {
		t.Fatalf("git init bare: %v", err)
	}
	if err := runGitCommand(local, "init"); err != nil {
		t.Fatalf("git init local: %v", err)
	}
	for key, value := range map[string]string{"user.name": "Gira Test", "user.email": "gira-test@example.invalid"} {
		if err := runGitCommand(local, "config", key, value); err != nil {
			t.Fatalf("git config %s: %v", key, err)
		}
	}
	if err := os.WriteFile(filepath.Join(local, "README.md"), []byte("test\n"), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}
	if err := runGitCommand(local, "add", "README.md"); err != nil {
		t.Fatalf("git add: %v", err)
	}
	if err := runGitCommand(local, "commit", "-m", "init"); err != nil {
		t.Fatalf("git commit: %v", err)
	}
	if err := runGitCommand(local, "checkout", "-b", "issue-126-work-command"); err != nil {
		t.Fatalf("git checkout: %v", err)
	}
	if err := runGitCommand(local, "remote", "add", "origin", remote); err != nil {
		t.Fatalf("git remote add: %v", err)
	}
	pinTestRemoteToGitHubURL(t, local, remote)
	return local, remote
}

func pinTestRemoteToGitHubURL(t *testing.T, local string, remote string) {
	t.Helper()
	githubURL := "https://github.com/StatPan/gira.git"
	if err := runGitCommand(local, "config", "remote.origin.url", githubURL); err != nil {
		t.Fatalf("set GitHub origin URL: %v", err)
	}
	if err := runGitCommand(local, "config", "url.file://"+remote+".insteadOf", githubURL); err != nil {
		t.Fatalf("configure local push rewrite: %v", err)
	}
}

func gitTestOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %s: %v", args, strings.TrimSpace(string(out)), err)
	}
	return strings.TrimSpace(string(out))
}

type advanceBeforePushRunner struct {
	local    string
	advanced bool
}

func (r *advanceBeforePushRunner) Run(name string, args ...string) ([]byte, error) {
	key := name + " " + strings.Join(args, " ")
	switch key {
	case "git remote get-url origin", "git remote get-url --push --all origin":
		return []byte("https://github.com/StatPan/gira.git\n"), nil
	case "git config --get-regexp " + workPRURLRewriteRulesQuery:
		return nil, fmt.Errorf("exit status 1")
	}
	if strings.HasPrefix(key, "git push ") && !r.advanced {
		r.advanced = true
		cmd := exec.Command("git", "-C", r.local, "commit", "--allow-empty", "-m", "concurrent branch advance")
		if out, err := cmd.CombinedOutput(); err != nil {
			return nil, fmt.Errorf("advance local branch: %s: %w", strings.TrimSpace(string(out)), err)
		}
	}
	return ExecCommandRunner{}.Run(name, args...)
}

func TestPrepareWorkPRBranchPushPinsValidatedCommitAgainstBranchAdvance(t *testing.T) {
	repo := ParseRepoRefMust("StatPan/gira")
	local, remote := initRealPushTestRepositories(t)
	t.Chdir(local)
	validatedHead := gitTestOutput(t, local, "rev-parse", "HEAD")
	runner := &advanceBeforePushRunner{local: local}
	_, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, runner)
	if err == nil || !strings.Contains(err.Error(), "changed during publication") {
		t.Fatalf("expected concurrent branch advance rejection, got %v", err)
	}
	if !runner.advanced {
		t.Fatalf("test runner did not advance branch before push")
	}
	remoteHead := gitTestOutput(t, "", "--git-dir", remote, "rev-parse", "refs/heads/issue-126-work-command")
	if remoteHead != validatedHead {
		t.Fatalf("remote head %q != validated commit %q", remoteHead, validatedHead)
	}
	if current := gitTestOutput(t, local, "rev-parse", "HEAD"); current == validatedHead {
		t.Fatalf("local branch did not advance during test")
	}
}

func TestPrepareWorkPRBranchPushDisablesFollowTagsConfig(t *testing.T) {
	repo := ParseRepoRefMust("StatPan/gira")
	local, remote := initRealPushTestRepositories(t)
	t.Chdir(local)
	if err := runGitCommand(local, "tag", "-a", "-m", "release tag", "v1"); err != nil {
		t.Fatalf("git tag: %v", err)
	}
	if err := runGitCommand(local, "config", "push.followTags", "true"); err != nil {
		t.Fatalf("git config push.followTags: %v", err)
	}
	push, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, spoofGitHubOriginRunner{CommandRunner: ExecCommandRunner{}})
	if err != nil || push.Status != "applied" {
		t.Fatalf("push failed: push=%+v err=%v", push, err)
	}
	refs := strings.Split(gitTestOutput(t, "", "--git-dir", remote, "for-each-ref", "--format=%(refname)"), "\n")
	if len(refs) != 1 || refs[0] != "refs/heads/issue-126-work-command" {
		t.Fatalf("push published unexpected refs: %v", refs)
	}
}

func TestBranchPolicyAndRemoteValidationRejectWildcardAndSuffixBaseMatches(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".gira", "config.yaml"), "repo: StatPan/gira\nbranch_policy:\n  mode: github-flow\n  default_base: main\n  release_branch_pattern: release/*\nprofiles:\n  default:\n    labels: []\n")
	t.Chdir(root)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	repo := ParseRepoRefMust("StatPan/gira")
	recorded := TicketLifecycleState{BaseBranch: "release/*", BaseSource: "explicit --base", BranchPolicyMode: BranchPolicyModeGitHubFlow, Target: "override"}
	issue := devStartIssue{Number: 126, Title: "Work command", Body: RenderTicketLifecycleBlock(recorded)}
	if _, err := resolveTicketPRBase(repo, issue, &workRunner{}); err == nil || !strings.Contains(err.Error(), "not allowed by repository branch policy") {
		t.Fatalf("PR resolution accepted literal wildcard base: %v", err)
	}
	runner := &workRunner{outputs: map[string][]byte{}}
	if err := validateRemoteBranchExists("origin", "release/*", runner); err == nil || !strings.Contains(err.Error(), "invalid base branch") {
		t.Fatalf("remote validation accepted wildcard base: %v", err)
	}
	if len(runner.calls) != 0 {
		t.Fatalf("wildcard base validation called remote: %v", runner.calls)
	}
	suffixRunner := &workRunner{outputs: map[string][]byte{
		"git ls-remote --exit-code --heads origin refs/heads/2.0": []byte("abc\trefs/heads/release/2.0"),
	}}
	if err := validateRemoteBranchExists("origin", "2.0", suffixRunner); err == nil || !strings.Contains(err.Error(), `base branch "2.0" does not exist`) {
		t.Fatalf("remote validation accepted suffix-only ref match: %v", err)
	}
	exactRunner := &workRunner{outputs: map[string][]byte{
		"git ls-remote --exit-code --heads origin refs/heads/release/2.0": []byte("abc\trefs/heads/release/2.0"),
	}}
	if err := validateRemoteBranchExists("origin", "release/2.0", exactRunner); err != nil {
		t.Fatalf("exact remote ref validation failed: %v", err)
	}
}

func realCommandExitError(t *testing.T, code int) error {
	t.Helper()
	_, err := exec.Command("sh", "-c", fmt.Sprintf("exit %d", code)).Output()
	if err == nil {
		t.Fatalf("exit %d command unexpectedly succeeded", code)
	}
	return err
}

func TestLSRemoteOperationalExitCodesAreNotTreatedAsMissingBranch(t *testing.T) {
	repo := ParseRepoRefMust("StatPan/gira")
	for _, code := range []int{20, 255} {
		t.Run(fmt.Sprintf("exit_%d", code), func(t *testing.T) {
			exitErr := realCommandExitError(t, code)
			if isGitRemoteBranchAbsentError(exitErr) {
				t.Fatalf("exit code %d was treated as missing branch", code)
			}
			baseRunner := &workRunner{
				outputs: map[string][]byte{},
				errs: map[string]error{
					"git ls-remote --exit-code --heads origin refs/heads/main": exitErr,
				},
			}
			if err := validateRemoteBranchExists("origin", "main", baseRunner); err == nil || !strings.Contains(err.Error(), "validate base branch") || strings.Contains(err.Error(), "does not exist") {
				t.Fatalf("validateRemoteBranchExists misclassified exit %d: %v", code, err)
			}
			liveRunner := &workRunner{
				outputs: map[string][]byte{
					"git branch --show-current":                                []byte("issue-126-work-command\n"),
					"git remote get-url origin":                                []byte("https://github.com/StatPan/gira.git\n"),
					"git remote get-url --push --all origin":                   []byte("https://github.com/StatPan/gira.git\n"),
					"git rev-parse --abbrev-ref --symbolic-full-name @{u}":     []byte("origin/issue-126-work-command\n"),
					"git rev-parse @{u}":                                       []byte("tracked111\n"),
					"git rev-list --left-right --count HEAD...@{u}":            []byte("0\t0\n"),
					"git rev-parse --verify refs/heads/issue-126-work-command": []byte("tracked111\n"),
					"git push --no-follow-tags https://github.com/StatPan/gira.git tracked111:refs/heads/issue-126-work-command": nil,
				},
				errs: map[string]error{
					"git ls-remote --exit-code --heads origin refs/heads/issue-126-work-command": exitErr,
				},
			}
			_, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, liveRunner)
			if err == nil || !strings.Contains(err.Error(), "verify live remote branch before PR create") {
				t.Fatalf("live lookup misclassified exit %d: %v", code, err)
			}
			for _, call := range liveRunner.calls {
				if strings.HasPrefix(call, "git push ") {
					t.Fatalf("operational exit %d must not push: %v", code, liveRunner.calls)
				}
			}
		})
	}
}

type switchDuringUpstreamRunner struct {
	*workRunner
	switched bool
}

func (r *switchDuringUpstreamRunner) Run(name string, args ...string) ([]byte, error) {
	key := name + " " + strings.Join(args, " ")
	if key == "git rev-parse --abbrev-ref --symbolic-full-name @{u}" {
		out, err := r.workRunner.Run(name, args...)
		if err == nil {
			r.switched = true
		}
		return out, err
	}
	if key == "git branch --show-current" && r.switched {
		return []byte("other-branch\n"), nil
	}
	return r.workRunner.Run(name, args...)
}

func TestPrepareWorkPRBranchPushRejectsCheckoutSwitchDuringUpstreamInspection(t *testing.T) {
	repo := ParseRepoRefMust("StatPan/gira")
	runner := &switchDuringUpstreamRunner{workRunner: &workRunner{outputs: map[string][]byte{
		"git branch --show-current":                                                  []byte("issue-126-work-command\n"),
		"git remote get-url origin":                                                  []byte("https://github.com/StatPan/gira.git\n"),
		"git remote get-url --push --all origin":                                     []byte("https://github.com/StatPan/gira.git\n"),
		"git rev-parse --abbrev-ref --symbolic-full-name @{u}":                       []byte("origin/issue-126-work-command\n"),
		"git rev-parse @{u}":                                                         []byte("tracked111\n"),
		"git rev-list --left-right --count HEAD...@{u}":                              []byte("1\t0\n"),
		"git ls-remote --exit-code --heads origin refs/heads/issue-126-work-command": []byte("tracked111\trefs/heads/issue-126-work-command"),
		"git rev-parse --verify refs/heads/issue-126-work-command":                   []byte("new999\n"),
		"git push --no-follow-tags https://github.com/StatPan/gira.git new999:refs/heads/issue-126-work-command": nil,
		"git config --replace-all branch.issue-126-work-command.remote origin":                                   nil,
		"git config --replace-all branch.issue-126-work-command.merge refs/heads/issue-126-work-command":         nil,
	}}}
	_, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, runner)
	if err == nil || !strings.Contains(err.Error(), "does not match validated branch") {
		t.Fatalf("expected checkout switch rejection, got %v", err)
	}
	for _, call := range runner.calls {
		if strings.HasPrefix(call, "git push ") {
			t.Fatalf("checkout switch during upstream inspection must not push: %v", runner.calls)
		}
	}
}

func TestRecordedTicketBaseRejectsReleaseOrHotfixTargetWithUnrelatedBase(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".gira", "config.yaml"), "repo: StatPan/gira\nbranch_policy:\n  mode: git-flow\n  default_target: dev\n  release_branch_pattern: release/*\n  hotfix_branch_pattern: hotfix/*\n  targets:\n    dev: develop\n    production: main\nprofiles:\n  default:\n    labels: []\n")
	t.Chdir(root)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	repo := ParseRepoRefMust("StatPan/gira")
	for _, tc := range []struct {
		state   TicketLifecycleState
		wantErr string
	}{
		{
			state:   TicketLifecycleState{BaseBranch: "main", BaseSource: "branch_policy.release", BranchPolicyMode: BranchPolicyModeGitFlow, Target: "release"},
			wantErr: "does not match branch policy release pattern",
		},
		{
			state:   TicketLifecycleState{BaseBranch: "main", BaseSource: "branch_policy.hotfix", BranchPolicyMode: BranchPolicyModeGitFlow, Target: "hotfix"},
			wantErr: "does not match branch policy hotfix pattern",
		},
		{
			state:   TicketLifecycleState{BaseBranch: "develop", BaseSource: "branch_policy.unknown", BranchPolicyMode: BranchPolicyModeGitFlow, Target: "unknown-target"},
			wantErr: "references unknown branch policy target",
		},
	} {
		issue := devStartIssue{Number: 126, Title: "Work command", Body: RenderTicketLifecycleBlock(tc.state)}
		if _, err := resolveTicketStartBase(repo, issue, "", &workRunner{}); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
			t.Fatalf("start accepted target/base mismatch %+v: err=%v", tc.state, err)
		}
		if _, err := resolveTicketPRBase(repo, issue, &workRunner{}); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
			t.Fatalf("PR resolution accepted target/base mismatch %+v: err=%v", tc.state, err)
		}
	}
	production := TicketLifecycleState{BaseBranch: "main", BaseSource: "branch_policy.production", BranchPolicyMode: BranchPolicyModeGitFlow, Target: "production"}
	issue := devStartIssue{Number: 126, Title: "Work command", Body: RenderTicketLifecycleBlock(production)}
	if _, err := resolveTicketPRBase(repo, issue, &workRunner{}); err != nil {
		t.Fatalf("valid production target rejected: %v", err)
	}
}

type singleBranchOpenPRRunner struct {
	gh *workRunner
}

func (r *singleBranchOpenPRRunner) Run(name string, args ...string) ([]byte, error) {
	key := name + " " + strings.Join(args, " ")
	if name == "git" {
		switch key {
		case "git remote get-url origin", "git remote get-url --push --all origin":
			return []byte("https://github.com/StatPan/gira.git\n"), nil
		case "git config --get-regexp " + workPRURLRewriteRulesQuery:
			return nil, fmt.Errorf("exit status 1")
		}
		return ExecCommandRunner{}.Run(name, args...)
	}
	return r.gh.Run(name, args...)
}

func TestOpenWorkPRApplyRejectsSingleBranchCloneWithoutTicketFetchMapping(t *testing.T) {
	base := t.TempDir()
	remote := filepath.Join(base, "remote.git")
	seed := filepath.Join(base, "seed")
	local := filepath.Join(base, "local")
	for _, dir := range []string{remote, seed} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}
	if err := runGitCommand(remote, "init", "--bare"); err != nil {
		t.Fatalf("git init bare: %v", err)
	}
	if err := runGitCommand(seed, "init"); err != nil {
		t.Fatalf("git init seed: %v", err)
	}
	for key, value := range map[string]string{"user.name": "Gira Test", "user.email": "gira-test@example.invalid"} {
		if err := runGitCommand(seed, "config", key, value); err != nil {
			t.Fatalf("seed git config: %v", err)
		}
	}
	if err := os.WriteFile(filepath.Join(seed, "README.md"), []byte("seed\n"), 0o644); err != nil {
		t.Fatalf("write seed file: %v", err)
	}
	if err := runGitCommand(seed, "add", "README.md"); err != nil {
		t.Fatalf("seed git add: %v", err)
	}
	if err := runGitCommand(seed, "commit", "-m", "seed"); err != nil {
		t.Fatalf("seed git commit: %v", err)
	}
	if err := runGitCommand(seed, "branch", "-M", "main"); err != nil {
		t.Fatalf("seed branch main: %v", err)
	}
	if err := runGitCommand(seed, "remote", "add", "origin", remote); err != nil {
		t.Fatalf("seed remote add: %v", err)
	}
	if err := runGitCommand(seed, "push", "-u", "origin", "main"); err != nil {
		t.Fatalf("seed push main: %v", err)
	}
	if out, err := exec.Command("git", "clone", "--single-branch", "--branch", "main", "file://"+remote, local).CombinedOutput(); err != nil {
		t.Fatalf("single-branch clone failed: %s: %v", strings.TrimSpace(string(out)), err)
	}
	pinTestRemoteToGitHubURL(t, local, remote)
	for key, value := range map[string]string{"user.name": "Gira Test", "user.email": "gira-test@example.invalid"} {
		if err := runGitCommand(local, "config", key, value); err != nil {
			t.Fatalf("local git config: %v", err)
		}
	}
	if err := runGitCommand(local, "checkout", "--no-track", "-b", "issue-126-work-command"); err != nil {
		t.Fatalf("local checkout ticket branch: %v", err)
	}
	if err := os.WriteFile(filepath.Join(local, "work.txt"), []byte("ticket work\n"), 0o644); err != nil {
		t.Fatalf("write ticket file: %v", err)
	}
	if err := runGitCommand(local, "add", "work.txt"); err != nil {
		t.Fatalf("local git add: %v", err)
	}
	if err := runGitCommand(local, "commit", "-m", "ticket work"); err != nil {
		t.Fatalf("local git commit: %v", err)
	}
	t.Chdir(local)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	issueCall := "gh api repos/StatPan/gira/issues/126"
	prListCall := "gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 126 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20"
	timelineCall := "gh api repos/StatPan/gira/issues/126/timeline --paginate"
	ticketHead := gitTestOutput(t, local, "rev-parse", "refs/heads/issue-126-work-command")
	ghRunner := &workRunner{
		outputs: map[string][]byte{
			issueCall:                             []byte(`{"number":126,"title":"Work command","state":"open","labels":[{"name":"status:in-progress"}]}`),
			timelineCall:                          workTimelineEmpty(),
			"gh api repos/StatPan/gira/pulls/200": workRESTPullFixtureWithHeadSHA(200, "open", false, "issue-126-work-command", "main", ticketHead),
			prListCall:                            []byte(`[]`),
			"gh pr create --repo StatPan/gira --title feat: Work command --body Closes #126 --base main --head issue-126-work-command": []byte("https://github.com/StatPan/gira/pull/200\n"),
			"gh api repos/StatPan/gira/issues/126/labels/status:in-progress -X DELETE":                                                 nil,
			"gh api repos/StatPan/gira/issues/126/labels -X POST -f labels[]=status:in-review":                                         nil,
		},
		queues: map[string][][]byte{
			timelineCall: {workTimelineEmpty(), workTimelineEmpty(), workTimelinePR(200)},
			prListCall: {
				[]byte(`[]`),
				[]byte(`[]`),
				[]byte(`[{"number":200,"title":"feat: Work command","body":"Closes #126","state":"OPEN","url":"https://github.com/StatPan/gira/pull/200","reviewDecision":"","isDraft":false,"mergeStateStatus":"CLEAN","headRefName":"issue-126-work-command","baseRefName":"main","headRefOid":"head220","statusCheckRollup":[]}]`),
			},
		},
	}
	_, err := OpenWorkPR(ParseRepoRefMust("StatPan/gira"), 126, false, false, &singleBranchOpenPRRunner{gh: ghRunner})
	if err == nil || !strings.Contains(err.Error(), "fetch refspec does not map branch") {
		t.Fatalf("single-branch clone without ticket fetch mapping was accepted: %v", err)
	}
	if err := exec.Command("git", "--git-dir", remote, "rev-parse", "--verify", "--quiet", "refs/heads/issue-126-work-command").Run(); err == nil {
		t.Fatalf("single-branch clone rejection unexpectedly published remote branch")
	}
	for _, call := range ghRunner.calls {
		if strings.HasPrefix(call, "gh pr create ") || strings.Contains(call, "/labels") {
			t.Fatalf("fetch mapping rejection must not create PR or mutate labels: %v", ghRunner.calls)
		}
	}
}

func postCreateOpenPRFixtureRunner(t *testing.T, openIssue, freshIssue []byte, freshPRNumber int, freshHeadRef string, freshHeadSHA string) *workRunner {
	t.Helper()
	issueCall := "gh api repos/StatPan/gira/issues/126"
	prCall := "gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 126 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20"
	timelineCall := "gh api repos/StatPan/gira/issues/126/timeline --paginate"
	openPR := []byte(fmt.Sprintf(`[{"number":%d,"title":"feat: Work command","body":"Closes #126","state":"OPEN","url":"https://github.com/StatPan/gira/pull/%d","reviewDecision":"","isDraft":false,"mergeStateStatus":"CLEAN","headRefName":%q,"baseRefName":"main","headRefOid":%q,"statusCheckRollup":[]}]`, freshPRNumber, freshPRNumber, freshHeadRef, freshHeadSHA))
	return &workRunner{
		outputs: map[string][]byte{
			issueCall:    openIssue,
			timelineCall: workTimelineEmpty(),
			fmt.Sprintf("gh api repos/StatPan/gira/pulls/%d", freshPRNumber): workRESTPullFixtureWithHeadSHA(freshPRNumber, "open", false, freshHeadRef, "main", freshHeadSHA),
			prCall:                      []byte(`[]`),
			"git branch --show-current": []byte("issue-126-work-command\n"),
			"git rev-parse --abbrev-ref --symbolic-full-name @{u}":                       []byte("origin/issue-126-work-command\n"),
			"git rev-list --left-right --count HEAD...@{u}":                              []byte("0\t0\n"),
			"git ls-remote --exit-code --heads origin refs/heads/issue-126-work-command": []byte("abc123\trefs/heads/issue-126-work-command"),
			"git rev-parse @{u}": []byte("abc123\n"),
			"git rev-parse --verify refs/heads/issue-126-work-command":                                                                 []byte("abc123\n"),
			"gh pr create --repo StatPan/gira --title feat: Work command --body Closes #126 --base main --head issue-126-work-command": []byte("https://github.com/StatPan/gira/pull/200\n"),
		},
		queues: map[string][][]byte{
			timelineCall: {workTimelineEmpty(), workTimelineEmpty(), workTimelinePR(freshPRNumber)},
			prCall:       {[]byte(`[]`), []byte(`[]`), openPR},
			issueCall:    {openIssue, openIssue, openIssue, openIssue, freshIssue},
		},
	}
}

func TestOpenWorkPRApplyRejectsPostCreateProviderDriftBeforeStatusMutation(t *testing.T) {
	for _, tc := range []struct {
		name          string
		freshPRNumber int
		freshHeadRef  string
		freshHeadSHA  string
		wantErr       string
	}{
		{name: "head SHA drift", freshPRNumber: 200, freshHeadRef: "issue-126-work-command", freshHeadSHA: "drifted999", wantErr: "does not match published branch"},
		{name: "head branch drift", freshPRNumber: 200, freshHeadRef: "other-branch", freshHeadSHA: "abc123", wantErr: "does not match published branch"},
		{name: "PR number drift", freshPRNumber: 201, freshHeadRef: "issue-126-work-command", freshHeadSHA: "abc123", wantErr: "provider revalidation returned PR #201"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			t.Chdir(t.TempDir())
			issue := []byte(`{"number":126,"title":"Work command","state":"open","labels":[{"name":"status:in-progress"}]}`)
			runner := postCreateOpenPRFixtureRunner(t, issue, issue, tc.freshPRNumber, tc.freshHeadRef, tc.freshHeadSHA)
			_, err := OpenWorkPR(ParseRepoRefMust("StatPan/gira"), 126, false, false, runner)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected post-create provider drift rejection %q, got %v", tc.wantErr, err)
			}
			for _, call := range runner.calls {
				if strings.Contains(call, "/labels") {
					t.Fatalf("provider drift must prevent issue status mutation: %v", runner.calls)
				}
			}
		})
	}
}

func TestOpenWorkPRApplyRejectsPostCreateRecordedWorkBranchChange(t *testing.T) {
	allowedBody := RenderTicketLifecycleBlock(TicketLifecycleState{BaseBranch: "main", BaseSource: "branch_policy.default", BranchPolicyMode: BranchPolicyModeGitHubFlow, Target: "default", WorkBranch: "issue-126-work-command"})
	for _, tc := range []struct {
		name      string
		freshBody string
	}{
		{name: "replacement", freshBody: RenderTicketLifecycleBlock(TicketLifecycleState{BaseBranch: "main", BaseSource: "branch_policy.default", BranchPolicyMode: BranchPolicyModeGitHubFlow, Target: "default", WorkBranch: "other-branch"})},
		{name: "removal", freshBody: RenderTicketLifecycleBlock(TicketLifecycleState{BaseBranch: "main", BaseSource: "branch_policy.default", BranchPolicyMode: BranchPolicyModeGitHubFlow, Target: "default"})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			t.Chdir(t.TempDir())
			openIssue := []byte(`{"number":126,"title":"Work command","state":"open","body":` + strconv.Quote(allowedBody) + `,"labels":[{"name":"status:in-progress"}]}`)
			freshIssue := []byte(`{"number":126,"title":"Work command","state":"open","body":` + strconv.Quote(tc.freshBody) + `,"labels":[{"name":"status:in-progress"}]}`)
			runner := postCreateOpenPRFixtureRunner(t, openIssue, freshIssue, 200, "issue-126-work-command", "abc123")
			_, err := OpenWorkPR(ParseRepoRefMust("StatPan/gira"), 126, false, false, runner)
			if err == nil || !strings.Contains(err.Error(), "recorded work branch changed") {
				t.Fatalf("expected post-create work branch change rejection, got %v", err)
			}
			created := false
			for _, call := range runner.calls {
				if strings.HasPrefix(call, "gh pr create ") {
					created = true
				}
				if strings.Contains(call, "/labels") {
					t.Fatalf("work branch change must prevent issue status mutation: %v", runner.calls)
				}
			}
			if !created {
				t.Fatalf("post-create work branch fixture did not reach PR create: %v", runner.calls)
			}
		})
	}
}

func TestPrepareWorkPRBranchPushPreservesAppliedDetailsWhenTrackingRefUpdateFails(t *testing.T) {
	repo := ParseRepoRefMust("StatPan/gira")
	runner := &workRunner{
		outputs: map[string][]byte{
			"git branch --show-current":                                []byte("issue-126-work-command\n"),
			"git remote get-url origin":                                []byte("https://github.com/StatPan/gira.git\n"),
			"git remote get-url --push --all origin":                   []byte("https://github.com/StatPan/gira.git\n"),
			"git rev-parse --verify refs/heads/issue-126-work-command": []byte("abc123\n"),
			"git push --no-follow-tags https://github.com/StatPan/gira.git abc123:refs/heads/issue-126-work-command": nil,
		},
		errs: map[string]error{
			"git rev-parse --abbrev-ref --symbolic-full-name @{u}":                                                                 errors.New("fatal: no upstream configured"),
			"git update-ref --no-deref refs/remotes/origin/issue-126-work-command abc123 0000000000000000000000000000000000000000": errors.New("update-ref failed"),
		},
	}
	push, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, runner)
	if err == nil || !strings.Contains(err.Error(), "reconcile remote-tracking ref") {
		t.Fatalf("expected tracking ref update error, got %v", err)
	}
	if push.Status != "applied" || push.Branch != "issue-126-work-command" || push.Commit != "abc123" {
		t.Fatalf("applied push details were lost after tracking ref update failure: %+v", push)
	}
}

func TestPrepareWorkPRBranchPushReconcilesTrackingRefForRetryAfterPublication(t *testing.T) {
	for _, existingUpstream := range []bool{false, true} {
		t.Run(fmt.Sprintf("existingUpstream=%t", existingUpstream), func(t *testing.T) {
			repo := ParseRepoRefMust("StatPan/gira")
			local, remote := initRealPushTestRepositories(t)
			t.Chdir(local)
			ticketBranch := "issue-126-work-command"
			if existingUpstream {
				oldHead := gitTestOutput(t, local, "rev-parse", "HEAD")
				if err := runGitCommand(local, "push", remote, "HEAD:refs/heads/"+ticketBranch); err != nil {
					t.Fatalf("seed remote ticket branch: %v", err)
				}
				if err := runGitCommand(local, "config", "branch."+ticketBranch+".remote", "origin"); err != nil {
					t.Fatalf("configure upstream remote: %v", err)
				}
				if err := runGitCommand(local, "config", "branch."+ticketBranch+".merge", "refs/heads/"+ticketBranch); err != nil {
					t.Fatalf("configure upstream merge: %v", err)
				}
				if err := runGitCommand(local, "update-ref", "refs/remotes/origin/"+ticketBranch, oldHead); err != nil {
					t.Fatalf("seed local tracking ref: %v", err)
				}
				writeTestFile(t, filepath.Join(local, "advance.txt"), "advance\n")
				if err := runGitCommand(local, "add", "advance.txt"); err != nil {
					t.Fatalf("git add advance: %v", err)
				}
				if err := runGitCommand(local, "commit", "-m", "advance ticket branch"); err != nil {
					t.Fatalf("git commit advance: %v", err)
				}
			}
			runner := spoofGitHubOriginRunner{CommandRunner: ExecCommandRunner{}}
			first, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, runner)
			if err != nil || first.Status != "applied" {
				t.Fatalf("first publication failed: push=%+v err=%v", first, err)
			}
			localHead := gitTestOutput(t, local, "rev-parse", "refs/heads/"+ticketBranch)
			trackingHead := gitTestOutput(t, local, "rev-parse", "refs/remotes/origin/"+ticketBranch)
			if trackingHead != localHead || first.Commit != localHead {
				t.Fatalf("tracking ref %q != published head %q (result commit %q)", trackingHead, localHead, first.Commit)
			}
			remoteHead := gitTestOutput(t, "", "--git-dir", remote, "rev-parse", "refs/heads/"+ticketBranch)
			if remoteHead != localHead {
				t.Fatalf("remote head %q != local head %q", remoteHead, localHead)
			}
			second, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, runner)
			if err != nil || second.Status != "skipped" || second.Commit != localHead {
				t.Fatalf("retry after publication was not recognized as current: push=%+v err=%v", second, err)
			}
		})
	}
}

func TestOpenWorkPRApplyPreservesAppliedPushDetailsOnTrackingRefFailure(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	repo := ParseRepoRefMust("StatPan/gira")
	prListCall := "gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 126 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20"
	runner := &workRunner{
		outputs: map[string][]byte{
			"gh api repos/StatPan/gira/issues/126":                     []byte(`{"number":126,"title":"Work command","state":"open","labels":[{"name":"status:in-progress"}]}`),
			"gh api repos/StatPan/gira/issues/126/timeline --paginate": workTimelineEmpty(),
			prListCall:                  []byte(`[]`),
			"git branch --show-current": []byte("issue-126-work-command\n"),
			"git rev-parse --verify refs/heads/issue-126-work-command":                                               []byte("abc123\n"),
			"git push --no-follow-tags https://github.com/StatPan/gira.git abc123:refs/heads/issue-126-work-command": nil,
		},
		errs: map[string]error{
			"git rev-parse --abbrev-ref --symbolic-full-name @{u}":                                                                 fmt.Errorf("fatal: no upstream configured: exit status 128"),
			"git update-ref --no-deref refs/remotes/origin/issue-126-work-command abc123 0000000000000000000000000000000000000000": errors.New("update-ref failed"),
		},
	}
	result, err := OpenWorkPRWithOptions(repo, 126, WorkPROptions{}, runner)
	if err == nil || !strings.Contains(err.Error(), "reconcile remote-tracking ref") {
		t.Fatalf("expected tracking ref reconciliation error, got %v", err)
	}
	if result.Branch != "issue-126-work-command" || result.BranchPush != "applied" || result.PushRemote != "origin" || result.LocalGit == "" {
		t.Fatalf("OpenWorkPRWithOptions lost applied push details: %+v", result)
	}
}

func TestOpenWorkPRApplyExistingPRRejectsRecordedWorkBranchMismatch(t *testing.T) {
	for _, dryRun := range []bool{true, false} {
		t.Run(fmt.Sprintf("dryRun=%t", dryRun), func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			t.Chdir(t.TempDir())
			repo := ParseRepoRefMust("StatPan/gira")
			body := RenderTicketLifecycleBlock(TicketLifecycleState{WorkBranch: "other-branch"})
			issueJSON := []byte(`{"number":126,"title":"Work command","state":"open","body":` + strconv.Quote(body) + `,"labels":[{"name":"status:in-progress"}]}`)
			prListCall := "gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 126 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20"
			prJSON := []byte(`[{"number":202,"title":"feat: Work command","body":"Closes #126","state":"OPEN","url":"https://github.com/StatPan/gira/pull/202","reviewDecision":"","isDraft":false,"mergeStateStatus":"CLEAN","headRefName":"issue-126-work-command","baseRefName":"main","headRefOid":"head220","statusCheckRollup":[]}]`)
			runner := &workRunner{outputs: map[string][]byte{
				"gh api repos/StatPan/gira/issues/126":                     issueJSON,
				"gh api repos/StatPan/gira/issues/126/timeline --paginate": workTimelinePR(202),
				"gh api repos/StatPan/gira/pulls/202":                      workRESTPullFixture(202, "open", false, "issue-126-work-command", "main"),
				prListCall:                                                 prJSON,
			}}
			result, err := OpenWorkPRWithOptions(repo, 126, WorkPROptions{DryRun: dryRun}, runner)
			if err == nil || !strings.Contains(err.Error(), `linked PR branch "issue-126-work-command" does not match recorded work branch "other-branch"`) {
				t.Fatalf("recorded work branch mismatch was not rejected: result=%+v err=%v", result, err)
			}
			for _, call := range runner.calls {
				if strings.Contains(call, "/labels") || strings.HasPrefix(call, "gh pr create ") || strings.HasPrefix(call, "git push ") {
					t.Fatalf("work branch mismatch must prevent status mutation: %v", runner.calls)
				}
			}
		})
	}
}

func TestOpenWorkPRApplyExistingPRRejectsFreshRecordedWorkBranchChange(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	repo := ParseRepoRefMust("StatPan/gira")
	initialBody := RenderTicketLifecycleBlock(TicketLifecycleState{WorkBranch: "issue-126-work-command"})
	freshBody := RenderTicketLifecycleBlock(TicketLifecycleState{WorkBranch: "other-branch"})
	openIssue := []byte(`{"number":126,"title":"Work command","state":"open","body":` + strconv.Quote(initialBody) + `,"labels":[{"name":"status:in-progress"}]}`)
	freshIssue := []byte(`{"number":126,"title":"Work command","state":"open","body":` + strconv.Quote(freshBody) + `,"labels":[{"name":"status:in-progress"}]}`)
	issueCall := "gh api repos/StatPan/gira/issues/126"
	prListCall := "gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 126 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20"
	prJSON := []byte(`[{"number":202,"title":"feat: Work command","body":"Closes #126","state":"OPEN","url":"https://github.com/StatPan/gira/pull/202","reviewDecision":"","isDraft":false,"mergeStateStatus":"CLEAN","headRefName":"issue-126-work-command","baseRefName":"main","headRefOid":"head220","statusCheckRollup":[]}]`)
	runner := &workRunner{
		outputs: map[string][]byte{
			"gh api repos/StatPan/gira/issues/126/timeline --paginate": workTimelinePR(202),
			"gh api repos/StatPan/gira/pulls/202":                      workRESTPullFixture(202, "open", false, "issue-126-work-command", "main"),
			prListCall:                                                 prJSON,
		},
		queues: map[string][][]byte{
			issueCall: {openIssue, freshIssue},
		},
	}
	result, err := OpenWorkPRWithOptions(repo, 126, WorkPROptions{}, runner)
	if err == nil || !strings.Contains(err.Error(), `recorded work branch changed from "issue-126-work-command" to "other-branch"`) {
		t.Fatalf("fresh recorded work branch change was not rejected: result=%+v err=%v", result, err)
	}
	for _, call := range runner.calls {
		if strings.Contains(call, "/labels") || strings.HasPrefix(call, "gh pr create ") || strings.HasPrefix(call, "git push ") {
			t.Fatalf("fresh work branch change must prevent status mutation: %v", runner.calls)
		}
	}
}

type spoofGitHubRemoteRunner struct {
	CommandRunner
	origin       string
	rewriteRules string
}

func (r spoofGitHubRemoteRunner) Run(name string, args ...string) ([]byte, error) {
	key := name + " " + strings.Join(args, " ")
	if key == "git remote get-url origin" || key == "git remote get-url --push --all origin" {
		return []byte(strings.TrimSpace(r.origin) + "\n"), nil
	}
	if key == "git config --get-regexp "+workPRURLRewriteRulesQuery {
		if strings.TrimSpace(r.rewriteRules) == "" {
			return nil, fmt.Errorf("exit status 1")
		}
		return []byte(r.rewriteRules), nil
	}
	return r.CommandRunner.Run(name, args...)
}

func setupLocalTicketBranchForRealPush(t *testing.T) (string, string) {
	t.Helper()
	local := t.TempDir()
	if err := runGitCommand(local, "init"); err != nil {
		t.Fatalf("git init local: %v", err)
	}
	for key, value := range map[string]string{"user.name": "Gira Test", "user.email": "gira-test@example.invalid"} {
		if err := runGitCommand(local, "config", key, value); err != nil {
			t.Fatalf("git config %s: %v", key, err)
		}
	}
	if err := os.WriteFile(filepath.Join(local, "README.md"), []byte("test\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	if err := runGitCommand(local, "add", "README.md"); err != nil {
		t.Fatalf("git add README: %v", err)
	}
	if err := runGitCommand(local, "commit", "-m", "init"); err != nil {
		t.Fatalf("git commit init: %v", err)
	}
	if err := runGitCommand(local, "checkout", "-b", "issue-126-work-command"); err != nil {
		t.Fatalf("git checkout ticket branch: %v", err)
	}
	return local, "issue-126-work-command"
}

func TestPrepareWorkPRBranchPushUsesRawConfiguredURLAgainstChainedRewrite(t *testing.T) {
	repo := ParseRepoRefMust("Example/service")
	base := t.TempDir()
	targetRoot := filepath.Join(base, "target")
	otherRoot := filepath.Join(base, "other")
	if err := os.MkdirAll(targetRoot, 0o755); err != nil {
		t.Fatalf("mkdir target root: %v", err)
	}
	if err := os.MkdirAll(otherRoot, 0o755); err != nil {
		t.Fatalf("mkdir other root: %v", err)
	}
	targetRemote := filepath.Join(targetRoot, "service.git")
	otherRemote := filepath.Join(otherRoot, "service.git")
	for _, dir := range []string{targetRemote, otherRemote} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir bare repo %s: %v", dir, err)
		}
	}
	if err := runGitCommand(targetRemote, "init", "--bare"); err != nil {
		t.Fatalf("git init target bare: %v", err)
	}
	if err := runGitCommand(otherRemote, "init", "--bare"); err != nil {
		t.Fatalf("git init other bare: %v", err)
	}
	local, branch := setupLocalTicketBranchForRealPush(t)
	if err := runGitCommand(local, "remote", "add", "origin", "example:service.git"); err != nil {
		t.Fatalf("git remote add raw origin: %v", err)
	}
	targetURL := "file://" + filepath.ToSlash(targetRoot) + "/"
	otherURL := "file://" + filepath.ToSlash(otherRoot) + "/"
	if err := runGitCommand(local, "config", "url."+targetURL+".insteadOf", "example:"); err != nil {
		t.Fatalf("configure raw-to-target rewrite: %v", err)
	}
	if err := runGitCommand(local, "config", "url."+otherURL+".insteadOf", "https://github.com/Example/"); err != nil {
		t.Fatalf("configure target-to-other rewrite: %v", err)
	}
	t.Chdir(local)
	localHead := gitTestOutput(t, local, "rev-parse", "refs/heads/"+branch)
	runner := spoofGitHubRemoteRunner{CommandRunner: ExecCommandRunner{}, origin: "https://github.com/Example/service.git", rewriteRules: "url.https://github.com/Example/.insteadof example:\n"}
	push, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, runner)
	if err != nil || push.Status != "applied" {
		t.Fatalf("raw configured URL push failed: push=%+v err=%v", push, err)
	}
	targetHead := gitTestOutput(t, "", "--git-dir", targetRemote, "rev-parse", "refs/heads/"+branch)
	if targetHead != localHead {
		t.Fatalf("target remote head %q != local head %q", targetHead, localHead)
	}
	if err := exec.Command("git", "--git-dir", otherRemote, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch).Run(); err == nil {
		t.Fatalf("chained rewrite redirected publication to the other repository")
	}
}

func TestPrepareWorkPRBranchPushRejectsPushDestinationNamingConfiguredRemote(t *testing.T) {
	repo := ParseRepoRefMust("Org/a")
	for _, dryRun := range []bool{true, false} {
		t.Run(fmt.Sprintf("dryRun=%t", dryRun), func(t *testing.T) {
			local, _ := setupLocalTicketBranchForRealPush(t)
			if err := runGitCommand(local, "config", "url.https://github.com/Org/a.git.insteadOf", "alias24"); err != nil {
				t.Fatalf("configure origin rewrite: %v", err)
			}
			if err := runGitCommand(local, "remote", "add", "origin", "alias24"); err != nil {
				t.Fatalf("git remote add origin: %v", err)
			}
			if err := runGitCommand(local, "remote", "add", "alias24", "https://github.com/Org/b.git"); err != nil {
				t.Fatalf("git remote add conflicting remote: %v", err)
			}
			t.Chdir(local)
			runner := &forbidPushRunner{CommandRunner: ExecCommandRunner{}}
			_, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", dryRun, runner)
			if err == nil || !strings.Contains(err.Error(), "matches configured remote name") {
				t.Fatalf("ambiguous push destination was not rejected: %v", err)
			}
			if runner.pushed {
				t.Fatalf("ambiguous push destination reached git push")
			}
		})
	}
}

func TestPrepareWorkPRBranchPushRejectsPushInsteadOfRedirect(t *testing.T) {
	repo := ParseRepoRefMust("StatPan/gira")
	local, _ := setupLocalTicketBranchForRealPush(t)
	if err := runGitCommand(local, "remote", "add", "origin", "https://github.com/StatPan/gira.git"); err != nil {
		t.Fatalf("git remote add origin: %v", err)
	}
	if err := runGitCommand(local, "config", "url.https://github.com/Other/repo.git.pushInsteadOf", "https://github.com/StatPan/gira.git"); err != nil {
		t.Fatalf("configure pushInsteadOf redirect: %v", err)
	}
	t.Chdir(local)
	_, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, ExecCommandRunner{})
	if err == nil || !strings.Contains(err.Error(), "cannot push ticket branch from local origin push URL") {
		t.Fatalf("pushInsteadOf redirect was not rejected: %v", err)
	}
}

type advanceTrackingRefRunner struct {
	CommandRunner
	ref           string
	concurrentSHA string
	advanced      bool
}

func (r *advanceTrackingRefRunner) Run(name string, args ...string) ([]byte, error) {
	if name == "git" && len(args) >= 3 && args[0] == "update-ref" {
		refIndex := 1
		if args[1] == "--no-deref" {
			refIndex = 2
		}
		if refIndex < len(args) && args[refIndex] == r.ref && !r.advanced {
			r.advanced = true
			if _, err := r.CommandRunner.Run("git", "update-ref", r.ref, r.concurrentSHA); err != nil {
				return nil, err
			}
		}
	}
	return r.CommandRunner.Run(name, args...)
}

func TestPrepareWorkPRBranchPushGuardsTrackingRefAgainstConcurrentAdvance(t *testing.T) {
	repo := ParseRepoRefMust("StatPan/gira")
	local, remote := initRealPushTestRepositories(t)
	t.Chdir(local)
	branch := "issue-126-work-command"
	ref := "refs/remotes/origin/" + branch
	oldHead := gitTestOutput(t, local, "rev-parse", "HEAD")
	if err := runGitCommand(local, "push", remote, "HEAD:refs/heads/"+branch); err != nil {
		t.Fatalf("seed remote branch: %v", err)
	}
	if err := runGitCommand(local, "config", "branch."+branch+".remote", "origin"); err != nil {
		t.Fatalf("configure upstream remote: %v", err)
	}
	if err := runGitCommand(local, "config", "branch."+branch+".merge", "refs/heads/"+branch); err != nil {
		t.Fatalf("configure upstream merge: %v", err)
	}
	if err := runGitCommand(local, "update-ref", ref, oldHead); err != nil {
		t.Fatalf("seed tracking ref: %v", err)
	}
	if err := os.WriteFile(filepath.Join(local, "advance.txt"), []byte("advance\n"), 0o644); err != nil {
		t.Fatalf("write advance file: %v", err)
	}
	if err := runGitCommand(local, "add", "advance.txt"); err != nil {
		t.Fatalf("git add advance: %v", err)
	}
	if err := runGitCommand(local, "commit", "-m", "advance ticket branch"); err != nil {
		t.Fatalf("git commit advance: %v", err)
	}
	newHead := gitTestOutput(t, local, "rev-parse", "HEAD")
	tree := gitTestOutput(t, local, "rev-parse", "HEAD^{tree}")
	concurrentSHA := gitTestOutput(t, local, "commit-tree", tree, "-p", newHead, "-m", "concurrent remote advance")
	wrapper := &advanceTrackingRefRunner{CommandRunner: ExecCommandRunner{}, ref: ref, concurrentSHA: concurrentSHA}
	runner := spoofGitHubOriginRunner{CommandRunner: wrapper}
	push, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, runner)
	if err == nil || !strings.Contains(err.Error(), "reconcile remote-tracking ref") {
		t.Fatalf("concurrent tracking advance was not rejected: push=%+v err=%v", push, err)
	}
	if !wrapper.advanced {
		t.Fatalf("test runner did not advance tracking ref before update")
	}
	if tracking := gitTestOutput(t, local, "rev-parse", ref); tracking != concurrentSHA {
		t.Fatalf("tracking ref %q was overwritten; want concurrent commit %q", tracking, concurrentSHA)
	}
	if remoteHead := gitTestOutput(t, "", "--git-dir", remote, "rev-parse", "refs/heads/"+branch); remoteHead != newHead {
		t.Fatalf("remote head %q != published local head %q", remoteHead, newHead)
	}
}

type failTrackingUpdateRunner struct {
	CommandRunner
	ref    string
	oldSHA string
	failed bool
}

func (r *failTrackingUpdateRunner) Run(name string, args ...string) ([]byte, error) {
	if name == "git" && len(args) >= 3 && args[0] == "update-ref" {
		refIndex := 1
		if args[1] == "--no-deref" {
			refIndex = 2
		}
		if refIndex < len(args) && args[refIndex] == r.ref {
			r.failed = true
			if r.oldSHA != "" {
				_ = exec.Command("git", "update-ref", r.ref, r.oldSHA).Run()
			}
			return nil, errors.New("tracking ref update failed")
		}
	}
	return r.CommandRunner.Run(name, args...)
}

func TestPrepareWorkPRBranchPushRetryReconcilesStaleUpstreamTrackingRef(t *testing.T) {
	repo := ParseRepoRefMust("StatPan/gira")
	local, remote := initRealPushTestRepositories(t)
	t.Chdir(local)
	branch := "issue-126-work-command"
	ref := "refs/remotes/origin/" + branch
	oldHead := gitTestOutput(t, local, "rev-parse", "HEAD")
	if err := runGitCommand(local, "push", remote, "HEAD:refs/heads/"+branch); err != nil {
		t.Fatalf("seed remote branch: %v", err)
	}
	for key, value := range map[string]string{
		"branch." + branch + ".remote": "origin",
		"branch." + branch + ".merge":  "refs/heads/" + branch,
	} {
		if err := runGitCommand(local, "config", key, value); err != nil {
			t.Fatalf("configure %s: %v", key, err)
		}
	}
	if err := runGitCommand(local, "update-ref", ref, oldHead); err != nil {
		t.Fatalf("seed tracking ref: %v", err)
	}
	if err := os.WriteFile(filepath.Join(local, "advance.txt"), []byte("advance\n"), 0o644); err != nil {
		t.Fatalf("write advance file: %v", err)
	}
	if err := runGitCommand(local, "add", "advance.txt"); err != nil {
		t.Fatalf("git add advance: %v", err)
	}
	if err := runGitCommand(local, "commit", "-m", "advance ticket branch"); err != nil {
		t.Fatalf("git commit advance: %v", err)
	}
	newHead := gitTestOutput(t, local, "rev-parse", "HEAD")
	failing := &failTrackingUpdateRunner{CommandRunner: ExecCommandRunner{}, ref: ref, oldSHA: oldHead}
	first, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, spoofGitHubOriginRunner{CommandRunner: failing})
	if err == nil || !failing.failed || first.Status != "applied" {
		t.Fatalf("first publication should fail at tracking update after push: push=%+v err=%v", first, err)
	}
	if tracking := gitTestOutput(t, local, "rev-parse", ref); tracking != oldHead {
		t.Fatalf("tracking ref %q changed despite failed update; want %q", tracking, oldHead)
	}
	second, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, spoofGitHubOriginRunner{CommandRunner: ExecCommandRunner{}})
	if err != nil || second.Status != "skipped" || second.Commit != newHead {
		t.Fatalf("retry did not reconcile stale tracking ref: push=%+v err=%v", second, err)
	}
	if tracking := gitTestOutput(t, local, "rev-parse", ref); tracking != newHead {
		t.Fatalf("tracking ref %q was not reconciled to %q", tracking, newHead)
	}
}

func TestPrepareWorkPRBranchPushReconcilesNonstandardFetchRefspecTrackingRef(t *testing.T) {
	repo := ParseRepoRefMust("StatPan/gira")
	local, remote := initRealPushTestRepositories(t)
	t.Chdir(local)
	branch := "issue-126-work-command"
	if err := runGitCommand(local, "config", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/mirror/*"); err != nil {
		t.Fatalf("configure nonstandard fetch refspec: %v", err)
	}
	runner := spoofGitHubOriginRunner{CommandRunner: ExecCommandRunner{}}
	first, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, runner)
	if err != nil || first.Status != "applied" {
		t.Fatalf("first publication with nonstandard fetch refspec failed: push=%+v err=%v", first, err)
	}
	localHead := gitTestOutput(t, local, "rev-parse", "refs/heads/"+branch)
	mirrorRef := "refs/remotes/origin/mirror/" + branch
	if tracking := gitTestOutput(t, local, "rev-parse", mirrorRef); tracking != localHead {
		t.Fatalf("mirror tracking ref %q != published head %q", tracking, localHead)
	}
	if err := exec.Command("git", "-C", local, "rev-parse", "--verify", "--quiet", "refs/remotes/origin/"+branch).Run(); err == nil {
		t.Fatalf("unexpected plain tracking ref was written for nonstandard fetch refspec")
	}
	if remoteHead := gitTestOutput(t, "", "--git-dir", remote, "rev-parse", "refs/heads/"+branch); remoteHead != localHead {
		t.Fatalf("remote head %q != local head %q", remoteHead, localHead)
	}
	second, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, runner)
	if err != nil || second.Status != "skipped" || second.Commit != localHead {
		t.Fatalf("second publication with nonstandard fetch refspec was not skipped: push=%+v err=%v", second, err)
	}
}

func TestPrepareWorkPRBranchPushRejectsPositionalPushInsteadOfRedirectForExplicitPushURL(t *testing.T) {
	repo := ParseRepoRefMust("StatPan/gira")
	local, _ := setupLocalTicketBranchForRealPush(t)
	if err := runGitCommand(local, "remote", "add", "origin", "https://github.com/StatPan/gira.git"); err != nil {
		t.Fatalf("git remote add origin: %v", err)
	}
	if err := runGitCommand(local, "config", "remote.origin.pushurl", "https://github.com/StatPan/gira.git"); err != nil {
		t.Fatalf("configure explicit pushurl: %v", err)
	}
	if err := runGitCommand(local, "config", "url.https://github.com/Other/repo.git.pushInsteadOf", "https://github.com/StatPan/gira.git"); err != nil {
		t.Fatalf("configure pushInsteadOf redirect: %v", err)
	}
	t.Chdir(local)
	runner := &forbidPushRunner{CommandRunner: ExecCommandRunner{}}
	_, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, runner)
	if err == nil || !strings.Contains(err.Error(), "effective push URL") {
		t.Fatalf("explicit pushurl positional pushInsteadOf redirect was not rejected: %v", err)
	}
	if runner.pushed {
		t.Fatalf("pushInsteadOf redirect reached git push")
	}
}

type forbidPushRunner struct {
	CommandRunner
	pushed bool
}

func (r *forbidPushRunner) Run(name string, args ...string) ([]byte, error) {
	if name == "git" && len(args) > 0 && args[0] == "push" {
		r.pushed = true
		return nil, errors.New("unexpected push")
	}
	return r.CommandRunner.Run(name, args...)
}

func TestPrepareWorkPRBranchPushRejectsUnsupportedFetchMappings(t *testing.T) {
	repo := ParseRepoRefMust("StatPan/gira")
	branch := "issue-126-work-command"
	for _, tc := range []struct {
		name      string
		fetch     string
		wantError string
	}{
		{
			name:      "local branch destination",
			fetch:     "+refs/heads/*:refs/heads/*\n",
			wantError: "unsupported destination",
		},
		{
			name:      "tag destination",
			fetch:     "+refs/heads/*:refs/tags/*\n",
			wantError: "unsupported destination",
		},
		{
			name:      "excluded branch",
			fetch:     "+refs/heads/*:refs/remotes/origin/*\n^refs/heads/issue-*\n",
			wantError: "excludes branch",
		},
		{
			name:      "absent mapping",
			fetch:     "+refs/heads/main:refs/remotes/origin/main\n",
			wantError: "does not map branch",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := &workRunner{outputs: map[string][]byte{
				"git branch --show-current":                []byte(branch + "\n"),
				"git remote get-url origin":                []byte("https://github.com/StatPan/gira.git\n"),
				"git remote get-url --push --all origin":   []byte("https://github.com/StatPan/gira.git\n"),
				"git config --get-all remote.origin.fetch": []byte(tc.fetch),
			}}
			_, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, runner)
			if err == nil || !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("fetch mapping %q was not rejected: %v", tc.fetch, err)
			}
			for _, call := range runner.calls {
				if strings.HasPrefix(call, "git push ") {
					t.Fatalf("unsupported fetch mapping reached push: %v", runner.calls)
				}
			}
		})
	}
}

func TestPrepareWorkPRBranchPushPreservesUnicodeWhitespaceBranchIdentity(t *testing.T) {
	expectedBranch := "issue-126-work-command"
	actualBranch := expectedBranch + "\u00a0"
	url := []byte("https://github.com/Org/demo.git\n")
	runner := &workRunner{outputs: map[string][]byte{
		"git branch --show-current":                           []byte(actualBranch + "\n"),
		"git remote get-url origin":                           url,
		"git remote get-url --push --all origin":              url,
		"git rev-parse --verify refs/heads/" + expectedBranch: []byte("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n"),
		"git rev-parse --verify refs/heads/" + actualBranch:   []byte("bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\n"),
	}}
	push, err := prepareWorkPRBranchPush(ParseRepoRefMust("Org/demo"), devStartIssue{Number: 126, Title: "Work command"}, 126, "main", true, runner)
	if err != nil {
		t.Fatalf("prepareWorkPRBranchPush rejected valid Unicode whitespace branch: %v", err)
	}
	if push.Branch != actualBranch || push.Commit != "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb" {
		t.Fatalf("checkout branch %q plan=%+v", actualBranch, push)
	}
}

func TestOpenWorkPRDryRunPreservesUnicodeWhitespaceBranchIdentity(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	expectedBranch := "issue-126-work-command"
	actualBranch := expectedBranch + "\u00a0"
	runner := &workRunner{outputs: map[string][]byte{
		"gh api repos/StatPan/gira/issues/126":                     []byte(`{"number":126,"title":"Work command","state":"open","labels":[{"name":"status:in-progress"}]}`),
		"gh api repos/StatPan/gira/issues/126/timeline --paginate": workTimelineEmpty(),
		"gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 126 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20": []byte(`[]`),
		"git branch --show-current":                           []byte(actualBranch + "\n"),
		"git rev-parse --verify refs/heads/" + expectedBranch: []byte("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n"),
		"git rev-parse --verify refs/heads/" + actualBranch:   []byte("bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\n"),
	}, errs: map[string]error{
		"git rev-parse --abbrev-ref --symbolic-full-name @{u}": fmt.Errorf("fatal: no upstream configured: exit status 128"),
	}}
	result, err := OpenWorkPR(repo, 126, true, false, runner)
	if err != nil {
		t.Fatalf("OpenWorkPR dry-run rejected Unicode whitespace branch: %v", err)
	}
	if result.Branch != actualBranch || result.BranchPush != "planned" {
		t.Fatalf("OpenWorkPR selected branch %q push %q, want %q planned", result.Branch, result.BranchPush, actualBranch)
	}
}

func TestPrepareWorkPRBranchPushReplacesMultivaluedUpstreamMerge(t *testing.T) {
	repo := ParseRepoRefMust("StatPan/gira")
	local, remote := initRealPushTestRepositories(t)
	t.Chdir(local)
	branch := "issue-126-work-command"
	for _, ref := range []string{"refs/heads/old-one", "refs/heads/old-two"} {
		if err := runGitCommand(local, "config", "--add", "branch."+branch+".merge", ref); err != nil {
			t.Fatalf("configure multivalued branch merge: %v", err)
		}
	}
	push, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, spoofGitHubOriginRunner{CommandRunner: ExecCommandRunner{}})
	if err != nil || push.Status != "applied" {
		t.Fatalf("publication with multivalued upstream merge failed: push=%+v err=%v", push, err)
	}
	localHead := gitTestOutput(t, local, "rev-parse", "refs/heads/"+branch)
	remoteHead := gitTestOutput(t, "", "--git-dir", remote, "rev-parse", "refs/heads/"+branch)
	if remoteHead != localHead {
		t.Fatalf("remote head %q != local head %q", remoteHead, localHead)
	}
	if merge := strings.TrimSpace(gitTestOutput(t, local, "config", "--get-all", "branch."+branch+".merge")); merge != "refs/heads/"+branch {
		t.Fatalf("upstream merge config = %q, want single refs/heads/%s", merge, branch)
	}
}

func TestExactRemoteBranchHeadFromLSRemoteKeepsUnicodeWhitespaceRef(t *testing.T) {
	branch := "release/2027\u00a0Q1"
	output := []byte("abc123\trefs/heads/" + branch + "\n")
	if sha, ok := exactRemoteBranchHeadFromLSRemote(output, branch); !ok || sha != "abc123" {
		t.Fatalf("tab-delimited Unicode whitespace ref was not parsed: sha=%q ok=%v", sha, ok)
	}
}

func TestValidateGitBranchPushNameAcceptsGitCompatibleBranches(t *testing.T) {
	for _, branch := range []string{"release./stable", "release/2027\u00a0Q1"} {
		if err := validateGitBranchPushName(branch); err != nil {
			t.Fatalf("valid git branch %q was rejected: %v", branch, err)
		}
	}
	for _, branch := range []string{".hidden/foo", "foo.lock/bar", "foo/.bar", "release./", "foo./bar."} {
		if err := validateGitBranchPushName(branch); err == nil {
			t.Fatalf("invalid git branch %q was accepted", branch)
		}
	}
}

func TestPrepareWorkPRBranchPushRejectsSymbolicTrackingRef(t *testing.T) {
	repo := ParseRepoRefMust("StatPan/gira")
	branch := "issue-126-work-command"
	for _, dryRun := range []bool{true, false} {
		t.Run(fmt.Sprintf("dryRun=%t", dryRun), func(t *testing.T) {
			local, remote := initRealPushTestRepositories(t)
			t.Chdir(local)
			ref := "refs/remotes/origin/" + branch
			if err := runGitCommand(local, "branch", "main", "HEAD"); err != nil {
				t.Fatalf("create local main branch: %v", err)
			}
			mainHead := gitTestOutput(t, local, "rev-parse", "refs/heads/main")
			if err := runGitCommand(local, "symbolic-ref", ref, "refs/heads/main"); err != nil {
				t.Fatalf("create symbolic tracking ref: %v", err)
			}
			_, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", dryRun, spoofGitHubOriginRunner{CommandRunner: ExecCommandRunner{}})
			if err == nil || !strings.Contains(err.Error(), "symbolic") {
				t.Fatalf("symbolic tracking ref was not rejected: %v", err)
			}
			if current := gitTestOutput(t, local, "rev-parse", "refs/heads/main"); current != mainHead {
				t.Fatalf("local main branch moved from %q to %q through symbolic tracking ref", mainHead, current)
			}
			if err := exec.Command("git", "--git-dir", remote, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch).Run(); err == nil {
				t.Fatalf("symbolic tracking ref rejection unexpectedly pushed ticket branch")
			}
		})
	}
}

func TestPrepareWorkPRBranchPushReconcilesPartialWildcardFetchRefspec(t *testing.T) {
	repo := ParseRepoRefMust("StatPan/gira")
	local, remote := initRealPushTestRepositories(t)
	t.Chdir(local)
	branch := "issue-126-work-command"
	if err := runGitCommand(local, "config", "remote.origin.fetch", "+refs/heads/issue-*:refs/remotes/origin/tickets/*"); err != nil {
		t.Fatalf("configure partial wildcard fetch refspec: %v", err)
	}
	runner := spoofGitHubOriginRunner{CommandRunner: ExecCommandRunner{}}
	first, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, runner)
	if err != nil || first.Status != "applied" {
		t.Fatalf("partial wildcard fetch mapping publication failed: push=%+v err=%v", first, err)
	}
	localHead := gitTestOutput(t, local, "rev-parse", "refs/heads/"+branch)
	trackingRef := "refs/remotes/origin/tickets/126-work-command"
	if tracking := gitTestOutput(t, local, "rev-parse", trackingRef); tracking != localHead {
		t.Fatalf("partial wildcard tracking ref %q != published head %q", tracking, localHead)
	}
	if remoteHead := gitTestOutput(t, "", "--git-dir", remote, "rev-parse", "refs/heads/"+branch); remoteHead != localHead {
		t.Fatalf("remote head %q != local head %q", remoteHead, localHead)
	}
	second, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, runner)
	if err != nil || second.Status != "skipped" || second.Commit != localHead {
		t.Fatalf("partial wildcard fetch mapping retry was not skipped: push=%+v err=%v", second, err)
	}
}

func TestPrepareWorkPRBranchPushRecoversDivergentTrackingWhenLiveMatchesLocal(t *testing.T) {
	repo := ParseRepoRefMust("StatPan/gira")
	local, remote := initRealPushTestRepositories(t)
	t.Chdir(local)
	branch := "issue-126-work-command"
	ref := "refs/remotes/origin/" + branch
	localHead := gitTestOutput(t, local, "rev-parse", "HEAD")
	if err := runGitCommand(local, "push", remote, "HEAD:refs/heads/"+branch); err != nil {
		t.Fatalf("seed remote branch: %v", err)
	}
	for key, value := range map[string]string{
		"branch." + branch + ".remote": "origin",
		"branch." + branch + ".merge":  "refs/heads/" + branch,
	} {
		if err := runGitCommand(local, "config", key, value); err != nil {
			t.Fatalf("configure %s: %v", key, err)
		}
	}
	tree := gitTestOutput(t, local, "rev-parse", "HEAD^{tree}")
	divergent := gitTestOutput(t, local, "commit-tree", tree, "-p", localHead, "-m", "divergent tracking commit")
	if err := runGitCommand(local, "update-ref", ref, divergent); err != nil {
		t.Fatalf("seed divergent tracking ref: %v", err)
	}
	runner := spoofGitHubOriginRunner{CommandRunner: ExecCommandRunner{}}
	push, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, runner)
	if err != nil || push.Status != "skipped" || push.Commit != localHead {
		t.Fatalf("divergent tracking history with live match was not recovered: push=%+v err=%v", push, err)
	}
	if tracking := gitTestOutput(t, local, "rev-parse", ref); tracking != localHead {
		t.Fatalf("tracking ref %q was not reconciled to live local head %q", tracking, localHead)
	}
}

func TestPrepareWorkPRBranchPushNoPushRepairFailureReportsSkipped(t *testing.T) {
	repo := ParseRepoRefMust("StatPan/gira")
	local, remote := initRealPushTestRepositories(t)
	t.Chdir(local)
	branch := "issue-126-work-command"
	ref := "refs/remotes/origin/" + branch
	localHead := gitTestOutput(t, local, "rev-parse", "HEAD")
	if err := runGitCommand(local, "push", remote, "HEAD:refs/heads/"+branch); err != nil {
		t.Fatalf("seed remote branch: %v", err)
	}
	for key, value := range map[string]string{
		"branch." + branch + ".remote": "origin",
		"branch." + branch + ".merge":  "refs/heads/" + branch,
	} {
		if err := runGitCommand(local, "config", key, value); err != nil {
			t.Fatalf("configure %s: %v", key, err)
		}
	}
	tree := gitTestOutput(t, local, "rev-parse", "HEAD^{tree}")
	divergent := gitTestOutput(t, local, "commit-tree", tree, "-p", localHead, "-m", "divergent tracking commit")
	if err := runGitCommand(local, "update-ref", ref, divergent); err != nil {
		t.Fatalf("seed divergent tracking ref: %v", err)
	}
	failing := &failTrackingUpdateRunner{CommandRunner: ExecCommandRunner{}, ref: ref, oldSHA: divergent}
	push, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, spoofGitHubOriginRunner{CommandRunner: failing})
	if err == nil || !strings.Contains(err.Error(), "reconcile remote-tracking ref") {
		t.Fatalf("no-push tracking repair failure was not reported: push=%+v err=%v", push, err)
	}
	if push.Status != "skipped" || push.Commit != localHead {
		t.Fatalf("no-push tracking repair failure reported status %q commit %q, want skipped/%q", push.Status, push.Commit, localHead)
	}
	if tracking := gitTestOutput(t, local, "rev-parse", ref); tracking != divergent {
		t.Fatalf("failed no-push repair changed tracking ref %q", tracking)
	}
}

func TestPrepareWorkPRBranchPushPreservesAppliedEvidenceAfterLaterPushURLFailure(t *testing.T) {
	repo := ParseRepoRefMust("StatPan/gira")
	branch := "issue-126-work-command"
	sshURL := "git@github.com:StatPan/gira.git"
	httpsURL := "https://github.com/StatPan/gira.git"
	runner := &workRunner{
		outputs: map[string][]byte{
			"git branch --show-current":                                            []byte(branch + "\n"),
			"git remote get-url origin":                                            []byte(httpsURL + "\n"),
			"git remote get-url --push --all origin":                               []byte(sshURL + "\n" + httpsURL + "\n"),
			"git rev-parse --verify refs/heads/" + branch:                          []byte("abc123\n"),
			"git push --no-follow-tags " + sshURL + " abc123:refs/heads/" + branch: nil,
		},
		errs: map[string]error{
			"git rev-parse --abbrev-ref --symbolic-full-name @{u}":                   errors.New("fatal: no upstream configured"),
			"git push --no-follow-tags " + httpsURL + " abc123:refs/heads/" + branch: errors.New("second push URL failed"),
		},
	}
	push, err := prepareWorkPRBranchPush(repo, devStartIssue{Number: 126, Title: "Work command"}, 126, "main", false, runner)
	if err == nil || push.Status != "applied" || push.Commit != "abc123" || push.Branch != branch {
		t.Fatalf("later push URL failure lost earlier publication evidence: push=%+v err=%v", push, err)
	}
}

func TestBranchPolicyPreservesUnicodeWhitespaceBranchIdentity(t *testing.T) {
	base := "main\u00a0"
	policy, err := ResolveBranchPolicy(&BranchPolicyConfig{
		Mode:            BranchPolicyModeCustom,
		DefaultBase:     base,
		DevelopmentBase: base,
		ProductionBase:  base,
		DefaultTarget:   "default",
		Targets:         map[string]string{"default": base},
		PRBaseSource:    BranchPolicyPRBaseRecordedTicketBase,
		StartMode:       BranchStartModeAuto,
	}, "main")
	if err != nil {
		t.Fatalf("ResolveBranchPolicy rejected a Git-compatible branch name: %v", err)
	}
	if policy.DefaultBase != base || policy.Targets["default"] != base {
		t.Fatalf("branch policy changed Unicode whitespace identity: %+v", policy)
	}
	if !branchPolicyAllowsBase(policy, base) {
		t.Fatalf("branch policy rejected its configured branch %q", base)
	}
	if branchPolicyAllowsBase(policy, "main") {
		t.Fatalf("branch policy conflated %q with %q", base, "main")
	}
	if err := validateRecordedTicketBase(policy, TicketLifecycleState{BaseBranch: base}); err != nil {
		t.Fatalf("recorded base %q was rejected: %v", base, err)
	}
	if err := validateRecordedTicketBase(policy, TicketLifecycleState{BaseBranch: "main"}); err == nil {
		t.Fatalf("recorded base %q was accepted for policy branch %q", "main", base)
	}
	trimmedPolicy, err := ResolveBranchPolicy(&BranchPolicyConfig{
		Mode:          BranchPolicyModeCustom,
		DefaultBase:   "main",
		DefaultTarget: "default",
		Targets:       map[string]string{"default": "main"},
		PRBaseSource:  BranchPolicyPRBaseRecordedTicketBase,
		StartMode:     BranchStartModeAuto,
	}, "main")
	if err != nil {
		t.Fatalf("ResolveBranchPolicy rejected main: %v", err)
	}
	if err := validateRecordedTicketBase(trimmedPolicy, TicketLifecycleState{BaseBranch: base}); err == nil {
		t.Fatalf("recorded base %q was accepted for policy branch %q", base, "main")
	}
}
