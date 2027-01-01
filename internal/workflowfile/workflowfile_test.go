package workflowfile

import "testing"

func TestName(t *testing.T) {
	tests := []struct {
		name, content, want string
		wantErr             bool
	}{
		{"a name", "name: ci\non: push\n", "ci", false},
		{"kept as written", "name: ' Build: all '\n", " Build: all ", false},
		{"a number", "name: 12\n", "12", false},
		{"an alias", "x: &n ci\nname: *n\n", "ci", false},
		{"none", "on: push\n", "", false},
		{"null", "name:\n", "", false},
		{"an empty file", "", "", false},
		{"triggers that cannot be read", "name: ci\non: 3\n", "ci", false},
		{"jobs that cannot be read", "name: ci\njobs: 3\n", "ci", false},
		{"a mapping", "name: {a: b}\n", "", true},
		{"broken YAML", "name: [ci\n", "", true},
		{"a file that is no map", "- name: ci\n", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Name(tt.content)
			if got != tt.want || (err != nil) != tt.wantErr {
				t.Errorf("Name = %q, %v; want %q, error: %t", got, err, tt.want, tt.wantErr)
			}
		})
	}
}
