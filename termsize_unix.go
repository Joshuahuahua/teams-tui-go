//go:build unix

package main

import (
	"os"

	"golang.org/x/sys/unix"
)

// terminalCellPixels returns the pixel size of one terminal cell, or 0,0 if unknown.
func terminalCellPixels() (int, int) {
	ws, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ)
	if err != nil || ws.Col == 0 || ws.Row == 0 || ws.Xpixel == 0 || ws.Ypixel == 0 {
		return 0, 0
	}
	return int(ws.Xpixel) / int(ws.Col), int(ws.Ypixel) / int(ws.Row)
}
