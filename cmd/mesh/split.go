package main

import "bytes"

// split cuts data into at most n parts on line boundaries.
func split(data []byte, n int, header bool) [][]byte {
	lines := bytes.SplitAfter(data, []byte("\n"))
	if len(lines[len(lines)-1]) == 0 {
		lines = lines[:len(lines)-1]
	}
	var head []byte
	if header && len(lines) > 0 {
		head, lines = lines[0], lines[1:]
	}
	var parts [][]byte
	size := max((len(lines)+n-1)/n, 1)
	for i := 0; i < len(lines); i += size {
		part := append([]byte{}, head...)
		for _, l := range lines[i:min(i+size, len(lines))] {
			part = append(part, l...)
		}
		parts = append(parts, part)
	}
	return parts
}
