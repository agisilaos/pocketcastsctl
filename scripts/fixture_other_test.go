//go:build !darwin

package scripts_test

func tryCloneFixture(src, dst string) bool {
	return false
}
