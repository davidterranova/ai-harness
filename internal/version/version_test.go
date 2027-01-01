package version

import "testing"

// withCommit sets Commit for the test and restores it after.
func withCommit(t *testing.T, c string) {
	t.Helper()
	old := Commit
	Commit = c
	t.Cleanup(func() { Commit = old })
}

// TestBuild: a commit of at least 12 lowercase hex characters stamps the release with its first 12;
// anything else leaves the release alone (FR-1, TD-2, EC-1).
func TestBuild(t *testing.T) {
	tests := []struct {
		commit, want string
	}{
		{"", Version},
		{"abc123def456", Version + "-dev.abc123def456"},
		{"abc123def4567890", Version + "-dev.abc123def456"},
		{"abc", Version},
		{"ABC123DEF456", Version},
		{"abc123def45g", Version},
		{"abc123def456 ", Version},
	}
	for _, tt := range tests {
		t.Run(tt.commit, func(t *testing.T) {
			withCommit(t, tt.commit)
			got := Build()
			if got != tt.want {
				t.Errorf("Build() with Commit %q = %q, want %q", tt.commit, got, tt.want)
			}
			if _, ok := Parse(got); !ok {
				t.Errorf("Parse(%q) rejects the build version", got)
			}
		})
	}
}

// TestParse: only vX.Y.Z and vX.Y.Z-dev.<12 lowercase hex> read (TD-3, FR-8, EC-3).
func TestParse(t *testing.T) {
	tests := []struct {
		in   string
		want Parsed
		ok   bool
	}{
		{"v0.14.2", Parsed{0, 14, 2, ""}, true},
		{"v0.15.0", Parsed{0, 15, 0, ""}, true},
		{"v0.14.1", Parsed{0, 14, 1, ""}, true},
		{"v0.13.9", Parsed{0, 13, 9, ""}, true},
		{"v0.14.1-dev.abc123def456", Parsed{0, 14, 1, "abc123def456"}, true},
		{"v0.14.0-dev.abc123def456", Parsed{0, 14, 0, "abc123def456"}, true},
		{"v0.14.1-dev.", Parsed{}, false},
		{"v0.14.1-dev.ABC123DEF456", Parsed{}, false},
		{"v0.14.1-dev.abc", Parsed{}, false},
		{"v0.14.1-rc.1", Parsed{}, false},
		{"v0.14.1+abc123def456", Parsed{}, false},
		{"v1.2.3-dev.abc123def456x", Parsed{}, false},
		{"v99999999999999999999.0.0", Parsed{}, false},
		{"0.14.1", Parsed{}, false},
		{"v0.14", Parsed{}, false},
		{"", Parsed{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, ok := Parse(tt.in)
			if ok != tt.ok || got != tt.want {
				t.Errorf("Parse(%q) = %+v, %t; want %+v, %t", tt.in, got, ok, tt.want, tt.ok)
			}
			if ok && got.String() != tt.in {
				t.Errorf("String of %q = %q", tt.in, got)
			}
		})
	}
}

// TestCompare: release < stamped build of it < next release; two stamped builds of one release are
// equal (TD-3, FR-7).
func TestCompare(t *testing.T) {
	const c = "-dev.abc123def456"
	tests := []struct {
		a, b string
		want int
	}{
		{"v0.14.1", "v0.14.1" + c, -1},
		{"v0.14.1" + c, "v0.14.1", 1},
		{"v0.14.1" + c, "v0.14.2", -1},
		{"v0.14.1" + c, "v0.15.0", -1},
		{"v0.14.1" + c, "v1.0.0", -1},
		{"v0.14.1" + c, "v0.14.1-dev.000000000000", 0},
		{"v0.14.0" + c, "v0.14.1", -1},
		{"v0.14.1", "v0.14.1", 0},
		{"v0.10.0", "v0.9.0", 1},
	}
	for _, tt := range tests {
		t.Run(tt.a+" vs "+tt.b, func(t *testing.T) {
			a, okA := Parse(tt.a)
			b, okB := Parse(tt.b)
			if !okA || !okB {
				t.Fatalf("Parse(%q) %t, Parse(%q) %t", tt.a, okA, tt.b, okB)
			}
			if got := a.Compare(b); got != tt.want {
				t.Errorf("Compare = %d, want %d", got, tt.want)
			}
		})
	}
}
