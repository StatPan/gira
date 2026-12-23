package gira

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const ReviewReceiptReportSchemaVersion = "gira-review-receipt-report/v1"

type ReviewerRunVerdict struct {
	Action   string
	Notes    string
	TestGaps []string
}

type ReviewReceiptInput struct {
	Repo              RepoRef
	Ticket            int
	RunID             string
	StateRoot         string
	ReviewerID        string
	ImplementerID     string
	ImplementerKind   string
	ImplementerRunRef string
	VerdictOverride   string
	EvidenceRefs      []string
	Limitations       []string
	ResolveFindingIDs []string
	DryRun            bool
	Apply             bool
}

type ReviewReceiptReport struct {
	SchemaVersion string                    `json:"schema_version"`
	Command       string                    `json:"command"`
	Repo          string                    `json:"repo"`
	Ticket        int                       `json:"ticket"`
	PullRequest   int                       `json:"pull_request,omitempty"`
	RunID         string                    `json:"run_id"`
	Recorder      string                    `json:"recorder,omitempty"`
	Verdict       string                    `json:"verdict,omitempty"`
	DryRun        bool                      `json:"dry_run"`
	Applied       bool                      `json:"applied"`
	Receipt       *IndependentReviewReceipt `json:"receipt,omitempty"`
	Body          string                    `json:"body,omitempty"`
	NextStep      string                    `json:"next_step,omitempty"`
}

var reviewerResultFencePattern = regexp.MustCompile("(?s)```[ \t]*((?i:json))?[ \t]*\\n?(.*?)```")
var reviewerJSONFenceOpenPattern = regexp.MustCompile("(?i)```[ \t]*json\\b")
var reviewerResultLinePattern = regexp.MustCompile(`(?im)^\s*(?:recommended[_ ]action|verdict|decision)\s*[:=]\s*"?([a-z][a-z _-]*)"?\s*$`)

