// The tools of this repository: what draws the architecture diagram, what
// records the demo, and the service the demo runs against. They are a module
// of their own, so that what they need is no dependency of Probe.
module github.com/mozership/probe/misc

go 1.26.11

require (
	github.com/creack/pty v1.1.24
	golang.org/x/image v0.49.0
	golang.org/x/text v0.45.0
	modernc.org/sqlite v1.64.0
)

require (
	github.com/dustin/go-humanize v1.1.0 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/ncruces/go-strftime v1.1.0 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	golang.org/x/sys v0.51.0 // indirect
	modernc.org/libc v1.80.1 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.12.1 // indirect
)
