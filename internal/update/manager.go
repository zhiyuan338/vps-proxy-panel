package update

import (
	"context"
	"log"
	"os"
	"sync"
	"time"
)

// AutoHour is the local hour (Asia/Shanghai) in which automatic updates run.
const AutoHour = 4

const checkEvery = 6 * time.Hour

// Manager keeps the result of the last check and runs updates one at a time.
type Manager struct {
	Current string
	Loc     *time.Location
	Auto    func() bool           // automatic updates enabled?
	Applied func(from, to string) // called after the binary was replaced
	Restart func()                // makes the process exit so systemd starts the new binary

	mu        sync.Mutex
	latest    Release
	checkedAt time.Time
	checkErr  string
	updating  string // target tag while an update runs
	applyErr  string
	autoTried time.Time
}

// Status is what the panel shows.
type Status struct {
	Current   string    `json:"current"`
	Latest    string    `json:"latest"`
	LatestURL string    `json:"latest_url"`
	Available bool      `json:"available"`
	CheckedAt time.Time `json:"checked_at"`
	Error     string    `json:"error"`
	Updating  string    `json:"updating"`
	CanApply  bool      `json:"can_apply"`
	Reason    string    `json:"reason"`
	Auto      bool      `json:"auto"`
	AutoHour  int       `json:"auto_hour"`
	Custom    bool      `json:"custom"`
}

// CanApply says whether this process can replace itself.
func (m *Manager) CanApply() (bool, string) {
	if !Valid(m.Current) {
		return false, "开发版本不能在线更新"
	}
	if goos != "linux" {
		return false, "只支持 Linux 服务器"
	}
	if os.Getenv("INVOCATION_ID") == "" {
		return false, "只有作为 systemd 服务运行时才能在线更新，请在服务器上运行 vpsp update"
	}
	return true, ""
}

func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	can, reason := m.CanApply()
	err := m.checkErr
	if m.applyErr != "" {
		err = m.applyErr
	}
	return Status{
		Current:   m.Current,
		Latest:    m.latest.Tag,
		LatestURL: m.latest.URL,
		Available: Newer(m.latest.Tag, m.Current),
		CheckedAt: m.checkedAt,
		Error:     err,
		Updating:  m.updating,
		CanApply:  can,
		Reason:    reason,
		Auto:      m.Auto != nil && m.Auto() && !Custom(m.Current),
		Custom:    Custom(m.Current),
		AutoHour:  AutoHour,
	}
}

// Check asks GitHub now.
func (m *Manager) Check(ctx context.Context) Status {
	if !Valid(m.Current) {
		m.mu.Lock()
		m.checkedAt = time.Now()
		m.checkErr = ""
		m.mu.Unlock()
		return m.Status()
	}
	rel, err := Latest(ctx, m.Current)
	m.mu.Lock()
	m.checkedAt = time.Now()
	if err != nil {
		m.checkErr = err.Error()
	} else {
		m.latest, m.checkErr = rel, ""
	}
	m.mu.Unlock()
	return m.Status()
}

// Start updates to the latest known release in the background. It returns
// false with a reason when nothing was started.
func (m *Manager) Start() (bool, string) {
	if ok, reason := m.CanApply(); !ok {
		return false, reason
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.updating != "" {
		return true, ""
	}
	if !Newer(m.latest.Tag, m.Current) {
		return false, "已经是最新版本"
	}
	tag := m.latest.Tag
	m.updating, m.applyErr = tag, ""
	go m.apply(tag)
	return true, ""
}

func (m *Manager) apply(tag string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	err := func() error {
		exe, err := Executable()
		if err != nil {
			return err
		}
		return Apply(ctx, tag, exe)
	}()
	if err != nil {
		log.Printf("update to %s failed: %v", tag, err)
		m.mu.Lock()
		m.updating, m.applyErr = "", "更新失败："+err.Error()
		m.mu.Unlock()
		return
	}
	log.Printf("updated %s -> %s, restarting", m.Current, tag)
	if m.Applied != nil {
		m.Applied(m.Current, tag)
	}
	if m.Restart != nil {
		m.Restart()
	}
}

// Loop checks every few hours and, when automatic updates are on, installs a
// newer release during AutoHour.
func (m *Manager) Loop(ctx context.Context) {
	if !Valid(m.Current) {
		return
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(time.Minute):
	}
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for {
		m.tick(ctx, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (m *Manager) tick(ctx context.Context, now time.Time) {
	m.mu.Lock()
	stale := now.Sub(m.checkedAt) >= checkEvery
	m.mu.Unlock()
	if stale {
		m.Check(ctx)
	}
	if m.Auto == nil || !m.Auto() || now.In(m.loc()).Hour() != AutoHour {
		return
	}
	// Custom builds such as v0.1.0-nj.2 are only ever updated by hand.
	if Custom(m.Current) {
		return
	}
	if ok, _ := m.CanApply(); !ok {
		return
	}
	// One automatic attempt per day: a failed update is retried tomorrow.
	m.mu.Lock()
	tried := now.Sub(m.autoTried) < 20*time.Hour
	if !tried {
		m.autoTried = now
	}
	m.mu.Unlock()
	if !tried {
		m.Check(ctx)
		m.Start()
	}
}

func (m *Manager) loc() *time.Location {
	if m.Loc != nil {
		return m.Loc
	}
	return time.Local
}
