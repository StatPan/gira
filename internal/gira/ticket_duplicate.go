package gira

import (
	"encoding/json"
	"strings"
)

// TicketDuplicateIssue is an open ticket whose normalized title matches a
// ticket that is about to be created. It is advisory evidence only.
type TicketDuplicateIssue struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url,omitempty"`
}

// FindDuplicateOpenTickets reports open tickets with the same normalized title.
// The lookup is best-effort: a failed or unreadable listing returns no
// duplicates so an advisory hint can never block ticket creation.
func FindDuplicateOpenTickets(repo RepoRef, title string, runner CommandRunner) []TicketDuplicateIssue {
	target := normalizeTicketTitle(title)
	if target == "" || runner == nil {
		return nil
	}
	out, err := runner.Run("gh", "issue", "list", "--repo", repo.FullName(), "--state", "open", "--limit", "100", "--json", "number,title,url")
	if err != nil {
		return nil
	}
	var issues []TicketDuplicateIssue
	if err := json.Unmarshal(out, &issues); err != nil {
		return nil
	}
	var duplicates []TicketDuplicateIssue
	for _, issue := range issues {
		if normalizeTicketTitle(issue.Title) == target {
			duplicates = append(duplicates, issue)
		}
	}
	return duplicates
}

func normalizeTicketTitle(title string) string {
	return strings.ToLower(strings.Join(strings.Fields(title), " "))
}
