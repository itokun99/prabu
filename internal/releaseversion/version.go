package releaseversion

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

type Bump string

const (
	BumpNone  Bump = "none"
	BumpPatch Bump = "patch"
	BumpMinor Bump = "minor"
	BumpMajor Bump = "major"
)

type Tag struct {
	Name   string
	Commit string
}

type Decision struct {
	Version string
	Bump    Bump
	Publish bool
	Resume  bool
}

type SemVer struct {
	Major uint64
	Minor uint64
	Patch uint64
}

var conventionalCommitHeader = regexp.MustCompile(`^([a-z][a-z0-9-]*)(?:\([^)]+\))?(!)?: .+$`)

func ParseTag(name string) (SemVer, bool) {
	if !strings.HasPrefix(name, "v") {
		return SemVer{}, false
	}

	parts := strings.Split(name[1:], ".")
	if len(parts) != 3 {
		return SemVer{}, false
	}

	values := [3]uint64{}
	for i, part := range parts {
		if part == "" || (len(part) > 1 && part[0] == '0') {
			return SemVer{}, false
		}
		value, err := strconv.ParseUint(part, 10, 64)
		if err != nil {
			return SemVer{}, false
		}
		values[i] = value
	}

	return SemVer{Major: values[0], Minor: values[1], Patch: values[2]}, true
}

func LatestTag(tags []Tag) (Tag, bool) {
	var latest Tag
	var latestVersion SemVer
	found := false

	for _, tag := range tags {
		version, ok := ParseTag(tag.Name)
		if !ok {
			continue
		}
		if !found || version.greaterThan(latestVersion) {
			latest = tag
			latestVersion = version
			found = true
		}
	}

	return latest, found
}

func Calculate(tags []Tag, head string, messages []string) (Decision, error) {
	latest, found := LatestTag(tags)
	if found && head != "" && latest.Commit != "" && latest.Commit == head {
		return Decision{Version: latest.Name, Bump: BumpNone, Publish: true, Resume: true}, nil
	}

	current := SemVer{}
	currentTag := ""
	if found {
		current, _ = ParseTag(latest.Name)
		currentTag = latest.Name
	}

	bump := requiredBump(messages)
	if bump == BumpNone {
		return Decision{Version: currentTag, Bump: BumpNone}, nil
	}

	next, err := current.increment(bump)
	if err != nil {
		return Decision{}, err
	}

	return Decision{
		Version: next.String(),
		Bump:    bump,
		Publish: true,
	}, nil
}

func requiredBump(messages []string) Bump {
	bump := BumpNone
	for _, message := range messages {
		candidate := classifyCommit(message)
		if candidate.precedence() > bump.precedence() {
			bump = candidate
		}
	}
	return bump
}

func classifyCommit(message string) Bump {
	header, body, _ := strings.Cut(message, "\n")
	header = strings.TrimSuffix(header, "\r")
	match := conventionalCommitHeader.FindStringSubmatch(header)
	if match == nil {
		return BumpNone
	}

	if match[2] == "!" || hasBreakingFooter(body) {
		return BumpMajor
	}

	switch match[1] {
	case "feat":
		return BumpMinor
	case "fix", "perf", "revert":
		return BumpPatch
	default:
		return BumpNone
	}
}

func hasBreakingFooter(body string) bool {
	for _, line := range strings.Split(body, "\n") {
		footer := strings.TrimSpace(line)
		if strings.HasPrefix(footer, "BREAKING CHANGE:") || strings.HasPrefix(footer, "BREAKING-CHANGE:") {
			return true
		}
	}
	return false
}

func (v SemVer) greaterThan(other SemVer) bool {
	switch {
	case v.Major != other.Major:
		return v.Major > other.Major
	case v.Minor != other.Minor:
		return v.Minor > other.Minor
	default:
		return v.Patch > other.Patch
	}
}

func (v SemVer) increment(bump Bump) (SemVer, error) {
	switch bump {
	case BumpMajor:
		if v.Major == ^uint64(0) {
			return SemVer{}, fmt.Errorf("major version overflow")
		}
		return SemVer{Major: v.Major + 1}, nil
	case BumpMinor:
		if v.Minor == ^uint64(0) {
			return SemVer{}, fmt.Errorf("minor version overflow")
		}
		return SemVer{Major: v.Major, Minor: v.Minor + 1}, nil
	case BumpPatch:
		if v.Patch == ^uint64(0) {
			return SemVer{}, fmt.Errorf("patch version overflow")
		}
		return SemVer{Major: v.Major, Minor: v.Minor, Patch: v.Patch + 1}, nil
	default:
		return SemVer{}, fmt.Errorf("cannot increment version with bump %q", bump)
	}
}

func (v SemVer) String() string {
	return fmt.Sprintf("v%d.%d.%d", v.Major, v.Minor, v.Patch)
}

func (b Bump) precedence() int {
	switch b {
	case BumpMajor:
		return 3
	case BumpMinor:
		return 2
	case BumpPatch:
		return 1
	default:
		return 0
	}
}
