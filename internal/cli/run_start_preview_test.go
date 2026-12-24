package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/StatPan/gira/internal/gira"
)

type previewPRBinding struct {
	number      int
	head        string
	baseRef     string
	baseSHA     string
	unavailable string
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
		if binding != nil && binding.unavailable != "" {
			report.LinkedPR = &gira.TicketHandoffLinkedPR{Available: false, Status: binding.unavailable}
		} else if binding != nil {
			report.LinkedPR = &gira.TicketHandoffLinkedPR{
				Available: true,
				Number:    binding.number,
				HeadSHA:   binding.head,
				BaseRef:   binding.baseRef,
				BaseSHA:   binding.baseSHA,
				Status:    "linked",
			}
		} else {
			report.LinkedPR = &gira.TicketHandoffLinkedPR{Available: false, Status: "missing_linked_pr"}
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

func makeRunStartPreview(t *testing.T, stateRoot string, workDir string, extra ...string) (string, gira.RunStartReport) {
	t.Helper()
	args := []string{"run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", stateRoot, "--workdir", workDir, "--dry-run", "--json"}
	args = append(args, extra...)
	code, out, stderr := runStartPreviewTest(t, args...)
	if code != 0 {
		t.Fatalf("dry-run exit=%d stderr=%s", code, stderr)
	}
	var preview gira.RunStartReport
	if err := json.Unmarshal([]byte(out), &preview); err != nil {
		t.Fatalf("decode preview: %v\n%s", err, out)
	}
	return writeRunStartPreviewFile(t, out), preview
}

func previewBinding() *previewPRBinding {
	return &previewPRBinding{number: 1695, head: strings.Repeat("a", 40), baseRef: "main", baseSHA: strings.Repeat("b", 40)}
}

func TestRunStartFromPreviewMatchExecutes(t *testing.T) {
	binding := previewBinding()
	execCalls := installRunStartPreviewStubs(t, binding)
	stateRoot := t.TempDir()
	workDir := t.TempDir()

	previewPath, preview := makeRunStartPreview(t, stateRoot, workDir)
	if !preview.DryRun || preview.Manifest.PullRequest != 1695 || preview.Manifest.HeadSHA != binding.head ||
		preview.Manifest.BaseRef != "main" || preview.Manifest.BaseSHA != binding.baseSHA {
		t.Fatalf("preview report missing binding: %+v", preview.Manifest)
	}
	resolvedWorkDir, err := gira.ResolveRunWorkDir(workDir)
	if err != nil {
		t.Fatalf("resolve workdir: %v", err)
	}
	if preview.Manifest.WorkDir != resolvedWorkDir {
		t.Fatalf("preview work_dir = %q, want resolved physical %q", preview.Manifest.WorkDir, resolvedWorkDir)
	}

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
	if applied.Manifest.WorkDir != resolvedWorkDir {
		t.Fatalf("apply manifest work_dir = %q, want %q", applied.Manifest.WorkDir, resolvedWorkDir)
	}
	execManifest := (*execCalls)[0]
	if execManifest.WorkDir != resolvedWorkDir {
		t.Fatalf("exec work_dir = %q, want resolved physical %q", execManifest.WorkDir, resolvedWorkDir)
	}
	if len(execManifest.Command) == 0 || !flagValueFollows(execManifest.Command, "-C", resolvedWorkDir) {
		t.Fatalf("exec command does not pass resolved work_dir to -C: %v", execManifest.Command)
	}
	if _, err := os.Stat(applied.Manifest.ManifestPath); err != nil {
		t.Fatalf("manifest not written: %v", err)
	}
}

func containsExactArg(args []string, want string) bool {
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
}

func flagValueFollows(args []string, flagName string, want string) bool {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flagName && args[i+1] == want {
			return true
		}
	}
	return false
}

func TestRunStartFromPreviewMismatchesRefuseWithoutWriteOrExec(t *testing.T) {
	cases := []struct {
		name          string
		field         string
		applyTicket   string
		applyRepo     string
		applyRole     string
		applyID       string
		applyWorkDir  func(workDir string) string
		mutateBinding func(b *previewPRBinding)
	}{
		{name: "repo", field: "repo", applyRepo: "StatPan/other"},
		{name: "ticket", field: "ticket", applyTicket: "1070"},
		{name: "role", field: "role", applyRole: "implementer"},
		{name: "run_id", field: "run_id", applyID: "explicit-other-id"},
		{name: "pull_request", field: "pull_request", mutateBinding: func(b *previewPRBinding) { b.number = 1696 }},
		{name: "head_sha", field: "head_sha", mutateBinding: func(b *previewPRBinding) { b.head = strings.Repeat("c", 40) }},
		{name: "base_ref", field: "base_ref", mutateBinding: func(b *previewPRBinding) { b.baseRef = "release" }},
		{name: "base_sha", field: "base_sha", mutateBinding: func(b *previewPRBinding) { b.baseSHA = strings.Repeat("d", 40) }},
		{name: "work_dir", field: "work_dir", applyWorkDir: func(string) string { return t.TempDir() }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			binding := previewBinding()
			execCalls := installRunStartPreviewStubs(t, binding)
			stateRoot := t.TempDir()
			workDir := t.TempDir()
			previewPath, _ := makeRunStartPreview(t, stateRoot, workDir)

			applyTicket := "1069"
			if tc.applyTicket != "" {
				applyTicket = tc.applyTicket
			}
			applyRepo := "StatPan/gira"
			if tc.applyRepo != "" {
				applyRepo = tc.applyRepo
			}
			applyRole := "reviewer"
			if tc.applyRole != "" {
				applyRole = tc.applyRole
			}
			applyWorkDir := workDir
			if tc.applyWorkDir != nil {
				applyWorkDir = tc.applyWorkDir(workDir)
			}
			if tc.mutateBinding != nil {
				tc.mutateBinding(binding)
			}
			args := []string{"run", "start", applyTicket, "--repo", applyRepo, "--role", applyRole,
				"--state-root", stateRoot, "--workdir", applyWorkDir, "--from-preview", previewPath, "--apply", "--exec", "--json"}
			if tc.applyID != "" {
				args = append(args, "--id", tc.applyID)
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

func TestRunStartFromPreviewWorkDirPinning(t *testing.T) {
	execCalls := installRunStartPreviewStubs(t, previewBinding())
	stateRoot := t.TempDir()
	dirA := t.TempDir()
	dirB := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dirA, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}

	// Same physical directory through its real path must match the symlinked preview.
	previewPath, preview := makeRunStartPreview(t, stateRoot, link)
	resolvedA, err := gira.ResolveRunWorkDir(dirA)
	if err != nil {
		t.Fatalf("resolve dirA: %v", err)
	}
	if preview.Manifest.WorkDir != resolvedA {
		t.Fatalf("preview work_dir = %q, want %q", preview.Manifest.WorkDir, resolvedA)
	}
	code, _, stderr := runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", stateRoot, "--workdir", dirA, "--from-preview", previewPath, "--apply", "--exec")
	if code != 0 {
		t.Fatalf("physical match exit=%d stderr=%s", code, stderr)
	}
	if len(*execCalls) != 1 {
		t.Fatalf("exec calls = %d, want 1", len(*execCalls))
	}
	if (*execCalls)[0].WorkDir != resolvedA {
		t.Fatalf("exec work_dir = %q, want %q", (*execCalls)[0].WorkDir, resolvedA)
	}

	// Retargeting the same symlink to another directory after preview must refuse.
	stateRoot2 := t.TempDir()
	link2 := filepath.Join(t.TempDir(), "link-retarget")
	if err := os.Symlink(dirA, link2); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	previewPath2, _ := makeRunStartPreview(t, stateRoot2, link2)
	if err := os.Remove(link2); err != nil {
		t.Fatalf("remove link: %v", err)
	}
	if err := os.Symlink(dirB, link2); err != nil {
		t.Fatalf("recreate link: %v", err)
	}
	code, _, stderr = runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", stateRoot2, "--workdir", link2, "--from-preview", previewPath2, "--apply", "--exec")
	if code == 0 || !strings.Contains(stderr, "work_dir preview=") {
		t.Fatalf("retargeted symlink should refuse: code=%d stderr=%s", code, stderr)
	}

	// A deleted preview directory must fail resolution instead of matching lexically.
	stateRoot3 := t.TempDir()
	goneDir := t.TempDir()
	previewPath3, _ := makeRunStartPreview(t, stateRoot3, goneDir)
	if err := os.Remove(goneDir); err != nil {
		t.Fatalf("remove dir: %v", err)
	}
	code, _, stderr = runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", stateRoot3, "--workdir", goneDir, "--from-preview", previewPath3, "--apply", "--exec")
	if code == 0 || !strings.Contains(stderr, "resolve workdir") {
		t.Fatalf("deleted workdir should refuse: code=%d stderr=%s", code, stderr)
	}

	// A trailing-space sibling directory is distinct and must refuse.
	stateRoot4 := t.TempDir()
	baseDir := filepath.Join(t.TempDir(), "project")
	sibling := baseDir + " "
	for _, dir := range []string{baseDir, sibling} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatalf("mkdir %q: %v", dir, err)
		}
	}
	previewPath4, _ := makeRunStartPreview(t, stateRoot4, baseDir)
	code, _, stderr = runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", stateRoot4, "--workdir", sibling, "--from-preview", previewPath4, "--apply", "--exec")
	if code == 0 || !strings.Contains(stderr, "work_dir preview=") {
		t.Fatalf("trailing-space sibling should refuse: code=%d stderr=%s", code, stderr)
	}
	// A symlinked component followed by ".." must follow the physical target,
	// not the lexical spelling that Abs/Clean would produce.
	stateRoot5 := t.TempDir()
	base5 := t.TempDir()
	otherSub := filepath.Join(base5, "other", "sub")
	if err := os.MkdirAll(otherSub, 0o700); err != nil {
		t.Fatalf("mkdir other: %v", err)
	}
	link5 := filepath.Join(base5, "link")
	if err := os.Symlink(otherSub, link5); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	// Preview the physical parent base5. A lexical Clean would resolve
	// link5/.. back to base5 and wrongly match; the physical target is
	// base5/other, so this must refuse.
	previewPath5, _ := makeRunStartPreview(t, stateRoot5, base5)
	code, _, stderr = runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", stateRoot5, "--workdir", link5+"/..", "--from-preview", previewPath5, "--apply", "--exec")
	if code == 0 || !strings.Contains(stderr, "work_dir preview=") {
		t.Fatalf("symlink-dotdot should refuse: code=%d stderr=%s", code, stderr)
	}
	// A missing component before ".." must fail resolution, not clean to base5.
	code, _, stderr = runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", stateRoot5, "--workdir", base5+"/missing/..", "--from-preview", previewPath5, "--apply", "--exec")
	if code == 0 || !strings.Contains(stderr, "resolve workdir") {
		t.Fatalf("missing-dotdot should refuse: code=%d stderr=%s", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(stateRoot5, "runs")); !os.IsNotExist(err) {
		t.Fatalf("symlink-dotdot refusal created run state, stat err=%v", err)
	}

	// A matching alias through a symlink followed by ".." resolves to the same
	// physical parent and executes with that canonical path passed to -C.
	stateRoot6 := t.TempDir()
	base6 := t.TempDir()
	work6 := filepath.Join(base6, "work")
	sub6 := filepath.Join(work6, "sub")
	if err := os.MkdirAll(sub6, 0o700); err != nil {
		t.Fatalf("mkdir work6: %v", err)
	}
	link6 := filepath.Join(base6, "link")
	if err := os.Symlink(sub6, link6); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	previewPath6, _ := makeRunStartPreview(t, stateRoot6, work6)
	code, _, stderr = runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", stateRoot6, "--workdir", link6+"/..", "--from-preview", previewPath6, "--apply", "--exec")
	if code != 0 {
		t.Fatalf("matching symlink-dotdot alias exit=%d stderr=%s", code, stderr)
	}
	resolvedWork6, err := gira.ResolveRunWorkDir(work6)
	if err != nil {
		t.Fatalf("resolve work6: %v", err)
	}
	lastExec := (*execCalls)[len(*execCalls)-1]
	if lastExec.WorkDir != resolvedWork6 || !flagValueFollows(lastExec.Command, "-C", resolvedWork6) {
		t.Fatalf("exec did not use canonical workdir %q: manifest=%q command=%v", resolvedWork6, lastExec.WorkDir, lastExec.Command)
	}

	if len(*execCalls) != 2 {
		t.Fatalf("exec calls after refusals and match = %d, want 2", len(*execCalls))
	}
	for _, root := range []string{stateRoot2, stateRoot3, stateRoot4} {
		if _, err := os.Stat(filepath.Join(root, "runs")); !os.IsNotExist(err) {
			t.Fatalf("refusal created run state in %s, stat err=%v", root, err)
		}
	}
}

func TestRunStartFromPreviewRelativeWorkDirUsesPreviewCwd(t *testing.T) {
	execCalls := installRunStartPreviewStubs(t, previewBinding())
	stateRoot := t.TempDir()
	cwdA := t.TempDir()
	cwdB := t.TempDir()
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	if err := os.Chdir(cwdA); err != nil {
		t.Fatalf("chdir A: %v", err)
	}
	previewPath, preview := makeRunStartPreview(t, stateRoot, ".")
	resolvedA, err := gira.ResolveRunWorkDir(cwdA)
	if err != nil {
		t.Fatalf("resolve cwdA: %v", err)
	}
	if preview.Manifest.WorkDir != resolvedA {
		t.Fatalf("relative preview work_dir = %q, want %q", preview.Manifest.WorkDir, resolvedA)
	}
	if err := os.Chdir(cwdB); err != nil {
		t.Fatalf("chdir B: %v", err)
	}
	code, _, stderr := runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", stateRoot, "--workdir", ".", "--from-preview", previewPath, "--apply", "--exec")
	if code == 0 || !strings.Contains(stderr, "work_dir preview=") {
		t.Fatalf("changed cwd should refuse relative workdir: code=%d stderr=%s", code, stderr)
	}
	if len(*execCalls) != 0 {
		t.Fatalf("exec calls = %d, want 0", len(*execCalls))
	}
	if _, err := os.Stat(filepath.Join(stateRoot, "runs")); !os.IsNotExist(err) {
		t.Fatalf("refusal created run state, stat err=%v", err)
	}
}

func TestRunStartFromPreviewPRLookupFailureRefuses(t *testing.T) {
	workDir := t.TempDir()

	// An unavailable lookup must refuse even a dry-run preview instead of
	// emitting a zero-PR preview that looks like confirmed absence.
	stateRoot0 := t.TempDir()
	execCalls0 := installRunStartPreviewStubs(t, &previewPRBinding{unavailable: "unavailable: gh api failed"})
	code, unavailableOut, stderr := runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", stateRoot0, "--workdir", workDir, "--dry-run", "--json")
	if code == 0 || !strings.Contains(stderr, "live PR lookup unavailable") {
		t.Fatalf("unavailable dry-run should refuse: code=%d stderr=%s", code, stderr)
	}
	if len(*execCalls0) != 0 {
		t.Fatalf("exec calls = %d, want 0", len(*execCalls0))
	}
	if _, err := os.Stat(filepath.Join(stateRoot0, "runs")); !os.IsNotExist(err) {
		t.Fatalf("unavailable dry-run created run state, stat err=%v", err)
	}
	// A failed dry run must not yield a preview that a later confirmed-absence
	// apply can use.
	stateRootOut := t.TempDir()
	execCallsOut := installRunStartPreviewStubs(t, nil)
	code, _, stderr = runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", stateRootOut, "--workdir", workDir, "--from-preview", writeRunStartPreviewFile(t, unavailableOut), "--apply", "--exec", "--json")
	if code == 0 || !strings.Contains(stderr, "invalid preview") {
		t.Fatalf("unavailable dry-run output must not be a usable preview: code=%d stderr=%s", code, stderr)
	}
	if len(*execCallsOut) != 0 {
		t.Fatalf("exec calls = %d, want 0", len(*execCallsOut))
	}
	if _, err := os.Stat(filepath.Join(stateRootOut, "runs")); !os.IsNotExist(err) {
		t.Fatalf("failed preview apply created run state, stat err=%v", err)
	}

	// Confirmed absence is valid for pinning, and still matches at apply time.
	stateRoot := t.TempDir()
	execCalls := installRunStartPreviewStubs(t, nil)
	previewPath, preview := makeRunStartPreview(t, stateRoot, workDir)
	if preview.Manifest.PullRequest != 0 || preview.Manifest.HeadSHA != "" {
		t.Fatalf("PR-less preview should carry zero binding: %+v", preview.Manifest)
	}
	code, _, stderr = runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", stateRoot, "--workdir", workDir, "--from-preview", previewPath, "--apply", "--exec")
	if code != 0 {
		t.Fatalf("confirmed missing PR should match: code=%d stderr=%s", code, stderr)
	}
	if len(*execCalls) != 1 {
		t.Fatalf("exec calls = %d, want 1", len(*execCalls))
	}

	// Confirmed absence at preview followed by an unavailable lookup at apply
	// must refuse rather than match zero-valued fields.
	stateRoot2 := t.TempDir()
	previewPath2, _ := makeRunStartPreviewWithStub(t, stateRoot2, workDir, nil)
	execCalls2 := installRunStartPreviewStubs(t, &previewPRBinding{unavailable: "unavailable: gh api failed"})
	code, _, stderr = runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", stateRoot2, "--workdir", workDir, "--from-preview", previewPath2, "--apply", "--exec")
	if code == 0 || !strings.Contains(stderr, "live PR lookup unavailable") {
		t.Fatalf("unavailable apply should refuse: code=%d stderr=%s", code, stderr)
	}
	if len(*execCalls2) != 0 {
		t.Fatalf("exec calls = %d, want 0", len(*execCalls2))
	}
	if _, err := os.Stat(filepath.Join(stateRoot2, "runs")); !os.IsNotExist(err) {
		t.Fatalf("unavailable apply created run state, stat err=%v", err)
	}
}

func makeRunStartPreviewWithStub(t *testing.T, stateRoot string, workDir string, previewBinding *previewPRBinding) (string, gira.RunStartReport) {
	t.Helper()
	execCalls := installRunStartPreviewStubs(t, previewBinding)
	_ = execCalls
	previewPath, preview := makeRunStartPreview(t, stateRoot, workDir)
	return previewPath, preview
}

func TestRunStartFromPreviewRejectsInvalidUsageAndFiles(t *testing.T) {
	execCalls := installRunStartPreviewStubs(t, previewBinding())
	workDir := t.TempDir()

	// Explicit empty or whitespace --from-preview must not silently disable pinning.
	for _, value := range []string{"", "   "} {
		stateRoot := t.TempDir()
		for _, mode := range [][]string{{"--apply", "--exec"}, {"--dry-run"}} {
			args := append([]string{"run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
				"--state-root", stateRoot, "--workdir", workDir, "--from-preview", value}, mode...)
			code, _, stderr := runStartPreviewTest(t, args...)
			if code != 2 || !strings.Contains(stderr, "--from-preview requires a file path") {
				t.Fatalf("blank from-preview %q mode=%v: code=%d stderr=%s", value, mode, code, stderr)
			}
		}
		if _, err := os.Stat(filepath.Join(stateRoot, "runs")); !os.IsNotExist(err) {
			t.Fatalf("blank from-preview created run state, stat err=%v", err)
		}
	}

	stateRoot := t.TempDir()
	validPreview, _ := makeRunStartPreview(t, stateRoot, workDir)
	if code, _, stderr := runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira",
		"--state-root", stateRoot, "--workdir", workDir, "--from-preview", validPreview, "--dry-run"); code != 2 || !strings.Contains(stderr, "--from-preview requires --apply") {
		t.Fatalf("from-preview with dry-run: code=%d stderr=%s", code, stderr)
	}
	for _, tc := range []struct {
		name string
		file func() string
		want string
	}{
		{name: "missing", file: func() string { return filepath.Join(t.TempDir(), "missing.json") }, want: "read preview"},
		{name: "malformed", file: func() string { return writeRunStartPreviewFile(t, "not json") }, want: "invalid preview"},
	} {
		freshRoot := t.TempDir()
		code, _, stderr := runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
			"--state-root", freshRoot, "--workdir", workDir, "--from-preview", tc.file(), "--apply", "--exec", "--json")
		if code == 0 || !strings.Contains(stderr, tc.want) {
			t.Fatalf("%s preview: code=%d stderr=%s", tc.name, code, stderr)
		}
		if _, err := os.Stat(filepath.Join(freshRoot, "runs")); !os.IsNotExist(err) {
			t.Fatalf("%s preview created run state, stat err=%v", tc.name, err)
		}
	}

	// A real preview whose nested manifest metadata is incompatible must fail closed.
	previewBytes, err := os.ReadFile(validPreview)
	if err != nil {
		t.Fatalf("read valid preview: %v", err)
	}
	for _, mutation := range []struct {
		name string
		edit func(report *gira.RunStartReport)
		want string
	}{
		{name: "manifest_schema", edit: func(r *gira.RunStartReport) { r.Manifest.SchemaVersion = "gira-run/v2" }, want: "preview manifest schema_version"},
		{name: "manifest_status", edit: func(r *gira.RunStartReport) { r.Manifest.Status = "running" }, want: "preview manifest status"},
	} {
		var report gira.RunStartReport
		if err := json.Unmarshal(previewBytes, &report); err != nil {
			t.Fatalf("decode preview: %v", err)
		}
		mutation.edit(&report)
		encoded, err := json.Marshal(report)
		if err != nil {
			t.Fatalf("encode mutated preview: %v", err)
		}
		mutatedRoot := t.TempDir()
		code, _, stderr := runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
			"--state-root", mutatedRoot, "--workdir", workDir, "--from-preview", writeRunStartPreviewFile(t, string(encoded)), "--apply", "--exec")
		if code == 0 || !strings.Contains(stderr, mutation.want) {
			t.Fatalf("%s mutation should refuse: code=%d stderr=%s", mutation.name, code, stderr)
		}
		if _, err := os.Stat(filepath.Join(mutatedRoot, "runs")); !os.IsNotExist(err) {
			t.Fatalf("%s mutation created run state, stat err=%v", mutation.name, err)
		}
	}

	// An apply report is not a dry-run preview.
	code, applyOut, stderr := runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", stateRoot, "--workdir", workDir, "--apply", "--json")
	if code != 0 {
		t.Fatalf("apply report exit=%d stderr=%s", code, stderr)
	}
	freshRoot := t.TempDir()
	if code, _, stderr := runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", freshRoot, "--workdir", workDir, "--from-preview", writeRunStartPreviewFile(t, applyOut), "--apply", "--exec"); code == 0 || !strings.Contains(stderr, "not a run start --dry-run report") {
		t.Fatalf("apply report as preview: code=%d stderr=%s", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(freshRoot, "runs")); !os.IsNotExist(err) {
		t.Fatalf("apply report as preview created run state, stat err=%v", err)
	}
	if len(*execCalls) != 0 {
		t.Fatalf("exec calls = %d, want 0", len(*execCalls))
	}
}

