package core

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/core/coredb"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/audit"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/Heriel143/bank-system/backend/internal/platform/jobs"
)

// The bank's scheduled work, in Dar es Salaam's day. Each is safe to run
// again: accruals are once per account and day, charges once per account,
// month and kind. So month-end runs every night, for the month before: after
// the 1st it finds everything done, and it heals a night that was missed.

// Job names.
const (
	JobAccrueInterest = "accrue-interest"
	JobMonthEnd       = "month-end"
	JobDormancy       = "dormancy"
	JobLoanCollection = "loan-collections"
	JobExpireCodes    = "expire-cash-codes"
	JobStandingOrders = "standing-orders"
	JobExpireRequests = "expire-requests"
	JobCardDeliveries = "card-deliveries"
	JobExpireCards    = "expire-cards"
	JobCardHolds      = "expire-card-holds"
)

// ScheduledJobs are the core's jobs, for a jobs.Runner.
func (s *Service) ScheduledJobs() []jobs.Job {
	return []jobs.Job{
		{Name: JobAccrueInterest, Every: 24 * time.Hour, At: 21*time.Hour + 30*time.Minute, // 00:30 in Dar es Salaam
			Run: func(ctx context.Context) (any, error) { return s.runJob(ctx, JobAccrueInterest, s.Now()) }},
		{Name: JobMonthEnd, Every: 24 * time.Hour, At: 22 * time.Hour, // 01:00
			Run: func(ctx context.Context) (any, error) { return s.runJob(ctx, JobMonthEnd, s.Now()) }},
		{Name: JobDormancy, Every: 24 * time.Hour, At: 23 * time.Hour, // 02:00
			Run: func(ctx context.Context) (any, error) { return s.runJob(ctx, JobDormancy, s.Now()) }},
		{Name: JobLoanCollection, Every: 24 * time.Hour, At: 3 * time.Hour, // 06:00
			Run: func(ctx context.Context) (any, error) { return s.runJob(ctx, JobLoanCollection, s.Now()) }},
		{Name: JobStandingOrders, Every: 24 * time.Hour, At: 3*time.Hour + 30*time.Minute, // 06:30
			Run: func(ctx context.Context) (any, error) { return s.runJob(ctx, JobStandingOrders, s.Now()) }},
		{Name: JobExpireRequests, Every: time.Hour,
			Run: func(ctx context.Context) (any, error) { return s.runJob(ctx, JobExpireRequests, s.Now()) }},
		{Name: JobCardDeliveries, Every: 24 * time.Hour, At: 4 * time.Hour, // 07:00, before the branches open
			Run: func(ctx context.Context) (any, error) { return s.runJob(ctx, JobCardDeliveries, s.Now()) }},
		{Name: JobExpireCards, Every: 24 * time.Hour, At: 21 * time.Hour, // 00:00
			Run: func(ctx context.Context) (any, error) { return s.runJob(ctx, JobExpireCards, s.Now()) }},
		{Name: JobCardHolds, Every: time.Hour,
			Run: func(ctx context.Context) (any, error) { return s.runJob(ctx, JobCardHolds, s.Now()) }},
	}
}

// runJob does a job's work as if it were at.
func (s *Service) runJob(ctx context.Context, name string, at time.Time) (any, error) {
	switch name {
	case JobAccrueInterest:
		return s.AccrueInterest(ctx, at)
	case JobMonthEnd:
		return s.MonthEnd(ctx, MonthStart(at).AddDate(0, -1, 0))
	case JobDormancy:
		n, err := s.MarkDormant(ctx, at)
		return map[string]int{"dormant": n}, err
	case JobLoanCollection:
		return s.CollectLoans(ctx, at)
	case JobExpireCodes:
		return s.ExpireCodes(ctx, at)
	case JobStandingOrders:
		return s.RunStandingOrders(ctx, at)
	case JobExpireRequests:
		return s.ExpireRequests(ctx, at)
	case JobCardDeliveries:
		return s.DeliverCards(ctx, at)
	case JobExpireCards:
		return s.ExpireCards(ctx, at)
	case JobCardHolds:
		return s.ExpireCardHolds(ctx, at)
	}
	return nil, fmt.Errorf("%w: no job %q", apperr.ErrNotFound, name)
}

// ErrNoTimeTravel is a run as of another moment, outside development.
var ErrNoTimeTravel = apperr.NewRule("no_time_travel", "jobs run as of another moment only in development")

// RunJob runs a job now, for an admin. In development it may run as of
// another moment, like the 1st of next month, to demonstrate month-end
// without waiting for it: interest for the days ahead accrues on today's
// balances, and the real run later finds it done.
func (s *Service) RunJob(ctx context.Context, admin authn.User, name string, asOf *time.Time) (any, error) {
	at := s.Now()
	if asOf != nil {
		if !s.TimeTravel {
			return nil, ErrNoTimeTravel
		}
		at = *asOf
	}
	if _, ok := map[string]bool{JobAccrueInterest: true, JobMonthEnd: true, JobDormancy: true, JobLoanCollection: true,
		JobStandingOrders: true, JobExpireRequests: true, JobCardDeliveries: true, JobExpireCards: true, JobCardHolds: true}[name]; !ok {
		return nil, fmt.Errorf("%w: no job %q", apperr.ErrNotFound, name)
	}
	// In the jobs' history too, beside the scheduled runs, marked as by hand.
	id, err := s.q.StartJobRun(ctx, coredb.StartJobRunParams{Job: name, Slot: s.Now()})
	if err != nil {
		return nil, fmt.Errorf("start job run: %w", err)
	}
	result, err := s.runJob(ctx, name, at)
	status, summary := "succeeded", map[string]any{"manual": true, "by": admin.ID, "as_of": at, "result": result}
	if err != nil {
		status, summary = "failed", map[string]any{"manual": true, "by": admin.ID, "as_of": at, "error": err.Error()}
	}
	body, _ := json.Marshal(summary) // maps of plain values always encode
	if ferr := s.q.FinishJobRun(context.WithoutCancel(ctx), coredb.FinishJobRunParams{
		ID: id, Status: status, Summary: body,
	}); ferr != nil {
		return nil, fmt.Errorf("finish job run: %w", ferr)
	}
	if err != nil {
		return nil, err
	}
	if err := audit.Record(ctx, s.pool, audit.Event{
		Actor: admin.ID.String(), Action: "job.run", Target: name,
		Details: map[string]any{"as_of": at, "result": result},
	}); err != nil {
		return nil, err
	}
	return result, nil
}

// JobRun is one run of a scheduled job.
type JobRun struct {
	ID         int64           `json:"id"`
	Job        string          `json:"job"`
	Slot       time.Time       `json:"slot"`
	Status     string          `json:"status"`
	Summary    json.RawMessage `json:"summary,omitempty"`
	StartedAt  time.Time       `json:"started_at"`
	FinishedAt *time.Time      `json:"finished_at,omitempty"`
}

// JobRuns returns the latest runs of the scheduled jobs.
func (s *Service) JobRuns(ctx context.Context) ([]JobRun, error) {
	rows, err := s.q.RecentJobRuns(ctx)
	if err != nil {
		return nil, fmt.Errorf("job runs: %w", err)
	}
	list := make([]JobRun, len(rows))
	for i, r := range rows {
		list[i] = JobRun{ID: r.ID, Job: r.Job, Slot: r.Slot, Status: r.Status, Summary: r.Summary,
			StartedAt: r.StartedAt, FinishedAt: r.FinishedAt}
	}
	return list, nil
}
