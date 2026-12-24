//go:build windows

package cli

import (
	"os/exec"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	runProcessJobsMu sync.Mutex
	runProcessJobs   = map[*exec.Cmd]windows.Handle{}
)

func configureRunProcess(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return
	}
	runProcessJobsMu.Lock()
	runProcessJobs[cmd] = job
	runProcessJobsMu.Unlock()
}

func trackRunProcessTree(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	job := runProcessJob(cmd)
	if job == 0 {
		return
	}
	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(cmd.Process.Pid))
	if err != nil {
		return
	}
	defer windows.CloseHandle(process)
	_ = windows.AssignProcessToJobObject(job, process)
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
	pid := uint32(cmd.Process.Pid)
	if job := takeRunProcessJob(cmd); job != 0 {
		_ = windows.TerminateJobObject(job, 1)
		_ = windows.CloseHandle(job)
	}
	terminateWindowsProcessTree(pid)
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

func terminateWindowsProcessTree(root uint32) {
	if root == 0 {
		return
	}
	children := map[uint32][]uint32{}
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err == nil {
		defer windows.CloseHandle(snapshot)
		var entry windows.ProcessEntry32
		entry.Size = uint32(unsafe.Sizeof(entry))
		if err := windows.Process32First(snapshot, &entry); err == nil {
			for {
				if entry.ProcessID != 0 && entry.ProcessID != entry.ParentProcessID {
					children[entry.ParentProcessID] = append(children[entry.ParentProcessID], entry.ProcessID)
				}
				if err := windows.Process32Next(snapshot, &entry); err != nil {
					break
				}
			}
		}
	}
	var descendants []uint32
	seen := map[uint32]bool{root: true}
	queue := []uint32{root}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for _, child := range children[current] {
			if !seen[child] {
				seen[child] = true
				descendants = append(descendants, child)
				queue = append(queue, child)
			}
		}
	}
	for i := len(descendants) - 1; i >= 0; i-- {
		terminateWindowsProcess(descendants[i])
	}
	terminateWindowsProcess(root)
}

func terminateWindowsProcess(pid uint32) {
	if pid == 0 {
		return
	}
	process, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		return
	}
	defer windows.CloseHandle(process)
	_ = windows.TerminateProcess(process, 1)
}
