//go:build unix

// Package loader: how a run of a program ended.
package loader

import "errors"

// errMayStillRun is wrapped by every ending after which a process the program
// started may still be running. It is reported ahead of a timeout or a cancel,
// whose messages say the program was stopped.
var errMayStillRun = errors.New("a process the program started may still run")

// programExit is how a program that did not end cleanly ended, in os/exec's
// own words ("exit status 3", "signal: killed").
type programExit string

// Error implements error.
func (e programExit) Error() string { return string(e) }
