//go:build !unix

package localai

import "errors"

// Local test runs on Windows: there is no US-1 Mini to switch.
func sendSignal(int, Signal) error { return errors.New("not supported on this OS") }
