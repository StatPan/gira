//go:build unix

package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/StatPan/gira/internal/gira"
)

func previewJSONForTest(t *testing.T, preview gira.RunStartReport) string {
	t.Helper()
	data, err := json.Marshal(preview)
	if err != nil {
		t.Fatalf("encode preview: %v", err)
	}
	return string(data)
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
	startRunProcess = func(manifest gira.RunManifest, publish runProcessPublisher, stderr io.Writer) (int, error) {
		execCalls = append(execCalls, manifest)
		if err := publish(4242, manifest); err != nil {
			return 0, err
		}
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
	_, preview := makeRunStartPreview(t, stateRoot, workDir)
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
}

func TestRunStartFromPreviewResolvesWorkdirAtPinTime(t *testing.T) {
	binding := previewBinding()
	execCalls := installRunStartPreviewStubs(t, binding)
	stateRoot := t.TempDir()
	dirA := t.TempDir()
	dirB := t.TempDir()
	link := filepath.Join(t.TempDir(), "worklink")
	if err := os.Symlink(dirA, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	_, preview := makeRunStartPreview(t, stateRoot, link)
	resolvedA, err := gira.ResolveRunWorkDir(dirA)
	if err != nil {
		t.Fatalf("resolve dirA: %v", err)
	}
	if preview.Manifest.WorkDir != resolvedA {
		t.Fatalf("preview work_dir = %q, want %q", preview.Manifest.WorkDir, resolvedA)
	}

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
			"--state-root", stateRoot, "--workdir", link, "--from-preview", fifoPath, "--apply", "--exec", "--json"}, &stdout, &stderr)
		done <- runResult{code: code, stderr: stderr.String()}
	}()

	// Retarget the workdir symlink while preview delivery is blocked.
	time.Sleep(150 * time.Millisecond)
	if err := os.Remove(link); err != nil {
		t.Fatalf("remove worklink: %v", err)
	}
	if err := os.Symlink(dirB, link); err != nil {
		t.Fatalf("recreate worklink: %v", err)
	}
	writer, err := os.OpenFile(fifoPath, os.O_WRONLY, 0)
	if err != nil {
		t.Fatalf("open preview fifo for write: %v", err)
	}
	if _, err := writer.WriteString(previewJSONForTest(t, preview)); err != nil {
		t.Fatalf("write preview fifo: %v", err)
	}
	_ = writer.Close()

	result := <-done
	if result.code == 0 || !strings.Contains(result.stderr, "work_dir preview=") {
		t.Fatalf("retargeted workdir during preview delivery must refuse: code=%d stderr=%s", result.code, result.stderr)
	}
	if len(*execCalls) != 0 {
		t.Fatalf("exec calls = %d, want 0", len(*execCalls))
	}
	if _, err := os.Stat(filepath.Join(stateRoot, "runs")); !os.IsNotExist(err) {
		t.Fatalf("refusal created run state, stat err=%v", err)
	}
}
