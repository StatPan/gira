package gira

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	FinishReviewPolicyRequired            = "required"
	FinishReviewPolicyNone                = "none"
	FinishReviewPolicyRecordedIndependent = "required_or_recorded_independent"
	// FinishReviewPolicyRecordedOnly accepts only a current-head recorded GO
	// receipt on an allowlisted base branch. A native GitHub approval alone
	// never satisfies it.
	FinishReviewPolicyRecordedOnly = "recorded_only"
	FinishReviewPolicyMissing      = "not_configured"
	FinishReviewPolicyNotEvaluated = "not_evaluated"
	IndependentReviewReceiptSchema = "gira-independent-review/v1"
	IndependentReviewReceiptMarker = "<!-- gira:independent-review/v1 -->"
	RecordedReviewGatePath         = "config/independent-review-gate.v1.json"
	RecordedReviewGateSchema       = "independent-review-gate/v1"
)

func isRecordedReviewPolicy(value string) bool {
	return value == FinishReviewPolicyRecordedIndependent || value == FinishReviewPolicyRecordedOnly
}

// RecordedReviewGate is the repository gate policy. It is read only from the
// immutable commit at the pull request base, so a candidate branch cannot
// weaken the policy that governs its own finish.
type RecordedReviewGate struct {
	SchemaVersion       string   `json:"schema_version"`
	Policy              string   `json:"policy"`
	AllowedRecorders    []string `json:"allowed_recorders"`
	AllowedBaseBranches []string `json:"allowed_base_branches"`
}

type FinishReviewPolicy struct {
	Value           string                `json:"value"`
	Source          string                `json:"source"`
	RecordedReview  *RecordedReviewConfig `json:"recorded_review,omitempty"`
	ValidationError string                `json:"validation_error,omitempty"`
}

type FinishReviewEvidence struct {
	Status      string `json:"status"`
	Decision    string `json:"decision,omitempty"`
	HeadSHA     string `json:"head_sha,omitempty"`
	BaseSHA     string `json:"base_sha,omitempty"`
	BaseTipSHA  string `json:"base_tip_sha,omitempty"`
	ApprovalSHA string `json:"approval_sha,omitempty"`
	Source      string `json:"source,omitempty"`
	Recorder    string `json:"recorder,omitempty"`
	ReviewerID  string `json:"reviewer_id,omitempty"`
	ReviewID    int64  `json:"review_id,omitempty"`
	Blocker     string `json:"blocker,omitempty"`
	Remediation string `json:"remediation,omitempty"`
}

func loadFinishReviewPolicy(repo RepoRef) FinishReviewPolicy {
	path, cfg, err := loadLocalRepoInitConfig(repo)
	if err != nil {
		return FinishReviewPolicy{Value: FinishReviewPolicyMissing, Source: "invalid_repo_config", ValidationError: err.Error()}
	}
	if path == "" {
		return FinishReviewPolicy{Value: FinishReviewPolicyMissing, Source: "repo_config_missing"}
	}
	return finishReviewPolicyFromConfig(cfg, "repo_config:"+path)
}

func loadLocalRepoInitConfig(repo RepoRef) (string, InitConfig, error) {
	root, err := os.Getwd()
	if err != nil {
		return "", InitConfig{}, fmt.Errorf("working directory unavailable: %w", err)
	}
	for {
		for _, path := range []string{filepath.Join(root, ".gira", "config.yaml"), filepath.Join(root, ".gira", "config.toml")} {
			if _, err := os.Stat(path); err != nil {
				if os.IsNotExist(err) {
					continue
				}
				return path, InitConfig{}, fmt.Errorf("inspect config %q: %w", path, err)
			}
			cfg, err := LoadInitConfig(path)
			if err != nil {
				return path, InitConfig{}, err
			}
			if configuredRepo := strings.TrimSpace(cfg.Repo); configuredRepo != "" {
				parsed, parseErr := ParseRepoRef(configuredRepo)
				if parseErr != nil {
					return path, InitConfig{}, fmt.Errorf("invalid repository binding in %q", path)
				}
				if !sameRepoRef(parsed, repo) {
					continue
				}
			}
			return path, cfg, nil
		}
		parent := filepath.Dir(root)
		if parent == root {
			break
		}
		root = parent
	}
	return "", InitConfig{}, nil
}

func finishReviewPolicyFromConfig(cfg InitConfig, source string) FinishReviewPolicy {
	value := strings.ToLower(strings.TrimSpace(cfg.FinishReviewPolicy))
	if value == "" {
		value = FinishReviewPolicyMissing
	}
	policy := FinishReviewPolicy{Value: value, Source: source}
	if cfg.RecordedReview != nil {
		copy := *cfg.RecordedReview
		copy.AllowedRecorders = append([]string(nil), cfg.RecordedReview.AllowedRecorders...)
		copy.AllowedBaseBranches = append([]string(nil), cfg.RecordedReview.AllowedBaseBranches...)
		policy.RecordedReview = &copy
	}
	return policy
}

