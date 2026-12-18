//go:build unix && !linux

// Package loader: no supervisor off Linux, where Load refuses every program
// and only tests, with confinement off, start one.
package loader

import "os/exec"

// userNamespaces is never asked off Linux, where no program is loaded.
var userNamespaces = func() error { return errNoConfinement }

// start starts cmd and returns the function that waits for it.
func (s *sandbox) start(cmd *exec.Cmd) (wait func() (left int, err error), err error) {
	if !s.off {
		return nil, errNoConfinement
	}
	return func() (int, error) { return 0, cmd.Wait() }, cmd.Start()
}
