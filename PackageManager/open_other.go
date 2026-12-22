//go:build !windows

package r2pkg

import "os"

func tryReplace(name string) error {
	f, err := os.OpenFile(name, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	return f.Close()
}
