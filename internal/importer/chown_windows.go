//go:build windows

package importer

import "errors"

func chownGroup(_, _ string) error {
	return errors.New("changing the group isn't supported on Windows")
}
