package gira

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type finishPolicyTestRunner struct {
	outputs map[string][]byte
	errs    map[string]error
	calls   []string
}

func (r *finishPolicyTestRunner) Run(name string, args ...string) ([]byte, error) {
	key := name + " " + strings.Join(args, " ")
	r.calls = append(r.calls, key)
	if err, ok := r.errs[key]; ok {
		return nil, err
	}
	if output, ok := r.outputs[key]; ok {
		return output, nil
	}
	return nil, fmt.Errorf("unexpected call: %s", key)
}

func TestResolveFinishReviewPolicyUsesOnlyImmutablePRBase(t *testing.T) {
	const baseSHA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	remoteRequired := `repo: StatPan/gira
finish_review_policy: required
profiles:
  default:
    labels: []
`

	tests := []struct {
		name        string
		local       string
		baseMissing bool
		wantPolicy  string
		wantBlocker string
	}{
		{
			name:       "local none cannot weaken committed required",
			local:      "repo: StatPan/gira\nfinish_review_policy: none\nprofiles:\n  default:\n    labels: []\n",
			wantPolicy: FinishReviewPolicyRequired,
		},
		{
			name:       "candidate recorded opt-in cannot override committed required",
			local:      recordedPolicyYAML(),
			wantPolicy: FinishReviewPolicyRequired,
		},
		{
			name:        "local none cannot authorize missing committed policy",
			local:       "repo: StatPan/gira\nfinish_review_policy: none\nprofiles:\n  default:\n    labels: []\n",
			baseMissing: true,
			wantPolicy:  FinishReviewPolicyMissing,
			wantBlocker: "review_policy_not_configured",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			writeTestFile(t, filepath.Join(root, ".gira", "config.yaml"), tt.local)
			t.Chdir(root)
			yamlKey := "gh api repos/StatPan/gira/contents/.gira/config.yaml --method GET -f ref=" + baseSHA
			tomlKey := "gh api repos/StatPan/gira/contents/.gira/config.toml --method GET -f ref=" + baseSHA
			runner := &finishPolicyTestRunner{outputs: map[string][]byte{}, errs: map[string]error{}}
			if tt.baseMissing {
				runner.errs[yamlKey] = fmt.Errorf("HTTP 404: Not Found")
				runner.errs[tomlKey] = fmt.Errorf("HTTP 404: Not Found")
			} else {
				runner.outputs[yamlKey] = githubContentsFile(".gira/config.yaml", remoteRequired)
			}
			status := DevPRStatusResult{BaseSHA: baseSHA}
			policy := resolveFinishReviewPolicy(repo, status, runner)
			if policy.Value != tt.wantPolicy {
				t.Fatalf("policy=%q source=%q validation=%q, want %q", policy.Value, policy.Source, policy.ValidationError, tt.wantPolicy)
			}
			if policy.Source == "repo_config" || !strings.Contains(policy.Source, baseSHA) {
				t.Fatalf("policy source must identify exact immutable base: %+v", policy)
			}
			if tt.wantBlocker != "" {
				evidence := finishReviewEvidence(repo, status, policy, runner)
				if evidence.Blocker != tt.wantBlocker {
					t.Fatalf("blocker=%q, want %q (%+v)", evidence.Blocker, tt.wantBlocker, evidence)
				}
			}
			if len(runner.calls) == 0 || !strings.Contains(runner.calls[0], "--method GET") || !strings.Contains(runner.calls[0], "ref="+baseSHA) {
				t.Fatalf("base config must be read with GET pinned to the exact base SHA: %#v", runner.calls)
			}
		})
	}
}

