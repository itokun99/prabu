package releaseversion

import "testing"

func TestCalculateUsesConventionalCommitsSinceLatestSemVer(t *testing.T) {
	tests := []struct {
		name        string
		tags        []Tag
		head        string
		messages    []string
		wantVersion string
		wantBump    Bump
		wantPublish bool
		wantResume  bool
	}{
		{
			name:        "fix produces patch after last semver tag",
			tags:        []Tag{{Name: "v1.3.0", Commit: "base"}, {Name: "v0.0.0-deadbee", Commit: "pseudo"}},
			head:        "head",
			messages:    []string{"fix(config): preserve the selected model"},
			wantVersion: "v1.3.1",
			wantBump:    BumpPatch,
			wantPublish: true,
		},
		{
			name:        "feature takes precedence over patch",
			tags:        []Tag{{Name: "v1.3.0", Commit: "base"}},
			head:        "head",
			messages:    []string{"fix(cli): handle missing input", "feat(doctor): report provider readiness"},
			wantVersion: "v1.4.0",
			wantBump:    BumpMinor,
			wantPublish: true,
		},
		{
			name:        "breaking header produces major",
			tags:        []Tag{{Name: "v1.3.0", Commit: "base"}},
			head:        "head",
			messages:    []string{"feat(api)!: change the setup contract"},
			wantVersion: "v2.0.0",
			wantBump:    BumpMajor,
			wantPublish: true,
		},
		{
			name:        "breaking footer produces major",
			tags:        []Tag{{Name: "v1.3.0", Commit: "base"}},
			head:        "head",
			messages:    []string{"refactor(paths): reorganize package\n\nBREAKING CHANGE: remove an exported API"},
			wantVersion: "v2.0.0",
			wantBump:    BumpMajor,
			wantPublish: true,
		},
		{
			name:        "non-release commits do not publish",
			tags:        []Tag{{Name: "v1.3.0", Commit: "base"}},
			head:        "head",
			messages:    []string{"docs: clarify the release process", "ci: run version tests"},
			wantVersion: "v1.3.0",
			wantBump:    BumpNone,
		},
		{
			name:        "sha tags are ignored",
			tags:        []Tag{{Name: "v1.3.0", Commit: "base"}, {Name: "v0.0.0-deadbee", Commit: "head"}},
			head:        "head",
			messages:    []string{"docs: update the changelog"},
			wantVersion: "v1.3.0",
			wantBump:    BumpNone,
		},
		{
			name:        "rerun at semver tag resumes the same release",
			tags:        []Tag{{Name: "v1.3.1", Commit: "head"}, {Name: "v0.0.0-deadbee", Commit: "older"}},
			head:        "head",
			wantVersion: "v1.3.1",
			wantBump:    BumpNone,
			wantPublish: true,
			wantResume:  true,
		},
		{
			name:        "latest version uses numeric precedence",
			tags:        []Tag{{Name: "v1.9.9", Commit: "older"}, {Name: "v1.10.0", Commit: "base"}},
			head:        "head",
			messages:    []string{"fix(config): handle fallback errors"},
			wantVersion: "v1.10.1",
			wantBump:    BumpPatch,
			wantPublish: true,
		},
		{
			name:        "first feature starts at zero minor",
			head:        "head",
			messages:    []string{"feat(setup): seed automatic release metadata"},
			wantVersion: "v0.1.0",
			wantBump:    BumpMinor,
			wantPublish: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Calculate(tt.tags, tt.head, tt.messages)
			if err != nil {
				t.Fatalf("Calculate() error = %v", err)
			}
			if got.Version != tt.wantVersion || got.Bump != tt.wantBump || got.Publish != tt.wantPublish || got.Resume != tt.wantResume {
				t.Fatalf("Calculate() = %+v, want version=%q bump=%q publish=%t resume=%t",
					got, tt.wantVersion, tt.wantBump, tt.wantPublish, tt.wantResume)
			}
		})
	}
}

func TestParseTagAcceptsOnlyStableSemVer(t *testing.T) {
	tests := []struct {
		name   string
		tag    string
		want   SemVer
		wantOK bool
	}{
		{name: "stable tag", tag: "v1.2.3", want: SemVer{Major: 1, Minor: 2, Patch: 3}, wantOK: true},
		{name: "sha pseudo tag", tag: "v0.0.0-80d0031"},
		{name: "prerelease tag", tag: "v1.4.0-rc.1"},
		{name: "leading zero", tag: "v1.02.3"},
		{name: "missing component", tag: "v1.2"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := ParseTag(tt.tag)
			if got != tt.want || ok != tt.wantOK {
				t.Fatalf("ParseTag(%q) = (%+v, %t), want (%+v, %t)", tt.tag, got, ok, tt.want, tt.wantOK)
			}
		})
	}
}
