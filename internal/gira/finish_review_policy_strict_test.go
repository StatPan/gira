package gira

import (
	"fmt"
	"strings"
	"testing"
)

func strictRecordedPolicy(recorders ...string) FinishReviewPolicy {
	return FinishReviewPolicy{
		Value:  FinishReviewPolicyRecordedOnly,
		Source: "qa_strict_base_fixture",
		RecordedReview: &RecordedReviewConfig{
			AllowedRecorders:    append([]string(nil), recorders...),
			AllowedBaseBranches: []string{"main"},
		},
	}
}

func TestRecordedOnlyPolicyAcceptsOnlyRecordedReceipt(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	status := qaRecordedReviewStatus(qaRecordedReviewHead1, qaRecordedReviewBase1, "main", "APPROVED")
	policy := strictRecordedPolicy("qa-recorder")
	native := qaNativeReview(41, "native-reviewer", "APPROVED", qaRecordedReviewHead1)
	receipt := qaIndependentReceipt(status, "qa-recorder")

	t.Run("native approval alone is not enough", func(t *testing.T) {
		runner := &qaRecordedReviewRunner{reviews: []finishReview{native}}
		evidence := finishReviewEvidence(repo, status, policy, runner)
		if evidence.Status != "blocked" || evidence.Blocker != "review_required_but_absent" {
			t.Fatalf("recorded_only must reject a native-only approval, got %+v", evidence)
		}
	})

	t.Run("a current receipt passes", func(t *testing.T) {
		runner := &qaRecordedReviewRunner{reviews: []finishReview{qaReceiptReview(t, 42, "qa-recorder", receipt)}}
		evidence := finishReviewEvidence(repo, status, policy, runner)
		if evidence.Status != "independent_recorded" || evidence.Blocker != "" {
			t.Fatalf("recorded_only must accept a current GO receipt, got %+v", evidence)
		}
	})

	t.Run("a stale receipt stays stale", func(t *testing.T) {
		staleStatus := qaRecordedReviewStatus(qaRecordedReviewHead2, qaRecordedReviewBase1, "main", "APPROVED")
		stale := qaReceiptReview(t, 43, "qa-recorder", qaIndependentReceipt(staleStatus, "qa-recorder"))
		runner := &qaRecordedReviewRunner{reviews: []finishReview{stale}}
		evidence := finishReviewEvidence(repo, status, policy, runner)
		if evidence.Blocker != "recorded_review_stale" {
			t.Fatalf("recorded_only must not accept a receipt for another head, got %+v", evidence)
		}
	})
}

func TestRecordedOnlyPolicyRejectsNonAllowlistedBase(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	status := qaRecordedReviewStatus(qaRecordedReviewHead1, qaRecordedReviewBase1, "dev", "APPROVED")
	policy := strictRecordedPolicy("qa-recorder")
	runner := &qaRecordedReviewRunner{reviews: []finishReview{qaNativeReview(51, "native-reviewer", "APPROVED", qaRecordedReviewHead1)}}
	evidence := finishReviewEvidence(repo, status, policy, runner)
	if evidence.Blocker != "recorded_review_target_not_allowed" {
		t.Fatalf("recorded_only must refuse a base branch outside the gate allowlist, got %+v", evidence)
	}
}

func TestRecordedOnlyGateMustMatchTheConfiguredMode(t *testing.T) {
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	const baseSHA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	baseConfigKey := "gh api repos/StatPan/gira/contents/.gira/config.yaml --method GET -f ref=" + baseSHA
	gateKey := "gh api repos/StatPan/gira/contents/" + RecordedReviewGatePath + " --method GET -f ref=" + baseSHA
	config := func(policy string) []byte {
		return githubContentsFile(".gira/config.yaml", "repo: StatPan/gira\nfinish_review_policy: "+policy+"\nprofiles:\n  default:\n    labels: []\n")
	}

	t.Run("gate declaring the permissive mode cannot serve a strict config", func(t *testing.T) {
		runner := &finishPolicyTestRunner{outputs: map[string][]byte{
			baseConfigKey: config(FinishReviewPolicyRecordedOnly),
			gateKey:       githubContentsFile(RecordedReviewGatePath, recordedReviewGateJSON("main")),
		}, errs: map[string]error{}}
		policy, err := loadFinishReviewPolicyAtCommit(repo, baseSHA, runner)
		if err != nil {
			t.Fatalf("load policy: %v", err)
		}
		if policy.ValidationError == "" || !strings.Contains(policy.ValidationError, FinishReviewPolicyRecordedIndependent) {
			t.Fatalf("gate mode mismatch must fail closed, got %+v", policy)
		}
	})

	t.Run("matching recorded_only gate is accepted", func(t *testing.T) {
		gate := fmt.Sprintf(`{"schema_version":%q,"policy":%q,"allowed_recorders":["StatPan"],"allowed_base_branches":["main"]}`, RecordedReviewGateSchema, FinishReviewPolicyRecordedOnly)
		runner := &finishPolicyTestRunner{outputs: map[string][]byte{
			baseConfigKey: config(FinishReviewPolicyRecordedOnly),
			gateKey:       githubContentsFile(RecordedReviewGatePath, gate),
		}, errs: map[string]error{}}
		policy, err := loadFinishReviewPolicyAtCommit(repo, baseSHA, runner)
		if err != nil {
			t.Fatalf("load policy: %v", err)
		}
		if policy.Value != FinishReviewPolicyRecordedOnly || policy.ValidationError != "" || policy.RecordedReview == nil {
			t.Fatalf("matching strict gate = %+v, want recorded_only with allowlists", policy)
		}
	})
}

func TestInitConfigAcceptsRecordedOnlyPolicy(t *testing.T) {
	cfg, err := parseInitConfigContent(".gira/config.yaml", []byte("repo: StatPan/gira\nfinish_review_policy: recorded_only\nprofiles:\n  default:\n    labels: []\n"))
	if err != nil {
		t.Fatalf("recorded_only must be accepted: %v", err)
	}
	if cfg.FinishReviewPolicy != FinishReviewPolicyRecordedOnly {
		t.Fatalf("finish_review_policy = %q, want %q", cfg.FinishReviewPolicy, FinishReviewPolicyRecordedOnly)
	}
}