func TestRecordedReviewMergeRevalidatesAndPreservesNativeApproval(t *testing.T) {
	const (
		reviewedHead = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		changedHead  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		baseSHA      = "cccccccccccccccccccccccccccccccccccccccc"
	)
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".gira", "config.yaml"), recordedPolicyYAML())
	t.Chdir(root)
	policy := FinishReviewPolicy{
		Value:  FinishReviewPolicyRecordedIndependent,
		Source: "base_commit:" + baseSHA + ":.gira/config.yaml",
		RecordedReview: &RecordedReviewConfig{
			AllowedRecorders:    []string{"gira-review-bot"},
			AllowedBaseBranches: []string{"dev"},
		},
	}
	approved := finishReview{
		ID:          301,
		State:       "APPROVED",
		CommitID:    reviewedHead,
		SubmittedAt: "2026-10-04T00:05:01Z",
	}
	approved.User.Login = "native-reviewer"

	t.Run("changed head prevents merge", func(t *testing.T) {
		runner := &recordedReviewLifecycleRunner{root: root, headSHA: changedHead, baseSHA: baseSHA, reviews: []finishReview{approved}}
		status := recordedReviewLifecycleStatus(reviewedHead, baseSHA)
		_, _, err := finishRecordedReviewMerge(repo, 219, status, policy, reviewedHead, runner, &WorkFinishResult{}, false)
		if err == nil || !strings.Contains(err.Error(), "changed since review") {
			t.Fatalf("changed PR head should block the pre-merge recheck, got %v", err)
		}
		if len(runner.mergeCalls) != 0 {
			t.Fatalf("recheck failure must not issue a merge: %v", runner.mergeCalls)
		}
	})

	t.Run("current native approval remains valid under recorded policy", func(t *testing.T) {
		runner := &recordedReviewLifecycleRunner{root: root, headSHA: reviewedHead, baseSHA: baseSHA, reviews: []finishReview{approved}}
		status := recordedReviewLifecycleStatus(reviewedHead, baseSHA)
		if _, _, err := finishRecordedReviewMerge(repo, 219, status, policy, reviewedHead, runner, &WorkFinishResult{}, false); err != nil {
			t.Fatalf("current native approval should satisfy recorded policy: %v", err)
		}
		want := "gh pr merge 220 --repo StatPan/gira --squash --delete-branch --match-head-commit " + reviewedHead
		if len(runner.mergeCalls) != 1 || runner.mergeCalls[0] != want {
			t.Fatalf("merge must be pinned to the reviewed head: got %v want %q", runner.mergeCalls, want)
		}
	})

	t.Run("case-only base-ref drift prevents merge", func(t *testing.T) {
		runner := &recordedReviewLifecycleRunner{root: root, headSHA: reviewedHead, baseSHA: baseSHA, baseRef: "Dev", reviews: []finishReview{approved}}
		status := recordedReviewLifecycleStatus(reviewedHead, baseSHA)
		_, _, err := finishRecordedReviewMerge(repo, 219, status, policy, reviewedHead, runner, &WorkFinishResult{}, false)
		if err == nil || !strings.Contains(err.Error(), "changed since review") {
			t.Fatalf("case-only base-ref drift should block the pre-merge recheck, got %v", err)
		}
		if len(runner.mergeCalls) != 0 {
			t.Fatalf("case-only base-ref drift must not issue a merge: %v", runner.mergeCalls)
		}
	})
}

func recordedReviewLifecycleStatus(headSHA, baseSHA string) DevPRStatusResult {
	return DevPRStatusResult{
		Repo:             "StatPan/gira",
		Issue:            219,
		PRNumber:         220,
		PRURL:            "https://github.com/StatPan/gira/pull/220",
		State:            "OPEN",
		Mergeable:        "CLEAN",
		ReviewDecision:   "APPROVED",
		Binding:          DevPRBinding{Trusted: true, Source: "legacy_issue_branch", HeadRef: "issue-219-finish", BaseRef: "dev"},
		HeadSHA:          headSHA,
		BaseSHA:          baseSHA,
		ClosingReference: true,
	}
}

type recordedReviewLifecycleRunner struct {
	root          string
	headSHA       string
	baseSHA       string
	baseRef       string
	reviews       []finishReview
	mergeCalls    []string
	calls         []string
	pullResponses [][]byte
	pullErrors    []error
	pullReads     int
	mergeErr      error
	issueBody     string
	issueClosed   bool
}