func TestRunStartRefusesIncompletePRDiscoveryFromRealHandoff(t *testing.T) {
	restoreRunner := devCommandRunner
	restoreExec := startRunProcess
	t.Cleanup(func() {
		devCommandRunner = restoreRunner
		startRunProcess = restoreExec
	})
	var execCalls []gira.RunManifest
	startRunProcess = func(manifest gira.RunManifest) (int, error) {
		execCalls = append(execCalls, manifest)
		return 4242, nil
	}
	t.Setenv("GIRA_DEV_PR_GRAPHQL_FALLBACK", "")

	issueOut := []byte(`{"number":1069,"title":"ticket","state":"open","body":"## Goal\nx\n","labels":[]}`)
	issueKey := "gh api repos/StatPan/gira/issues/1069"
	timelineKey := "gh api repos/StatPan/gira/issues/1069/timeline --paginate"
	pullsKey := "gh api repos/StatPan/gira/pulls -X GET -f state=all -f sort=updated -f direction=desc -f per_page=100"
	pullDetailKey := "gh api repos/StatPan/gira/pulls/99"

	// First produce a legitimate zero-PR preview from confirmed absence.
	workDir := t.TempDir()
	previewRoot := t.TempDir()
	devCommandRunner = devCLIRunner{
		outputs: map[string][]byte{issueKey: issueOut, timelineKey: []byte(`[]`)},
		errs:    map[string]error{},
	}
	code, previewOut, stderr := runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", previewRoot, "--workdir", workDir, "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("confirmed-absence preview exit=%d stderr=%s", code, stderr)
	}
	previewPath := writeRunStartPreviewFile(t, previewOut)

	failureCases := []struct {
		name    string
		outputs map[string][]byte
		errs    map[string]error
	}{
		{
			name:    "rest_endpoints_fail",
			outputs: map[string][]byte{issueKey: issueOut},
			errs: map[string]error{
				timelineKey: fmt.Errorf("timeline unavailable"),
				pullsKey:    fmt.Errorf("list unavailable"),
			},
		},
		{
			name: "candidate_detail_fails",
			outputs: map[string][]byte{
				issueKey:    issueOut,
				timelineKey: []byte(`[{"event":"cross-referenced","source":{"issue":{"number":99,"body":"Closes #1069","pull_request":{"url":"https://api.github.com/repos/StatPan/gira/pulls/99"}}}}]`),
			},
			errs: map[string]error{
				pullDetailKey: fmt.Errorf("pull detail unavailable"),
			},
		},
	}

	for _, tc := range failureCases {
		t.Run(tc.name, func(t *testing.T) {
			devCommandRunner = devCLIRunner{outputs: tc.outputs, errs: tc.errs}

			// Preview (dry-run) must refuse rather than emit a zero-PR preview.
			dryRoot := t.TempDir()
			code, out, stderr := runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
				"--state-root", dryRoot, "--workdir", workDir, "--dry-run", "--json")
			if code == 0 || !strings.Contains(stderr, "live PR lookup unavailable") {
				t.Fatalf("dry-run should refuse: code=%d stderr=%s", code, stderr)
			}
			if strings.TrimSpace(out) != "" {
				t.Fatalf("refused dry-run emitted preview output: %s", out)
			}
			if _, err := os.Stat(filepath.Join(dryRoot, "runs")); !os.IsNotExist(err) {
				t.Fatalf("dry-run refusal created run state, stat err=%v", err)
			}

			// Apply pinned to the earlier zero-PR preview must refuse instead of matching zeros.
			applyRoot := t.TempDir()
			code, _, stderr = runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
				"--state-root", applyRoot, "--workdir", workDir, "--from-preview", previewPath, "--apply", "--exec", "--json")
			if code == 0 || !strings.Contains(stderr, "live PR lookup unavailable") {
				t.Fatalf("apply should refuse: code=%d stderr=%s", code, stderr)
			}
			if len(execCalls) != 0 {
				t.Fatalf("exec calls = %d, want 0", len(execCalls))
			}
			if _, err := os.Stat(filepath.Join(applyRoot, "runs")); !os.IsNotExist(err) {
				t.Fatalf("apply refusal created run state, stat err=%v", err)
			}
		})
	}
}

