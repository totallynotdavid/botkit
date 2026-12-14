package cli

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/totallynotdavid/botkit/messaging"
)

// Job is work a bot does on its own while it runs, with no message to answer.
// The offline REPL runs no jobs.
type Job struct {
	// Name identifies the job in the log.
	Name string
	// Every is the time between two runs. The first run is one Every after the
	// bot starts.
	Every time.Duration
	// Run does the work due at now. An error is logged and the job runs again at
	// its next turn. A run that takes longer than Every delays the next one.
	Run func(ctx context.Context, transport messaging.Transport, now time.Time) error
}

// startJobs runs jobs until ctx is done. The function it returns waits for the
// runs in progress.
func startJobs(ctx context.Context, client messaging.Transport, jobs []Job, log *slog.Logger) (wait func()) {
	var running sync.WaitGroup

	for _, job := range jobs {
		running.Go(func() { runJob(ctx, client, job, log) })
	}

	return running.Wait
}

func runJob(ctx context.Context, client messaging.Transport, job Job, log *slog.Logger) {
	ticker := time.NewTicker(job.Every)
	defer ticker.Stop()

	for {
		select {
		case now := <-ticker.C:
			err := job.Run(ctx, client, now)
			if err != nil {
				log.ErrorContext(ctx, "job failed", "job", job.Name, "error", err)
			}
		case <-ctx.Done():
			return
		}
	}
}
