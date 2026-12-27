package scripts_test

import "golang.org/x/sys/unix"

func tryCloneFixture(src, dst string) bool {
	return unix.Clonefile(src, dst, 0) == nil
}
