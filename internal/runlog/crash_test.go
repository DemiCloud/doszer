package runlog

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// A goroutine panic can't be recovered: the process dies, the run is
// left "running", and only crash.log says why.
func TestCrashedRun(t *testing.T) {
	if dir := os.Getenv("DOSZER_CRASH_CHILD"); dir != "" {
		if err := Start(dir, "run", nil, nil); err != nil {
			os.Exit(3)
		}
		CoreLog("[1] about to fail")
		done := make(chan bool)
		go func() {
			if done != nil {
				panic("boom")
			}
		}()
		<-done
	}
	logs := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestCrashedRun$")
	cmd.Env = append(os.Environ(), "DOSZER_CRASH_CHILD="+logs)
	if err := cmd.Run(); err == nil {
		t.Fatal("child did not die")
	}
	runs, err := List(logs)
	if err != nil || len(runs) != 1 {
		t.Fatalf("List: %v, %d runs", err, len(runs))
	}
	r := runs[0]
	if r.Result != ResultCrashed || !strings.Contains(r.Error, "boom") {
		t.Errorf("result %q error %q, want crashed: boom", r.Result, r.Error)
	}
	if b, _ := os.ReadFile(r.Folder() + "/" + CoreLogFile); !strings.Contains(string(b), "about to fail") {
		t.Errorf("core.log = %q", b)
	}
}

// A clean run leaves no crash.log behind.
func TestCleanRunNoCrashFile(t *testing.T) {
	defer reset()
	logs := t.TempDir()
	if err := Start(logs, "run", nil, nil); err != nil {
		t.Fatal(err)
	}
	Finish(nil)
	runs, _ := List(logs)
	if len(runs) != 1 {
		t.Fatal("no run")
	}
	if _, err := os.Stat(runs[0].Folder() + "/" + CrashFile); err == nil {
		t.Error("crash.log left after a clean run")
	}
}
