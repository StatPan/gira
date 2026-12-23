package gira

import (
	"encoding/json"
	"fmt"
	"strings"
)

const VersionCheckSchemaVersion = "gira-version-check/v1"

// GiraSourceRepo is the repository that builds the gira binary. A version
// check compares the build commit with this repository, not with the product
// repository that the binary happens to operate on.
const GiraSourceRepo = "StatPan/gira"

type VersionCheckInput struct {
	Repo   RepoRef
	Binary *VersionInfo
}

type VersionCheckReport struct {
	SchemaVersion string      `json:"schema_version"`
	Binary        VersionInfo `json:"binary"`
	Repo          string      `json:"repo"`
	Branch        string      `json:"branch,omitempty"`
	BranchSHA     string      `json:"branch_sha,omitempty"`
	BranchDate    string      `json:"branch_date,omitempty"`
	Relation      string      `json:"relation,omitempty"`
	AheadBy       int         `json:"ahead_by,omitempty"`
	BehindBy      int         `json:"behind_by,omitempty"`
	OK            bool        `json:"ok"`
	Warning       string      `json:"warning,omitempty"`
	NextStep      string      `json:"next_step,omitempty"`
}

// BuildVersionCheckReport compares the running binary's build commit with the
// repository's current default-branch head. Gira reads review policy from the
// PR base commit, so a binary older than that commit may not understand the
// policy it is reading.
func BuildVersionCheckReport(input VersionCheckInput, runner CommandRunner) (VersionCheckReport, error) {
	if runner == nil {
		return VersionCheckReport{}, fmt.Errorf("GitHub reader is unavailable")
	}
	if !repoRefIsSet(input.Repo) {
		parsed, err := ParseRepoRef(GiraSourceRepo)
		if err != nil {
			return VersionCheckReport{}, err
		}
		input.Repo = parsed
	}
	binary := BuildVersionInfo()
	if input.Binary != nil {
		binary = *input.Binary
	}
	report := VersionCheckReport{
		SchemaVersion: VersionCheckSchemaVersion,
		Binary:        binary,
		Repo:          input.Repo.FullName(),
	}
	fail := func(relation, warning string) VersionCheckReport {
		report.Relation = relation
		report.OK = false
		report.Warning = warning
		report.NextStep = "Install a build from the current branch and rerun gira version --check."
		return report
	}
	if !isFullCommitSHA(strings.TrimSpace(binary.Commit)) {
		return fail("unknown", "the build has no full commit stamp; rebuild from the current branch before trusting finish policy"), nil
	}

	out, err := runner.Run("gh", "repo", "view", input.Repo.FullName(), "--json", "defaultBranchRef", "--jq", ".defaultBranchRef.name")
	if err != nil {
		return VersionCheckReport{}, fmt.Errorf("read default branch: %w", err)
	}
	branch := strings.TrimSpace(string(out))
	if branch == "" {
		return VersionCheckReport{}, fmt.Errorf("default branch name is empty")
	}
	report.Branch = branch

	out, err = runner.Run("gh", "api", fmt.Sprintf("repos/%s/commits/%s", input.Repo.FullName(), branch), "--jq", "{sha:.sha,date:.commit.committer.date}")
	if err != nil {
		return VersionCheckReport{}, fmt.Errorf("read %s head: %w", branch, err)
	}
	var head struct {
		SHA  string `json:"sha"`
		Date string `json:"date"`
	}
	if err := json.Unmarshal(out, &head); err != nil {
		return VersionCheckReport{}, fmt.Errorf("decode %s head: %w", branch, err)
	}
	head.SHA = strings.TrimSpace(head.SHA)
	if !isFullCommitSHA(head.SHA) {
		return VersionCheckReport{}, fmt.Errorf("%s head SHA is unavailable", branch)
	}
	report.BranchSHA = head.SHA
	report.BranchDate = strings.TrimSpace(head.Date)

	if strings.EqualFold(strings.TrimSpace(binary.Commit), head.SHA) {
		report.Relation = "identical"
		report.OK = true
		return report, nil
	}
	out, err = runner.Run("gh", "api", fmt.Sprintf("repos/%s/compare/%s...%s", input.Repo.FullName(), binary.Commit, head.SHA), "--jq", "{status:.status,ahead_by:.ahead_by,behind_by:.behind_by}")
	if err != nil {
		if isGitHubNotFound(err) {
			return fail("unknown", fmt.Sprintf("build commit %s is not on %s; install a build from the current branch", shortCommit(binary.Commit), input.Repo.FullName())), nil
		}
		return VersionCheckReport{}, fmt.Errorf("compare build commit with %s: %w", branch, err)
	}
	var comparison struct {
		Status   string `json:"status"`
		AheadBy  int    `json:"ahead_by"`
		BehindBy int    `json:"behind_by"`
	}
	if err := json.Unmarshal(out, &comparison); err != nil {
		return VersionCheckReport{}, fmt.Errorf("decode comparison: %w", err)
	}
	report.Relation = strings.ToLower(strings.TrimSpace(comparison.Status))
	report.AheadBy = comparison.AheadBy
	report.BehindBy = comparison.BehindBy
	switch report.Relation {
	case "identical":
		report.OK = true
	case "ahead":
		report.OK = true
		report.Warning = fmt.Sprintf("build commit %s includes commits not on %s; use a build from %s for release judgments", shortCommit(binary.Commit), branch, branch)
		report.NextStep = fmt.Sprintf("Reinstall from %s when this build is no longer needed.", branch)
	case "behind":
		report.Warning = fmt.Sprintf("build commit %s is %d commit(s) behind %s; install a build from %s before trusting finish policy", shortCommit(binary.Commit), report.BehindBy, branch, branch)
		report.NextStep = "Install a build from the current branch and rerun gira version --check."
	case "diverged":
		report.Warning = fmt.Sprintf("build commit %s diverges from %s; rebuild from the current branch", shortCommit(binary.Commit), branch)
		report.NextStep = "Install a build from the current branch and rerun gira version --check."
	default:
		return fail("unknown", fmt.Sprintf("could not compare build commit %s with %s", shortCommit(binary.Commit), branch)), nil
	}
	return report, nil
}

func shortCommit(commit string) string {
	commit = strings.TrimSpace(commit)
	if len(commit) > 12 {
		return commit[:12]
	}
	return commit
}

func FormatVersionCheckReport(report VersionCheckReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "gira %s (%s, %s)\n", report.Binary.Version, report.Binary.Commit, report.Binary.Date)
	fmt.Fprintf(&b, "repository: %s branch=%s head=%s\n", report.Repo, valueOrUnknown(report.Branch), valueOrUnknown(report.BranchSHA))
	status := "ok"
	if !report.OK {
		status = "stale"
	}
	if report.Relation != "" {
		fmt.Fprintf(&b, "build: status=%s relation=%s ahead=%d behind=%d\n", status, report.Relation, report.AheadBy, report.BehindBy)
	} else {
		fmt.Fprintf(&b, "build: status=%s\n", status)
	}
	if report.Warning != "" {
		fmt.Fprintf(&b, "warning: %s\n", report.Warning)
	}
	if report.NextStep != "" {
		fmt.Fprintf(&b, "next step: %s\n", report.NextStep)
	}
	return b.String()
}
