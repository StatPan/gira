package gira

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
)

// RunStatusNotReviewed marks a reviewer run whose recorded event log contains
// no tool execution items. The result file may still contain a verdict, but
// the run did not inspect the repository or pull request, so it must not be
// treated as a completed review or converted into a receipt.
const RunStatusNotReviewed = "not_reviewed"

func isReviewerRole(role string) bool {
	return strings.EqualFold(strings.TrimSpace(role), "reviewer")
}

// reviewerRunRecordedWithoutTools reports whether the run is a reviewer run
// with an existing event log that records no tool execution. A missing event
// log returns false so externally completed runs whose tool activity was not
// recorded locally retain their current behavior.
func reviewerRunRecordedWithoutTools(manifest RunManifest) (bool, error) {
	if !isReviewerRole(manifest.Role) {
		return false, nil
	}
	var notReviewed bool
	err := withRunDir(manifest, func(runDir *anchoredDir) error {
		var inspectErr error
		notReviewed, inspectErr = reviewerRunRecordedWithoutToolsInDir(manifest, runDir)
		return inspectErr
	})
	if err != nil {
		return false, err
	}
	return notReviewed, nil
}

func reviewerRunRecordedWithoutToolsInDir(manifest RunManifest, runDir *anchoredDir) (bool, error) {
	if !isReviewerRole(manifest.Role) {
		return false, nil
	}
	present, hasTools, err := reviewerEventLogToolActivity(runDir)
	if err != nil {
		return false, err
	}
	return present && !hasTools, nil
}

func reviewerEventLogToolActivity(runDir *anchoredDir) (bool, bool, error) {
	file, err := runDir.openRead("events.jsonl")
	if err != nil {
		if os.IsNotExist(err) || errors.Is(err, fs.ErrNotExist) {
			return false, false, nil
		}
		return false, false, fmt.Errorf("open run event log: %w", err)
	}
	defer func() { _ = file.Close() }()
	reader := bufio.NewReader(file)
	for {
		line, readErr := reader.ReadString('\n')
		if strings.TrimSpace(line) != "" {
			var event struct {
				Type string `json:"type"`
				Item struct {
					Type string `json:"type"`
				} `json:"item"`
			}
			if json.Unmarshal([]byte(line), &event) == nil &&
				strings.HasPrefix(strings.TrimSpace(event.Type), "item.") &&
				isReviewerToolExecutionItem(event.Item.Type) {
				return true, true, nil
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return true, false, nil
			}
			return false, false, fmt.Errorf("read run event log: %w", readErr)
		}
	}
}

func isReviewerToolExecutionItem(itemType string) bool {
	normalized := strings.ToLower(strings.TrimSpace(itemType))
	switch normalized {
	case "command_execution", "file_change", "mcp_tool_call", "web_search", "computer_use":
		return true
	case "", "agent_message", "reasoning", "todo_list":
		return false
	}
	return strings.HasSuffix(normalized, "_call") || strings.Contains(normalized, "tool")
}
