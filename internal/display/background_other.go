//go:build !(darwin || dragonfly || freebsd || linux || netbsd || openbsd)

package display

func lightTerminal() bool { return false }
