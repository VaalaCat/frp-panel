package watcher

import (
	"context"
	"reflect"
	"runtime/debug"
	"time"

	"github.com/VaalaCat/frp-panel/utils/logger"
	"github.com/go-co-op/gocron/v2"
)

type Client interface {
	Run()
	Stop()
	AddDurationTask(time.Duration, any, ...any) error
	AddCronTask(string, any, ...any) error
}

type client struct {
	s gocron.Scheduler
}

func NewClient() Client {
	s, err := gocron.NewScheduler()
	if err != nil {
		logger.Logger(context.Background()).WithError(err).Fatalf("create scheduler error")
	}
	return &client{
		s: s,
	}
}

func (c *client) AddDurationTask(duration time.Duration, function any, parameters ...any) error {
	_, err := c.s.NewJob(
		gocron.DurationJob(duration),
		gocron.NewTask(wrapTaskWithRecover(function, parameters)),
	)
	if err != nil {
		logger.Logger(context.Background()).WithError(err).Fatalf("create task error")
	}
	return err
}

func (c *client) AddCronTask(cron string, function any, parameters ...any) error {
	_, err := c.s.NewJob(
		gocron.CronJob(cron, true),
		gocron.NewTask(wrapTaskWithRecover(function, parameters)),
	)
	if err != nil {
		logger.Logger(context.Background()).WithError(err).Fatalf("create task error")
	}
	return err
}

// wrapTaskWithRecover 把任意签名的 (function, parameters) 收敛成无参 func(),
// 内部 recover 兜住任务 panic(决策 D3:周期任务 panic 不该崩整个进程)。
// 反射调用原 function 保留原参数传递语义。
func wrapTaskWithRecover(function any, parameters []any) func() {
	return func() {
		defer func() {
			if r := recover(); r != nil {
				logger.Logger(context.Background()).
					Errorf("scheduled task panic recovered: %v\n%s", r, debug.Stack())
			}
		}()
		fn := reflect.ValueOf(function)
		if fn.Kind() != reflect.Func {
			logger.Logger(context.Background()).Errorf("scheduled task is not a function: %T", function)
			return
		}
		in := make([]reflect.Value, len(parameters))
		for i, p := range parameters {
			if p == nil {
				// 无法可靠反射零值参数类型,交由 gocron 校验层拦截;这里跳过以防 reflect panic
				in[i] = reflect.Zero(fn.Type().In(i))
				continue
			}
			in[i] = reflect.ValueOf(p)
		}
		fn.Call(in)
	}
}

func (c *client) Run() {
	ctx := context.Background()
	logger.Logger(ctx).Infof("start to run scheduler")
	c.s.Start()
}

func (c *client) Stop() {
	if err := c.s.Shutdown(); err != nil {
		logger.Logger(context.Background()).WithError(err).Errorf("shutdown scheduler error")
	}
}