type recordingCLIRunner struct {
	outputs map[string][]byte
	errs    map[string]error
	calls   *[]string
}

func (r recordingCLIRunner) Run(name string, args ...string) ([]byte, error) {
	key := name + " " + strings.Join(args, " ")
	if r.calls != nil {
		*r.calls = append(*r.calls, key)
	}
	if err, ok := r.errs[key]; ok {
		return nil, err
	}
	if out, ok := r.outputs[key]; ok {
		return out, nil
	}
	return nil, fmt.Errorf("unexpected call: %s", key)
}

func TestRunStartFromPreviewRealHandoffBindingDriftIsRefused(t *testing.T) {
	restoreRunner := devCommandRunner
	restoreExec := startRunProcess
	t.Cleanup(func() {
		devCommandRunner = restoreRunner
		startRunProcess = restoreExec
	})
	var execCalls []gira.RunManifest
	startRunProcess = func(manifest gira.RunManifest) (int, error) {
		execCalls = append(execCalls, manifest)
		return 4242, nil
	}
	t.Setenv("GIRA_DEV_PR_GRAPHQL_FALLBACK", "")

	issueKey := "gh api repos/StatPan/gira/issues/1069"
	timelineKey := "gh api repos/StatPan/gira/issues/1069/timeline --paginate"
	issueOut := []byte(`{"number":1069,"title":"ticket","state":"open","body":"## Goal\nx\n","labels":[]}`)
	checksOut := []byte(`{"check_runs":[{"name":"test","status":"completed","conclusion":"success"}]}`)
	statusesOut := []byte(`{"statuses":[]}`)

	// 1) Unique trusted PR preview, then a second closing PR makes the binding
	// ambiguous while the representative number stays the same.
	uniqueRunner := recordingCLIRunner{outputs: map[string][]byte{
		issueKey:                             issueOut,
		timelineKey:                          []byte(`[{"event":"cross-referenced","source":{"issue":{"number":99,"pull_request":{"url":"https://api.github.com/repos/StatPan/gira/pulls/99"}}}}]`),
		"gh api repos/StatPan/gira/pulls/99": []byte(`{"number":99,"body":"Closes #1069","state":"open","html_url":"https://github.com/StatPan/gira/pull/99","head":{"ref":"issue-1069-x","sha":"abc99"},"base":{"ref":"main","sha":"base000"}}`),
		"gh api repos/StatPan/gira/pulls/99/reviews --paginate":                                                      []byte(`[{"state":"APPROVED","submitted_at":"2026-06-18T09:00:00Z"}]`),
		"gh api repos/StatPan/gira/commits/abc99/check-runs -X GET -f per_page=100 -f filter=all --paginate --slurp": checksOut,
		"gh api repos/StatPan/gira/commits/abc99/status -X GET -f per_page=100 --paginate --slurp":                   statusesOut,
	}}
	stateRoot := t.TempDir()
	workDir := t.TempDir()
	devCommandRunner = uniqueRunner
	code, previewOut, stderr := runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", stateRoot, "--workdir", workDir, "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("unique preview exit=%d stderr=%s", code, stderr)
	}
	var preview gira.RunStartReport
	if err := json.Unmarshal([]byte(previewOut), &preview); err != nil {
		t.Fatalf("decode preview: %v", err)
	}
	if preview.Manifest.PullRequest != 99 || preview.Manifest.HeadSHA != "abc99" {
		t.Fatalf("unexpected unique preview binding: %+v", preview.Manifest)
	}
	previewPath := writeRunStartPreviewFile(t, previewOut)

	ambiguousRunner := recordingCLIRunner{outputs: map[string][]byte{
		issueKey: issueOut,
		timelineKey: []byte(`[
			{"event":"cross-referenced","source":{"issue":{"number":99,"pull_request":{"url":"https://api.github.com/repos/StatPan/gira/pulls/99"}}}},
			{"event":"cross-referenced","source":{"issue":{"number":98,"pull_request":{"url":"https://api.github.com/repos/StatPan/gira/pulls/98"}}}}
		]`),
		"gh api repos/StatPan/gira/pulls/99": []byte(`{"number":99,"body":"Closes #1069","state":"closed","html_url":"https://github.com/StatPan/gira/pull/99","head":{"ref":"issue-1069-x","sha":"abc99"},"base":{"ref":"main","sha":"base000"}}`),
		"gh api repos/StatPan/gira/pulls/98": []byte(`{"number":98,"body":"Closes #1069","state":"closed","html_url":"https://github.com/StatPan/gira/pull/98","head":{"ref":"issue-1069-y","sha":"abc98"},"base":{"ref":"main","sha":"base000"}}`),
	}}
	devCommandRunner = ambiguousRunner
	code, _, stderr = runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", stateRoot, "--workdir", workDir, "--from-preview", previewPath, "--apply", "--exec")
	if code == 0 || !strings.Contains(stderr, "live PR lookup unavailable") {
		t.Fatalf("ambiguous binding should refuse the pinned apply: code=%d stderr=%s", code, stderr)
	}
	if len(execCalls) != 0 {
		t.Fatalf("exec calls = %d, want 0", len(execCalls))
	}
	if _, err := os.Stat(filepath.Join(stateRoot, "runs")); !os.IsNotExist(err) {
		t.Fatalf("ambiguous refusal created run state, stat err=%v", err)
	}

	// 2) Foreign timeline reference alongside a valid local closing PR must not
	// be fetched locally, and preview plus pinned apply use the local binding.
	calls := []string{}
	foreignLocal := recordingCLIRunner{
		outputs: map[string][]byte{
			issueKey: issueOut,
			timelineKey: []byte(`[
				{"event":"cross-referenced","source":{"issue":{"number":99,"html_url":"https://github.com/Other/repo/pull/99","pull_request":{"url":"https://api.github.com/repos/Other/repo/pulls/99","html_url":"https://github.com/Other/repo/pull/99"}}}},
				{"event":"cross-referenced","source":{"issue":{"number":50,"html_url":"https://github.com/StatPan/gira/pull/50","pull_request":{"url":"https://api.github.com/repos/StatPan/gira/pulls/50","html_url":"https://github.com/StatPan/gira/pull/50"}}}}
			]`),
			"gh api repos/StatPan/gira/pulls/50":                                                                         []byte(`{"number":50,"body":"Closes #1069","state":"open","html_url":"https://github.com/StatPan/gira/pull/50","head":{"ref":"issue-1069-local","sha":"abc50"},"base":{"ref":"main","sha":"base000"}}`),
			"gh api repos/StatPan/gira/pulls/50/reviews --paginate":                                                      []byte(`[{"state":"APPROVED","submitted_at":"2026-06-18T09:00:00Z"}]`),
			"gh api repos/StatPan/gira/commits/abc50/check-runs -X GET -f per_page=100 -f filter=all --paginate --slurp": checksOut,
			"gh api repos/StatPan/gira/commits/abc50/status -X GET -f per_page=100 --paginate --slurp":                   statusesOut,
		},
		calls: &calls,
	}
	devCommandRunner = foreignLocal
	foreignRoot := t.TempDir()
	code, foreignPreviewOut, stderr := runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", foreignRoot, "--workdir", workDir, "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("foreign+local preview exit=%d stderr=%s", code, stderr)
	}
	var foreignPreview gira.RunStartReport
	if err := json.Unmarshal([]byte(foreignPreviewOut), &foreignPreview); err != nil {
		t.Fatalf("decode foreign+local preview: %v", err)
	}
	if foreignPreview.Manifest.PullRequest != 50 || foreignPreview.Manifest.HeadSHA != "abc50" {
		t.Fatalf("foreign reference affected local binding: %+v", foreignPreview.Manifest)
	}
	for _, call := range calls {
		if strings.Contains(call, "/pulls/99") {
			t.Fatalf("foreign PR number must not be fetched locally: %v", calls)
		}
	}
	foreignPreviewPath := writeRunStartPreviewFile(t, foreignPreviewOut)
	code, _, stderr = runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", foreignRoot, "--workdir", workDir, "--from-preview", foreignPreviewPath, "--apply", "--exec")
	if code != 0 {
		t.Fatalf("foreign+local pinned apply exit=%d stderr=%s", code, stderr)
	}
	if len(execCalls) != 1 || execCalls[0].PullRequest != 50 || execCalls[0].HeadSHA != "abc50" {
		t.Fatalf("pinned apply did not execute the local binding: %+v", execCalls)
	}
}

