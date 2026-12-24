package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/StatPan/gira/internal/gira"
)

type previewPRBinding struct {
	number  int
	head    string
	baseRef string
	baseSHA string
}

func installRunStartPreviewStubs(t *testing.T, binding *previewPRBinding) *[]gira.RunManifest {
	t.Helper()
	restoreHandoff := newTicketHandoffReport
	restoreExec := startRunProcess
	t.Cleanup(func() {
		newTicketHandoffReport = restoreHandoff
		startRunProcess = restoreExec
	})
	newTicketHandoffReport = func(input gira.TicketHandoffInput) (gira.TicketHandoffReport, error) {
		report := gira.TicketHandoffReport{
			Command:       "ticket handoff",
			SchemaVersion: gira.WorkerHandoffSchemaVersion,
			Repo:          input.Repo.FullName(),
			Issue:         input.Ticket,
			Role:          input.Role,
			Profile:       input.Profile,
			Readiness:     gira.TicketReadinessReport{SchemaVersion: gira.TicketReadinessSchemaVersion, Readiness: "ready"},
			NextAction:    "implement",
		}
		if binding != nil {
			report.LinkedPR = &gira.TicketHandoffLinkedPR{
				Available: true,
				Number:    binding.number,
				HeadSHA:   binding.head,
				BaseRef:   binding.baseRef,
				BaseSHA:   binding.baseSHA,
			}
		}
		return report, nil
	}
	var execCalls []gira.RunManifest
	startRunProcess = func(manifest gira.RunManifest) (int, error) {
		execCalls = append(execCalls, manifest)
		return 4242, nil
	}
	return &execCalls
}

func runStartPreviewTest(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Run(args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func writeRunStartPreviewFile(t *testing.T, stdout string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "preview.json")
	if err := os.WriteFile(path, []byte(stdout), 0o600); err != nil {
		t.Fatalf("write preview file: %v", err)
	}
	return path
}

func TestRunStartFromPreviewMatchExecutes(t *testing.T) {
	binding := &previewPRBinding{number: 1695, head: strings.Repeat("a", 40), baseRef: "main", baseSHA: strings.Repeat("b", 40)}
	execCalls := installRunStartPreviewStubs(t, binding)
	stateRoot := t.TempDir()
	workDir := t.TempDir()

	code, previewOut, stderr := runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", stateRoot, "--workdir", workDir, "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("dry-run exit=%d stderr=%s", code, stderr)
	}
	var preview gira.RunStartReport
	if err := json.Unmarshal([]byte(previewOut), &preview); err != nil {
		t.Fatalf("decode preview: %v\n%s", err, previewOut)
	}
	if !preview.DryRun || preview.Manifest.PullRequest != 1695 || preview.Manifest.HeadSHA != binding.head ||
		preview.Manifest.BaseRef != "main" || preview.Manifest.BaseSHA != binding.baseSHA {
		t.Fatalf("preview report missing binding: %+v", preview.Manifest)
	}
	previewPath := writeRunStartPreviewFile(t, previewOut)

	code, applyOut, stderr := runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", stateRoot, "--workdir", workDir, "--from-preview", previewPath, "--apply", "--exec", "--json")
	if code != 0 {
		t.Fatalf("apply exit=%d stderr=%s", code, stderr)
	}
	if len(*execCalls) != 1 {
		t.Fatalf("exec calls = %d, want 1", len(*execCalls))
	}
	var applied gira.RunStartReport
	if err := json.Unmarshal([]byte(applyOut), &applied); err != nil {
		t.Fatalf("decode apply: %v\n%s", err, applyOut)
	}
	if applied.Manifest.RunID != preview.Manifest.RunID {
		t.Fatalf("apply run id = %q, want preview run id %q", applied.Manifest.RunID, preview.Manifest.RunID)
	}
	if applied.Manifest.PullRequest != 1695 || applied.Manifest.HeadSHA != binding.head || applied.Manifest.PID != 4242 {
		t.Fatalf("apply manifest = %+v", applied.Manifest)
	}
	if _, err := os.Stat(applied.Manifest.ManifestPath); err != nil {
		t.Fatalf("manifest not written: %v", err)
	}
}

