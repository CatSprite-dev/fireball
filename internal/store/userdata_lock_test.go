package store

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestUserDataLockProcess(t *testing.T) {
	path := os.Getenv("FIREBALL_TEST_USERDATA_LOCK")
	if path == "" {
		return
	}
	unlock, err := lockUserDataFile(path)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	fmt.Println("ready")
	_, _ = io.Copy(io.Discard, os.Stdin)
}

func TestUserDataLockExcludesAnotherProcessAndSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fireball.lock")
	for _, crash := range []bool{false, true} {
		t.Run(fmt.Sprint("crash=", crash), func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestUserDataLockProcess$")
			cmd.Env = append(os.Environ(), "FIREBALL_TEST_USERDATA_LOCK="+path)
			in, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			defer in.Close()
			out, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				_ = cmd.Process.Kill()
				_ = cmd.Wait()
			}()
			ready := make(chan string, 1)
			go func() {
				line, _ := bufio.NewReader(out).ReadString('\n')
				ready <- line
			}()
			select {
			case line := <-ready:
				if line != "ready\n" {
					t.Fatalf("lock helper: %q", line)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("lock helper did not start")
			}
			if unlock, err := lockUserDataFile(path); !errors.Is(err, ErrUserDataInUse) {
				if unlock != nil {
					unlock()
				}
				t.Fatalf("second process lock: %v", err)
			}
			if crash {
				if err := cmd.Process.Kill(); err != nil {
					t.Fatal(err)
				}
			} else {
				_ = in.Close()
			}
			if err := cmd.Wait(); err != nil && !crash {
				t.Fatal(err)
			}
			unlock, err := lockUserDataFile(path)
			if err != nil {
				t.Fatalf("restart cannot acquire lock: %v", err)
			}
			unlock()
			if _, err := os.Stat(path); err != nil {
				t.Fatal("lock file must remain at a stable path", err)
			}
		})
	}
}
