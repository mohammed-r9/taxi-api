package scheduler

import (
	"context"
	"fmt"

	"github.com/go-co-op/gocron/v2"
	"github.com/mohammed-r9/taxi-api/db"
	"github.com/mohammed-r9/taxi-api/internal/apperrors"
	"github.com/rs/zerolog"
)

const (
	sessionCleanupHour   = uint(03)
	sessionCleanupMinute = uint(00)
)

type Scheduler struct {
	scheduler gocron.Scheduler
	store     db.Querier
	logger    *zerolog.Logger
}

func Init(store db.Querier, logger *zerolog.Logger) (*Scheduler, error) {
	if logger == nil {
		nop := zerolog.Nop()
		logger = &nop
	}

	gocronScheduler, err := gocron.NewScheduler()
	if err != nil {
		return nil, apperrors.Here(fmt.Errorf("create scheduler: %w", err))
	}

	s := &Scheduler{
		scheduler: gocronScheduler,
		store:     store,
		logger:    logger,
	}
	if err := s.registerJobs(); err != nil {
		_ = gocronScheduler.Shutdown()
		return nil, err
	}
	s.scheduler.Start()
	return s, nil
}

func (s *Scheduler) registerJobs() error {
	return s.addDaily(dailyJob{
		name:   "cleanup-sessions",
		hour:   sessionCleanupHour,
		minute: sessionCleanupMinute,
		run:    s.cleanupSessions,
	})
}

func (s *Scheduler) addDaily(job dailyJob) error {
	_, err := s.scheduler.NewJob(
		gocron.DailyJob(1, gocron.NewAtTimes(gocron.NewAtTime(job.hour, job.minute, 0))),
		gocron.NewTask(func(ctx context.Context) {
			s.logger.Info().
				Msg(fmt.Sprintf("cronjob <%s> started...", job.name))
			if err := job.run(ctx); err != nil {
				s.logger.Error().
					Err(err).
					Str("job", job.name).
					Msg("scheduled job failed")
			}
		}),
		gocron.WithName(job.name),
	)
	if err != nil {
		return apperrors.Here(fmt.Errorf("schedule %s: %w", job.name, err))
	}
	s.logger.Info().
		Msg(fmt.Sprintf("cronjob <%s> registered", job.name))
	return nil
}

func (s *Scheduler) cleanupSessions(ctx context.Context) error {
	deleted, err := s.store.CleanupSessions(ctx)
	if err != nil {
		return fmt.Errorf("cleanup sessions: %w", err)
	}
	s.logger.Info().
		Int64("deleted", deleted).
		Msg("deleted expired and revoked sessions")
	return nil
}

func (s *Scheduler) Shutdown() error {
	return s.scheduler.Shutdown()
}

type dailyJob struct {
	name   string
	hour   uint
	minute uint
	run    func(context.Context) error
}