func (r *recordedReviewLifecycleRunner) Run(name string, args ...string) ([]byte, error) {
	key := name + " " + strings.Join(args, " ")
	r.calls = append(r.calls, key)
	switch {
	case key == "gh issue view 219 --repo StatPan/gira --json number,title,body":
		return []byte(`{"number":219,"title":"Finish","body":""}`), nil
	case key == "gh repo view StatPan/gira --json nameWithOwner,viewerPermission,defaultBranchRef":
		return []byte(`{"nameWithOwner":"StatPan/gira","viewerPermission":"ADMIN","defaultBranchRef":{"name":"main"}}`), nil
	case key == "git rev-parse --show-toplevel":
		return []byte(r.root), nil
	case key == "gh api repos/StatPan/gira/issues/219/timeline --paginate":
		return []byte(`[{"source":{"issue":{"number":220,"body":"Closes #219","pull_request":{"url":"https://api.github.com/repos/StatPan/gira/pulls/220"}}}}]`), nil
	case key == "gh api repos/StatPan/gira/pulls/220":
		index := r.pullReads
		r.pullReads++
		if index < len(r.pullErrors) && r.pullErrors[index] != nil {
			return nil, r.pullErrors[index]
		}
		if index < len(r.pullResponses) {
			return r.pullResponses[index], nil
		}
		baseRef := r.baseRef
		if baseRef == "" {
			baseRef = "dev"
		}
		pull, err := json.Marshal(map[string]any{
			"number": 220, "body": "Closes #219", "state": "open", "html_url": "https://github.com/StatPan/gira/pull/220",
			"mergeable_state": "clean", "head": map[string]string{"ref": "issue-219-finish", "sha": r.headSHA},
			"base": map[string]string{"ref": baseRef, "sha": r.baseSHA},
		})
		return pull, err
	case key == "gh api repos/StatPan/gira/pulls/220/reviews --paginate":
		return json.Marshal(r.reviews)
	case key == "gh api repos/StatPan/gira/branches/dev/protection/required_pull_request_reviews":
		return nil, fmt.Errorf("HTTP 404: branch protection is not configured")
	case strings.HasPrefix(key, "gh api repos/StatPan/gira/commits/") && strings.Contains(key, "/check-runs "):
		return []byte(`{"check_runs":[{"status":"completed","conclusion":"success"}]}`), nil
	case strings.HasPrefix(key, "gh api repos/StatPan/gira/commits/") && strings.Contains(key, "/status "):
		return []byte(`{"statuses":[{"state":"success"}]}`), nil
	case strings.HasPrefix(key, "gh api repos/StatPan/gira/contents/.gira/config.yaml --method GET -f ref="):
		return githubContentsFile(".gira/config.yaml", recordedPolicyYAML()), nil
	case strings.HasPrefix(key, "gh api repos/StatPan/gira/contents/"+RecordedReviewGatePath+" --method GET -f ref="):
		return githubContentsFile(RecordedReviewGatePath, recordedReviewGateJSON("dev")), nil
	case strings.HasPrefix(key, "gh api repos/StatPan/gira/git/ref/heads/"):
		return []byte(r.baseSHA + "\n"), nil
	case key == "gh api repos/StatPan/gira/issues/219":
		body := r.issueBody
		if body == "" {
			body = "Finish issue"
		}
		state := "open"
		if r.issueClosed {
			state = "closed"
		}
		issue, err := json.Marshal(map[string]any{"number": 219, "title": "Finish", "state": state, "body": body, "labels": []any{}})
		return issue, err
	case key == "gh api repos/StatPan/gira/pulls/220/reviews --paginate --slurp":
		return json.Marshal([][]finishReview{r.reviews})
	case strings.HasPrefix(key, "gh pr merge 220 "):
		r.mergeCalls = append(r.mergeCalls, key)
		return nil, r.mergeErr
	case strings.HasPrefix(key, "gh issue close "):
		r.issueClosed = true
		return nil, nil
	case strings.HasPrefix(key, "gh issue comment "), strings.HasPrefix(key, "gh issue edit "):
		return nil, nil
	case key == "gh label list --repo StatPan/gira --json name --limit 1000":
		return []byte(`[]`), nil
	default:
		return nil, fmt.Errorf("unexpected lifecycle fixture call: %s", key)
	}
}

func githubContentsFile(path, content string) []byte {
	encoded := base64.StdEncoding.EncodeToString([]byte(content))
	body, _ := json.Marshal(map[string]string{"type": "file", "path": path, "encoding": "base64", "content": encoded})
	return body
}

// finishReviewPolicyFixtureResponse supplies a base-commit snapshot only for
// legacy tests whose local fixture stands in for an unchanged committed config.
// Security tests use explicit remote responses so a local proposal cannot
// accidentally become the authority under test.
func finishReviewPolicyFixtureResponse(key string) ([]byte, error, bool) {
	const prefix = "gh api repos/"
	const suffix = " --method GET -f ref="
	if !strings.HasPrefix(key, prefix) || !strings.Contains(key, suffix) {
		return nil, nil, false
	}
	request := strings.TrimPrefix(strings.SplitN(key, suffix, 2)[0], prefix)
	repoName, path, ok := strings.Cut(request, "/contents/")
	if !ok {
		return nil, nil, false
	}
	repo, err := ParseRepoRef(repoName)
	if err != nil {
		return nil, fmt.Errorf("invalid repository in finish-policy fixture request: %w", err), true
	}
	if path == RecordedReviewGatePath {
		localPath, _, err := loadLocalRepoInitConfig(repo)
		if err != nil {
			return nil, err, true
		}
		if localPath == "" {
			return nil, fmt.Errorf("HTTP 404: Not Found"), true
		}
		root := filepath.Dir(filepath.Dir(localPath))
		if content, err := os.ReadFile(filepath.Join(root, RecordedReviewGatePath)); err == nil {
			return githubContentsFile(path, string(content)), nil, true
		}
		return githubContentsFile(path, recordedReviewGateJSON("dev", "main")), nil, true
	}
	if path != ".gira/config.yaml" && path != ".gira/config.toml" {
		return nil, fmt.Errorf("unexpected config path: %s", path), true
	}
	localPath, _, err := loadLocalRepoInitConfig(repo)
	if err != nil {
		return nil, err, true
	}
	if localPath == "" || filepath.Base(localPath) != filepath.Base(path) {
		return nil, fmt.Errorf("HTTP 404: Not Found"), true
	}
	content, err := os.ReadFile(localPath)
	if err != nil {
		return nil, err, true
	}
	return githubContentsFile(path, string(content)), nil, true
}

