//go:build !darwin || !cgo

package credential

func System() Secure { return nil }
