//go:build !unix

package main

func terminalCellPixels() (int, int) { return 0, 0 }
