package reimsenv

import (
	"os"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"
)

func startDonorProcess(cmd *exec.Cmd, logFile *os.File) (*os.Process, func(), error) {
	exe, err := syscall.UTF16PtrFromString(cmd.Path)
	if err != nil {
		return nil, nil, err
	}
	argv := make([]string, len(cmd.Args))
	for i, arg := range cmd.Args {
		argv[i] = syscall.EscapeArg(arg)
	}
	args, err := syscall.UTF16PtrFromString(strings.Join(argv, " "))
	if err != nil {
		return nil, nil, err
	}
	dir, err := syscall.UTF16PtrFromString(cmd.Dir)
	if err != nil {
		return nil, nil, err
	}
	var env []uint16
	for _, entry := range cmd.Environ() {
		value, err := syscall.UTF16FromString(entry)
		if err != nil {
			return nil, nil, err
		}
		env = append(env, value...)
	}
	env = append(env, 0)

	stdin, err := os.Open(os.DevNull)
	if err != nil {
		return nil, nil, err
	}
	defer stdin.Close()
	current, _ := syscall.GetCurrentProcess()
	var handles [2]syscall.Handle
	for i, file := range []*os.File{stdin, logFile} {
		err := syscall.DuplicateHandle(current, syscall.Handle(file.Fd()), current, &handles[i], 0, true, syscall.DUPLICATE_SAME_ACCESS)
		if err != nil {
			return nil, nil, err
		}
		defer syscall.CloseHandle(handles[i])
	}

	job, _, err := kernel32.NewProc("CreateJobObjectW").Call(0, 0)
	if job == 0 {
		return nil, nil, err
	}
	closeJob := func() { _ = syscall.CloseHandle(syscall.Handle(job)) }
	started := false
	defer func() {
		if !started {
			closeJob()
		}
	}()
	var limits struct {
		Basic struct {
			PerProcessTime, PerJobTime     int64
			Flags                          uint32
			MinWorkingSet, MaxWorkingSet   uintptr
			MaxProcesses                   uint32
			Affinity                       uintptr
			PriorityClass, SchedulingClass uint32
		}
		IO     [6]uint64
		Memory [4]uintptr
	}
	const jobObjectExtendedLimitInformation = 9
	const killOnJobClose = 0x2000
	limits.Basic.Flags = killOnJobClose
	ok, _, err := kernel32.NewProc("SetInformationJobObject").Call(job, jobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limits)), unsafe.Sizeof(limits))
	if ok == 0 {
		return nil, nil, err
	}

	initList := kernel32.NewProc("InitializeProcThreadAttributeList")
	var size uintptr
	initList.Call(0, 2, 0, uintptr(unsafe.Pointer(&size)))
	mem := make([]uintptr, (size+unsafe.Sizeof(uintptr(0))-1)/unsafe.Sizeof(uintptr(0)))
	list := unsafe.Pointer(unsafe.SliceData(mem))
	ok, _, err = initList.Call(uintptr(list), 2, 0, uintptr(unsafe.Pointer(&size)))
	if ok == 0 {
		return nil, nil, err
	}
	defer kernel32.NewProc("DeleteProcThreadAttributeList").Call(uintptr(list))
	update := kernel32.NewProc("UpdateProcThreadAttribute")
	const jobList = 0x0002000d
	const handleList = 0x00020002
	ok, _, err = update.Call(uintptr(list), 0, jobList, uintptr(unsafe.Pointer(&job)), unsafe.Sizeof(job), 0, 0)
	if ok == 0 {
		return nil, nil, err
	}
	ok, _, err = update.Call(uintptr(list), 0, handleList, uintptr(unsafe.Pointer(&handles)), unsafe.Sizeof(handles), 0, 0)
	if ok == 0 {
		return nil, nil, err
	}
	startup := struct {
		syscall.StartupInfo
		Attributes unsafe.Pointer
	}{StartupInfo: syscall.StartupInfo{
		Flags:    syscall.STARTF_USESTDHANDLES | syscall.STARTF_USESHOWWINDOW,
		StdInput: handles[0], StdOutput: handles[1], StdErr: handles[1],
	}, Attributes: list}
	startup.Cb = uint32(unsafe.Sizeof(startup))
	var native syscall.ProcessInformation
	const createSuspended = 0x4
	const extendedStartupInfoPresent = 0x80000
	flags := cmd.SysProcAttr.CreationFlags | createSuspended | syscall.CREATE_UNICODE_ENVIRONMENT | extendedStartupInfoPresent
	if err := syscall.CreateProcess(exe, args, nil, nil, true, flags, &env[0], dir, &startup.StartupInfo, &native); err != nil {
		return nil, nil, err
	}
	defer syscall.CloseHandle(native.Process)
	defer syscall.CloseHandle(native.Thread)
	process, findErr := os.FindProcess(int(native.ProcessId))
	if findErr != nil {
		return nil, nil, findErr
	}
	if result, _, err := kernel32.NewProc("ResumeThread").Call(uintptr(native.Thread)); uint32(result) == ^uint32(0) {
		_ = process.Release()
		return nil, nil, err
	}
	started = true
	return process, closeJob, nil
}
