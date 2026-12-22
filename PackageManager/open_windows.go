package r2pkg

import (
	"os"
	"syscall"
)

// tryReplace opens a file with the rights needed to overwrite and rename it. That fails for
// a running exe, and for a file another program keeps open.
func tryReplace(name string) error {
	p, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	const deleteAccess = 0x10000
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ|syscall.GENERIC_WRITE|deleteAccess,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE,
		nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return &os.PathError{Op: "open", Path: name, Err: err}
	}
	return syscall.CloseHandle(h)
}
