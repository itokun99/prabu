package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/itokun99/prabu/internal/releaseversion"
)

func main() {
	if err := writeDecision(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func writeDecision() error {
	head, err := git("rev-parse", "HEAD")
	if err != nil {
		return err
	}

	tags, err := readSemVerTags()
	if err != nil {
		return err
	}

	latest, hasLatest := releaseversion.LatestTag(tags)
	if hasLatest && latest.Commit != head {
		if err := exec.Command("git", "merge-base", "--is-ancestor", latest.Commit, head).Run(); err != nil {
			return fmt.Errorf("latest SemVer tag %s is not an ancestor of HEAD: %w", latest.Name, err)
		}
	}

	messages, err := readCommitMessages(latest, hasLatest, head)
	if err != nil {
		return err
	}

	decision, err := releaseversion.Calculate(tags, head, messages)
	if err != nil {
		return fmt.Errorf("calculate release version: %w", err)
	}

	fmt.Printf("version=%s\n", decision.Version)
	fmt.Printf("publish=%t\n", decision.Publish)
	fmt.Printf("resume=%t\n", decision.Resume)
	fmt.Printf("bump=%s\n", decision.Bump)
	return nil
}

func readSemVerTags() ([]releaseversion.Tag, error) {
	output, err := git("tag", "--list")
	if err != nil {
		return nil, err
	}

	tags := make([]releaseversion.Tag, 0)
	for _, name := range strings.Fields(output) {
		if _, ok := releaseversion.ParseTag(name); !ok {
			continue
		}

		commit, err := git("rev-list", "-n", "1", name)
		if err != nil {
			return nil, err
		}
		tags = append(tags, releaseversion.Tag{Name: name, Commit: commit})
	}
	return tags, nil
}

func readCommitMessages(latest releaseversion.Tag, hasLatest bool, head string) ([]string, error) {
	args := []string{"log", "--format=%B%x00"}
	if hasLatest {
		args = append(args, latest.Name+".."+head)
	} else {
		args = append(args, head)
	}

	output, err := git(args...)
	if err != nil {
		return nil, err
	}

	messages := strings.Split(output, "\x00")
	for i := range messages {
		messages[i] = strings.TrimLeft(messages[i], "\r\n")
	}
	return messages, nil
}

func git(args ...string) (string, error) {
	command := exec.Command("git", args...)
	output, err := command.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(output)))
	}
	return strings.TrimSpace(string(output)), nil
}
