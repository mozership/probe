//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package display

import (
	"errors"

	"golang.org/x/sys/unix"
)

// backgroundWait is how long the terminal may take to answer, in tenths of a
// second.
const backgroundWait = 3

// LightTerminal reports whether the terminal of the process has a light
// background. It is taken to be dark when it does not tell.
func LightTerminal() bool {
	fd, err := unix.Open("/dev/tty", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return false
	}
	defer func() { _ = unix.Close(fd) }()
	// A process in the background is stopped when it changes the terminal.
	if group, err := unix.IoctlGetInt(fd, unix.TIOCGPGRP); err != nil || group != unix.Getpgrp() {
		return false
	}
	return lightBackground(queryBackground(fd))
}

// queryBackground returns what the terminal fd answers to askBackground. The
// answer comes as if it was typed, so it is read without echo and without
// waiting for a newline. Ctrl-C still interrupts.
func queryBackground(fd int) []byte {
	old, err := unix.IoctlGetTermios(fd, ioctlReadTermios)
	if err != nil {
		return nil
	}
	t := *old
	t.Lflag &^= unix.ECHO | unix.ICANON
	t.Cc[unix.VMIN], t.Cc[unix.VTIME] = 0, backgroundWait
	if err := unix.IoctlSetTermios(fd, ioctlWriteTermios, &t); err != nil {
		return nil
	}
	defer func() { _ = unix.IoctlSetTermios(fd, ioctlWriteTermios, old) }()

	if _, err := unix.Write(fd, []byte(askBackground)); err != nil {
		return nil
	}
	var answer []byte
	buf := make([]byte, 256)
	// What is typed meanwhile is read too, so the answer has a limit.
	for len(answer) < 4096 && !kindAnswer.Match(answer) {
		n, err := unix.Read(fd, buf)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil || n <= 0 {
			break
		}
		answer = append(answer, buf[:n]...)
	}
	return answer
}
