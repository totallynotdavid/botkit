package cli

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/risinghq/botkit/messaging"
	"github.com/risinghq/botkit/module"
)

// startJobs runs the jobs of built until ctx is done. The function it returns waits for the
// runs in progress.
func startJobs(ctx context.Context, client messaging.Transport, built module.Built, log *slog.Logger) (wait func()) {
	var running sync.WaitGroup

	for _, job := range built.Jobs {
		running.Go(func() { runJob(ctx, client, job, log) })
	}

	return running.Wait
}

func runJob(ctx context.Context, client messaging.Transport, job module.Job, log *slog.Logger) {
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