// resolveFinishReviewPolicy treats the immutable commit at the actual PR base
// as the sole policy authority. Local config is parsed only to fail closed on
// malformed checkout state; it never authorizes a finish or weakens the
// policy committed at the base.
func resolveFinishReviewPolicy(repo RepoRef, status DevPRStatusResult, runner CommandRunner) FinishReviewPolicy {
	local := loadFinishReviewPolicy(repo)
	if local.ValidationError != "" {
		return local
	}
	baseSHA := strings.TrimSpace(status.BaseSHA)
	if !isFullCommitSHA(baseSHA) {
		return FinishReviewPolicy{Value: FinishReviewPolicyMissing, Source: "base_commit_unavailable", ValidationError: "the pull request base commit SHA is unavailable; a weaker or alternate local policy cannot be trusted"}
	}
	base, err := loadFinishReviewPolicyAtCommit(repo, baseSHA, runner)
	if err != nil {
		return FinishReviewPolicy{Value: FinishReviewPolicyMissing, Source: "base_commit:" + baseSHA + ":config_unavailable", ValidationError: err.Error()}
	}
	if base.Value == FinishReviewPolicyMissing {
		base.Source += ":policy_missing"
	}
	return base
}

func loadFinishReviewPolicyAtCommit(repo RepoRef, commitSHA string, runner CommandRunner) (FinishReviewPolicy, error) {
	if runner == nil {
		return FinishReviewPolicy{}, fmt.Errorf("GitHub reader is unavailable")
	}
	commitSHA = strings.TrimSpace(commitSHA)
	if !isFullCommitSHA(commitSHA) {
		return FinishReviewPolicy{}, fmt.Errorf("base commit SHA is invalid")
	}
	policy := FinishReviewPolicy{Value: FinishReviewPolicyMissing, Source: "base_commit:" + commitSHA + ":repo_config_missing"}
	for _, path := range []string{".gira/config.yaml", ".gira/config.toml"} {
		content, found, err := readBaseContentsFile(repo, path, commitSHA, runner)
		if err != nil {
			return FinishReviewPolicy{}, err
		}
		if !found {
			continue
		}
		cfg, err := parseInitConfigContent(path, content)
		if err != nil {
			return FinishReviewPolicy{}, err
		}
		if configuredRepo := strings.TrimSpace(cfg.Repo); configuredRepo != "" {
			parsed, parseErr := ParseRepoRef(configuredRepo)
			if parseErr != nil || !sameRepoRef(parsed, repo) {
				return FinishReviewPolicy{}, fmt.Errorf("base config repository binding does not match %s", repo.FullName())
			}
		}
		policy = finishReviewPolicyFromConfig(cfg, "base_commit:"+commitSHA+":"+path)
		break
	}
	if !isRecordedReviewPolicy(policy.Value) {
		return policy, nil
	}
	gate, gateFound, err := loadRecordedReviewGateAtCommit(repo, commitSHA, runner)
	if err != nil {
		return FinishReviewPolicy{}, err
	}
	if gateFound {
		if strings.ToLower(strings.TrimSpace(gate.Policy)) != policy.Value {
			policy.ValidationError = fmt.Sprintf("%s at the pull request base commit %s declares policy %q while the base config selects %q; the gate cannot change the selected mode", RecordedReviewGatePath, commitSHA, gate.Policy, policy.Value)
			return policy, nil
		}
		return FinishReviewPolicy{
			Value:  policy.Value,
			Source: "base_commit:" + commitSHA + ":" + RecordedReviewGatePath,
			RecordedReview: &RecordedReviewConfig{
				AllowedRecorders:    append([]string(nil), gate.AllowedRecorders...),
				AllowedBaseBranches: append([]string(nil), gate.AllowedBaseBranches...),
			},
		}, nil
	}
	policy.ValidationError = fmt.Sprintf("recorded review requires %s at the pull request base commit %s", RecordedReviewGatePath, commitSHA)
	return policy, nil
}

// finishPolicyReadError marks a provider read failure while loading the
// committed review policy. A caller can distinguish "the policy could not be
// read" from "the policy is present but invalid" without parsing messages.
type finishPolicyReadError struct {
	err error
}

func (e *finishPolicyReadError) Error() string { return e.err.Error() }
func (e *finishPolicyReadError) Unwrap() error { return e.err }

func readBaseContentsFile(repo RepoRef, path string, commitSHA string, runner CommandRunner) ([]byte, bool, error) {
	out, err := runner.Run("gh", "api", fmt.Sprintf("repos/%s/contents/%s", repo.FullName(), path), "--method", "GET", "-f", "ref="+commitSHA)
	if err != nil {
		if isGitHubNotFound(err) {
			return nil, false, nil
		}
		return nil, false, &finishPolicyReadError{err: fmt.Errorf("read %s at PR base %s: %w", path, commitSHA, err)}
	}
	var file struct {
		Type     string `json:"type"`
		Path     string `json:"path"`
		Encoding string `json:"encoding"`
		Content  string `json:"content"`
	}
	if err := json.Unmarshal(out, &file); err != nil {
		return nil, false, &finishPolicyReadError{err: fmt.Errorf("decode base file metadata for %s: %w", path, err)}
	}
	if file.Type != "file" || file.Path != path || file.Encoding != "base64" || strings.TrimSpace(file.Content) == "" {
		return nil, false, &finishPolicyReadError{err: fmt.Errorf("base file %s is not a complete file response", path)}
	}
	content, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(file.Content), ""))
	if err != nil {
		return nil, false, &finishPolicyReadError{err: fmt.Errorf("decode base file content for %s: %w", path, err)}
	}
	return content, true, nil
}

