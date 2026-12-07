//go:build windows && (amd64 || arm64)

package main

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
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

func readWindowsClashUsage(ctx context.Context, startMS, endMS int64) (windowsClashUsage, error) {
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
	for index := uint32(0); index < count; index++ {
		if ctx.Err() != nil {
			result.FailedProfiles += int(count - index)
			break
		}
		upload, download, matched, err := readWindowsProfileUsage(ctx, profiles, index, start, end)
		if err != nil {
			result.FailedProfiles++
			continue
		}
		result.Upload += upload
		result.Download += download
		if matched {
			result.MatchedProfiles++
		}
	}
	if count > 0 && result.FailedProfiles == int(count) {
		return result, errWindowsUsageUnavailable
	}
	return result, nil
}

func readWindowsProfileUsage(ctx context.Context, profiles *usageInterface, index uint32, start, end uintptr) (uint64, uint64, bool, error) {
	var profile *usageInterface
	if err := usageCall(profiles, usageVectorGetAtSlot, &profile, uintptr(index)); err != nil {
		return 0, 0, false, err
	}
	defer profile.release()
	profile3, err := profile.query(&usageProfileIID)
	if err != nil {
		return 0, 0, false, err
	}
	defer profile3.release()
	var operation *usageInterface
	// Two zero TriStates fields mean DoNotCare for roaming and sharing.
	if err := usageCall(profile3, usageGetAttributedUsageSlot, &operation, start, end, 0); err != nil {
		return 0, 0, false, err
	}
	defer operation.release()
	if err := waitForUsage(ctx, operation); err != nil {
		return 0, 0, false, err
	}
	var entries *usageInterface
	if err := usageCall(operation, usageAsyncResultsSlot, &entries); err != nil {
		return 0, 0, false, err
	}
	defer entries.release()
	var count uint32
	if err := usageCall(entries, usageVectorSizeSlot, &count); err != nil {
		return 0, 0, false, err
	}
	var upload, download uint64
	var matched bool
	for index := uint32(0); index < count; index++ {
		up, down, found, err := readClashUsageEntry(entries, index)
		if err != nil {
			return 0, 0, false, err
		}
		upload += up
		download += down
		matched = matched || found
	}
	return upload, download, matched, nil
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

func readClashUsageEntry(entries *usageInterface, index uint32) (uint64, uint64, bool, error) {
	var entry *usageInterface
	if err := usageCall(entries, usageVectorGetAtSlot, &entry, uintptr(index)); err != nil {
		return 0, 0, false, err
	}
	defer entry.release()
	var id uintptr
	if err := usageCall(entry, usageAttributionIDSlot, &id); err != nil {
		return 0, 0, false, err
	}
	defer usageDeleteString.Call(id)
	var length uint32
	address, _, _ := usageGetStringBuffer.Call(id, uintptr(unsafe.Pointer(&length)))
	if address == 0 || length == 0 {
		return 0, 0, false, nil
	}
	name := filepath.Base(windows.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(address)), length)))
	switch strings.ToLower(name) {
	case "clash.exe", "clash-meta.exe", "clash-win64.exe", "mihomo.exe", "mihomo-alpha.exe", "verge-mihomo.exe", "verge-mihomo-alpha.exe":
		var upload, download uint64
		if err := usageCall(entry, usageBytesSentSlot, &upload); err != nil {
			return 0, 0, false, err
		}
		err := usageCall(entry, usageBytesReceivedSlot, &download)
		return upload, download, err == nil, err
	default:
		return 0, 0, false, nil
	}
}
