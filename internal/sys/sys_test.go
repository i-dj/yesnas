package sys

import (
	"bufio"
	"slices"
	"strings"
	"testing"
)

func TestSplitProgress(t *testing.T) {
	s := bufio.NewScanner(strings.NewReader("a 1%\ra 2%\nend"))
	s.Split(SplitProgress)
	var got []string
	for s.Scan() {
		got = append(got, s.Text())
	}
	if want := []string{"a 1%", "a 2%", "end"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestRun(t *testing.T) {
	if err := Run(t.Context(), "true"); err != nil {
		t.Fatal(err)
	}
	if err := Run(t.Context(), "sh", "-c", "echo first; echo last; exit 1"); err == nil || !strings.HasSuffix(err.Error(), "last") {
		t.Fatalf("got %v", err)
	}
	// give a reason even when there is no output
	if err := Run(t.Context(), "false"); err == nil || !strings.Contains(err.Error(), "exit status 1") {
		t.Fatalf("got %v", err)
	}
}