func loadRecordedReviewGateAtCommit(repo RepoRef, commitSHA string, runner CommandRunner) (*RecordedReviewGate, bool, error) {
	content, found, err := readBaseContentsFile(repo, RecordedReviewGatePath, commitSHA, runner)
	if err != nil || !found {
		return nil, found, err
	}
	if err := validateUniqueJSONKeys(content); err != nil {
		return nil, true, fmt.Errorf("invalid %s at PR base %s: %w", RecordedReviewGatePath, commitSHA, err)
	}
	decoder := json.NewDecoder(bytes.NewReader(content))
	var gate RecordedReviewGate
	if err := decoder.Decode(&gate); err != nil {
		return nil, true, fmt.Errorf("invalid %s at PR base %s: %w", RecordedReviewGatePath, commitSHA, err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		if err == nil {
			return nil, true, fmt.Errorf("%s at PR base %s contains trailing JSON", RecordedReviewGatePath, commitSHA)
		}
		return nil, true, fmt.Errorf("invalid %s at PR base %s: %w", RecordedReviewGatePath, commitSHA, err)
	}
	if strings.TrimSpace(gate.SchemaVersion) != RecordedReviewGateSchema {
		return nil, true, fmt.Errorf("%s at PR base %s must declare schema_version %q", RecordedReviewGatePath, commitSHA, RecordedReviewGateSchema)
	}
	if !isRecordedReviewPolicy(strings.ToLower(strings.TrimSpace(gate.Policy))) {
		return nil, true, fmt.Errorf("%s at PR base %s must declare a recorded review policy (%q or %q); a base gate cannot be disabled from the candidate branch", RecordedReviewGatePath, commitSHA, FinishReviewPolicyRecordedIndependent, FinishReviewPolicyRecordedOnly)
	}
	if len(gate.AllowedRecorders) == 0 {
		return nil, true, fmt.Errorf("%s at PR base %s must allow at least one recorder", RecordedReviewGatePath, commitSHA)
	}
	seenRecorders := map[string]struct{}{}
	recorders := make([]string, 0, len(gate.AllowedRecorders))
	for _, raw := range gate.AllowedRecorders {
		recorder := strings.TrimSpace(raw)
		if !validGitHubLogin(recorder) {
			return nil, true, fmt.Errorf("%s at PR base %s has an invalid allowed recorder", RecordedReviewGatePath, commitSHA)
		}
		key := strings.ToLower(recorder)
		if _, duplicate := seenRecorders[key]; duplicate {
			return nil, true, fmt.Errorf("%s at PR base %s has duplicate allowed recorders", RecordedReviewGatePath, commitSHA)
		}
		seenRecorders[key] = struct{}{}
		recorders = append(recorders, recorder)
	}
	if len(gate.AllowedBaseBranches) == 0 {
		return nil, true, fmt.Errorf("%s at PR base %s must allow at least one base branch", RecordedReviewGatePath, commitSHA)
	}
	baseBranches := make([]string, 0, len(gate.AllowedBaseBranches))
	for _, raw := range gate.AllowedBaseBranches {
		branch := trimASCIIWhitespace(raw)
		if branch == "" {
			return nil, true, fmt.Errorf("%s at PR base %s has an empty allowed base branch", RecordedReviewGatePath, commitSHA)
		}
		baseBranches = append(baseBranches, branch)
	}
	gate.AllowedRecorders = recorders
	gate.AllowedBaseBranches = baseBranches
	return &gate, true, nil
}

// validateUniqueJSONKeys rejects duplicate object keys, comparing names after
// lowercasing so case variants cannot address the same Go field twice. Keys
// must be ASCII: encoding/json folds some Unicode letters differently from
// strings.ToLower (for example U+017F), so a non-ASCII key could alias an
// ASCII field outside this check. The standard decoder keeps the last
// duplicate silently, which could make Gira and another consumer of the same
// file read different policies.
func validateUniqueJSONKeys(content []byte) error {
	type objectFrame struct {
		object    bool
		expectKey bool
		keys      map[string]struct{}
	}
	decoder := json.NewDecoder(bytes.NewReader(content))
	var stack []objectFrame
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		switch value := token.(type) {
		case json.Delim:
			switch value {
			case '{':
				stack = append(stack, objectFrame{object: true, expectKey: true, keys: map[string]struct{}{}})
			case '[':
				stack = append(stack, objectFrame{})
			case '}', ']':
				stack = stack[:len(stack)-1]
				if len(stack) > 0 && stack[len(stack)-1].object {
					stack[len(stack)-1].expectKey = true
				}
			}
		case string:
			if len(stack) > 0 && stack[len(stack)-1].object {
				frame := &stack[len(stack)-1]
				if frame.expectKey {
					for _, r := range value {
						if r > 127 {
							return fmt.Errorf("non-ASCII JSON key %q", value)
						}
					}
					key := strings.ToLower(value)
					if _, exists := frame.keys[key]; exists {
						return fmt.Errorf("duplicate JSON key %q", value)
					}
					frame.keys[key] = struct{}{}
					frame.expectKey = false
				} else {
					frame.expectKey = true
				}
			}
		default:
			if len(stack) > 0 && stack[len(stack)-1].object {
				stack[len(stack)-1].expectKey = true
			}
		}
	}
}

func sameFinishReviewPolicy(left, right FinishReviewPolicy) bool {
	if left.Value != right.Value {
		return false
	}
	if (left.RecordedReview == nil) != (right.RecordedReview == nil) {
		return false
	}
	if left.RecordedReview == nil {
		return true
	}
	return sameTrimmedStrings(left.RecordedReview.AllowedRecorders, right.RecordedReview.AllowedRecorders) &&
		sameTrimmedStrings(left.RecordedReview.AllowedBaseBranches, right.RecordedReview.AllowedBaseBranches)
}

func sameTrimmedStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if strings.TrimSpace(left[index]) != strings.TrimSpace(right[index]) {
			return false
		}
	}
	return true
}