func BuildReviewReceiptReport(input ReviewReceiptInput, status *DevPRStatusResult, runner CommandRunner) (ReviewReceiptReport, error) {
	if runner == nil {
		runner = ExecCommandRunner{}
	}
	if !input.DryRun && !input.Apply {
		return ReviewReceiptReport{}, fmt.Errorf("run receipt requires --dry-run or --apply")
	}
	if input.DryRun && input.Apply {
		return ReviewReceiptReport{}, fmt.Errorf("use only one of --dry-run or --apply")
	}
	if !repoRefIsSet(input.Repo) {
		return ReviewReceiptReport{}, fmt.Errorf("repo is required")
	}
	runID := strings.TrimSpace(input.RunID)
	if runID == "" {
		return ReviewReceiptReport{}, fmt.Errorf("reviewer run id is required")
	}
	implementerID := strings.TrimSpace(input.ImplementerID)
	implementerRunRef := strings.TrimSpace(input.ImplementerRunRef)
	if implementerID == "" || implementerRunRef == "" {
		return ReviewReceiptReport{}, fmt.Errorf("implementer id and implementer run ref are required")
	}
	implementerKind := strings.ToLower(strings.TrimSpace(input.ImplementerKind))
	if implementerKind == "" {
		implementerKind = "ai"
	}
	if implementerKind != "ai" && implementerKind != "human" {
		return ReviewReceiptReport{}, fmt.Errorf("implementer kind must be ai or human")
	}
	reviewerID := strings.TrimSpace(input.ReviewerID)
	if reviewerID == "" {
		reviewerID = runID
	}
	resolveFindingIDs := uniqueNonEmptyStrings(input.ResolveFindingIDs)
	if len(resolveFindingIDs) > 0 && strings.TrimSpace(input.ReviewerID) == "" {
		return ReviewReceiptReport{}, fmt.Errorf("--reviewer-id is required when --resolve is used so findings stay bound to the same reviewer identity")
	}

	manifest, _, err := selectRunManifest(RunSelectInput{Repo: input.Repo, Ticket: input.Ticket, RunID: runID, StateRoot: input.StateRoot})
	if err != nil {
		return ReviewReceiptReport{}, err
	}
	if manifest == nil {
		return ReviewReceiptReport{}, fmt.Errorf("reviewer run %q was not found for ticket #%d", runID, input.Ticket)
	}
	refreshed, _ := RefreshRunManifest(*manifest, time.Now().UTC())
	manifest = &refreshed
	ticket := input.Ticket
	if ticket <= 0 {
		ticket = manifest.Ticket
	}
	if ticket <= 0 {
		return ReviewReceiptReport{}, fmt.Errorf("ticket is required")
	}
	if manifest.Ticket != ticket {
		return ReviewReceiptReport{}, fmt.Errorf("run %q belongs to ticket #%d, not #%d", runID, manifest.Ticket, ticket)
	}
	if !strings.EqualFold(strings.TrimSpace(manifest.Role), "reviewer") {
		return ReviewReceiptReport{}, fmt.Errorf("run %q role is %q; a reviewer run is required", runID, manifest.Role)
	}
	if !strings.EqualFold(strings.TrimSpace(manifest.Status), "completed") {
		return ReviewReceiptReport{}, fmt.Errorf("run %q status is %q; a completed reviewer run is required", runID, manifest.Status)
	}
	if manifest.PullRequest <= 0 || !isFullCommitSHA(manifest.HeadSHA) || !isFullCommitSHA(manifest.BaseSHA) || strings.TrimSpace(manifest.BaseRef) == "" {
		return ReviewReceiptReport{}, fmt.Errorf("run %q has no reviewed pull request binding; start a new reviewer run so the reviewed head and base are recorded", runID)
	}
	resultPath := strings.TrimSpace(manifest.ResultPath)
	if resultPath == "" {
		resultPath = filepath.Join(filepath.Dir(manifest.ManifestPath), "result.md")
	}
	resultBytes, err := os.ReadFile(resultPath)
	if err != nil {
		return ReviewReceiptReport{}, fmt.Errorf("read reviewer result: %w", err)
	}

	verdict, err := reviewReceiptVerdict(string(resultBytes), input.VerdictOverride)
	if err != nil {
		return ReviewReceiptReport{}, err
	}
	if status == nil {
		fetched, err := DevPRStatus(input.Repo, ticket, runner)
		if err != nil {
			return ReviewReceiptReport{}, fmt.Errorf("read linked pull request: %w", err)
		}
		status = &fetched
	}
	if status.PRNumber <= 0 {
		return ReviewReceiptReport{}, fmt.Errorf("ticket #%d has no linked pull request", ticket)
	}
	if strings.TrimSpace(status.State) != "" && !strings.EqualFold(strings.TrimSpace(status.State), "OPEN") {
		return ReviewReceiptReport{}, fmt.Errorf("linked pull request #%d state is %q; a review can be posted only to an open pull request", status.PRNumber, status.State)
	}
	if !status.Binding.Trusted || strings.HasPrefix(strings.TrimSpace(status.Binding.Source), "ambiguous_") {
		return ReviewReceiptReport{}, fmt.Errorf("linked pull request #%d binding is ambiguous or untrusted; resolve the linked pull request before posting a receipt", status.PRNumber)
	}
	if !isFullCommitSHA(status.HeadSHA) || !isFullCommitSHA(status.BaseSHA) || strings.TrimSpace(status.Binding.BaseRef) == "" {
		return ReviewReceiptReport{}, fmt.Errorf("linked pull request head, base, or base ref is unavailable")
	}
	if manifest.PullRequest != status.PRNumber ||
		!strings.EqualFold(strings.TrimSpace(manifest.HeadSHA), strings.TrimSpace(status.HeadSHA)) ||
		strings.TrimSpace(manifest.BaseRef) != strings.TrimSpace(status.Binding.BaseRef) ||
		!strings.EqualFold(strings.TrimSpace(manifest.BaseSHA), strings.TrimSpace(status.BaseSHA)) {
		return ReviewReceiptReport{}, fmt.Errorf("reviewer run %q reviewed PR #%d at head %s (base %s %s), but the linked pull request is now #%d at head %s (base %s %s); start a new reviewer run for the current head and base",
			runID, manifest.PullRequest, valueOrUnknown(manifest.HeadSHA), valueOrUnknown(manifest.BaseRef), valueOrUnknown(manifest.BaseSHA),
			status.PRNumber, valueOrUnknown(status.HeadSHA), valueOrUnknown(status.Binding.BaseRef), valueOrUnknown(status.BaseSHA))
	}

	recorder, err := reviewReceiptRecorder(runner)
	if err != nil {
		return ReviewReceiptReport{}, err
	}
	author := strings.TrimSpace(status.Author)
	if author == "" {
		author, err = reviewReceiptAuthor(input.Repo, status.PRNumber, runner)
		if err != nil {
			return ReviewReceiptReport{}, err
		}
	}
	if author == "" {
		return ReviewReceiptReport{}, fmt.Errorf("pull request author is unavailable; cannot verify recorder independence")
	}
	if strings.EqualFold(author, recorder) {
		return ReviewReceiptReport{}, fmt.Errorf("recorder %q is the pull request author; post the receipt from a separate reviewer account", recorder)
	}
	policy := resolveFinishReviewPolicy(input.Repo, *status, runner)
	if policy.ValidationError != "" {
		return ReviewReceiptReport{}, fmt.Errorf("repository finish-review policy is invalid: %s", policy.ValidationError)
	}
	if policy.Value != FinishReviewPolicyRecordedIndependent || policy.RecordedReview == nil {
		return ReviewReceiptReport{}, fmt.Errorf("repository finish_review_policy is %q; a recorded receipt is only accepted when the base-branch policy is %s", policy.Value, FinishReviewPolicyRecordedIndependent)
	}
	if !containsFold(policy.RecordedReview.AllowedRecorders, recorder) {
		return ReviewReceiptReport{}, fmt.Errorf("recorder %q is not in recorded_review.allowed_recorders; finish would ignore this receipt", recorder)
	}
	if !containsExactTrimmed(policy.RecordedReview.AllowedBaseBranches, status.Binding.BaseRef) {
		return ReviewReceiptReport{}, fmt.Errorf("base branch %q is not in recorded_review.allowed_base_branches; finish would ignore this receipt", status.Binding.BaseRef)
	}

	evidenceRefs := append([]string(nil), input.EvidenceRefs...)
	pullURL := strings.TrimSpace(status.PRURL)
	if pullURL == "" {
		pullURL = fmt.Sprintf("https://github.com/%s/pull/%d", input.Repo.FullName(), status.PRNumber)
	}
	evidenceRefs = append([]string{pullURL}, evidenceRefs...)
	resolutionFindings := []IndependentReviewFinding{}
	if len(resolveFindingIDs) > 0 {
		resolutionFindings, err = reviewReceiptResolutionFindings(input.Repo, *status, policy, recorder, reviewerID, runID, pullURL, evidenceRefs, resolveFindingIDs, runner)
		if err != nil {
			return ReviewReceiptReport{}, err
		}
	}
	limitations := append([]string(nil), input.Limitations...)
	if verdict.Action == "request_changes" && len(verdict.TestGaps) > 0 {
		limitations = append(limitations, verdict.TestGaps...)
	}
	if len(limitations) == 0 {
		limitations = append(limitations, "This receipt records a reviewer run result; it does not prove the reviewer model or identity.")
	}

	receipt := IndependentReviewReceipt{
		SchemaVersion: IndependentReviewReceiptSchema,
		Repository:    input.Repo.FullName(),
		PullRequest:   status.PRNumber,
		HeadSHA:       status.HeadSHA,
		BaseRef:       status.Binding.BaseRef,
		BaseSHA:       status.BaseSHA,
		Verdict:       "GO",
		Reviewer: IndependentReviewIdentity{
			ID:     reviewerID,
			Kind:   "ai",
			RunRef: "gira-run:" + runID,
		},
		Implementer: IndependentReviewIdentity{
			ID:     implementerID,
			Kind:   implementerKind,
			RunRef: implementerRunRef,
		},
		Recorder:     recorder,
		Independent:  true,
		EvidenceRefs: evidenceRefs,
		Findings:     resolutionFindings,
		Limitations:  limitations,
	}
	switch verdict.Action {
	case "approve":
	case "request_changes":
		receipt.Verdict = "BLOCKED"
		summary := strings.TrimSpace(verdict.Notes)
		if summary == "" {
			summary = "Reviewer requested changes."
		}
		receipt.Findings = append(receipt.Findings, IndependentReviewFinding{
			ID:           "review-result",
			Severity:     "blocking",
			Status:       "open",
			Summary:      summary,
			EvidenceRefs: []string{pullURL},
		})
	default:
		return ReviewReceiptReport{}, fmt.Errorf("unsupported reviewer action %q", verdict.Action)
	}
	if err := validateIndependentReviewReceipt(input.Repo, *status, policy, recorder, receipt); err != nil {
		return ReviewReceiptReport{}, fmt.Errorf("generated receipt does not satisfy the verifier: %w", err)
	}
	encoded, err := json.MarshalIndent(receipt, "", "  ")
	if err != nil {
		return ReviewReceiptReport{}, err
	}
	body := IndependentReviewReceiptMarker + "\n" + string(encoded) + "\n"
	report := ReviewReceiptReport{
		SchemaVersion: ReviewReceiptReportSchemaVersion,
		Command:       "run receipt",
		Repo:          input.Repo.FullName(),
		Ticket:        ticket,
		PullRequest:   status.PRNumber,
		RunID:         runID,
		Recorder:      recorder,
		Verdict:       receipt.Verdict,
		DryRun:        input.DryRun,
		Receipt:       &receipt,
		Body:          body,
	}
	if input.DryRun {
		report.NextStep = reviewReceiptApplyCommand(input, runID, reviewerID, implementerKind, ticket, resolveFindingIDs)
		return report, nil
	}
	if err := postReviewReceipt(input.Repo, *status, body, runner); err != nil {
		return report, err
	}
	report.Applied = true
	report.NextStep = fmt.Sprintf("gira ticket finish %d --dry-run", ticket)
	return report, nil
}

