//go:build unix

package fsstate

import (
	"fmt"
	"os"
	"syscall"
)

// Identity returns a stable device/inode key for a file when the platform
// exposes one.
func Identity(info os.FileInfo) (string, bool) {
	if info == nil {
		return "", false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat == nil {
		return "", false
	}
	return fmt.Sprintf("%d:%d", uint64(stat.Dev), uint64(stat.Ino)), true
}
