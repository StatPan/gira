package gira

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const GoalFinishReadinessSchemaVersion = "goal-finish-readiness/v2"
const GoalFinishReceiptSchemaVersion = "goal-finish-receipt/v1"

type GoalFinishInput struct {
	Repo     RepoRef `json:"repo"`
	Goal     int     `json:"goal"`
	DryRun   bool    `json:"dry_run"`
	Apply    bool    `json:"apply,omitempty"`
	Terminal string  `json:"terminal,omitempty"`
}

type GoalFinishReport struct {
	Command    string              `json:"command"`
	Repo       string              `json:"repo"`
	Goal       int                 `json:"goal"`
	DryRun     bool                `json:"dry_run"`
	Apply      bool                `json:"apply,omitempty"`
	Readiness  GoalFinishReadiness `json:"readiness"`
	Receipt    GoalFinishReceipt   `json:"receipt"`
	Actions    []GoalFinishAction  `json:"actions,omitempty"`
	NextAction string              `json:"next_action"`
	NextStep   string              `json:"next_step"`
}

type GoalFinishAction struct {
	Action string `json:"action"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

type goalFinishMutationPlan struct {
	Actions      []GoalFinishAction
	AddLabels    []string
	RemoveLabels []string
	CommentDone  bool
	CloseGoal    bool
}

type GoalFinishReadiness struct {
	SchemaVersion          string                    `json:"schema_version"`
	Repository             string                    `json:"repository"`
	Goal                   GoalStatusIssue           `json:"goal"`
	Ready                  bool                      `json:"ready"`
	TerminalRecommendation string                    `json:"terminal_recommendation"`
	Counts                 map[string]int            `json:"counts"`
	DiscoveryComplete      bool                      `json:"discovery_complete"`
	StatusComplete         bool                      `json:"status_complete"`
	AcquisitionFailures    []GoalStatusFailure       `json:"acquisition_failures,omitempty"`
	KnownRemainingOpenWork int                       `json:"known_remaining_open_work"`
	RemainingOpenWork      *int                      `json:"remaining_open_work"`
	Children               []GoalFinishChildEvidence `json:"children"`
	Blockers               []string                  `json:"blockers"`
	Warnings               []string                  `json:"warnings,omitempty"`
	HandoffReceiptPresent  bool                      `json:"handoff_receipt_present"`
	NextAction             string                    `json:"next_action"`
	NextStep               string                    `json:"next_step"`
}

type GoalFinishChildEvidence struct {
	Number            int      `json:"number"`
	Title             string   `json:"title"`
	State             string   `json:"state"`
	Status            string   `json:"status"`
	Category          string   `json:"category"`
	StatusAvailable   bool     `json:"status_available"`
	PRNumber          int      `json:"pr_number,omitempty"`
	PRURL             string   `json:"pr_url,omitempty"`
	PRState           string   `json:"pr_state,omitempty"`
	PRHeadSHA         string   `json:"pr_head_sha,omitempty"`
	ChecksStatus      string   `json:"checks_status,omitempty"`
	ReviewStatus      string   `json:"review_status,omitempty"`
	ReceiptPresent    bool     `json:"receipt_present"`
	PlanningOnly      bool     `json:"planning_only,omitempty"`
	PRNotRequired     bool     `json:"pr_not_required,omitempty"`
	ChecksNotRequired bool     `json:"checks_not_required,omitempty"`
	Evidence          []string `json:"evidence,omitempty"`
	Blockers          []string `json:"blockers,omitempty"`
	URL               string   `json:"url,omitempty"`
}

type GoalFinishReceipt struct {
	SchemaVersion          string          `json:"schema_version"`
	FinishedAt             string          `json:"finished_at"`
	Repository             string          `json:"repository"`
	Goal                   GoalStatusIssue `json:"goal"`
	Ready                  bool            `json:"ready"`
	TerminalRecommendation string          `json:"terminal_recommendation"`
	ChildSummary           map[string]int  `json:"child_summary"`
	Blockers               []string        `json:"blockers,omitempty"`
	Warnings               []string        `json:"warnings,omitempty"`
	FinalState             string          `json:"final_state"`
	Target                 string          `json:"target"`
	RenderedBody           string          `json:"rendered_body"`
}

var goalFinishReceiptNow = func() time.Time { return time.Now().UTC() }

func BuildGoalFinishReport(input GoalFinishInput, runner CommandRunner) (GoalFinishReport, error) {
	if runner == nil {
		runner = ExecCommandRunner{}
	}
	goalNumber, _, err := ResolveGoalNumber(input.Repo, input.Goal, runner)
	if err != nil {
		return GoalFinishReport{}, err
	}
	input.Goal = goalNumber
	if input.DryRun == input.Apply {
		return GoalFinishReport{}, fmt.Errorf("exactly one of --dry-run or --apply is required")
	}
	terminal := strings.TrimSpace(input.Terminal)
	if terminal == "" {
		terminal = "auto"
	}
	if !validGoalTerminalRecommendation(terminal) {
		return GoalFinishReport{}, fmt.Errorf("--terminal must be one of done, human_review, blocked, superseded, abandoned")
	}
	status, err := BuildGoalStatusReport(GoalStatusInput{Repo: input.Repo, Goal: input.Goal}, runner)
	if err != nil {
		return GoalFinishReport{}, err
	}
	readiness := buildGoalFinishReadiness(input.Repo, status, terminal, runner)
	receipt := buildGoalFinishReceipt(readiness)
	report := GoalFinishReport{
		Command:    "goal finish",
		Repo:       input.Repo.FullName(),
		Goal:       input.Goal,
		DryRun:     input.DryRun,
		Apply:      input.Apply,
		Readiness:  readiness,
		Receipt:    receipt,
		Actions:    []GoalFinishAction{},
		NextAction: readiness.NextAction,
		NextStep:   readiness.NextStep,
	}
	if !status.DiscoveryComplete || !status.StatusComplete {
		return report, nil
	}
	plan, err := goalFinishActions(input, readiness, runner)
	if err != nil {
		return GoalFinishReport{}, err
	}
	report.Actions = plan.Actions
	if input.Apply {
		report, err = applyGoalFinish(input, readiness, receipt, plan, report, runner)
	}
	return report, err
}

func validGoalTerminalRecommendation(value string) bool {
	switch value {
	case "auto", "done", "human_review", "blocked", "superseded", "abandoned":
		return true
	default:
		return false
	}
}

func buildGoalFinishReadiness(repo RepoRef, status GoalStatusReport, terminal string, runner CommandRunner) GoalFinishReadiness {
	readiness := GoalFinishReadiness{
		SchemaVersion:          GoalFinishReadinessSchemaVersion,
		Repository:             repo.FullName(),
		Goal:                   status.Goal,
		Counts:                 copyStringIntMap(status.Counts),
		DiscoveryComplete:      status.DiscoveryComplete,
		StatusComplete:         status.StatusComplete,
		AcquisitionFailures:    append([]GoalStatusFailure(nil), status.AcquisitionFailures...),
		KnownRemainingOpenWork: status.KnownRemainingAutonomousWork,
		RemainingOpenWork:      status.RemainingAutonomousWork,
		Children:               []GoalFinishChildEvidence{},
		Blockers:               []string{},
		Warnings:               []string{},
	}
	readiness.HandoffReceiptPresent = goalFinishGoalReceiptPresent(repo, status.Goal.Number, runner)
	if !status.DiscoveryComplete {
		readiness.Blockers = appendUniqueStrings(readiness.Blockers, "child_discovery_incomplete")
	}
	if !status.StatusComplete {
		readiness.Blockers = appendUniqueStrings(readiness.Blockers, "child_status_incomplete")
	}
	if !status.DiscoveryComplete || !status.StatusComplete {
		for _, child := range status.Children {
			evidence := GoalFinishChildEvidence{
				Number: child.Number, Title: child.Title, State: child.State, Status: child.Status,
				Category: child.Category, StatusAvailable: child.StatusAvailable,
				PRNumber: child.PRNumber, PRURL: child.PRURL, PRState: child.PRState,
				ChecksStatus: child.ChecksStatus, ReviewStatus: child.ReviewStatus, URL: child.URL,
			}
			if !child.StatusAvailable {
				evidence.Blockers = []string{fmt.Sprintf("child_%d_status_unavailable", child.Number)}
			}
			readiness.Children = append(readiness.Children, evidence)
			readiness.Blockers = appendUniqueStrings(readiness.Blockers, evidence.Blockers...)
		}
		readiness.TerminalRecommendation = goalTerminalRecommendation(terminal, readiness)
		readiness.Ready = false
		readiness.NextAction, readiness.NextStep = goalFinishNextStep(repo, readiness)
		return readiness
	}
	for _, child := range status.Children {
		evidence := goalFinishChildEvidence(repo, child, runner)
		readiness.Children = append(readiness.Children, evidence)
		readiness.Blockers = appendUniqueStrings(readiness.Blockers, evidence.Blockers...)
	}
	if status.DiscoveryComplete && status.StatusComplete && status.Counts["total"] == 0 {
		readiness.Blockers = appendUniqueStrings(readiness.Blockers, "no_child_tickets")
	}
	readiness.TerminalRecommendation = goalTerminalRecommendation(terminal, readiness)
	readiness.Ready = len(readiness.Blockers) == 0 && readiness.TerminalRecommendation == "done"
	readiness.NextAction, readiness.NextStep = goalFinishNextStep(repo, readiness)
	return readiness
}

func goalFinishChildEvidence(repo RepoRef, child GoalStatusChild, runner CommandRunner) GoalFinishChildEvidence {
	evidence := GoalFinishChildEvidence{
		Number:          child.Number,
		Title:           child.Title,
		State:           child.State,
		Status:          child.Status,
		Category:        child.Category,
		StatusAvailable: child.StatusAvailable,
		PRNumber:        child.PRNumber,
		PRURL:           child.PRURL,
		PRState:         child.PRState,
		PRHeadSHA:       child.PRHeadSHA,
		ChecksStatus:    child.ChecksStatus,
		ReviewStatus:    child.ReviewStatus,
		URL:             child.URL,
	}
	if !child.StatusAvailable {
		evidence.Blockers = []string{fmt.Sprintf("child_%d_status_unavailable", child.Number)}
		return evidence
	}
	receipt := goalFinishChildReceiptEvidence(repo, child, runner)
	evidence.ReceiptPresent = receipt.Present
	evidence.PlanningOnly = receipt.PlanningOnly
	evidence.PRNotRequired = receipt.PRNotRequired
	evidence.ChecksNotRequired = receipt.ChecksNotRequired
	if child.PRNumber > 0 {
		evidence.Evidence = append(evidence.Evidence, "linked_pr")
	}
	if strings.EqualFold(child.PRState, "MERGED") {
		evidence.Evidence = append(evidence.Evidence, "merged_pr")
	}
	if child.ChecksStatus == "passed" {
		evidence.Evidence = append(evidence.Evidence, "checks_passed")
	}
	if evidence.ReceiptPresent {
		evidence.Evidence = append(evidence.Evidence, "finish_receipt")
	}
	if evidence.PlanningOnly {
		evidence.Evidence = append(evidence.Evidence, "planning_only_completion")
	}
	if evidence.PRNotRequired {
		evidence.Evidence = append(evidence.Evidence, "pr_not_required")
	}
	if evidence.ChecksNotRequired {
		evidence.Evidence = append(evidence.Evidence, "checks_not_required")
	}
	evidence.Blockers = goalFinishChildBlockers(child, evidence)
	return evidence
}

func goalFinishChildBlockers(child GoalStatusChild, evidence GoalFinishChildEvidence) []string {
	blockers := []string{}
	if child.Category != "done" {
		blockers = append(blockers, fmt.Sprintf("child_%d_open", child.Number))
	}
	if child.Category == "blocked" {
		blockers = append(blockers, fmt.Sprintf("child_%d_blocked", child.Number))
	}
	if evidence.PRNumber == 0 && !goalFinishChildPRNotRequired(child, evidence) {
		blockers = append(blockers, fmt.Sprintf("child_%d_missing_pr", child.Number))
	}
	if evidence.PRNumber > 0 && !strings.EqualFold(evidence.PRState, "MERGED") {
		blockers = append(blockers, fmt.Sprintf("child_%d_unmerged_pr", child.Number))
	}
	switch evidence.ChecksStatus {
	case "failed":
		blockers = append(blockers, fmt.Sprintf("child_%d_checks_failed", child.Number))
	case "pending":
		blockers = append(blockers, fmt.Sprintf("child_%d_checks_pending", child.Number))
	case "missing":
		if !goalFinishChildChecksNotRequired(child, evidence) {
			blockers = append(blockers, fmt.Sprintf("child_%d_checks_missing", child.Number))
		}
	case "unknown":
		if !goalFinishChildChecksNotRequired(child, evidence) {
			blockers = append(blockers, fmt.Sprintf("child_%d_checks_unknown", child.Number))
		}
	}
	if child.Category == "done" && !evidence.ReceiptPresent {
		blockers = append(blockers, fmt.Sprintf("child_%d_missing_finish_receipt", child.Number))
	}
	return blockers
}

func goalFinishChildPRNotRequired(child GoalStatusChild, evidence GoalFinishChildEvidence) bool {
	return child.Category == "done" && evidence.ReceiptPresent && evidence.PlanningOnly && evidence.PRNotRequired
}

func goalFinishChildChecksNotRequired(child GoalStatusChild, evidence GoalFinishChildEvidence) bool {
	return child.Category == "done" && evidence.ReceiptPresent && evidence.ChecksNotRequired
}

type goalFinishChildReceipt struct {
	Present              bool
	PlanningOnly         bool
	PRNotRequired        bool
	ChecksNotRequired    bool
	LinkedPRNumber       int
	LinkedPRHeadSHA      string
	LinkedPRMerged       bool
	ChecksPolicyVerified bool
}

func goalFinishChildReceiptEvidence(repo RepoRef, child GoalStatusChild, runner CommandRunner) goalFinishChildReceipt {
	out, err := runner.Run("gh", "issue", "view", strconv.Itoa(child.Number), "--repo", repo.FullName(), "--json", "comments")
	if err != nil {
		return goalFinishChildReceipt{}
	}
	var raw struct {
		Comments []struct {
			Body string `json:"body"`
		} `json:"comments"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return goalFinishChildReceipt{}
	}
	var receipt goalFinishChildReceipt
	for _, comment := range raw.Comments {
		current := parseGoalFinishChildReceiptComment(comment.Body)
		if !current.Present {
			continue
		}
		receipt.Present = true
		if current.PlanningOnly {
			receipt.PlanningOnly = true
			receipt.PRNotRequired = receipt.PRNotRequired || current.PRNotRequired
			receipt.ChecksNotRequired = receipt.ChecksNotRequired || current.ChecksNotRequired
			continue
		}
		if current.ChecksNotRequired && current.ChecksPolicyVerified && goalFinishNormalReceiptBindsChild(current, child) {
			receipt.ChecksNotRequired = true
		}
	}
	return receipt
}