func isGitHubNotFound(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "http 404") || strings.Contains(message, "404 not found") || strings.Contains(message, "status: 404")
}

func finishReviewEvidence(repo RepoRef, status DevPRStatusResult, policy FinishReviewPolicy, runner CommandRunner) FinishReviewEvidence {
	evidence := FinishReviewEvidence{Decision: strings.ToUpper(strings.TrimSpace(status.ReviewDecision)), HeadSHA: strings.TrimSpace(status.HeadSHA), BaseSHA: strings.TrimSpace(status.BaseSHA)}
	// Freshness comes before policy interpretation. The policy is read from the
	// PR base commit, so if that commit is no longer the tip of the base branch
	// the committed policy itself may be obsolete. Even an unreadable or
	// invalid policy must not mask a stale starting point.
	if _, tipSHA, blocker, remediation := finishReviewBaseFreshness(repo, status, runner); blocker != "" {
		evidence.BaseTipSHA = tipSHA
		return blockedFinishReview(evidence, blocker, remediation)
	} else if tipSHA != "" {
		evidence.BaseTipSHA = tipSHA
	}
	if policy.ValidationError != "" {
		return blockedFinishReview(evidence, "review_policy_invalid", "Repair the repository finish-review configuration: "+policy.ValidationError)
	}
	if policy.Value == FinishReviewPolicyNone {
		evidence.Status = "not_required"
		return evidence
	}
	if policy.Value == FinishReviewPolicyMissing {
		return blockedFinishReview(evidence, "review_policy_not_configured", "Set an explicit finish_review_policy in the repository config.")
	}
	if isRecordedReviewPolicy(policy.Value) {
		return recordedIndependentReviewEvidence(repo, status, policy, runner, evidence)
	}
	if policy.Value != FinishReviewPolicyRequired {
		return blockedFinishReview(evidence, "review_policy_invalid", "Select a supported finish-review policy and retry.")
	}
	if evidence.Decision != "APPROVED" {
		return blockedFinishReview(evidence, "review_required_but_absent", "Request and record an approving review for the current PR head.")
	}
	if evidence.HeadSHA == "" {
		return blockedFinishReview(evidence, "review_evidence_unavailable", "Restore the current PR head SHA in GitHub metadata and rerun ticket finish.")
	}
	reviews, err := fetchFinishReviews(repo, status.PRNumber, runner)
	if err != nil {
		return blockedFinishReview(evidence, "review_evidence_unavailable", "Restore GitHub review-read access and rerun ticket finish.")
	}
	for _, review := range reviews {
		if strings.EqualFold(strings.TrimSpace(review.State), "APPROVED") && strings.EqualFold(strings.TrimSpace(review.CommitID), evidence.HeadSHA) {
			evidence.Status = "approved"
			evidence.Source = "github_approval"
			evidence.ApprovalSHA = strings.TrimSpace(review.CommitID)
			return evidence
		}
	}
	return blockedFinishReview(evidence, "review_approval_stale", "Request a new approving review after the current PR head change.")
}

func blockedFinishReview(evidence FinishReviewEvidence, blocker, remediation string) FinishReviewEvidence {
	evidence.Status = "blocked"
	evidence.Blocker = blocker
	evidence.Remediation = remediation
	return evidence
}

// finishReviewBaseFreshness verifies that the pull request base commit is the
// current tip of its base branch. When it is not, any policy read from that
// commit describes an older starting point and must not be trusted. The
// read-only check is shared by finish evaluation and by transitions that
// mutate the pull request before evaluation, such as marking a draft ready.
func finishReviewBaseFreshness(repo RepoRef, status DevPRStatusResult, runner CommandRunner) (baseSHA, tipSHA, blocker, remediation string) {
	baseRef := trimASCIIWhitespace(status.Binding.BaseRef)
	baseSHA = strings.TrimSpace(status.BaseSHA)
	if baseRef == "" || !isFullCommitSHA(baseSHA) {
		return baseSHA, "", "", ""
	}
	tipSHA, err := readBaseTipSHA(repo, baseRef, runner)
	if err != nil {
		return baseSHA, "", "review_evidence_unavailable", "Restore read access to the current base branch tip and rerun ticket finish."
	}
	if !strings.EqualFold(tipSHA, baseSHA) {
		return baseSHA, tipSHA, "review_policy_stale_base", "The pull request base commit is not the current " + baseRef + " tip; merge or rebase the current tip into the pull request so finish reads the committed policy, then retry."
	}
	return baseSHA, tipSHA, "", ""
}

func readBaseTipSHA(repo RepoRef, baseRef string, runner CommandRunner) (string, error) {
	if runner == nil {
		return "", fmt.Errorf("GitHub reader is unavailable")
	}
	out, err := runner.Run("gh", "api", fmt.Sprintf("repos/%s/git/ref/heads/%s", repo.FullName(), baseRef), "--jq", ".object.sha")
	if err != nil {
		return "", err
	}
	sha := strings.TrimSpace(string(out))
	if !isFullCommitSHA(sha) {
		return "", fmt.Errorf("base branch %q tip SHA is unavailable", baseRef)
	}
	return sha, nil
}

func fetchFinishReviews(repo RepoRef, prNumber int, runner CommandRunner) ([]finishReview, error) {
	if runner == nil || prNumber <= 0 {
		return nil, fmt.Errorf("review reader and pull request are required")
	}
	out, err := runner.Run("gh", "api", fmt.Sprintf("repos/%s/pulls/%d/reviews", repo.FullName(), prNumber), "--paginate", "--slurp")
	if err != nil {
		return nil, err
	}
	reviews, err := decodePaginatedReviews(out)
	if err != nil {
		return nil, err
	}
	return reviews, nil
}

