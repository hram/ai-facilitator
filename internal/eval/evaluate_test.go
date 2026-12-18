package eval

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ai-facilitator/internal/core"
)

func TestMain(m *testing.M) {
	if err := os.Chdir("../.."); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

func TestPilot(t *testing.T) {
	t.Setenv("TEAM_ZONE", "Europe/Moscow")
	t.Setenv("PAUSE_SECONDS", "60")
	s := core.Read(Evaluate(false, filepath.Join(t.TempDir(), "reports")))
	for _, want := range []string{"Всего 12 | REVIEW=4 | QUIET=8", "NO_GOAL", "SILENT PAUSE"} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %q", want)
		}
	}
}
