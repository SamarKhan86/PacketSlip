package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
	"unsafe"
)

const (
	jobObjectExtendedLimitInfoClass = 9
	jobObjectLimitKillOnJobClose    = 0x00002000
	processSetQuota                   = 0x0100
	processTerminate                  = 0x0001
	createNoWindow                    = 0x08000000
)

var (
	procCreateJobObjectW         = modKernel32.NewProc("CreateJobObjectW")
	procSetInformationJobObject  = modKernel32.NewProc("SetInformationJobObject")
	procAssignProcessToJobObject = modKernel32.NewProc("AssignProcessToJobObject")
	procTerminateJobObject       = modKernel32.NewProc("TerminateJobObject")
	procOpenProcess              = modKernel32.NewProc("OpenProcess")
	procCloseHandle              = modKernel32.NewProc("CloseHandle")
)

type jobObjectBasicLimitInformation struct {
	PerProcessUserTimeLimit int64
	PerJobUserTimeLimit     int64
	LimitFlags              uint32
	MinimumWorkingSetSize   uintptr
	MaximumWorkingSetSize   uintptr
	ActiveProcessLimit      uint32
	Affinity                uintptr
	PriorityClass           uint32
	SchedulingClass         uint32
}

type ioCounters struct {
	ReadOperationCount  uint64
	WriteOperationCount uint64
	OtherOperationCount uint64
	ReadTransferCount   uint64
	WriteTransferCount  uint64
	OtherTransferCount  uint64
}

type jobObjectExtendedLimitInformation struct {
	BasicLimitInformation jobObjectBasicLimitInformation
	IoInfo                ioCounters
	ProcessMemoryLimit    uintptr
	JobMemoryLimit        uintptr
	PeakProcessMemoryUsed uintptr
	PeakJobMemoryUsed     uintptr
}

type processJob struct {
	handle syscall.Handle
}

func createKillOnCloseJob() (*processJob, error) {
	h, _, err := procCreateJobObjectW.Call(0, 0)
	if h == 0 {
		return nil, err
	}
	var info jobObjectExtendedLimitInformation
	info.BasicLimitInformation.LimitFlags = jobObjectLimitKillOnJobClose
	r, _, err := procSetInformationJobObject.Call(
		h,
		uintptr(jobObjectExtendedLimitInfoClass),
		uintptr(unsafe.Pointer(&info)),
		unsafe.Sizeof(info),
	)
	if r == 0 {
		_, _, _ = procCloseHandle.Call(h)
		return nil, err
	}
	return &processJob{handle: syscall.Handle(h)}, nil
}

func (j *processJob) assignPID(pid int) error {
	if j == nil || j.handle == 0 || pid <= 0 {
		return nil
	}
	ph, _, err := procOpenProcess.Call(
		uintptr(processSetQuota|processTerminate),
		0,
		uintptr(pid),
	)
	if ph == 0 {
		return err
	}
	defer procCloseHandle.Call(ph)

	r, _, err := procAssignProcessToJobObject.Call(uintptr(j.handle), ph)
	if r == 0 {
		return err
	}
	return nil
}

func (j *processJob) terminateAndClose() {
	if j == nil || j.handle == 0 {
		return
	}
	_, _, _ = procTerminateJobObject.Call(uintptr(j.handle), 1)
	_, _, _ = procCloseHandle.Call(uintptr(j.handle))
	j.handle = 0
}

func system32Exe(name string) string {
	if sysRoot := os.Getenv("SystemRoot"); sysRoot != "" {
		cand := filepath.Join(sysRoot, "System32", name)
		if _, err := os.Stat(cand); err == nil {
			return cand
		}
	}
	return name
}

func killProcessTree(pid int) {
	if pid <= 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, system32Exe("taskkill.exe"), "/F", "/T", "/PID", strconv.Itoa(pid))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	_ = cmd.Run()
}

func stopWinDivertDriverBestEffort() {
	scExe := system32Exe("sc.exe")
	for _, svc := range []string{"WinDivert", "WinDivert14"} {
		ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		cmd := exec.CommandContext(ctx, scExe, "stop", svc)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
		_ = cmd.Run()
		cancel()
	}
}