func TestRecordedReviewPolicyReadsBaseGateFile(t *testing.T) {
	const baseSHA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".gira", "config.yaml"), recordedPolicyYAML())
	t.Chdir(root)
	baseConfigKey := "gh api repos/StatPan/gira/contents/.gira/config.yaml --method GET -f ref=" + baseSHA
	gateKey := "gh api repos/StatPan/gira/contents/" + RecordedReviewGatePath + " --method GET -f ref=" + baseSHA
	runner := &finishPolicyTestRunner{outputs: map[string][]byte{
		baseConfigKey: githubContentsFile(".gira/config.yaml", recordedPolicyYAML()),
		gateKey:       githubContentsFile(RecordedReviewGatePath, recordedReviewGateJSON("main")),
		"gh api repos/StatPan/gira/pulls/8/reviews --paginate --slurp":  mustJSON(t, [][]finishReview{{}}),
		"gh api repos/StatPan/gira/git/ref/heads/main --jq .object.sha": []byte(baseSHA + "\n"),
	}}
	status := DevPRStatusResult{
		Repo:     "StatPan/gira",
		PRNumber: 8,
		HeadSHA:  "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		BaseSHA:  baseSHA,
		Binding:  DevPRBinding{Trusted: true, Source: "test", BaseRef: "main"},
	}
	policy := resolveFinishReviewPolicy(repo, status, runner)
	if policy.Value != FinishReviewPolicyRecordedIndependent || policy.ValidationError != "" {
		t.Fatalf("base gate file must supply the recorded review policy: %+v", policy)
	}
	if policy.RecordedReview == nil || !sameTrimmedStrings(policy.RecordedReview.AllowedBaseBranches, []string{"main"}) || !containsFold(policy.RecordedReview.AllowedRecorders, "gira-review-bot") {
		t.Fatalf("gate allowlists must come from the base commit file: %+v", policy.RecordedReview)
	}
	if !strings.Contains(policy.Source, RecordedReviewGatePath) || !strings.Contains(policy.Source, baseSHA) {
		t.Fatalf("policy source must identify the base commit gate file: %q", policy.Source)
	}
	evidence := finishReviewEvidence(repo, status, policy, runner)
	if evidence.Blocker != "review_required_but_absent" {
		t.Fatalf("a receipt-less PR must block on the recorded gate, got %+v", evidence)
	}
}

