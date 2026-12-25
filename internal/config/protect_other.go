//go:build !windows

package config

// 其他系统只用于开发测试，不加密。
func Protect(b []byte) ([]byte, error)   { return b, nil }
func Unprotect(b []byte) ([]byte, error) { return b, nil }
