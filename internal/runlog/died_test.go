package runlog

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A run whose process is gone and never finished is "died", with what
// it was last doing; a live one is left alone; Fatal ends a run crashed.
func TestDiedAndFatal(t *testing.T) {
	logs := t.TempDir()
	t.Cleanup(reset)
	if err := Start(logs, "run", nil, nil); err != nil {
		t.Fatal(err)
	}
	Ended("the window was closed")
	Ended("later cause") // the first stays
	live := Dir()
	Finish(nil)
	reset()

	// A dead process's pid: a child that has exited.
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	dead := cmd.Process.Pid

	// Rewrite that run's report as one the dead process left.
	r, err := Load(live)
	if err != nil {
		t.Fatal(err)
	}
	if r.Ended != "the window was closed" {
		t.Errorf("Ended = %q", r.Ended)
	}
	r.Result, r.PID = ResultRunning, dead
	if err := (&recorder{r: r}).save(); err != nil {
		t.Fatal(err)
	}

	if err := Start(logs, "run", nil, nil); err != nil { // reaps
		t.Fatal(err)
	}
	r, err = Load(live)
	if err != nil {
		t.Fatal(err)
	}
	if r.Result != ResultDied || !strings.Contains(r.Error, "the window was closed") {
		t.Errorf("result %q error %q, want died after the window was closed", r.Result, r.Error)
	}
	tr, _ := os.ReadFile(filepath.Join(live, TranscriptFile))
	if !strings.Contains(string(tr), "# ended: the window was closed") || !strings.Contains(string(tr), "# died:") {
		t.Errorf("transcript:\n%s", tr)
	}

	cur := Dir()
	Fatal("crash.txt", "native exception 0xC0000005", "report text\n")
	r, err = Load(cur)
	if err != nil {
		t.Fatal(err)
	}
	if r.Result != ResultCrashed || r.Ended != "native exception 0xC0000005" || r.Error != "native exception 0xC0000005" {
		t.Errorf("fatal: result %q ended %q error %q", r.Result, r.Ended, r.Error)
	}
	if b, _ := os.ReadFile(filepath.Join(cur, "crash.txt")); string(b) != "report text\n" {
		t.Errorf("crash.txt = %q", b)
	}
}
