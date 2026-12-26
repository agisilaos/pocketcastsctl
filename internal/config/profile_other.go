//go:build !darwin

package config

func matchesProfileName(_, name, want string) bool { return name == want }
