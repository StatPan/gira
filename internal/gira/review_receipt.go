package gira

import (
	"encoding/json"
	"fmt"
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
	ImplementerID     string
	ImplementerKind   string
	ImplementerRunRef string
	VerdictOverride   string
	EvidenceRefs      []string
	Limitations       []string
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

var reviewerResultFencePattern = regexp.MustCompile("(?s)```(?:json)?\\s*(.*?)```")
var reviewerResultLinePattern = regexp.MustCompile(`(?im)^\s*(?:recommended[_ ]action|verdict|decision)\s*[:=]\s*"?([a-z][a-z _-]*)"?\s*$`)

type reviewerResultDocument struct {
	RecommendedAction string   `json:"recommended_action"`
	Verdict           string   `json:"verdict"`
	ReviewerNotes     string   `json:"reviewer_notes"`
	Notes             string   `json:"notes"`
	TestGaps          []string `json:"test_gaps"`
}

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
	if !isFullCommitSHA(status.HeadSHA) || !isFullCommitSHA(status.BaseSHA) || strings.TrimSpace(status.Binding.BaseRef) == "" {
		return ReviewReceiptReport{}, fmt.Errorf("linked pull request head, base, or base ref is unavailable")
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

	evidenceRefs := append([]string(nil), input.EvidenceRefs...)
	pullURL := strings.TrimSpace(status.PRURL)
	if pullURL == "" {
		pullURL = fmt.Sprintf("https://github.com/%s/pull/%d", input.Repo.FullName(), status.PRNumber)
	}
	evidenceRefs = append([]string{pullURL}, evidenceRefs...)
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
			ID:     runID,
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
		Findings:     []IndependentReviewFinding{},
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
	if err := validateIndependentReviewReceipt(input.Repo, *status, reviewReceiptValidationPolicy(recorder, status.Binding.BaseRef), recorder, receipt); err != nil {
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
		report.NextStep = fmt.Sprintf("gira run receipt --id %s --repo %s --ticket %d --implementer-id %s --implementer-run-ref %s --apply", QuoteShellArg(runID), QuoteShellArg(input.Repo.FullName()), ticket, QuoteShellArg(implementerID), QuoteShellArg(implementerRunRef))
		return report, nil
	}
	if _, err := runner.Run("gh", "pr", "review", strconv.Itoa(status.PRNumber), "--repo", input.Repo.FullName(), "--comment", "--body", body); err != nil {
		return report, fmt.Errorf("post review receipt: %w", err)
	}
	report.Applied = true
	report.NextStep = fmt.Sprintf("gira ticket finish %d --dry-run", ticket)
	return report, nil
}

func reviewReceiptVerdict(text string, override string) (ReviewerRunVerdict, error) {
	if value := strings.TrimSpace(override); value != "" {
		action := normalizeReviewerAction(value)
		if action != "approve" && action != "request_changes" {
			return ReviewerRunVerdict{}, fmt.Errorf("verdict must be approve or request_changes")
		}
		return ReviewerRunVerdict{Action: action}, nil
	}
	verdicts := []ReviewerRunVerdict{}
	for _, match := range reviewerResultFencePattern.FindAllStringSubmatch(text, -1) {
		if parsed, ok := parseReviewerResultJSON(match[1]); ok {
			verdicts = append(verdicts, parsed)
		}
	}
	if strings.HasPrefix(strings.TrimSpace(text), "{") {
		if parsed, ok := parseReviewerResultJSON(text); ok {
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
	return first, nil
}

func parseReviewerResultJSON(text string) (ReviewerRunVerdict, bool) {
	var document reviewerResultDocument
	if err := json.Unmarshal([]byte(text), &document); err != nil {
		return ReviewerRunVerdict{}, false
	}
	action := document.RecommendedAction
	if strings.TrimSpace(action) == "" {
		action = document.Verdict
	}
	action = normalizeReviewerAction(action)
	if action == "" {
		return ReviewerRunVerdict{}, false
	}
	notes := strings.TrimSpace(document.ReviewerNotes)
	if notes == "" {
		notes = strings.TrimSpace(document.Notes)
	}
	return ReviewerRunVerdict{Action: action, Notes: notes, TestGaps: append([]string(nil), document.TestGaps...)}, true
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

func reviewReceiptValidationPolicy(recorder string, baseRef string) FinishReviewPolicy {
	return FinishReviewPolicy{
		Value:  FinishReviewPolicyRecordedIndependent,
		Source: "run_receipt",
		RecordedReview: &RecordedReviewConfig{
			AllowedRecorders:    []string{recorder},
			AllowedBaseBranches: []string{baseRef},
		},
	}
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
