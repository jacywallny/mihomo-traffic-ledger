//go:build windows && (amd64 || arm64)

package main

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	usageCombase          = windows.NewLazySystemDLL("combase.dll")
	usageRoInitialize     = usageCombase.NewProc("RoInitialize")
	usageRoUninitialize   = usageCombase.NewProc("RoUninitialize")
	usageGetFactory       = usageCombase.NewProc("RoGetActivationFactory")
	usageCreateString     = usageCombase.NewProc("WindowsCreateString")
	usageDeleteString     = usageCombase.NewProc("WindowsDeleteString")
	usageGetStringBuffer  = usageCombase.NewProc("WindowsGetStringRawBuffer")
	usageNetworkInfoIID   = windows.GUID{Data1: 0x5074f851, Data2: 0x950d, Data3: 0x4165, Data4: [8]byte{0x9c, 0x15, 0x36, 0x56, 0x19, 0x48, 0x1e, 0xea}}
	usageProfileIID       = windows.GUID{Data1: 0x578c2528, Data2: 0x4cd9, Data3: 0x4161, Data4: [8]byte{0x80, 0x45, 0x20, 0x1c, 0xfd, 0x5b, 0x11, 0x5c}}
	usageAsyncInfoIID     = windows.GUID{Data1: 0x00000036, Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
)

// These slots follow the Windows.Foundation and Windows.Networking.Connectivity
// ABI. WinRT's IInspectable methods occupy slots 0–5 on each interface.
const (
	usageQueryInterfaceSlot       = 0
	usageReleaseSlot              = 2
	usageGetConnectionProfilesSlot = 6
	usageGetAttributedUsageSlot   = 6
	usageVectorGetAtSlot          = 6
	usageVectorSizeSlot           = 7
	usageAsyncStatusSlot          = 7
	usageAsyncResultsSlot         = 8
	usageAsyncCancelSlot          = 9
	usageBytesSentSlot            = 6
	usageBytesReceivedSlot        = 7
	usageAttributionIDSlot        = 8
	usageWindowsEpochMS           = 11644473600000
)

// A profile scan can take several seconds. Only one request uses WinRT at a time.
var windowsUsageSlot = make(chan struct{}, 1)

type usageInterface struct {
	vtable *[10]uintptr
}

func usageCall[T any](object *usageInterface, slot int, destination *T, args ...uintptr) error {
	call := object.vtable[slot]
	var status uintptr
	switch len(args) {
	case 0:
		status, _, _ = syscall.SyscallN(call, uintptr(unsafe.Pointer(object)), uintptr(unsafe.Pointer(destination)))
	case 1:
		status, _, _ = syscall.SyscallN(call, uintptr(unsafe.Pointer(object)), args[0], uintptr(unsafe.Pointer(destination)))
	case 3:
		status, _, _ = syscall.SyscallN(call, uintptr(unsafe.Pointer(object)), args[0], args[1], args[2], uintptr(unsafe.Pointer(destination)))
	default:
		panic("invalid WinRT method arguments")
	}
	return usageHRESULT(status)
}

func (object *usageInterface) release() {
	if object != nil {
		syscall.SyscallN(object.vtable[usageReleaseSlot], uintptr(unsafe.Pointer(object)))
	}
}

func usageHRESULT(status uintptr) error {
	if int32(status) < 0 {
		return syscall.Errno(uint32(status))
	}
	return nil
}

func (object *usageInterface) query(id *windows.GUID) (*usageInterface, error) {
	var result *usageInterface
	// Pass the GUID directly to SyscallN rather than storing it as a uintptr.
	status, _, _ := syscall.SyscallN(object.vtable[usageQueryInterfaceSlot],
		uintptr(unsafe.Pointer(object)), uintptr(unsafe.Pointer(id)), uintptr(unsafe.Pointer(&result)))
	return result, usageHRESULT(status)
}