func TestRunStartFromPreviewIncompleteFallbackThenGraphQLMatchRefuses(t *testing.T) {
	restoreRunner := devCommandRunner
	restoreExec := startRunProcess
	t.Cleanup(func() {
		devCommandRunner = restoreRunner
		startRunProcess = restoreExec
	})
	var execCalls []gira.RunManifest
	startRunProcess = func(manifest gira.RunManifest) (int, error) {
		execCalls = append(execCalls, manifest)
		return 4242, nil
	}

	issueKey := "gh api repos/StatPan/gira/issues/1069"
	timelineKey := "gh api repos/StatPan/gira/issues/1069/timeline --paginate"
	pullsKey := "gh api repos/StatPan/gira/pulls -X GET -f state=all -f sort=updated -f direction=desc -f per_page=100"
	graphQLKey := "gh pr list --repo StatPan/gira --state all --search repo:StatPan/gira is:pr 1069 --json number,title,body,state,url,author,reviewDecision,isDraft,mergeStateStatus,statusCheckRollup,headRefName,baseRefName,headRefOid,baseRefOid --limit 20"
	issueOut := []byte(`{"number":1069,"title":"ticket","state":"open","body":"## Goal\nx\n","labels":[]}`)
	checksOut := []byte(`{"check_runs":[{"name":"test","status":"completed","conclusion":"success"}]}`)
	statusesOut := []byte(`{"statuses":[]}`)

	// Preview a unique trusted PR through the timeline path.
	t.Setenv("GIRA_DEV_PR_GRAPHQL_FALLBACK", "")
	stateRoot := t.TempDir()
	workDir := t.TempDir()
	devCommandRunner = recordingCLIRunner{outputs: map[string][]byte{
		issueKey:                             issueOut,
		timelineKey:                          []byte(`[{"event":"cross-referenced","source":{"issue":{"number":99,"pull_request":{"url":"https://api.github.com/repos/StatPan/gira/pulls/99"}}}}]`),
		"gh api repos/StatPan/gira/pulls/99": []byte(`{"number":99,"body":"Closes #1069","state":"open","html_url":"https://github.com/StatPan/gira/pull/99","head":{"ref":"issue-1069-x","sha":"abc99"},"base":{"ref":"main","sha":"base99"}}`),
		"gh api repos/StatPan/gira/pulls/99/reviews --paginate":                                                      []byte(`[{"state":"APPROVED","submitted_at":"2026-06-18T09:00:00Z"}]`),
		"gh api repos/StatPan/gira/commits/abc99/check-runs -X GET -f per_page=100 -f filter=all --paginate --slurp": checksOut,
		"gh api repos/StatPan/gira/commits/abc99/status -X GET -f per_page=100 --paginate --slurp":                   statusesOut,
	}}
	code, previewOut, stderr := runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", stateRoot, "--workdir", workDir, "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("preview exit=%d stderr=%s", code, stderr)
	}
	previewPath := writeRunStartPreviewFile(t, previewOut)

	// Both REST paths fail; GraphQL returns a full 20-result page containing the
	// same PR as the only visible closing match. The bounded page cannot prove
	// uniqueness, so pinned apply must refuse.
	t.Setenv("GIRA_DEV_PR_GRAPHQL_FALLBACK", "1")
	items := make([]string, 0, 20)
	items = append(items, `{"number":99,"title":"x","body":"Closes #1069","state":"OPEN","url":"https://github.com/StatPan/gira/pull/99","reviewDecision":"APPROVED","isDraft":false,"mergeStateStatus":"CLEAN","headRefName":"issue-1069-x","baseRefName":"main","headRefOid":"abc99","baseRefOid":"base99","statusCheckRollup":[]}`)
	for i := 0; i < 19; i++ {
		items = append(items, fmt.Sprintf(`{"number":%d,"title":"other","body":"relates to work","state":"OPEN","url":"https://github.com/StatPan/gira/pull/%d","reviewDecision":"","isDraft":false,"mergeStateStatus":"CLEAN","headRefName":"other-%d","baseRefName":"main","headRefOid":"other%d","baseRefOid":"base","statusCheckRollup":[]}`, 200+i, 200+i, i, i))
	}
	devCommandRunner = recordingCLIRunner{
		outputs: map[string][]byte{
			issueKey:   issueOut,
			graphQLKey: []byte(`[` + strings.Join(items, ",") + `]`),
		},
		errs: map[string]error{
			timelineKey: fmt.Errorf("timeline unavailable"),
			pullsKey:    fmt.Errorf("list unavailable"),
		},
	}
	applyRoot := t.TempDir()
	code, _, stderr = runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", applyRoot, "--workdir", workDir, "--from-preview", previewPath, "--apply", "--exec", "--json")
	if code == 0 || !strings.Contains(stderr, "live PR lookup unavailable") {
		t.Fatalf("bounded GraphQL match after REST failure must refuse: code=%d stderr=%s", code, stderr)
	}
	if len(execCalls) != 0 {
		t.Fatalf("exec calls = %d, want 0", len(execCalls))
	}
	if _, err := os.Stat(filepath.Join(applyRoot, "runs")); !os.IsNotExist(err) {
		t.Fatalf("refusal created run state, stat err=%v", err)
	}
}