func reviewReceiptApplyCommand(input ReviewReceiptInput, runID string, reviewerID string, implementerKind string, ticket int, resolveFindingIDs []string) string {
	parts := []string{
		"gira", "run", "receipt",
		"--id", QuoteShellArg(runID),
		"--repo", QuoteShellArg(input.Repo.FullName()),
		"--ticket", strconv.Itoa(ticket),
		"--reviewer-id", QuoteShellArg(reviewerID),
		"--implementer-id", QuoteShellArg(strings.TrimSpace(input.ImplementerID)),
		"--implementer-run-ref", QuoteShellArg(strings.TrimSpace(input.ImplementerRunRef)),
	}
	if implementerKind != "ai" {
		parts = append(parts, "--implementer-kind", QuoteShellArg(implementerKind))
	}
	if strings.TrimSpace(input.StateRoot) != "" {
		parts = append(parts, "--state-root", QuoteShellArg(strings.TrimSpace(input.StateRoot)))
	}
	if strings.TrimSpace(input.VerdictOverride) != "" {
		parts = append(parts, "--verdict", QuoteShellArg(strings.TrimSpace(input.VerdictOverride)))
	}
	for _, ref := range input.EvidenceRefs {
		parts = append(parts, "--evidence-ref", QuoteShellArg(strings.TrimSpace(ref)))
	}
	for _, limitation := range input.Limitations {
		parts = append(parts, "--limitation", QuoteShellArg(strings.TrimSpace(limitation)))
	}
	for _, id := range resolveFindingIDs {
		parts = append(parts, "--resolve", QuoteShellArg(id))
	}
	parts = append(parts, "--apply")
	return strings.Join(parts, " ")
}

