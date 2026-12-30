//go:build unix

package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestOutputLockWaitsForOtherBatch(t *testing.T) {
	dir := t.TempDir()
	release, err := lockOutputDir(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()
	if secondRelease, err := lockOutputDir(ctx, dir); !errors.Is(err, context.DeadlineExceeded) {
		if secondRelease != nil {
			secondRelease()
		}
		t.Fatalf("second lock error = %v, want deadline exceeded", err)
	}
	release()
	secondRelease, err := lockOutputDir(t.Context(), dir)
	if err != nil {
		t.Fatalf("lock after release: %v", err)
	}
	secondRelease()
}
