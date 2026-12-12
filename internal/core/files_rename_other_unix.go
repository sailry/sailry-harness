//go:build unix && !darwin && !linux

package core

import "errors"

func renameExclusive(int, string, int, string) error {
	return errors.ErrUnsupported
}
