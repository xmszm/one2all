//go:build !windows

package main

// Stored like the SSH host key: user-only file (0600) in a private directory.
func protectOwner(data []byte, _ bool) ([]byte, error) { return data, nil }
