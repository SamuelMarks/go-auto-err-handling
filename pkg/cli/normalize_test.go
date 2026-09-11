package cli

import (
	"reflect"
	"testing"
)

// TestNormalizeArgs verifies pre-processing of command-line flags.
func TestNormalizeArgs(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		expected []string
	}{
		{
			name:     "Empty",
			args:     []string{},
			expected: []string{},
		},
		{
			name: "SingleDashFlagsNoEquals",
			args: []string{
				"-blank",
				"-asserts",
				"-assert",
				"-ignoretests",
				"-verbose",
				"-abspath",
			},
			expected: []string{
				"--blank",
				"--asserts",
				"--asserts",
				"--ignoretests",
				"--verbose",
				"--abspath",
			},
		},
		{
			name: "SingleDashFlagsWithEquals",
			args: []string{
				"-exclude=exc.txt",
				"-tags=tag1,tag2",
				"-mod=readonly",
				"-assert=true",
			},
			expected: []string{
				"--exclude=exc.txt",
				"--tags=tag1,tag2",
				"--mod=readonly",
				"--asserts=true",
			},
		},
		{
			name: "DoubleDashPreserved",
			args: []string{
				"--blank",
				"--asserts",
				"--exclude=exc.txt",
				"--tags", "tag1",
			},
			expected: []string{
				"--blank",
				"--asserts",
				"--exclude=exc.txt",
				"--tags", "tag1",
			},
		},
		{
			name: "PositionalArgumentsPreserved",
			args: []string{
				"-blank",
				".",
				"./pkg/...",
			},
			expected: []string{
				"--blank",
				".",
				"./pkg/...",
			},
		},
		{
			name: "DoubleDashTerminator",
			args: []string{
				"-blank",
				"--",
				"-assert",
				"-exclude=exc.txt",
				"file.go",
			},
			expected: []string{
				"--blank",
				"--",
				"-assert",
				"-exclude=exc.txt",
				"file.go",
			},
		},
		{
			name: "StdinHyphenPreserved",
			args: []string{
				"-",
				"-blank",
			},
			expected: []string{
				"-",
				"--blank",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := NormalizeArgs(tt.args)
			if !reflect.DeepEqual(got, tt.expected) {
				t.Errorf("NormalizeArgs(%v) = %v; want %v", tt.args, got, tt.expected)
			}
		})
	}
}
