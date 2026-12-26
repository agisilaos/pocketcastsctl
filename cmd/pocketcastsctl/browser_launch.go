package main

import (
	"fmt"
	"os/exec"
	"strings"
)

func (cli commandHost) openInBrowser(appName, url string, launchArgs ...string) error {
	url = strings.TrimSpace(url)
	if url == "" {
		return fmt.Errorf("url cannot be empty")
	}
	args := []string{}
	if strings.TrimSpace(appName) != "" {
		args = append(args, "-a", appName)
	}
	args = append(args, url)
	if len(launchArgs) > 0 {
		args = append(args, "--args")
		args = append(args, launchArgs...)
	}
	path, err := cli.lookPath("open")
	if err != nil {
		return err
	}
	cmd := exec.Command(path, args...)
	cmd.Stdout = cli.stdout
	cmd.Stderr = cli.stderr
	return cmd.Run()
}
