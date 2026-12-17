package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// runBuildCommand runs a configuration's build command through the shell
// in dir, with its output on stderr (stdout stays clean for --json)
func runBuildCommand(dir, command string, env []string) error {
	command = strings.TrimSpace(command)
	if command == "" {
		return nil
	}
	plain("$ %s", command)
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/C", command)
	} else {
		cmd = exec.Command("sh", "-c", command)
	}
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("build command failed (%s): %w", command, err)
	}
	return nil
}
