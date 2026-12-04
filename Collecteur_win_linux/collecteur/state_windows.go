package main

import (
	"os"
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
