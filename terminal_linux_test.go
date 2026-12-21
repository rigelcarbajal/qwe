package main

import (
	"fmt"
	"os"
	"syscall"
	"testing"
	"unsafe"
)

func openTerminal(t *testing.T) (ptmx, tty *os.File) {
	t.Helper()
	ptmx, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skip("needs /dev/ptmx")
	}
	var unlock, number int32
	ioctl(t, ptmx, syscall.TIOCSPTLCK, unsafe.Pointer(&unlock))
	ioctl(t, ptmx, syscall.TIOCGPTN, unsafe.Pointer(&number))
	tty, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", number), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	return ptmx, tty
}
