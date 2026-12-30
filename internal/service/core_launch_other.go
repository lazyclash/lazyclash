//go:build !linux

package service

import "errors"

func ExecSystemdUserCore(string, string, string, bool) error {
	return errors.New("systemd core launching requires Linux")
}

func ExecSupervisedCore(Scope, int, int, string, string, string, bool) error {
	return errors.New("builtin core launching requires Linux")
}