func TestRunStartFromPreviewReadsPreviewBeforeLiveLookup(t *testing.T) {
	restoreHandoff := newTicketHandoffReport
	restoreExec := startRunProcess
	t.Cleanup(func() {
		newTicketHandoffReport = restoreHandoff
		startRunProcess = restoreExec
	})
	binding := previewBinding()
	var execCalls []gira.RunManifest
	startRunProcess = func(manifest gira.RunManifest) (int, error) {
		execCalls = append(execCalls, manifest)
		return 4242, nil
	}
	handoffCalled := make(chan struct{}, 4)
	newTicketHandoffReport = func(input gira.TicketHandoffInput) (gira.TicketHandoffReport, error) {
		handoffCalled <- struct{}{}
		return gira.TicketHandoffReport{
			Command:       "ticket handoff",
			SchemaVersion: gira.WorkerHandoffSchemaVersion,
			Repo:          input.Repo.FullName(),
			Issue:         input.Ticket,
			Role:          input.Role,
			Profile:       input.Profile,
			Readiness:     gira.TicketReadinessReport{SchemaVersion: gira.TicketReadinessSchemaVersion, Readiness: "ready"},
			NextAction:    "implement",
			LinkedPR: &gira.TicketHandoffLinkedPR{
				Available: true,
				Number:    binding.number,
				HeadSHA:   binding.head,
				BaseRef:   binding.baseRef,
				BaseSHA:   binding.baseSHA,
				Status:    "linked",
			},
		}, nil
	}
	stateRoot := t.TempDir()
	workDir := t.TempDir()
	previewPath, preview := makeRunStartPreview(t, stateRoot, workDir)
	handoffCalled = make(chan struct{}, 4)

	fifoPath := filepath.Join(t.TempDir(), "preview.fifo")
	if err := syscall.Mkfifo(fifoPath, 0o600); err != nil {
		t.Skipf("mkfifo unavailable: %v", err)
	}
	type runResult struct {
		code   int
		stderr string
	}
	done := make(chan runResult, 1)
	go func() {
		var stdout, stderr bytes.Buffer
		code := Run([]string{"run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
			"--state-root", stateRoot, "--workdir", workDir, "--from-preview", fifoPath, "--apply", "--exec", "--json"}, &stdout, &stderr)
		done <- runResult{code: code, stderr: stderr.String()}
	}()

	// While the preview source has not delivered its content, the live lookup
	// must not have happened yet.
	select {
	case <-handoffCalled:
		t.Fatalf("live PR lookup ran before the preview file was read")
	case <-time.After(150 * time.Millisecond):
	}

	// The PR advances while the preview source is still pending; then the
	// preview for the old head arrives. Apply must compare the fresh B against
	// preview A and refuse.
	binding.head = strings.Repeat("c", 40)
	writer, err := os.OpenFile(fifoPath, os.O_WRONLY, 0)
	if err != nil {
		t.Fatalf("open preview fifo for write: %v", err)
	}
	if _, err := writer.WriteString(previewJSONForTest(t, preview)); err != nil {
		t.Fatalf("write preview fifo: %v", err)
	}
	_ = writer.Close()

	result := <-done
	if result.code == 0 || !strings.Contains(result.stderr, "head_sha preview=") {
		t.Fatalf("delayed preview with advanced head must refuse: code=%d stderr=%s", result.code, result.stderr)
	}
	if len(execCalls) != 0 {
		t.Fatalf("exec calls = %d, want 0", len(execCalls))
	}
	if _, err := os.Stat(filepath.Join(stateRoot, "runs")); !os.IsNotExist(err) {
		t.Fatalf("refusal created run state, stat err=%v", err)
	}
	_ = previewPath
}

