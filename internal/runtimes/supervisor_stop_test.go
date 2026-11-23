package runtimes

import (
	"context"
	"os/exec"
	"runtime"
	"syscall"
	"testing"
	"time"
)

func TestStopTreatsExitedUnreapedRuntimeAsStillExiting(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the unreaped-group EPERM answer is Darwin behaviour")
	}
	cmd := exec.Command("/bin/sleep", "60")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	group := cmd.Process.Pid
	done := make(chan struct{})
	handedOff := false
	t.Cleanup(func() {
		if handedOff {
			<-done
			return
		}
		_ = syscall.Kill(-group, syscall.SIGKILL)
		_ = cmd.Wait()
	})
	// The runtime crashes: it has exited, but its supervisor has not reaped it
	// yet, so it is still the manager's owned child.
	if err := syscall.Kill(-group, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for syscall.Kill(-group, 0) == nil {
		if time.Now().After(deadline) {
			t.Fatal("killed fixture never exited")
		}
		time.Sleep(time.Millisecond)
	}
	if err := syscall.Kill(-group, 0); err != syscall.EPERM {
		t.Fatalf("fixture group is not in the unreaped state: %v", err)
	}

	m := &Manager{child: cmd, childDone: done, process: ProcessState{Status: "running", PID: group}}
	// Stand-in for the supervisor's wait goroutine publishing the exit.
	handedOff = true
	go func() {
		time.Sleep(100 * time.Millisecond)
		_ = cmd.Wait()
		m.mu.Lock()
		m.child = nil
		close(done)
		m.mu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := m.stopSpecific(ctx, cmd); err != nil {
		t.Fatalf("stopping an exited runtime that is not reaped yet reported a cleanup failure: %v", err)
	}
}
