package core

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json"
)

// Core runs one embedded sing-box instance at a time and swaps it when the
// config changes.
type Core struct {
	Tracker     *Tracker
	CurrentCert adapter.CertificateProvider

	mu        sync.Mutex
	instance  *box.Box
	cancel    context.CancelFunc
	config    []byte
	lastGood  []byte
	startedAt time.Time
	lastErr   error
}

func New() *Core { return &Core{Tracker: NewTracker()} }

// Check parses and builds a config without starting it.
func Check(cfg []byte) error {
	ctx, cancel := context.WithCancel(boxContext(nil))
	defer cancel()
	opts, err := json.UnmarshalExtendedContext[option.Options](ctx, cfg)
	if err != nil {
		return fmt.Errorf("parse config: %w", err)
	}
	b, err := box.New(box.Options{Context: ctx, Options: opts})
	if err != nil {
		return err
	}
	return b.Close()
}

func (c *Core) start(cfg []byte) error {
	ctx, cancel := context.WithCancel(boxContext(c.CurrentCert))
	opts, err := json.UnmarshalExtendedContext[option.Options](ctx, cfg)
	if err != nil {
		cancel()
		return fmt.Errorf("parse config: %w", err)
	}
	b, err := box.New(box.Options{Context: ctx, Options: opts})
	if err != nil {
		cancel()
		return err
	}
	b.Router().AppendTracker(c.Tracker)
	if err := b.Start(); err != nil {
		b.Close()
		cancel()
		return err
	}
	c.instance, c.cancel, c.config, c.startedAt = b, cancel, cfg, time.Now()
	return nil
}

func (c *Core) stop() {
	if c.instance != nil {
		_ = c.instance.Close()
		c.cancel()
		c.instance, c.cancel = nil, nil
	}
}

// Apply replaces the running instance with cfg. If cfg fails to start, the
// previous working config is started again and the error is returned.
func (c *Core) Apply(cfg []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.instance != nil && string(cfg) == string(c.config) {
		return nil
	}
	c.stop()
	err := c.start(cfg)
	if err == nil {
		c.lastGood, c.lastErr = cfg, nil
		return nil
	}
	c.lastErr = err
	if c.lastGood != nil {
		if rerr := c.start(c.lastGood); rerr != nil {
			return errors.Join(err, fmt.Errorf("restore previous config: %w", rerr))
		}
	}
	return err
}

// Restart stops and starts the current config again.
func (c *Core) Restart() error {
	c.mu.Lock()
	cfg := c.config
	c.mu.Unlock()
	if cfg == nil {
		return errors.New("core has no config yet")
	}
	c.mu.Lock()
	c.stop()
	c.mu.Unlock()
	return c.Apply(cfg)
}

func (c *Core) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stop()
}

type Status struct {
	Running   bool      `json:"running"`
	StartedAt time.Time `json:"started_at"`
	Error     string    `json:"error,omitempty"`
}

func (c *Core) Status() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := Status{Running: c.instance != nil, StartedAt: c.startedAt}
	if c.lastErr != nil {
		s.Error = c.lastErr.Error()
	}
	return s
}
