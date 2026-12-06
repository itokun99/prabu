package systemd

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Runner executes child programs with prabu's sanitized environment and
// streamed output. It is the single subprocess surface for setup, doctor,
// lifecycle, and retention.
type Runner struct {
	home string
	path string
	env  []string
	in   io.Reader
	out  io.Writer
	err  io.Writer
}

// Command describes one child invocation: an operation label used in
// errors, the program, its args, and optional stdin handling.
type Command struct {
	Operation string
	Program   string
	Args      []string
	Stdin     io.Reader
	InheritIn bool
	Quiet     bool
}

// NewRunner builds a Runner whose search path puts the managed install
// directories first and whose environment strips secrets (the Telegram
// token, provider key) plus HOME/PATH, then points HOME at the managed
// home.
func NewRunner(home string, in io.Reader, out, err io.Writer) Runner {
	basePath := os.Getenv("PATH")
	searchPath := strings.Join([]string{
		filepath.Join(home, ".local", "bin"),
		filepath.Join(home, ".cargo", "bin"),
		basePath,
	}, string(os.PathListSeparator))
	env := make([]string, 0, len(os.Environ())+2)
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case "HOME", "PATH", "PRABU_TELEGRAM_BOT_TOKEN", "PRABU_PROVIDER_API_KEY":
			continue
		default:
			env = append(env, entry)
		}
	}
	env = append(env, "HOME="+home, "PATH="+searchPath)
	return Runner{home: home, path: searchPath, env: env, in: in, out: out, err: err}
}

// Lookup resolves a program name on the runner's search path.
func (runner Runner) Lookup(program string) (string, error) {
	for _, directory := range filepath.SplitList(runner.path) {
		if directory == "" {
			continue
		}
		candidate := filepath.Join(directory, program)
		if Executable(candidate) {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("%s is not installed or is not on PATH", program)
}

// Run executes the command, streaming output to the runner's writers
// (or capturing it when Quiet is set).
func (runner Runner) Run(ctx context.Context, spec Command) error {
	program, err := runner.resolve(spec)
	if err != nil {
		return err
	}
	command := exec.CommandContext(ctx, program, spec.Args...)
	command.Env = runner.env
	if spec.Stdin != nil {
		command.Stdin = spec.Stdin
	} else if spec.InheritIn {
		command.Stdin = runner.in
	}
	if spec.Quiet {
		var stdout, stderr bytes.Buffer
		command.Stdout = &stdout
		command.Stderr = &stderr
	} else {
		command.Stdout = runner.out
		command.Stderr = runner.err
	}
	if err := command.Run(); err != nil {
		return fmt.Errorf("%s: %w", spec.Operation, err)
	}
	return nil
}

// Output executes the command and returns its captured stdout.
func (runner Runner) Output(ctx context.Context, spec Command) ([]byte, error) {
	program, err := runner.resolve(spec)
	if err != nil {
		return nil, err
	}
	command := exec.CommandContext(ctx, program, spec.Args...)
	command.Env = runner.env
	var stdout bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = runner.err
	if err := command.Run(); err != nil {
		return nil, fmt.Errorf("%s: %w", spec.Operation, err)
	}
	return stdout.Bytes(), nil
}

func (runner Runner) resolve(spec Command) (string, error) {
	if filepath.IsAbs(spec.Program) {
		return spec.Program, nil
	}
	resolved, err := runner.Lookup(spec.Program)
	if err != nil {
		return "", fmt.Errorf("%s: %w", spec.Operation, err)
	}
	return resolved, nil
}

// Executable reports whether path is a regular file with an exec bit.
func Executable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}