func parseGoalFinishChildReceiptComment(body string) goalFinishChildReceipt {
	lower := strings.ToLower(body)
	receipt := goalFinishChildReceipt{
		Present: strings.Contains(lower, "finish receipt") || strings.Contains(lower, "finish-receipt/v1") || strings.Contains(lower, "finish-receipt/v2") || strings.Contains(lower, "ticket-finish-receipt/v1"),
	}
	if !receipt.Present {
		return receipt
	}
	receipt.PlanningOnly = strings.Contains(lower, "planning_done") ||
		strings.Contains(lower, "planning-only") ||
		strings.Contains(lower, "planning only") ||
		strings.Contains(lower, "not_required_planning_only") ||
		strings.Contains(lower, "not required planning only")
	receipt.PRNotRequired = goalFinishReceiptFieldNotRequired(lower, []string{"pr", "linked pr", "pull request"})
	receipt.ChecksNotRequired = goalFinishReceiptFieldNotRequired(lower, []string{"checks", "check"})
	for _, rawLine := range strings.Split(lower, "\n") {
		line := strings.TrimSpace(strings.TrimLeft(rawLine, "-* "))
		switch {
		case strings.HasPrefix(line, "linked pr:"):
			for _, field := range strings.Fields(line) {
				switch {
				case strings.HasPrefix(field, "#"):
					if number, err := strconv.Atoi(strings.TrimPrefix(field, "#")); err == nil {
						receipt.LinkedPRNumber = number
					}
				case strings.HasPrefix(field, "state="):
					receipt.LinkedPRMerged = strings.EqualFold(strings.TrimPrefix(field, "state="), "merged")
				case strings.HasPrefix(field, "merged="):
					receipt.LinkedPRMerged = receipt.LinkedPRMerged || strings.TrimPrefix(field, "merged=") == "true"
				case strings.HasPrefix(field, "head="):
					receipt.LinkedPRHeadSHA = strings.TrimPrefix(field, "head=")
				}
			}
		case strings.HasPrefix(line, "checks:"):
			if strings.Contains(line, "policy=no_required_checks") {
				receipt.ChecksPolicyVerified = true
			}
			if strings.Contains(line, "policy=unknown") && strings.Contains(line, "attested=true") {
				receipt.ChecksPolicyVerified = true
			}
		}
	}
	return receipt
}