func recordedIndependentReviewEvidence(repo RepoRef, status DevPRStatusResult, policy FinishReviewPolicy, runner CommandRunner, evidence FinishReviewEvidence) FinishReviewEvidence {
	if status.PRNumber <= 0 || !isFullCommitSHA(evidence.HeadSHA) || !isFullCommitSHA(evidence.BaseSHA) {
		return blockedFinishReview(evidence, "review_evidence_unavailable", "Restore exact PR head and base commit SHAs before evaluating review evidence.")
	}
	if policy.RecordedReview == nil || len(policy.RecordedReview.AllowedRecorders) == 0 {
		return blockedFinishReview(evidence, "review_policy_invalid", "Repair the recorded_review policy and retry.")
	}
	reviews, err := fetchFinishReviews(repo, status.PRNumber, runner)
	if err != nil {
		return blockedFinishReview(evidence, "review_evidence_unavailable", "Restore GitHub review-read access and retry.")
	}
	if err := sortAndValidateFinishReviews(reviews); err != nil {
		return blockedFinishReview(evidence, "review_evidence_unavailable", "Restore complete GitHub review IDs and submission timestamps before retrying.")
	}
	if hasActiveChangesRequestedReview(reviews) {
		return blockedFinishReview(evidence, "review_changes_requested", "Resolve every active CHANGES_REQUESTED review before finish.")
	}
	// Independence is recorded by agent run identity, not by GitHub account:
	// the receipt must name a reviewer run and an implementer run that differ
	// in both identity and run reference. The recording account may be the PR
	// author, so receipts are evaluated without an account-based exclusion.
	baseRef := trimASCIIWhitespace(status.Binding.BaseRef)
	strictRecorded := policy.Value == FinishReviewPolicyRecordedOnly
	if baseRef == "" || !containsExactTrimmed(policy.RecordedReview.AllowedBaseBranches, baseRef) {
		if strictRecorded {
			return blockedFinishReview(evidence, "recorded_review_target_not_allowed", "The "+FinishReviewPolicyRecordedOnly+" policy accepts only a recorded receipt on a base branch listed in "+RecordedReviewGatePath+"; native approval cannot satisfy it.")
		}
		if evidence.Decision == "APPROVED" && hasCurrentHeadApproval(reviews, evidence.HeadSHA) {
			evidence.Status = "approved"
			evidence.Source = "github_approval"
			evidence.ApprovalSHA = evidence.HeadSHA
			return evidence
		}
		if evidence.Decision != "APPROVED" {
			return blockedFinishReview(evidence, "review_required_but_absent", "Request and record a native approving review for the current PR head.")
		}
		if !isFullCommitSHA(evidence.HeadSHA) {
			return blockedFinishReview(evidence, "review_evidence_unavailable", "Restore the current PR head SHA before verifying its native review.")
		}
		return blockedFinishReview(evidence, "review_approval_stale", "Request a native approving review after the current PR head change.")
	}
	resolved, stale, reviewID, recorder, reviewerID := evaluateIndependentReviewReceipts(repo, status, policy, reviews)
	if resolved.Blocker != "" {
		return blockedFinishReview(evidence, resolved.Blocker, resolved.Remediation)
	}
	if resolved.Status == "independent_recorded" {
		evidence.Status = resolved.Status
		evidence.ReviewID = resolved.ReviewID
		evidence.Recorder = resolved.Recorder
		evidence.ReviewerID = resolved.ReviewerID
		evidence.Source = "recorded_independent_review"
		return evidence
	}
	if !strictRecorded && evidence.Decision == "APPROVED" && hasCurrentHeadApproval(reviews, evidence.HeadSHA) {
		evidence.Status = "approved"
		evidence.Source = "github_approval"
		evidence.ApprovalSHA = evidence.HeadSHA
		return evidence
	}
	if stale {
		return blockedFinishReview(evidence, "recorded_review_stale", "Record a new independent review for the current PR head and base.")
	}
	if reviewID > 0 || recorder != "" || reviewerID != "" {
		evidence.ReviewID = reviewID
		evidence.Recorder = recorder
		evidence.ReviewerID = reviewerID
	}
	return blockedFinishReview(evidence, "review_required_but_absent", "Record a versioned independent review on the current PR head using an allowlisted recorder and a reviewer run distinct from the implementer run.")
}

func hasCurrentHeadApproval(reviews []finishReview, headSHA string) bool {
	for _, review := range reviews {
		if strings.EqualFold(strings.TrimSpace(review.State), "APPROVED") && strings.EqualFold(strings.TrimSpace(review.CommitID), headSHA) {
			return true
		}
	}
	return false
}

func hasActiveChangesRequestedReview(reviews []finishReview) bool {
	latest := map[string]finishReview{}
	for _, review := range reviews {
		state := strings.ToUpper(strings.TrimSpace(review.State))
		if state != "APPROVED" && state != "CHANGES_REQUESTED" && state != "DISMISSED" {
			continue
		}
		login := strings.ToLower(strings.TrimSpace(review.User.Login))
		if login == "" {
			if state == "CHANGES_REQUESTED" {
				return true
			}
			continue
		}
		latest[login] = review
	}
	for _, review := range latest {
		if strings.EqualFold(strings.TrimSpace(review.State), "CHANGES_REQUESTED") {
			return true
		}
	}
	return false
}