func TestRunStartFromPreviewMismatchesRefuseWithoutWriteOrExec(t *testing.T) {
	baseBinding := previewPRBinding{number: 1695, head: strings.Repeat("a", 40), baseRef: "main", baseSHA: strings.Repeat("b", 40)}
	cases := []struct {
		name       string
		field      string
		mutate     func(binding *previewPRBinding, workDir *string)
		extraArgs  func(workDir string) []string
		mutateOnly func(binding *previewPRBinding)
	}{
		{name: "repo", field: "repo", extraArgs: func(string) []string { return []string{"--repo", "StatPan/other"} }},
		{name: "ticket", field: "ticket", extraArgs: func(string) []string { return nil }, mutateOnly: nil},
		{name: "role", field: "role", extraArgs: func(string) []string { return []string{"--role", "implementer"} }},
		{name: "run_id", field: "run_id", extraArgs: func(string) []string { return []string{"--id", "explicit-other-id"} }},
		{name: "pull_request", field: "pull_request", mutate: func(b *previewPRBinding, _ *string) { b.number = 1696 }},
		{name: "head_sha", field: "head_sha", mutate: func(b *previewPRBinding, _ *string) { b.head = strings.Repeat("c", 40) }},
		{name: "base_ref", field: "base_ref", mutate: func(b *previewPRBinding, _ *string) { b.baseRef = "release" }},
		{name: "base_sha", field: "base_sha", mutate: func(b *previewPRBinding, _ *string) { b.baseSHA = strings.Repeat("d", 40) }},
		{name: "work_dir", field: "work_dir", extraArgs: func(string) []string { return nil }, mutate: nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			binding := baseBinding
			execCalls := installRunStartPreviewStubs(t, &binding)
			stateRoot := t.TempDir()
			workDir := t.TempDir()

			code, previewOut, stderr := runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
				"--state-root", stateRoot, "--workdir", workDir, "--dry-run", "--json")
			if code != 0 {
				t.Fatalf("dry-run exit=%d stderr=%s", code, stderr)
			}
			previewPath := writeRunStartPreviewFile(t, previewOut)

			applyTicket := "1069"
			if tc.name == "ticket" {
				applyTicket = "1070"
			}
			applyWorkDir := workDir
			if tc.name == "work_dir" {
				applyWorkDir = t.TempDir()
			}
			var mutatedWorkDir *string
			if tc.mutate != nil {
				tc.mutate(&binding, mutatedWorkDir)
			}
			args := []string{"run", "start", applyTicket, "--repo", "StatPan/gira", "--role", "reviewer",
				"--state-root", stateRoot, "--workdir", applyWorkDir, "--from-preview", previewPath, "--apply", "--exec", "--json"}
			if tc.name == "repo" {
				args = []string{"run", "start", applyTicket, "--repo", "StatPan/other", "--role", "reviewer",
					"--state-root", stateRoot, "--workdir", applyWorkDir, "--from-preview", previewPath, "--apply", "--exec", "--json"}
			}
			if tc.extraArgs != nil {
				if extra := tc.extraArgs(workDir); len(extra) > 0 {
					args = append(args, extra...)
				}
			}
			code, stdout, stderr := runStartPreviewTest(t, args...)
			if code == 0 {
				t.Fatalf("mismatched apply succeeded; stdout=%s", stdout)
			}
			if !strings.Contains(stderr, "run start preview mismatch") || !strings.Contains(stderr, tc.field+" preview=") {
				t.Fatalf("stderr missing mismatch detail for %s: %s", tc.field, stderr)
			}
			if len(*execCalls) != 0 {
				t.Fatalf("exec calls = %d, want 0 on mismatch", len(*execCalls))
			}
			if _, err := os.Stat(filepath.Join(stateRoot, "runs")); !os.IsNotExist(err) {
				t.Fatalf("mismatch created run state, stat err=%v", err)
			}
		})
	}
}

