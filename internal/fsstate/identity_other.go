//go:build !unix

package fsstate

import "os"

// Identity is unavailable on platforms without device/inode identities.
func Identity(os.FileInfo) (string, bool) {
	return "", false
}
