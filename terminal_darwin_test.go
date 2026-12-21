package main

import (
	"bytes"
	"os"
	"syscall"
	"testing"
	"unsafe"
)

func openTerminal(t *testing.T) (ptmx, tty *os.File) {
	t.Helper()
	ptmx, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	var name [128]byte
	ioctl(t, ptmx, syscall.TIOCPTYGRANT, nil)
	ioctl(t, ptmx, syscall.TIOCPTYUNLK, nil)
	ioctl(t, ptmx, syscall.TIOCPTYGNAME, unsafe.Pointer(&name))
	path, _, _ := bytes.Cut(name[:], []byte{0})
	tty, err = os.OpenFile(string(path), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	return ptmx, tty
}