func TestRunStartFromPreviewPhysicalWorkDir(t *testing.T) {
	binding := &previewPRBinding{number: 1695, head: strings.Repeat("a", 40), baseRef: "main", baseSHA: strings.Repeat("b", 40)}
	execCalls := installRunStartPreviewStubs(t, binding)
	stateRoot := t.TempDir()
	realDir := t.TempDir()
	linkDir := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	otherDir := t.TempDir()
	otherLink := filepath.Join(t.TempDir(), "other-link")
	if err := os.Symlink(otherDir, otherLink); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}

	code, previewOut, stderr := runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", stateRoot, "--workdir", linkDir, "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("dry-run exit=%d stderr=%s", code, stderr)
	}
	previewPath := writeRunStartPreviewFile(t, previewOut)

	// Same physical directory through the real path must match the symlinked preview.
	code, _, stderr = runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", stateRoot, "--workdir", realDir, "--from-preview", previewPath, "--apply", "--exec")
	if code != 0 {
		t.Fatalf("physical match exit=%d stderr=%s", code, stderr)
	}
	if len(*execCalls) != 1 {
		t.Fatalf("exec calls = %d, want 1", len(*execCalls))
	}

	// A different physical directory must be refused.
	stateRoot2 := t.TempDir()
	code, previewOut, stderr = runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", stateRoot2, "--workdir", realDir, "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("dry-run 2 exit=%d stderr=%s", code, stderr)
	}
	previewPath2 := writeRunStartPreviewFile(t, previewOut)
	code, _, stderr = runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", stateRoot2, "--workdir", otherLink, "--from-preview", previewPath2, "--apply", "--exec")
	if code == 0 || !strings.Contains(stderr, "work_dir preview=") {
		t.Fatalf("physical mismatch should refuse: code=%d stderr=%s", code, stderr)
	}
	if len(*execCalls) != 1 {
		t.Fatalf("exec calls after mismatch = %d, want still 1", len(*execCalls))
	}
	if _, err := os.Stat(filepath.Join(stateRoot2, "runs")); !os.IsNotExist(err) {
		t.Fatalf("mismatch created run state, stat err=%v", err)
	}
}

func TestRunStartFromPreviewRejectsInvalidUsageAndFiles(t *testing.T) {
	execCalls := installRunStartPreviewStubs(t, &previewPRBinding{number: 1695, head: strings.Repeat("a", 40), baseRef: "main", baseSHA: strings.Repeat("b", 40)})
	stateRoot := t.TempDir()
	workDir := t.TempDir()
	previewPath := writeRunStartPreviewFile(t, `{"schema_version":"gira-run-start-report/v1","dry_run":true,"manifest":{"schema_version":"gira-run/v1","run_id":"r1","repo":"StatPan/gira","ticket":1069,"role":"reviewer","work_dir":"`+workDir+`"}}`)
	// Manifest in the preview above carries an old schema field name; use a real dry-run report for the remaining checks.
	code, previewOut, stderr := runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", stateRoot, "--workdir", workDir, "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("dry-run exit=%d stderr=%s", code, stderr)
	}
	validPreview := writeRunStartPreviewFile(t, previewOut)

	if code, _, stderr := runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira",
		"--state-root", stateRoot, "--workdir", workDir, "--from-preview", validPreview, "--dry-run"); code != 2 || !strings.Contains(stderr, "--from-preview requires --apply") {
		t.Fatalf("from-preview with dry-run: code=%d stderr=%s", code, stderr)
	}
	if code, _, stderr := runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira",
		"--state-root", stateRoot, "--workdir", workDir, "--from-preview", filepath.Join(t.TempDir(), "missing.json"), "--apply"); code == 0 || !strings.Contains(stderr, "read preview") {
		t.Fatalf("missing preview: code=%d stderr=%s", code, stderr)
	}
	if code, _, stderr := runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira",
		"--state-root", stateRoot, "--workdir", workDir, "--from-preview", writeRunStartPreviewFile(t, "not json"), "--apply"); code == 0 || !strings.Contains(stderr, "invalid preview") {
		t.Fatalf("malformed preview: code=%d stderr=%s", code, stderr)
	}
	code, applyOut, stderr := runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", stateRoot, "--workdir", workDir, "--apply", "--json")
	if code != 0 {
		t.Fatalf("apply report exit=%d stderr=%s", code, stderr)
	}
	if code, _, stderr := runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", stateRoot, "--workdir", workDir, "--from-preview", writeRunStartPreviewFile(t, applyOut), "--apply"); code == 0 || !strings.Contains(stderr, "not a run start --dry-run report") {
		t.Fatalf("apply report as preview: code=%d stderr=%s", code, stderr)
	}
	if len(*execCalls) != 0 {
		t.Fatalf("exec calls = %d, want 0", len(*execCalls))
	}
	_ = previewPath
}
