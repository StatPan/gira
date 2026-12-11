package gira

import (
	"strings"
	"testing"
)

func TestFinishDefaultPinStopsBeforeDispatch(t *testing.T) {
	useFinishReviewPolicy(t, FinishReviewPolicyNone)
	for _, tc := range []struct{ name, initial, refreshed, blocker string }{
		{"changed head", finishExpectedHeadSHA, finishDifferentHeadSHA, "expected_head_mismatch"},
		{"missing initial head", "", finishExpectedHeadSHA, "expected_head_verification_unavailable"},
		{"abbreviated initial head", "abcd123", finishExpectedHeadSHA, "expected_head_verification_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := &finishRunner{outputs: map[string][][]byte{
				finishPRListKey:                        {finishHeadPRList(tc.initial, "OPEN", false, "COMPLETED"), finishHeadPRList(tc.refreshed, "OPEN", false, "COMPLETED")},
				"gh api repos/StatPan/gira/issues/219": finishIssueResponses(),
			}}
			result, err := FinishWork(RepoRef{Owner: "StatPan", Name: "gira"}, 219, false, 0, runner)
			if err == nil || !containsString(result.Blockers, tc.blocker) || result.Merged {
				t.Fatalf("expected %s before merge, got %v, err %v", tc.blocker, result.Blockers, err)
			}
			for _, call := range runner.calls {
				if strings.HasPrefix(call, "gh pr merge ") || strings.HasPrefix(call, "gh api -X PUT ") {
					t.Fatalf("unexpected dispatch: %s", call)
				}
			}
		})
	}
}
