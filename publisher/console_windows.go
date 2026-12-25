package main

import (
	"syscall"
	"unsafe"
)

// A console opened just for this executable (a double-click or file drop)
// should stay open for the owner to read the result.
func standaloneConsole() bool {
	var ids [2]uint32
	n, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetConsoleProcessList").Call(
		uintptr(unsafe.Pointer(&ids[0])), uintptr(len(ids)))
	return n == 1
}
