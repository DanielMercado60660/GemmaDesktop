package runtimes

import (
	"context"
	"errors"
	"os/exec"
	"runtime"
	"syscall"
	"testing"
	"time"
)

func TestOwnedGroupCleanupTreatsUnreapedMemberAsStillExiting(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the unreaped-group EPERM answer is Darwin behaviour")
	}
	cmd := exec.Command("/bin/sleep", "60")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	group := cmd.Process.Pid
	reaped := false
	t.Cleanup(func() {
		if !reaped {
			_ = syscall.Kill(-group, syscall.SIGKILL)
			_ = cmd.Wait()
		}
	})
	if err := syscall.Kill(-group, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	// Until this test reaps it, the killed child stays in its group as a zombie,
	// which Darwin answers with EPERM instead of ESRCH.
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

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	err := reapOwnedProcessGroup(ctx, group)
	cancel()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("an unreaped group is still exiting, not a permission failure: %v", err)
	}

	ctx, cancel = context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- reapOwnedProcessGroup(ctx, group) }()
	_ = cmd.Wait()
	reaped = true
	if err = <-result; err != nil {
		t.Fatalf("cleanup failed once the member was reaped: %v", err)
	}
}
