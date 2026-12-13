package forge

import "testing"

// BlobSHA matches `git hash-object`: the platforms report blob shas, and the engine compares them.
func TestBlobSHA(t *testing.T) {
	tests := []struct{ content, want string }{
		{"", "e69de29bb2d1d6434b8b29ae775ad8c2e48c5391"},
		{"on: push\n", "b83836ed8c80558d4e40ea4ac5d69f4405334799"},
	}
	for _, tt := range tests {
		if got := BlobSHA(tt.content); got != tt.want {
			t.Errorf("BlobSHA(%q) = %s, want %s", tt.content, got, tt.want)
		}
	}
}
