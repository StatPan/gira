//go:build windows

package cli

import (
	"fmt"
	"os/exec"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	runProcessJobsMu sync.Mutex
	runProcessJobs   = map[*exec.Cmd]windows.Handle{}
)

func detachRunExitWatcher(cmd *exec.Cmd) error {
	if cmd == nil {
		return fmt.Errorf("run exit watcher command is missing")
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS
	return nil
}

// configureRunProcess creates the job that owns the executor and marks the
// child suspended so job assignment completes before executor code can run.
func configureRunProcess(cmd *exec.Cmd) error {
	if cmd == nil {
		return fmt.Errorf("run command is missing")
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return fmt.Errorf("create run job object: %w", err)
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_SUSPENDED
	runProcessJobsMu.Lock()
	runProcessJobs[cmd] = job
	runProcessJobsMu.Unlock()
	return nil
}

// trackRunProcessTree assigns the suspended child to its job and only resumes
// it after ownership is established. Any failure leaves the child suspended
// for the caller's rollback kill.
func trackRunProcessTree(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return fmt.Errorf("run process is missing")
	}
	job := runProcessJob(cmd)
	if job == 0 {
		return fmt.Errorf("run job object is missing")
	}
	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(cmd.Process.Pid))
	if err != nil {
		return fmt.Errorf("open suspended run process: %w", err)
	}
	assignErr := windows.AssignProcessToJobObject(job, process)
	_ = windows.CloseHandle(process)
	if assignErr != nil {
		return fmt.Errorf("assign run process to job object: %w", assignErr)
	}
	if err := resumeSuspendedWindowsProcess(uint32(cmd.Process.Pid)); err != nil {
		return err
	}
	return nil
}

func resumeSuspendedWindowsProcess(pid uint32) error {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return fmt.Errorf("snapshot run process threads: %w", err)
	}
	defer windows.CloseHandle(snapshot)
	var entry windows.ThreadEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	resumed := 0
	err = windows.Thread32First(snapshot, &entry)
	for err == nil {
		if entry.OwnerProcessID == pid {
			thread, openErr := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, entry.ThreadID)
			if openErr != nil {
				return fmt.Errorf("open run process thread: %w", openErr)
			}
			_, resumeErr := windows.ResumeThread(thread)
			_ = windows.CloseHandle(thread)
			if resumeErr != nil {
				return fmt.Errorf("resume run process: %w", resumeErr)
			}
			resumed++
		}
		err = windows.Thread32Next(snapshot, &entry)
	}
	if resumed == 0 {
		return fmt.Errorf("suspended run process has no resumable thread")
	}
	return nil
}

func releaseRunProcessTree(cmd *exec.Cmd) {
	if job := takeRunProcessJob(cmd); job != 0 {
		_ = windows.CloseHandle(job)
	}
}

func killRunProcessTree(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		releaseRunProcessTree(cmd)
		return
	}
	if job := takeRunProcessJob(cmd); job != 0 {
		_ = windows.TerminateJobObject(job, 1)
		_ = windows.CloseHandle(job)
	}
	_ = cmd.Process.Kill()
}

func runProcessJob(cmd *exec.Cmd) windows.Handle {
	if cmd == nil {
		return 0
	}
	runProcessJobsMu.Lock()
	defer runProcessJobsMu.Unlock()
	return runProcessJobs[cmd]
}

func takeRunProcessJob(cmd *exec.Cmd) windows.Handle {
	if cmd == nil {
		return 0
	}
	runProcessJobsMu.Lock()
	defer runProcessJobsMu.Unlock()
	job := runProcessJobs[cmd]
	delete(runProcessJobs, cmd)
	return job
}