func postReviewReceipt(repo RepoRef, status DevPRStatusResult, body string, runner CommandRunner) error {
	out, err := runner.Run("gh", "api", "--method", "POST",
		fmt.Sprintf("repos/%s/pulls/%d/reviews", repo.FullName(), status.PRNumber),
		"-f", "commit_id="+status.HeadSHA,
		"-f", "event=COMMENT",
		"-f", "body="+body,
	)
	if err != nil {
		return fmt.Errorf("post review receipt: %w", err)
	}
	var posted struct {
		ID       int64  `json:"id"`
		CommitID string `json:"commit_id"`
		State    string `json:"state"`
	}
	if err := json.Unmarshal(out, &posted); err != nil {
		return fmt.Errorf("decode posted review: %w", err)
	}
	if posted.ID <= 0 {
		return fmt.Errorf("posted review did not return a review id")
	}
	if !strings.EqualFold(strings.TrimSpace(posted.CommitID), strings.TrimSpace(status.HeadSHA)) {
		return fmt.Errorf("posted review is bound to commit %q, not reviewed head %q", posted.CommitID, status.HeadSHA)
	}
	if !strings.EqualFold(strings.TrimSpace(posted.State), "COMMENTED") {
		return fmt.Errorf("posted review state is %q, want COMMENTED", posted.State)
	}
	return nil
}