func sortAndValidateFinishReviews(reviews []finishReview) error {
	type orderedReview struct {
		review    finishReview
		submitted time.Time
		valid     bool
	}
	ordered := make([]orderedReview, len(reviews))
	ids := map[int64]struct{}{}
	for index, review := range reviews {
		ordered[index].review = review
		state := strings.ToUpper(strings.TrimSpace(review.State))
		relevant := state == "APPROVED" || state == "CHANGES_REQUESTED" || state == "DISMISSED" || strings.HasPrefix(strings.TrimSpace(review.Body), IndependentReviewReceiptMarker)
		if !relevant {
			continue
		}
		if review.ID <= 0 {
			return fmt.Errorf("relevant review has no positive ID")
		}
		if _, duplicate := ids[review.ID]; duplicate {
			return fmt.Errorf("relevant review ID is duplicated")
		}
		ids[review.ID] = struct{}{}
		submittedAt, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(review.SubmittedAt))
		if err != nil {
			return fmt.Errorf("relevant review has invalid submitted_at")
		}
		ordered[index].submitted = submittedAt
		ordered[index].valid = true
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].valid != ordered[j].valid {
			return ordered[i].valid
		}
		if ordered[i].valid && !ordered[i].submitted.Equal(ordered[j].submitted) {
			return ordered[i].submitted.Before(ordered[j].submitted)
		}
		return ordered[i].review.ID < ordered[j].review.ID
	})
	for index := range ordered {
		reviews[index] = ordered[index].review
	}
	return nil
}

type IndependentReviewIdentity struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	RunRef string `json:"run_ref"`
}

type IndependentReviewFinding struct {
	ID           string   `json:"id"`
	Severity     string   `json:"severity"`
	Status       string   `json:"status"`
	Summary      string   `json:"summary"`
	EvidenceRefs []string `json:"evidence_refs"`
}

type IndependentReviewReceipt struct {
	SchemaVersion       string                     `json:"schema_version"`
	Repository          string                     `json:"repository"`
	PullRequest         int                        `json:"pull_request"`
	HeadSHA             string                     `json:"head_sha"`
	BaseRef             string                     `json:"base_ref"`
	BaseSHA             string                     `json:"base_sha"`
	Verdict             string                     `json:"verdict"`
	Reviewer            IndependentReviewIdentity  `json:"reviewer"`
	Implementer         IndependentReviewIdentity  `json:"implementer"`
	Recorder            string                     `json:"recorder"`
	Independent         bool                       `json:"independent"`
	EvidenceRefs        []string                   `json:"evidence_refs"`
	Findings            []IndependentReviewFinding `json:"findings"`
	SupersedesReviewIDs []int64                    `json:"supersedes_review_ids,omitempty"`
	Limitations         []string                   `json:"limitations"`
}

type independentReviewEvaluation struct {
	Status      string
	Blocker     string
	Remediation string
	ReviewID    int64
	Recorder    string
	ReviewerID  string
}

