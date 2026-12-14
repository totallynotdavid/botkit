package cli

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/totallynotdavid/botkit/messaging"
	"github.com/totallynotdavid/botkit/module"
)

// startJobs runs jobs until ctx is done. The function it returns waits for the
// runs in progress.
func startJobs(ctx context.Context, client messaging.Transport, jobs []module.Job, log *slog.Logger) (wait func()) {
	var running sync.WaitGroup

	for _, job := range jobs {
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
