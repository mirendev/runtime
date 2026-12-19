package base

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	containerd "github.com/containerd/containerd/v2/client"
	"github.com/stretchr/testify/require"
)

// fakeContainer is only handed to CreateTask, which never calls it.
type fakeContainer struct {
	containerd.Container
}

func TestMonitorExitIgnoresIntentionalStops(t *testing.T) {
	tests := []struct {
		name      string
		cancelled bool // the context the monitor was started with is done
		stopped   bool // Stop has closed stopMonitor
		exit      containerd.ExitStatus
		restarts  int
	}{
		{
			// containerd's Wait reports its own context ending as an exit.
			name:      "shutdown ends the wait",
			cancelled: true,
			exit:      *containerd.NewExitStatus(containerd.UnknownExitStatus, time.Time{}, context.Canceled),
		},
		{
			name:    "stop races a real exit",
			stopped: true,
			exit:    *containerd.NewExitStatus(0, time.Now(), nil),
		},
		{
			name:     "process crashes",
			exit:     *containerd.NewExitStatus(1, time.Now(), nil),
			restarts: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// select picks at random between ready cases, so a single pass
			// could succeed by luck.
			for range 50 {
				logs, restarts := runExitMonitor(t, tt.cancelled, tt.stopped, tt.exit)
				require.Equal(t, tt.restarts, restarts, logs)
				require.Equal(t, tt.restarts > 0, strings.Contains(logs, "exited unexpectedly"), logs)
			}
		})
	}
}

// runExitMonitor runs monitorExit until it returns after one exit status, and
// reports what it logged and how many restarts it attempted.
func runExitMonitor(t *testing.T, cancelled, stopped bool, exit containerd.ExitStatus) (string, int) {
	var logs bytes.Buffer
	restarts := 0
	b := NewBaseComponent(slog.New(slog.NewTextHandler(&logs, nil)), nil, "test", "", "test")
	b.RestartPolicy.BackoffBase = time.Millisecond
	b.SetContainer(fakeContainer{})
	b.CreateTask = func(context.Context, containerd.Container) (containerd.Task, error) {
		restarts++
		return nil, errors.New("no task in a unit test")
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if cancelled {
		cancel()
	}
	stopMonitor := make(chan struct{})
	if stopped {
		close(stopMonitor)
	}
	exitCh := make(chan containerd.ExitStatus, 1)
	exitCh <- exit

	b.monitorExit(ctx, exitCh, stopMonitor, make(chan struct{}))
	return logs.String(), restarts
}