func TestRecordedReviewGateFailuresAreClosed(t *testing.T) {
	const baseSHA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".gira", "config.yaml"), recordedPolicyYAML())
	t.Chdir(root)
	baseConfigKey := "gh api repos/StatPan/gira/contents/.gira/config.yaml --method GET -f ref=" + baseSHA
	gateKey := "gh api repos/StatPan/gira/contents/" + RecordedReviewGatePath + " --method GET -f ref=" + baseSHA
	recordedBaseConfig := githubContentsFile(".gira/config.yaml", recordedPolicyYAML())

	tests := []struct {
		name   string
		output []byte
		err    error
	}{
		{name: "gate file missing", err: fmt.Errorf("HTTP 404: Not Found")},
		{name: "gate file malformed", output: githubContentsFile(RecordedReviewGatePath, `{"schema_version":`)},
		{name: "gate cannot disable itself", output: githubContentsFile(RecordedReviewGatePath, `{"schema_version":"independent-review-gate/v1","policy":"none","allowed_recorders":["review-bot"],"allowed_base_branches":["main"]}`)},
		{name: "gate requires a recorder", output: githubContentsFile(RecordedReviewGatePath, `{"schema_version":"independent-review-gate/v1","policy":"required_or_recorded_independent","allowed_recorders":[],"allowed_base_branches":["main"]}`)},
		{name: "gate requires a base branch", output: githubContentsFile(RecordedReviewGatePath, `{"schema_version":"independent-review-gate/v1","policy":"required_or_recorded_independent","allowed_recorders":["review-bot"],"allowed_base_branches":[]}`)},
		{name: "gate rejects duplicate policy keys", output: githubContentsFile(RecordedReviewGatePath, `{"schema_version":"independent-review-gate/v1","policy":"none","policy":"required_or_recorded_independent","allowed_recorders":["review-bot"],"allowed_base_branches":["main"]}`)},
		{name: "gate rejects case-folded duplicate keys", output: githubContentsFile(RecordedReviewGatePath, `{"Schema_Version":"independent-review-gate/v1","schema_version":"independent-review-gate/v1","policy":"required_or_recorded_independent","allowed_recorders":["review-bot"],"allowed_base_branches":["main"]}`)},
		{name: "gate rejects duplicate recorder keys", output: githubContentsFile(RecordedReviewGatePath, `{"schema_version":"independent-review-gate/v1","policy":"required_or_recorded_independent","allowed_recorders":[],"allowed_recorders":["review-bot"],"allowed_base_branches":["main"]}`)},
		{name: "gate rejects Unicode key aliases", output: githubContentsFile(RecordedReviewGatePath, `{"schema_version":"independent-review-gate/v1","policy":"required_or_recorded_independent","allowed_recorders":["review-bot"],"allowed_recorder\u017f":["other"],"allowed_base_branches":["main"]}`)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &finishPolicyTestRunner{outputs: map[string][]byte{
				baseConfigKey: recordedBaseConfig,
				"gh api repos/StatPan/gira/git/ref/heads/main --jq .object.sha": []byte(baseSHA + "\n"),
			}, errs: map[string]error{}}
			if tt.err != nil {
				runner.errs[gateKey] = tt.err
			} else {
				runner.outputs[gateKey] = tt.output
			}
			policy := resolveFinishReviewPolicy(repo, DevPRStatusResult{BaseSHA: baseSHA}, runner)
			if policy.ValidationError == "" {
				t.Fatalf("invalid base gate must fail closed: %+v", policy)
			}
			evidence := finishReviewEvidence(repo, DevPRStatusResult{PRNumber: 8, HeadSHA: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", BaseSHA: baseSHA, Binding: DevPRBinding{BaseRef: "main"}}, policy, runner)
			if evidence.Blocker != "review_policy_invalid" {
				t.Fatalf("invalid gate must block finish with review_policy_invalid, got %+v", evidence)
			}
		})
	}
}

func TestValidateUniqueJSONKeys(t *testing.T) {
	valid := []string{
		`{"a":1,"b":{"c":2,"d":[{"e":3,"f":4}]}}`,
		`[{"a":1},{"b":2}]`,
		`{"a":"b","C":"d"}`,
	}
	for _, content := range valid {
		if err := validateUniqueJSONKeys([]byte(content)); err != nil {
			t.Fatalf("valid JSON %s rejected: %v", content, err)
		}
	}
	invalid := []string{
		`{"a":1,"a":2}`,
		`{"A":1,"a":2}`,
		`{"pol\u0069cy":1,"policy":2}`,
		`{"\u0050olicy":1,"policy":2}`,
		`{"allowed_recorders":1,"allowed_recorder\u017f":2}`,
		`{"a":{"b":1,"B":2}}`,
		`{"a":[{"b":1,"b":2}]}`,
	}
	for _, content := range invalid {
		if err := validateUniqueJSONKeys([]byte(content)); err == nil {
			t.Fatalf("duplicate keys accepted in %s", content)
		}
	}
}

func recordedReviewGateJSON(baseBranches ...string) string {
	if len(baseBranches) == 0 {
		baseBranches = []string{"main"}
	}
	gate := map[string]any{
		"schema_version":        RecordedReviewGateSchema,
		"policy":                FinishReviewPolicyRecordedIndependent,
		"allowed_recorders":     []string{"gira-review-bot"},
		"allowed_base_branches": baseBranches,
	}
	body, err := json.MarshalIndent(gate, "", "  ")
	if err != nil {
		panic(err)
	}
	return string(body)
}

func recordedPolicyYAML() string {
	return `repo: StatPan/gira
finish_review_policy: required_or_recorded_independent
branch_policy:
  mode: github-flow
profiles:
  default:
    labels: []
`
}