func readWindowsClashUsage(ctx context.Context, startMS, endMS int64, includeApps bool) (windowsClashUsage, error) {
	var result windowsClashUsage
	select {
	case windowsUsageSlot <- struct{}{}:
		defer func() { <-windowsUsageSlot }()
	case <-ctx.Done():
		return result, ctx.Err()
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	status, _, _ := usageRoInitialize.Call(1) // RO_INIT_MULTITHREADED
	if err := usageHRESULT(status); err != nil {
		return result, err
	}
	defer usageRoUninitialize.Call()

	class, err := windows.UTF16FromString("Windows.Networking.Connectivity.NetworkInformation")
	if err != nil {
		return result, err
	}
	var hstring uintptr
	status, _, _ = usageCreateString.Call(uintptr(unsafe.Pointer(&class[0])), uintptr(len(class)-1), uintptr(unsafe.Pointer(&hstring)))
	if err := usageHRESULT(status); err != nil {
		return result, err
	}
	defer usageDeleteString.Call(hstring)

	var factory *usageInterface
	status, _, _ = usageGetFactory.Call(hstring, uintptr(unsafe.Pointer(&usageNetworkInfoIID)), uintptr(unsafe.Pointer(&factory)))
	if err := usageHRESULT(status); err != nil {
		return result, err
	}
	defer factory.release()
	var profiles *usageInterface
	if err := usageCall(factory, usageGetConnectionProfilesSlot, &profiles); err != nil {
		return result, err
	}
	defer profiles.release()

	start := uintptr((startMS + usageWindowsEpochMS) * 10000)
	end := uintptr((endMS + usageWindowsEpochMS) * 10000)
	var count uint32
	if err := usageCall(profiles, usageVectorSizeSlot, &count); err != nil {
		return result, err
	}
	apps := make(map[string]windowsAppUsage)
	for index := uint32(0); index < count; index++ {
		if ctx.Err() != nil {
			result.FailedProfiles += int(count - index)
			break
		}
		entries, err := readWindowsProfileUsage(ctx, profiles, index, start, end, includeApps)
		if err != nil {
			result.FailedProfiles++
			continue
		}
		var matched bool
		for _, entry := range entries {
			if isWindowsClashCore(entry.Name) {
				result.Upload += entry.Upload
				result.Download += entry.Download
				matched = true
			}
			if includeApps && (entry.Upload > 0 || entry.Download > 0) {
				total := apps[entry.Name]
				total.Name = entry.Name
				total.Upload += entry.Upload
				total.Download += entry.Download
				apps[entry.Name] = total
			}
		}
		if matched {
			result.MatchedProfiles++
		}
	}
	if count > 0 && result.FailedProfiles == int(count) {
		return result, errWindowsUsageUnavailable
	}
	for _, app := range apps {
		result.Apps = append(result.Apps, app)
	}
	sort.Slice(result.Apps, func(i, j int) bool {
		left, right := result.Apps[i], result.Apps[j]
		if left.Download == right.Download {
			return left.Name < right.Name
		}
		return left.Download > right.Download
	})
	return result, nil
}

func readWindowsProfileUsage(ctx context.Context, profiles *usageInterface, index uint32, start, end uintptr, includeApps bool) ([]windowsAppUsage, error) {
	var profile *usageInterface
	if err := usageCall(profiles, usageVectorGetAtSlot, &profile, uintptr(index)); err != nil {
		return nil, err
	}
	defer profile.release()
	profile3, err := profile.query(&usageProfileIID)
	if err != nil {
		return nil, err
	}
	defer profile3.release()
	var operation *usageInterface
	// Two zero TriStates fields mean DoNotCare for roaming and sharing.
	if err := usageCall(profile3, usageGetAttributedUsageSlot, &operation, start, end, 0); err != nil {
		return nil, err
	}
	defer operation.release()
	if err := waitForUsage(ctx, operation); err != nil {
		return nil, err
	}
	var entries *usageInterface
	if err := usageCall(operation, usageAsyncResultsSlot, &entries); err != nil {
		return nil, err
	}
	defer entries.release()
	var count uint32
	if err := usageCall(entries, usageVectorSizeSlot, &count); err != nil {
		return nil, err
	}
	var result []windowsAppUsage
	for index := uint32(0); index < count; index++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		entry, found, err := readWindowsUsageEntry(entries, index, includeApps)
		if err != nil {
			return nil, err
		}
		if found {
			result = append(result, entry)
		}
	}
	return result, nil
}

func waitForUsage(parent context.Context, operation *usageInterface) error {
	info, err := operation.query(&usageAsyncInfoIID)
	if err != nil {
		return err
	}
	defer info.release()
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		var status int32
		if err := usageCall(info, usageAsyncStatusSlot, &status); err != nil {
			return err
		}
		if status == 1 {
			return nil
		}
		if status != 0 {
			return errors.New("Windows attribution query did not finish successfully")
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			syscall.SyscallN(info.vtable[usageAsyncCancelSlot], uintptr(unsafe.Pointer(info)))
			return ctx.Err()
		}
	}
}

func readWindowsUsageEntry(entries *usageInterface, index uint32, includeApps bool) (windowsAppUsage, bool, error) {
	var result windowsAppUsage
	var entry *usageInterface
	if err := usageCall(entries, usageVectorGetAtSlot, &entry, uintptr(index)); err != nil {
		return result, false, err
	}
	defer entry.release()
	var id uintptr
	if err := usageCall(entry, usageAttributionIDSlot, &id); err != nil {
		return result, false, err
	}
	defer usageDeleteString.Call(id)
	var length uint32
	address, _, _ := usageGetStringBuffer.Call(id, uintptr(unsafe.Pointer(&length)))
	if address != 0 && length != 0 {
		name := windows.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(address)), length))
		result.Name = strings.ToLower(filepath.Base(strings.TrimSpace(name)))
	}
	if !includeApps && !isWindowsClashCore(result.Name) {
		return result, false, nil
	}
	if err := usageCall(entry, usageBytesSentSlot, &result.Upload); err != nil {
		return result, false, err
	}
	err := usageCall(entry, usageBytesReceivedSlot, &result.Download)
	return result, err == nil, err
}

func isWindowsClashCore(name string) bool {
	switch name {
	case "clash.exe", "clash-meta.exe", "clash-win64.exe", "mihomo.exe", "mihomo-alpha.exe", "verge-mihomo.exe", "verge-mihomo-alpha.exe":
		return true
	default:
		return false
	}
}
