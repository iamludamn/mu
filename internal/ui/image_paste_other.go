//go:build !darwin || ios

package ui

func decodeRTFD([]byte) []clipboardPart { return nil }