func reviewReceiptResolutionFindings(repo RepoRef, status DevPRStatusResult, policy FinishReviewPolicy, recorder string, reviewerID string, runID string, pullURL string, evidenceRefs []string, findingIDs []string, runner CommandRunner) ([]IndependentReviewFinding, error) {
	reviews, err := fetchFinishReviews(repo, status.PRNumber, runner)
	if err != nil {
		return nil, fmt.Errorf("read recorded reviews to resolve findings: %w", err)
	}
	open := map[string]struct{}{}
	for _, review := range reviews {
		receipt, marked, err := decodeIndependentReviewReceipt(review.Body)
		if !marked || err != nil {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(review.User.Login), recorder) ||
			!strings.EqualFold(strings.TrimSpace(receipt.Reviewer.ID), reviewerID) {
			continue
		}
		if validateIndependentReviewReceiptHistory(repo, status.PRNumber, policy, recorder, receipt) != nil {
			continue
		}
		for _, finding := range receipt.Findings {
			if finding.Severity != "blocking" {
				continue
			}
			if finding.Status == "open" {
				open[finding.ID] = struct{}{}
			} else {
				delete(open, finding.ID)
			}
		}
	}
	findings := make([]IndependentReviewFinding, 0, len(findingIDs))
	for _, id := range findingIDs {
		if _, exists := open[id]; !exists {
			return nil, fmt.Errorf("no open blocking finding %q from reviewer %q recorded by %s", id, reviewerID, recorder)
		}
		findings = append(findings, IndependentReviewFinding{
			ID:           id,
			Severity:     "blocking",
			Status:       "resolved",
			Summary:      fmt.Sprintf("Resolved by reviewer run %s.", runID),
			EvidenceRefs: append([]string(nil), evidenceRefs...),
		})
	}
	return findings, nil
}

