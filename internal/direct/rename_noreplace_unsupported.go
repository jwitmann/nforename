//go:build !linux || !amd64

package direct

import (
	"fmt"
	"runtime"
)

func renameFileNoReplace(source, target string) error {
	return fmt.Errorf("atomic no-replace rename %s to %s is unsupported on %s/%s", source, target, runtime.GOOS, runtime.GOARCH)
}
