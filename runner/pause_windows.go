package main

import (
	"bufio"
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

// ownConsole reports whether this process is alone in its console window,
// which is the case when the program was started by a double-click: the window
// would close the moment we exit, taking the result with it.
func ownConsole() bool {
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GetConsoleProcessList")
	var pids [4]uint32
	n, _, _ := proc.Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids)))
	return n == 1
}

func pauseIfOwnConsole() {
	if !ownConsole() {
		return
	}
	fmt.Print("\nPress Enter to close this window.")
	bufio.NewReader(os.Stdin).ReadString('\n')
}