func reviewReceiptVerdict(text string, override string) (ReviewerRunVerdict, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return ReviewerRunVerdict{}, fmt.Errorf("reviewer result is empty")
	}
	if reviewerJSONFenceOpenPattern.MatchString(text) && strings.Count(text, "```")%2 != 0 {
		return ReviewerRunVerdict{}, fmt.Errorf("reviewer result has an unterminated json fence; refusing to infer a verdict from it")
	}
	overrideAction := ""
	if value := strings.TrimSpace(override); value != "" {
		overrideAction = normalizeReviewerAction(value)
		if overrideAction != "approve" && overrideAction != "request_changes" {
			return ReviewerRunVerdict{}, fmt.Errorf("verdict must be approve or request_changes")
		}
	}
	verdicts := []ReviewerRunVerdict{}
	for _, match := range reviewerResultFencePattern.FindAllStringSubmatch(text, -1) {
		body := match[2]
		parsed, ok, err := parseReviewerResultJSON(body, strings.EqualFold(match[1], "json") || strings.HasPrefix(strings.TrimSpace(body), "{"))
		if err != nil {
			return ReviewerRunVerdict{}, err
		}
		if ok {
			verdicts = append(verdicts, parsed)
		}
	}
	if strings.HasPrefix(text, "{") {
		parsed, ok, err := parseReviewerResultJSON(text, true)
		if err != nil {
			return ReviewerRunVerdict{}, err
		}
		if ok {
			verdicts = append(verdicts, parsed)
		}
	}
	for _, match := range reviewerResultLinePattern.FindAllStringSubmatch(text, -1) {
		action := normalizeReviewerAction(match[1])
		if action == "" {
			continue
		}
		verdicts = append(verdicts, ReviewerRunVerdict{Action: action})
	}
	if len(verdicts) == 0 {
		if overrideAction != "" {
			return ReviewerRunVerdict{Action: overrideAction}, nil
		}
		return ReviewerRunVerdict{}, fmt.Errorf("reviewer result has no approve or request_changes verdict")
	}
	first := verdicts[0]
	for _, candidate := range verdicts[1:] {
		if candidate.Action != first.Action {
			return ReviewerRunVerdict{}, fmt.Errorf("reviewer result has conflicting verdicts: %s and %s", first.Action, candidate.Action)
		}
		if first.Notes == "" {
			first.Notes = candidate.Notes
		}
		if len(first.TestGaps) == 0 {
			first.TestGaps = candidate.TestGaps
		}
	}
	if first.Action != "approve" && first.Action != "request_changes" {
		return ReviewerRunVerdict{}, fmt.Errorf("reviewer action %q cannot be recorded as a receipt", first.Action)
	}
	if overrideAction != "" && overrideAction != first.Action {
		return ReviewerRunVerdict{}, fmt.Errorf("--verdict %s contradicts the reviewer result verdict %s; reconcile the reviewer result instead of overriding it", overrideAction, first.Action)
	}
	return first, nil
}

func parseReviewerResultJSON(text string, strict bool) (ReviewerRunVerdict, bool, error) {
	fields, err := reviewerJSONFields(text)
	if err != nil {
		if strict {
			return ReviewerRunVerdict{}, false, fmt.Errorf("reviewer result JSON is malformed; refusing to infer a verdict from it")
		}
		return ReviewerRunVerdict{}, false, nil
	}
	recommended, hasRecommended, err := reviewerJSONStringField(fields, "recommended_action")
	if err != nil {
		return ReviewerRunVerdict{}, false, err
	}
	verdict, hasVerdict, err := reviewerJSONStringField(fields, "verdict")
	if err != nil {
		return ReviewerRunVerdict{}, false, err
	}
	if !hasRecommended && !hasVerdict {
		return ReviewerRunVerdict{}, false, nil
	}
	recommended = normalizeReviewerAction(recommended)
	verdict = normalizeReviewerAction(verdict)
	if recommended != "" && verdict != "" && recommended != verdict {
		return ReviewerRunVerdict{}, false, fmt.Errorf("reviewer result has conflicting verdicts: %s and %s", recommended, verdict)
	}
	action := recommended
	if action == "" {
		action = verdict
	}
	if action == "" {
		return ReviewerRunVerdict{}, false, nil
	}
	notes, _, _ := reviewerJSONStringField(fields, "reviewer_notes")
	if strings.TrimSpace(notes) == "" {
		notes, _, _ = reviewerJSONStringField(fields, "notes")
	}
	return ReviewerRunVerdict{Action: action, Notes: strings.TrimSpace(notes), TestGaps: reviewerJSONStringList(fields["test_gaps"])}, true, nil
}

