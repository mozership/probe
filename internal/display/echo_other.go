//go:build !(darwin || dragonfly || freebsd || linux || netbsd || openbsd)

package display

import "errors"

func echoOff(int) (func() error, error) {
	return nil, errors.New("reading a secret at the terminal is not supported on this system")
}
