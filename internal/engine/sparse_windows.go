package engine

import (
	"os"
	"syscall"
)

// makeSparse lets connections write in the middle of a large file at once.
// Without it, Windows first fills everything before that point with zeros.
func makeSparse(f *os.File) {
	const fsctlSetSparse = 0x900c4
	var n uint32
	syscall.DeviceIoControl(syscall.Handle(f.Fd()), fsctlSetSparse, nil, 0, nil, 0, &n, nil)
}

// markWeb records that the file came from the internet, as browsers do, so
// Windows checks it with SmartScreen when it is opened.
func markWeb(path, from string) {
	os.WriteFile(path+":Zone.Identifier", []byte("[ZoneTransfer]\r\nZoneId=3\r\n"), 0o644)
}