func evaluateIndependentReviewReceipts(repo RepoRef, status DevPRStatusResult, policy FinishReviewPolicy, reviews []finishReview) (independentReviewEvaluation, bool, int64, string, string) {
	if policy.RecordedReview == nil || len(policy.RecordedReview.AllowedRecorders) == 0 {
		return independentReviewEvaluation{Blocker: "review_policy_invalid", Remediation: "Repair the recorded_review policy and retry."}, false, 0, "", ""
	}
	allowlist := map[string]struct{}{}
	for _, login := range policy.RecordedReview.AllowedRecorders {
		allowlist[strings.ToLower(strings.TrimSpace(login))] = struct{}{}
	}
	type findingIdentity struct {
		recorder  string
		reviewer  string
		findingID string
	}
	unresolvedFindings := map[findingIdentity]struct{}{}
	unresolvedMalformed := map[int64]string{}
	latest := independentReviewEvaluation{}
	stale := false
	var lastReviewID int64
	var lastRecorder, lastReviewerID string
	for _, review := range reviews {
		receipt, marked, err := decodeIndependentReviewReceipt(review.Body)
		if !marked {
			continue
		}
		login := strings.TrimSpace(review.User.Login)
		if _, trusted := allowlist[strings.ToLower(login)]; !trusted {
			continue
		}
		if review.ID <= 0 {
			unresolvedMalformed[0] = strings.ToLower(login)
			latest = independentReviewEvaluation{Blocker: "recorded_review_invalid", Remediation: "GitHub did not return a stable review ID for the recorded review."}
			continue
		}
		lastReviewID, lastRecorder = review.ID, login
		if strings.ToUpper(strings.TrimSpace(review.State)) != "COMMENTED" || err != nil || validateIndependentReviewReceiptHistory(repo, status.PRNumber, policy, login, receipt) != nil || !strings.EqualFold(strings.TrimSpace(review.CommitID), strings.TrimSpace(receipt.HeadSHA)) {
			unresolvedMalformed[review.ID] = strings.ToLower(login)
			latest = independentReviewEvaluation{Blocker: "recorded_review_invalid", Remediation: "Replace the malformed recorded review with a valid versioned receipt that explicitly supersedes its review ID."}
			continue
		}
		lastReviewerID = strings.TrimSpace(receipt.Reviewer.ID)
		current := strings.EqualFold(strings.TrimSpace(receipt.HeadSHA), strings.TrimSpace(status.HeadSHA)) &&
			strings.EqualFold(strings.TrimSpace(receipt.BaseSHA), strings.TrimSpace(status.BaseSHA)) &&
			trimASCIIWhitespace(receipt.BaseRef) == trimASCIIWhitespace(status.Binding.BaseRef)
		if current && validateIndependentReviewReceipt(repo, status, policy, login, receipt) != nil {
			unresolvedMalformed[review.ID] = strings.ToLower(login)
			latest = independentReviewEvaluation{Blocker: "recorded_review_invalid", Remediation: "Replace the malformed recorded review with a valid versioned receipt that explicitly supersedes its review ID."}
			continue
		}
		if !current {
			stale = true
		}
		stagedMalformed := make(map[int64]string, len(unresolvedMalformed))
		for id, owner := range unresolvedMalformed {
			stagedMalformed[id] = owner
		}
		stagedFindings := make(map[findingIdentity]struct{}, len(unresolvedFindings))
		for key := range unresolvedFindings {
			stagedFindings[key] = struct{}{}
		}
		invalidSupersession := false
		for _, supersededID := range receipt.SupersedesReviewIDs {
			owner, exists := stagedMalformed[supersededID]
			if !exists || owner != strings.ToLower(login) {
				invalidSupersession = true
				break
			}
		}
		if invalidSupersession {
			unresolvedMalformed[review.ID] = strings.ToLower(login)
			latest = independentReviewEvaluation{Blocker: "recorded_review_invalid", Remediation: "A recorded review may supersede only an earlier malformed receipt from the same trusted recorder."}
			continue
		}
		for _, supersededID := range receipt.SupersedesReviewIDs {
			delete(stagedMalformed, supersededID)
		}
		for _, finding := range receipt.Findings {
			if finding.Severity != "blocking" {
				continue
			}
			findingKey := findingIdentity{
				recorder:  strings.ToLower(login),
				reviewer:  strings.ToLower(strings.TrimSpace(receipt.Reviewer.ID)),
				findingID: finding.ID,
			}
			if finding.Status == "open" {
				stagedFindings[findingKey] = struct{}{}
			} else if finding.Status == "resolved" {
				if _, exists := stagedFindings[findingKey]; !exists {
					unresolvedMalformed[review.ID] = strings.ToLower(login)
					latest = independentReviewEvaluation{Blocker: "recorded_review_invalid", Remediation: "A resolution must identify an existing open finding from the same trusted recorder and reviewer."}
					invalidSupersession = true
					break
				}
				delete(stagedFindings, findingKey)
			}
		}
		if invalidSupersession {
			continue
		}
		unresolvedMalformed = stagedMalformed
		unresolvedFindings = stagedFindings
		if strings.EqualFold(receipt.Verdict, "BLOCKED") {
			if current {
				latest = independentReviewEvaluation{Blocker: "recorded_review_blocked", Remediation: "Resolve the blocking findings in the latest recorded review, then submit a new review with evidence refs."}
			}
			continue
		}
		if current {
			latest = independentReviewEvaluation{Status: "independent_recorded", ReviewID: review.ID, Recorder: login, ReviewerID: receipt.Reviewer.ID}
		}
	}
	if len(unresolvedMalformed) > 0 {
		return independentReviewEvaluation{Blocker: "recorded_review_invalid", Remediation: "A trusted malformed review receipt remains unresolved; supersede it explicitly with a valid receipt."}, stale, lastReviewID, lastRecorder, lastReviewerID
	}
	if len(unresolvedFindings) > 0 {
		return independentReviewEvaluation{Blocker: "recorded_review_blocked", Remediation: "Resolve every blocking finding with evidence in a later recorded review."}, stale, lastReviewID, lastRecorder, lastReviewerID
	}
	return latest, stale, lastReviewID, lastRecorder, lastReviewerID
}

