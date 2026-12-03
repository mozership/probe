//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package display

import "golang.org/x/sys/unix"

// echoOff turns off the echo of the terminal fd, keeping its lines, as
// term.ReadPassword does, and returns what turns it on again.
func echoOff(fd int) (echoOn func() error, err error) {
	old, err := unix.IoctlGetTermios(fd, ioctlReadTermios)
	if err != nil {
		return nil, err
	}
	t := *old
	t.Lflag &^= unix.ECHO
	t.Lflag |= unix.ICANON | unix.ISIG
	t.Iflag |= unix.ICRNL
	if err := unix.IoctlSetTermios(fd, ioctlWriteTermios, &t); err != nil {
		return nil, err
	}
	return func() error { return unix.IoctlSetTermios(fd, ioctlWriteTermios, old) }, nil
}
