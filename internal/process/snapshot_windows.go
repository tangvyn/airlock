package process

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modNtdll                      = windows.NewLazySystemDLL("ntdll.dll")
	procNtQueryInformationProcess = modNtdll.NewProc("NtQueryInformationProcess")
)

type processBasicInformation struct {
	ExitStatus                   uintptr
	PebBaseAddress               uintptr
	AffinityMask                 uintptr
	BasePriority                 uintptr
	UniqueProcessId              uintptr
	InheritedFromUniqueProcessId uintptr
}

// QueryProcessInfo fetches ParentPID, CreateTime, and full executable path for a single PID
// via NtQueryInformationProcess(ProcessBasicInformation) in tens of microseconds without
// scanning the entire OS process table.
func QueryProcessInfo(pid uint32) (SnapshotEntry, bool) {
	if pid == 0 || pid == 4 {
		return SnapshotEntry{}, false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return SnapshotEntry{}, false
	}
	defer windows.CloseHandle(h)

	var pbi processBasicInformation
	var retLen uint32
	r1, _, _ := procNtQueryInformationProcess.Call(
		uintptr(h),
		0, // ProcessBasicInformation
		uintptr(unsafe.Pointer(&pbi)),
		unsafe.Sizeof(pbi),
		uintptr(unsafe.Pointer(&retLen)),
	)
	if r1 != 0 {
		return SnapshotEntry{}, false
	}

	var exePath string
	var buf [512]uint16
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err == nil && size > 0 {
		exePath = windows.UTF16ToString(buf[:size])
	}

	var createTime uint64
	var ct, et, kt, ut windows.Filetime
	if err := windows.GetProcessTimes(h, &ct, &et, &kt, &ut); err == nil {
		createTime = (uint64(ct.HighDateTime) << 32) | uint64(ct.LowDateTime)
	}

	exeName := ""
	if exePath != "" {
		exeName = strings.ToLower(filepath.Base(exePath))
	}
	return SnapshotEntry{
		PID:        pid,
		ParentPID:  uint32(pbi.InheritedFromUniqueProcessId),
		CreateTime: createTime,
		ExeName:    exeName,
		ExePath:    exePath,
	}, true
}

// TakeSnapshot enumerates all currently running Windows processes with full path and CreationTime.
func TakeSnapshot() ([]SnapshotEntry, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, fmt.Errorf("CreateToolhelp32Snapshot failed: %w", err)
	}
	defer windows.CloseHandle(snap)

	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := windows.Process32First(snap, &pe); err != nil {
		return nil, fmt.Errorf("Process32First failed: %w", err)
	}

	entries := make([]SnapshotEntry, 0, 256)
	for {
		exeName := strings.ToLower(windows.UTF16ToString(pe.ExeFile[:]))
		exePath, createTime := queryProcessMeta(pe.ProcessID)
		if exePath != "" {
			exeName = strings.ToLower(filepath.Base(exePath))
		}
		entries = append(entries, SnapshotEntry{
			PID:        pe.ProcessID,
			ParentPID:  pe.ParentProcessID,
			CreateTime: createTime,
			ExeName:    exeName,
			ExePath:    exePath,
		})

		err := windows.Process32Next(snap, &pe)
		if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("Process32Next failed: %w", err)
		}
	}
	return entries, nil
}

func queryProcessMeta(pid uint32) (exePath string, createTime uint64) {
	if pid == 0 || pid == 4 {
		return "", 0
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "", 0
	}
	defer windows.CloseHandle(h)

	buf := make([]uint16, 512)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err == nil && size > 0 {
		exePath = windows.UTF16ToString(buf[:size])
	}

	var ct, et, kt, ut windows.Filetime
	if err := windows.GetProcessTimes(h, &ct, &et, &kt, &ut); err == nil {
		createTime = (uint64(ct.HighDateTime) << 32) | uint64(ct.LowDateTime)
	}
	return exePath, createTime
}