func decodeIndependentReviewReceipt(body string) (IndependentReviewReceipt, bool, error) {
	trimmed := strings.TrimSpace(body)
	if !strings.HasPrefix(trimmed, IndependentReviewReceiptMarker) {
		return IndependentReviewReceipt{}, false, nil
	}
	raw := strings.TrimSpace(strings.TrimPrefix(trimmed, IndependentReviewReceiptMarker))
	if err := validateUniqueJSONKeys([]byte(raw)); err != nil {
		return IndependentReviewReceipt{}, true, fmt.Errorf("receipt JSON is malformed: %w", err)
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	var receipt IndependentReviewReceipt
	if err := decoder.Decode(&receipt); err != nil {
		return receipt, true, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		if err == nil {
			return receipt, true, fmt.Errorf("receipt contains trailing JSON")
		}
		return receipt, true, err
	}
	return receipt, true, nil
}

func validateIndependentReviewReceiptHistory(repo RepoRef, prNumber int, policy FinishReviewPolicy, recorder string, receipt IndependentReviewReceipt) error {
	if receipt.SchemaVersion != IndependentReviewReceiptSchema {
		return fmt.Errorf("unsupported receipt schema")
	}
	receiptRepo, err := ParseRepoRef(strings.TrimSpace(receipt.Repository))
	if err != nil || !sameRepoRef(receiptRepo, repo) || receipt.PullRequest != prNumber {
		return fmt.Errorf("receipt repository or PR does not match")
	}
	if !isFullCommitSHA(strings.TrimSpace(receipt.HeadSHA)) || !isFullCommitSHA(strings.TrimSpace(receipt.BaseSHA)) || trimASCIIWhitespace(receipt.BaseRef) == "" {
		return fmt.Errorf("receipt head or base binding is incomplete")
	}
	if !strings.EqualFold(strings.TrimSpace(receipt.Recorder), recorder) || !containsFold(policy.RecordedReview.AllowedRecorders, recorder) {
		return fmt.Errorf("receipt recorder is not trusted")
	}
	if !receipt.Independent || strings.TrimSpace(receipt.Reviewer.ID) == "" || strings.TrimSpace(receipt.Implementer.ID) == "" || strings.EqualFold(strings.TrimSpace(receipt.Reviewer.ID), strings.TrimSpace(receipt.Implementer.ID)) {
		return fmt.Errorf("reviewer and implementer are not explicitly independent")
	}
	if (receipt.Reviewer.Kind != "human" && receipt.Reviewer.Kind != "ai") || (receipt.Implementer.Kind != "human" && receipt.Implementer.Kind != "ai") || strings.TrimSpace(receipt.Reviewer.RunRef) == "" || strings.TrimSpace(receipt.Implementer.RunRef) == "" || strings.EqualFold(strings.TrimSpace(receipt.Reviewer.RunRef), strings.TrimSpace(receipt.Implementer.RunRef)) {
		return fmt.Errorf("reviewer and implementer run references are missing or not distinct")
	}
	if receipt.Verdict != "GO" && receipt.Verdict != "BLOCKED" {
		return fmt.Errorf("review verdict is invalid")
	}
	if len(receipt.EvidenceRefs) == 0 || !validEvidenceRefs(receipt.EvidenceRefs) || !nonEmptyStrings(receipt.Limitations) {
		return fmt.Errorf("inspectable evidence refs and explicit limitations are required")
	}
	seen := map[string]struct{}{}
	hasOpenBlocking := false
	for _, finding := range receipt.Findings {
		id := strings.TrimSpace(finding.ID)
		if id == "" || strings.TrimSpace(finding.Summary) == "" || (finding.Severity != "blocking" && finding.Severity != "non_blocking") || (finding.Status != "open" && finding.Status != "resolved") {
			return fmt.Errorf("review finding is incomplete")
		}
		if _, duplicate := seen[id]; duplicate {
			return fmt.Errorf("review finding IDs must be unique")
		}
		seen[id] = struct{}{}
		if finding.Status == "resolved" && !validEvidenceRefs(finding.EvidenceRefs) {
			return fmt.Errorf("resolved findings require inspectable evidence refs")
		}
		if finding.Severity == "blocking" && finding.Status == "open" {
			hasOpenBlocking = true
		}
	}
	if receipt.Verdict == "GO" && hasOpenBlocking {
		return fmt.Errorf("GO receipt contains unresolved blocking findings")
	}
	if receipt.Verdict == "BLOCKED" && !hasOpenBlocking {
		return fmt.Errorf("BLOCKED receipt must include an open blocking finding")
	}
	seenSuperseded := map[int64]struct{}{}
	for _, id := range receipt.SupersedesReviewIDs {
		if id <= 0 {
			return fmt.Errorf("superseded review IDs must be positive")
		}
		if _, duplicate := seenSuperseded[id]; duplicate {
			return fmt.Errorf("superseded review IDs must be unique")
		}
		seenSuperseded[id] = struct{}{}
	}
	return nil
}

func validateIndependentReviewReceipt(repo RepoRef, status DevPRStatusResult, policy FinishReviewPolicy, recorder string, receipt IndependentReviewReceipt) error {
	if err := validateIndependentReviewReceiptHistory(repo, status.PRNumber, policy, recorder, receipt); err != nil {
		return err
	}
	if !strings.EqualFold(strings.TrimSpace(receipt.HeadSHA), strings.TrimSpace(status.HeadSHA)) || !strings.EqualFold(strings.TrimSpace(receipt.BaseSHA), strings.TrimSpace(status.BaseSHA)) || trimASCIIWhitespace(receipt.BaseRef) != trimASCIIWhitespace(status.Binding.BaseRef) {
		return fmt.Errorf("receipt head or base does not match current pull request")
	}
	return nil
}

func validEvidenceRefs(refs []string) bool {
	if len(refs) == 0 {
		return false
	}
	for _, ref := range refs {
		parsed, err := url.Parse(strings.TrimSpace(ref))
		if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
			return false
		}
	}
	return true
}

func nonEmptyStrings(values []string) bool {
	if len(values) == 0 {
		return false
	}
	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			return false
		}
	}
	return true
}

func containsFold(values []string, target string) bool {
	for _, value := range values {
		if strings.EqualFold(strings.TrimSpace(value), strings.TrimSpace(target)) {
			return true
		}
	}
	return false
}

func containsExactTrimmed(values []string, target string) bool {
	target = trimASCIIWhitespace(target)
	for _, value := range values {
		if trimASCIIWhitespace(value) == target {
			return true
		}
	}
	return false
}

func isFullCommitSHA(value string) bool {
	if len(value) != 40 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

// IsFullCommitSHA reports whether value is a complete 40-character commit ID.
// It intentionally does not trim whitespace or accept abbreviated object IDs.
func IsFullCommitSHA(value string) bool {
	return isFullCommitSHA(value)
}

type finishReview struct {
	ID          int64  `json:"id"`
	State       string `json:"state"`
	CommitID    string `json:"commit_id"`
	Body        string `json:"body"`
	SubmittedAt string `json:"submitted_at"`
	User        struct {
		Login string `json:"login"`
	} `json:"user"`
}

func decodePaginatedReviews(out []byte) ([]finishReview, error) {
	var pages [][]finishReview
	if err := json.Unmarshal(out, &pages); err == nil {
		reviews := make([]finishReview, 0)
		for _, page := range pages {
			reviews = append(reviews, page...)
		}
		return reviews, nil
	}
	var reviews []finishReview
	if err := json.Unmarshal(out, &reviews); err != nil {
		return nil, err
	}
	return reviews, nil
}