func goalFinishNormalReceiptBindsChild(receipt goalFinishChildReceipt, child GoalStatusChild) bool {
	if child.PRNumber <= 0 || receipt.LinkedPRNumber != child.PRNumber {
		return false
	}
	if !strings.EqualFold(strings.TrimSpace(child.PRState), "MERGED") || !receipt.LinkedPRMerged {
		return false
	}
	childHead := strings.TrimSpace(child.PRHeadSHA)
	receiptHead := strings.TrimSpace(receipt.LinkedPRHeadSHA)
	return childHead != "" && strings.EqualFold(childHead, receiptHead)
}

func goalFinishReceiptFieldNotRequired(lower string, fields []string) bool {
	for _, line := range strings.Split(lower, "\n") {
		line = strings.TrimSpace(strings.TrimLeft(line, "-* "))
		for _, field := range fields {
			if !strings.HasPrefix(line, field) {
				continue
			}
			if strings.Contains(line, "not_required") || strings.Contains(line, "not required") {
				return true
			}
		}
	}
	return false
}

func goalFinishReceiptPresent(repo RepoRef, issue int, runner CommandRunner) bool {
	return goalFinishChildReceiptEvidence(repo, GoalStatusChild{Number: issue}, runner).Present
}

func goalFinishGoalReceiptPresent(repo RepoRef, goal int, runner CommandRunner) bool {
	out, err := runner.Run("gh", "issue", "view", strconv.Itoa(goal), "--repo", repo.FullName(), "--json", "comments")
	if err != nil {
		return false
	}
	var raw struct {
		Comments []struct {
			Body string `json:"body"`
		} `json:"comments"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return false
	}
	for _, comment := range raw.Comments {
		if strings.Contains(strings.ToLower(comment.Body), GoalFinishReceiptSchemaVersion) {
			return true
		}
	}
	return false
}

func goalTerminalRecommendation(requested string, readiness GoalFinishReadiness) string {
	if requested != "auto" {
		return requested
	}
	if len(readiness.Blockers) == 0 {
		return "done"
	}
	for _, blocker := range readiness.Blockers {
		if strings.Contains(blocker, "blocked") || blocker == "child_discovery_incomplete" || blocker == "child_status_incomplete" {
			return "blocked"
		}
	}
	return "human_review"
}

func goalFinishNextStep(repo RepoRef, readiness GoalFinishReadiness) (string, string) {
	if readiness.Ready {
		return "finish_goal", fmt.Sprintf("gira goal finish --repo %s --goal %d --terminal done --apply", repo.FullName(), readiness.Goal.Number)
	}
	if !readiness.DiscoveryComplete || !readiness.StatusComplete {
		return "resolve_blockers", fmt.Sprintf("gira goal status --repo %s --goal %d --json", repo.FullName(), readiness.Goal.Number)
	}
	switch readiness.TerminalRecommendation {
	case "superseded", "abandoned":
		return "human_review", fmt.Sprintf("confirm terminal recommendation %s for #%d with a maintainer", readiness.TerminalRecommendation, readiness.Goal.Number)
	case "blocked":
		return "resolve_blockers", fmt.Sprintf("gira goal status --repo %s --goal %d --json", repo.FullName(), readiness.Goal.Number)
	default:
		return "human_review", fmt.Sprintf("review blockers, then rerun gira goal finish --repo %s --goal %d --dry-run --json", repo.FullName(), readiness.Goal.Number)
	}
}

func goalFinishActions(input GoalFinishInput, readiness GoalFinishReadiness, runner CommandRunner) (goalFinishMutationPlan, error) {
	if readiness.TerminalRecommendation == "human_review" && len(readiness.Blockers) > 0 {
		status := "planned"
		detail := fmt.Sprintf("post goal-finish-receipt/v1 human review handoff to issue #%d", readiness.Goal.Number)
		if readiness.HandoffReceiptPresent {
			status = "skipped"
			detail = fmt.Sprintf("goal-finish-receipt/v1 human review handoff already exists on issue #%d", readiness.Goal.Number)
		}
		return goalFinishMutationPlan{Actions: []GoalFinishAction{{
			Action: "goal:comment",
			Status: status,
			Detail: detail,
		}}}, nil
	}
	if readiness.TerminalRecommendation == "done" && readiness.Ready {
		return buildGoalFinishDonePlan(input.Repo, readiness, runner)
	}
	return goalFinishMutationPlan{}, nil
}

func buildGoalFinishDonePlan(repo RepoRef, readiness GoalFinishReadiness, runner CommandRunner) (goalFinishMutationPlan, error) {
	addLabels, removeLabels, err := goalFinishDoneLabelChanges(repo, readiness, runner)
	if err != nil {
		return goalFinishMutationPlan{}, err
	}
	receiptPresent := goalFinishGoalTerminalReceiptPresent(repo, readiness.Goal.Number, "done", runner)
	plan := goalFinishMutationPlan{
		AddLabels:    addLabels,
		RemoveLabels: removeLabels,
		CommentDone:  !receiptPresent,
		CloseGoal:    !strings.EqualFold(readiness.Goal.State, "closed"),
	}
	commentStatus := "planned"
	commentDetail := fmt.Sprintf("post goal-finish-receipt/v1 done receipt to issue #%d", readiness.Goal.Number)
	if receiptPresent {
		commentStatus = "skipped"
		commentDetail = fmt.Sprintf("goal-finish-receipt/v1 done receipt already exists on issue #%d", readiness.Goal.Number)
	}
	plan.Actions = append(plan.Actions, GoalFinishAction{
		Action: "goal:comment",
		Status: commentStatus,
		Detail: commentDetail,
	})
	normalizeStatus := "planned"
	normalizeDetail := finishStatusNormalizeDetail(addLabels, removeLabels)
	if normalizeDetail == "" {
		normalizeStatus = "skipped"
		normalizeDetail = "goal already has terminal status labels"
	}
	plan.Actions = append(plan.Actions, GoalFinishAction{
		Action: "goal:normalize-status",
		Status: normalizeStatus,
		Detail: normalizeDetail,
	})
	closeStatus := "planned"
	closeDetail := fmt.Sprintf("close goal #%d", readiness.Goal.Number)
	if !plan.CloseGoal {
		closeStatus = "skipped"
		closeDetail = "goal is already closed"
	}
	plan.Actions = append(plan.Actions, GoalFinishAction{
		Action: "goal:close",
		Status: closeStatus,
		Detail: closeDetail,
	})
	return plan, nil
}

func goalFinishDoneLabelChanges(repo RepoRef, readiness GoalFinishReadiness, runner CommandRunner) ([]string, []string, error) {
	removeLabels := activeStatusLabels(readiness.Goal.Labels)
	addLabels := []string{}
	statusDoneExists, err := repoHasLabel(repo, "status:done", runner)
	if err != nil {
		return nil, nil, fmt.Errorf("plan goal done status labels: %w", err)
	}
	if statusDoneExists && !hasLabel(readiness.Goal.Labels, "status:done") {
		addLabels = append(addLabels, "status:done")
	}
	return addLabels, removeLabels, nil
}

func goalFinishGoalTerminalReceiptPresent(repo RepoRef, goal int, terminal string, runner CommandRunner) bool {
	out, err := runner.Run("gh", "issue", "view", strconv.Itoa(goal), "--repo", repo.FullName(), "--json", "comments")
	if err != nil {
		return false
	}
	var raw struct {
		Comments []struct {
			Body string `json:"body"`
		} `json:"comments"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return false
	}
	needle := "terminal recommendation: " + strings.ToLower(strings.TrimSpace(terminal))
	for _, comment := range raw.Comments {
		lower := strings.ToLower(comment.Body)
		if strings.Contains(lower, GoalFinishReceiptSchemaVersion) && strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

func applyGoalFinish(input GoalFinishInput, readiness GoalFinishReadiness, receipt GoalFinishReceipt, plan goalFinishMutationPlan, report GoalFinishReport, runner CommandRunner) (GoalFinishReport, error) {
	switch strings.TrimSpace(input.Terminal) {
	case "human_review":
		actionStatus, err := applyGoalFinishHandoff(input, readiness, receipt, runner)
		if err != nil {
			return report, err
		}
		for i := range report.Actions {
			if report.Actions[i].Action == "goal:comment" {
				report.Actions[i].Status = actionStatus
			}
		}
		if actionStatus == "skipped" {
			report.NextStep = "human review handoff receipt already present"
		} else {
			report.NextStep = "human review handoff receipt posted"
		}
		return report, nil
	case "done":
		actions, err := applyGoalFinishDone(input, readiness, receipt, plan, runner)
		report.Actions = actions
		if err != nil {
			return report, err
		}
		report.NextAction = "done"
		report.NextStep = "goal is done"
		return report, nil
	default:
		return report, fmt.Errorf("goal finish --apply requires explicit --terminal done or --terminal human_review")
	}
}

func applyGoalFinishHandoff(input GoalFinishInput, readiness GoalFinishReadiness, receipt GoalFinishReceipt, runner CommandRunner) (string, error) {
	if strings.TrimSpace(input.Terminal) != "human_review" {
		return "", fmt.Errorf("goal finish --apply currently supports only explicit --terminal human_review")
	}
	if readiness.TerminalRecommendation != "human_review" || len(readiness.Blockers) == 0 {
		return "", fmt.Errorf("goal finish --apply requires terminal human_review with blockers to preserve a handoff instead of closing the goal")
	}
	if readiness.HandoffReceiptPresent {
		return "skipped", nil
	}
	if _, err := runner.Run("gh", "issue", "comment", strconv.Itoa(input.Goal), "--repo", input.Repo.FullName(), "--body", receipt.RenderedBody); err != nil {
		return "", fmt.Errorf("post goal finish receipt: %w", err)
	}
	return "applied", nil
}

func applyGoalFinishDone(input GoalFinishInput, readiness GoalFinishReadiness, receipt GoalFinishReceipt, plan goalFinishMutationPlan, runner CommandRunner) ([]GoalFinishAction, error) {
	actions := append([]GoalFinishAction(nil), plan.Actions...)
	if !readiness.Ready || len(readiness.Blockers) > 0 || readiness.TerminalRecommendation != "done" {
		return actions, fmt.Errorf("goal finish --terminal done --apply requires ready=true with no blockers")
	}
	if len(actions) == 0 {
		return actions, fmt.Errorf("goal finish --terminal done has no planned mutations")
	}
	if plan.CommentDone {
		if _, err := runner.Run("gh", "issue", "comment", strconv.Itoa(input.Goal), "--repo", input.Repo.FullName(), "--body", receipt.RenderedBody); err != nil {
			markGoalFinishActionStatus(actions, "goal:comment", "failed")
			return actions, fmt.Errorf("post goal finish receipt: %w", err)
		}
		markGoalFinishActionStatus(actions, "goal:comment", "applied")
	}
	if len(plan.AddLabels) > 0 || len(plan.RemoveLabels) > 0 {
		if err := applyFinishedIssueStatusLabels(input.Repo, input.Goal, plan.AddLabels, plan.RemoveLabels, runner); err != nil {
			markGoalFinishActionStatus(actions, "goal:normalize-status", "failed")
			return actions, fmt.Errorf("normalize goal status labels: %w", err)
		}
		markGoalFinishActionStatus(actions, "goal:normalize-status", "applied")
	}
	if plan.CloseGoal {
		if _, err := runner.Run("gh", "issue", "close", strconv.Itoa(input.Goal), "--repo", input.Repo.FullName(), "--comment", "Closed by gira goal finish"); err != nil {
			markGoalFinishActionStatus(actions, "goal:close", "failed")
			return actions, fmt.Errorf("close goal issue: %w", err)
		}
		markGoalFinishActionStatus(actions, "goal:close", "applied")
	}
	return actions, nil
}

func markGoalFinishActionStatus(actions []GoalFinishAction, actionName string, status string) {
	for i := range actions {
		if actions[i].Action == actionName {
			actions[i].Status = status
		}
	}
}

func buildGoalFinishReceipt(readiness GoalFinishReadiness) GoalFinishReceipt {
	receipt := GoalFinishReceipt{
		SchemaVersion:          GoalFinishReceiptSchemaVersion,
		FinishedAt:             goalFinishReceiptNow().Format(time.RFC3339),
		Repository:             readiness.Repository,
		Goal:                   readiness.Goal,
		Ready:                  readiness.Ready,
		TerminalRecommendation: readiness.TerminalRecommendation,
		ChildSummary:           copyStringIntMap(readiness.Counts),
		Blockers:               append([]string(nil), readiness.Blockers...),
		Warnings:               append([]string(nil), readiness.Warnings...),
		FinalState:             readiness.NextAction,
		Target:                 fmt.Sprintf("issue#%d", readiness.Goal.Number),
	}
	receipt.RenderedBody = renderGoalFinishReceipt(receipt)
	return receipt
}

func renderGoalFinishReceipt(receipt GoalFinishReceipt) string {
	blockers := strings.Join(receipt.Blockers, ",")
	if blockers == "" {
		blockers = "none"
	}
	return fmt.Sprintf("## Goal Finish Receipt\n\n- Schema: %s\n- Finished at: %s\n- Goal: #%d status=%s state=%s\n- Ready: %t\n- Terminal recommendation: %s\n- Children: total=%d done=%d ready=%d in_progress=%d in_review=%d blocked=%d\n- Blockers: %s\n- Next: %s\n", receipt.SchemaVersion, receipt.FinishedAt, receipt.Goal.Number, receipt.Goal.Status, receipt.Goal.State, receipt.Ready, receipt.TerminalRecommendation, receipt.ChildSummary["total"], receipt.ChildSummary["done"], receipt.ChildSummary["ready"], receipt.ChildSummary["in_progress"], receipt.ChildSummary["in_review"], receipt.ChildSummary["blocked"], blockers, receipt.FinalState)
}

func FormatGoalFinish(report GoalFinishReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "goal finish: #%d ready=%t terminal=%s discovery_complete=%t status_complete=%t remaining=%s blockers=%d\n", report.Goal, report.Readiness.Ready, report.Readiness.TerminalRecommendation, report.Readiness.DiscoveryComplete, report.Readiness.StatusComplete, goalStatusRemainingText(report.Readiness.RemainingOpenWork), len(report.Readiness.Blockers))
	if len(report.Readiness.Blockers) > 0 {
		fmt.Fprintf(&b, "blockers: %s\n", strings.Join(report.Readiness.Blockers, ","))
	}
	for _, failure := range report.Readiness.AcquisitionFailures {
		fmt.Fprintf(&b, "acquisition failure: %s\n", goalStatusFailureSummary(failure))
	}
	fmt.Fprintf(&b, "next step: %s\n", report.NextStep)
	return b.String()
}
