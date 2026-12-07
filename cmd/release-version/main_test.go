package main

import (
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestWriteDecisionUsesStableTagAndAllConventionalCommits(t *testing.T) {
	repo := t.TempDir()
	runGitForTest(t, repo, "init")
	runGitForTest(t, repo, "config", "user.name", "Release Version Test")
	runGitForTest(t, repo, "config", "user.email", "release-version-test@example.invalid")

	runGitForTest(t, repo, "commit", "--allow-empty", "-m", "chore: establish release baseline")
	runGitForTest(t, repo, "tag", "v1.3.0")
	runGitForTest(t, repo, "commit", "--allow-empty", "-m", "feat(doctor): report model readiness")
	runGitForTest(t, repo, "tag", "v0.0.0-deadbee")
	runGitForTest(t, repo, "commit", "--allow-empty", "-m", "fix(config): repair fallback selection")

	originalDirectory, err := os.Getwd()
	if err != nil {
		t.Fatalf("get current directory: %v", err)
	}
	if err := os.Chdir(repo); err != nil {
		t.Fatalf("change to test repository: %v", err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(originalDirectory); err != nil {
			t.Errorf("restore current directory: %v", err)
		}
	})

	originalStdout := os.Stdout
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("create stdout pipe: %v", err)
	}
	os.Stdout = writer
	writeErr := writeDecision()
	os.Stdout = originalStdout
	if err := writer.Close(); err != nil {
		t.Fatalf("close stdout pipe: %v", err)
	}
	output, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("read release decision: %v", err)
	}
	if err := reader.Close(); err != nil {
		t.Fatalf("close stdout reader: %v", err)
	}
	if writeErr != nil {
		t.Fatalf("writeDecision() error = %v", writeErr)
	}

	want := "version=v1.4.0\npublish=true\nresume=false\nbump=minor\n"
	if got := string(output); got != want {
		t.Fatalf("writeDecision() output = %q, want %q", got, want)
	}
}

func runGitForTest(t *testing.T, directory string, args ...string) {
	t.Helper()

	command := exec.Command("git", args...)
	command.Dir = directory
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(string(output)))
	}
}
