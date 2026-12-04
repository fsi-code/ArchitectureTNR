package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

func lockState(name string) (*os.File, error) {
	path, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	// Zero sharing denies a second opener until this process closes the handle.
	handle, err := syscall.CreateFile(path, syscall.GENERIC_READ|syscall.GENERIC_WRITE,
		0, nil, syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(handle), name), nil
}

var moveFileEx = syscall.NewLazyDLL("kernel32.dll").NewProc("MoveFileExW")

func publishState(temp, dest string) error {
	from, err := syscall.UTF16PtrFromString(temp)
	if err != nil {
		return err
	}
	to, err := syscall.UTF16PtrFromString(dest)
	if err != nil {
		return err
	}
	const replaceExisting = 0x1
	const writeThrough = 0x8
	ok, _, callErr := moveFileEx.Call(uintptr(unsafe.Pointer(from)),
		uintptr(unsafe.Pointer(to)), replaceExisting|writeThrough)
	if ok == 0 {
		return os.NewSyscallError("MoveFileExW", callErr)
	}
	return nil
}

var getDiskFreeSpaceEx = syscall.NewLazyDLL("kernel32.dll").NewProc("GetDiskFreeSpaceExW")

func availableBytes(dir string) (int64, error) {
	path, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	var available uint64
	ok, _, callErr := getDiskFreeSpaceEx.Call(uintptr(unsafe.Pointer(path)),
		uintptr(unsafe.Pointer(&available)), 0, 0)
	if ok == 0 {
		return 0, os.NewSyscallError("GetDiskFreeSpaceExW", callErr)
	}
	return int64(available), nil
}

// Configure read-only access for engine accounts via NTFS ACLs on the data volume.
// The Windows read-only file attribute would also prevent deleting hard links.
func protectObject(file *os.File) error { return nil }

func pathKey(name string) string { return strings.ToLower(name) }
func supportedPath(name string) bool {
	if strings.ContainsAny(name, `\:<>"|?*`) || !filepath.IsLocal(filepath.FromSlash(name)) {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if strings.TrimRight(part, ". ") != part || strings.IndexFunc(part, func(r rune) bool {return r < 32}) >= 0 {
			return false
		}
	}
	return true
}
