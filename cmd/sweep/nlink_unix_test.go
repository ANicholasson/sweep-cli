//go:build unix

package main_test

import (
	"os"
	"syscall"
	"testing"
)

func linkCount(t *testing.T, path string) int {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatalf("stat of %s gave no link count", path)
	}
	return int(st.Nlink)
}
