//go:build !darwin && !linux

package scopedfile

import "os"

const searchFlag = directoryFlag

func searchParent(f *os.File, err error) (parent, error) {
	f.Close()
	return nil, err
}
