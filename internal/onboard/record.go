package onboard

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

// projectFile is the repository's own configuration, which Render only starts.
const projectFile = ".ai-harness/project.yaml"

// RecordFile holds the digest of each generated file as it was rendered, in the format of sha256sum,
// so that a later run can tell the files a person edited. It leaves out itself and project.yaml.
const RecordFile = ".ai-harness/generated.sha256"

// LastWithoutRecord is the last release whose onboarding and upgrades write no RecordFile.
const LastWithoutRecord = "v0.20.0"

// Digest is the SHA-256 of a file's content, in hex, as RecordFile writes it.
func Digest(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// record is the text of RecordFile for the rendered files, sorted by path.
func record(files map[string]string) string {
	var b strings.Builder
	for _, p := range sortedKeys(files) {
		if p == projectFile || p == RecordFile {
			continue
		}
		fmt.Fprintf(&b, "%s  %s\n", Digest(files[p]), p)
	}
	return b.String()
}

// ParseRecord reads the text of a RecordFile: the digest of each path. It refuses a text that record
// cannot have written.
func ParseRecord(raw string) (map[string]string, error) {
	digests := map[string]string{}
	for i, line := range strings.Split(strings.TrimSuffix(raw, "\n"), "\n") {
		digest, path, ok := strings.Cut(line, "  ")
		if !ok || path == "" || !sha256Hex.MatchString(digest) {
			return nil, fmt.Errorf("%s: line %d is not `<sha256>  <path>`", RecordFile, i+1)
		}
		if _, dup := digests[path]; dup {
			return nil, fmt.Errorf("%s: line %d lists %s again", RecordFile, i+1, path)
		}
		digests[path] = digest
	}
	return digests, nil
}
