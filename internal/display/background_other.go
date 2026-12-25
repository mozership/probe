//go:build !(darwin || dragonfly || freebsd || linux || netbsd || openbsd)

package display

// LightTerminal reports false: the terminal is not asked on this system.
func LightTerminal() bool { return false }