func previewJSONForTest(t *testing.T, preview gira.RunStartReport) string {
	t.Helper()
	data, err := json.Marshal(preview)
	if err != nil {
		t.Fatalf("encode preview: %v", err)
	}
	return string(data)
}

func TestRunStartZeroPRPreviewRefusesMalformedTimelineAndPullDetails(t *testing.T) {
	restoreRunner := devCommandRunner
	restoreExec := startRunProcess
	t.Cleanup(func() {
		devCommandRunner = restoreRunner
		startRunProcess = restoreExec
	})
	var execCalls []gira.RunManifest
	startRunProcess = func(manifest gira.RunManifest) (int, error) {
		execCalls = append(execCalls, manifest)
		return 4242, nil
	}
	t.Setenv("GIRA_DEV_PR_GRAPHQL_FALLBACK", "")

	issueKey := "gh api repos/StatPan/gira/issues/1069"
	timelineKey := "gh api repos/StatPan/gira/issues/1069/timeline --paginate"
	pullsKey := "gh api repos/StatPan/gira/pulls -X GET -f state=all -f sort=updated -f direction=desc -f per_page=100"
	issueOut := []byte(`{"number":1069,"title":"ticket","state":"open","body":"## Goal\nx\n","labels":[]}`)
	timelinePR99 := []byte(`[{"event":"cross-referenced","source":{"issue":{"number":99,"pull_request":{"url":"https://api.github.com/repos/StatPan/gira/pulls/99"}}}}]`)

	// Valid empty-array timeline yields a pinned zero-PR preview.
	workDir := t.TempDir()
	previewRoot := t.TempDir()
	devCommandRunner = devCLIRunner{
		outputs: map[string][]byte{issueKey: issueOut, timelineKey: []byte(`[]`)},
	}
	code, previewOut, stderr := runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", previewRoot, "--workdir", workDir, "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("empty-array preview exit=%d stderr=%s", code, stderr)
	}
	previewPath := writeRunStartPreviewFile(t, previewOut)

	// Control: confirmed empty array still matches and executes.
	controlRoot := t.TempDir()
	code, _, stderr = runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", controlRoot, "--workdir", workDir, "--from-preview", previewPath, "--apply", "--exec")
	if code != 0 {
		t.Fatalf("empty-array control apply exit=%d stderr=%s", code, stderr)
	}
	if len(execCalls) != 1 {
		t.Fatalf("exec calls = %d, want 1", len(execCalls))
	}

	refusalCases := []struct {
		name    string
		outputs map[string][]byte
		errs    map[string]error
	}{
		{
			name:    "null_timeline",
			outputs: map[string][]byte{issueKey: issueOut, timelineKey: []byte(`null`)},
			errs:    map[string]error{pullsKey: fmt.Errorf("list unavailable")},
		},
		{
			name: "null_pull_detail",
			outputs: map[string][]byte{
				issueKey:                             issueOut,
				timelineKey:                          timelinePR99,
				"gh api repos/StatPan/gira/pulls/99": []byte(`null`),
			},
		},
		{
			name: "empty_pull_detail",
			outputs: map[string][]byte{
				issueKey:                             issueOut,
				timelineKey:                          timelinePR99,
				"gh api repos/StatPan/gira/pulls/99": []byte(`{}`),
			},
		},
		{
			name: "mismatched_pull_number",
			outputs: map[string][]byte{
				issueKey:                             issueOut,
				timelineKey:                          timelinePR99,
				"gh api repos/StatPan/gira/pulls/99": []byte(`{"number":100,"body":"Closes #1069","state":"open","html_url":"https://github.com/StatPan/gira/pull/100","head":{"ref":"issue-1069-x","sha":"abc100"},"base":{"ref":"main","sha":"base100"}}`),
			},
		},
	}
	for _, tc := range refusalCases {
		t.Run(tc.name, func(t *testing.T) {
			devCommandRunner = devCLIRunner{outputs: tc.outputs, errs: tc.errs}
			root := t.TempDir()
			code, _, stderr := runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
				"--state-root", root, "--workdir", workDir, "--from-preview", previewPath, "--apply", "--exec")
			if code == 0 || !strings.Contains(stderr, "live PR lookup unavailable") {
				t.Fatalf("%s should refuse: code=%d stderr=%s", tc.name, code, stderr)
			}
			if len(execCalls) != 1 {
				t.Fatalf("exec calls = %d, want still 1", len(execCalls))
			}
			if _, err := os.Stat(filepath.Join(root, "runs")); !os.IsNotExist(err) {
				t.Fatalf("%s created run state, stat err=%v", tc.name, err)
			}
		})
	}
}
