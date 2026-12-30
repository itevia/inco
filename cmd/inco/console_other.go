//go:build !windows

package main

// enableColors reports whether a terminal can show colors: always on systems
// other than Windows.
func enableColors() bool { return true }
