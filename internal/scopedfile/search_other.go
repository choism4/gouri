//go:build (!darwin || ios) && !linux

package scopedfile

import "os"

func searchParent(f *os.File, err error) (parent, error) {
	f.Close()
	return nil, err
}