func reviewerJSONFields(text string) (map[string]json.RawMessage, error) {
	decoder := json.NewDecoder(strings.NewReader(text))
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	if delim, ok := token.(json.Delim); !ok || delim != '{' {
		return nil, fmt.Errorf("reviewer result JSON is not an object")
	}
	fields := map[string]json.RawMessage{}
	seenVerdicts := map[string]struct{}{}
	for decoder.More() {
		keyToken, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		key, ok := keyToken.(string)
		if !ok {
			return nil, fmt.Errorf("reviewer result JSON has a non-string key")
		}
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			return nil, err
		}
		lower := strings.ToLower(strings.TrimSpace(key))
		if lower == "verdict" || lower == "recommended_action" {
			if _, duplicate := seenVerdicts[lower]; duplicate {
				return nil, fmt.Errorf("reviewer result has duplicate %q fields", lower)
			}
			seenVerdicts[lower] = struct{}{}
		}
		fields[lower] = raw
	}
	if _, err := decoder.Token(); err != nil {
		return nil, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, fmt.Errorf("reviewer result JSON has trailing content")
	}
	return fields, nil
}

func reviewerJSONStringField(fields map[string]json.RawMessage, name string) (string, bool, error) {
	raw, ok := fields[name]
	if !ok {
		return "", false, nil
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", true, fmt.Errorf("reviewer result field %q must be a string", name)
	}
	return value, true, nil
}

func reviewerJSONStringList(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var list []string
	if err := json.Unmarshal(raw, &list); err == nil {
		return list
	}
	var value string
	if err := json.Unmarshal(raw, &value); err == nil && strings.TrimSpace(value) != "" {
		return []string{value}
	}
	return nil
}

func normalizeReviewerAction(value string) string {
	normalized := strings.ToLower(strings.TrimSpace(value))
	normalized = strings.ReplaceAll(normalized, "-", "_")
	normalized = strings.ReplaceAll(normalized, " ", "_")
	switch normalized {
	case "approve", "approved":
		return "approve"
	case "request_changes", "request_changes_requested", "changes_requested":
		return "request_changes"
	default:
		return normalized
	}
}

func reviewReceiptRecorder(runner CommandRunner) (string, error) {
	out, err := runner.Run("gh", "api", "user", "--jq", ".login")
	if err != nil {
		return "", fmt.Errorf("read authenticated recorder: %w", err)
	}
	login := strings.TrimSpace(string(out))
	if login == "" {
		return "", fmt.Errorf("authenticated recorder login is empty")
	}
	return login, nil
}

func reviewReceiptAuthor(repo RepoRef, pullRequest int, runner CommandRunner) (string, error) {
	out, err := runner.Run("gh", "pr", "view", strconv.Itoa(pullRequest), "--repo", repo.FullName(), "--json", "author", "--jq", ".author.login")
	if err != nil {
		return "", fmt.Errorf("read pull request author: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

func uniqueNonEmptyStrings(values []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func FormatReviewReceiptReport(report ReviewReceiptReport) string {
	mode := "dry-run"
	if report.Applied {
		mode = "applied"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "run receipt: run=%s ticket=#%d pr=%d verdict=%s recorder=%s mode=%s\n", report.RunID, report.Ticket, report.PullRequest, report.Verdict, report.Recorder, mode)
	if report.Body != "" {
		fmt.Fprintf(&b, "receipt body:\n%s", report.Body)
	}
	if report.NextStep != "" {
		fmt.Fprintf(&b, "next step: %s\n", report.NextStep)
	}
	return b.String()
}
