package update

import (
	"context"
	"crypto/ed25519"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"suchuan/internal/secure"
)

const pendingName = "github.pending"

type Status struct {
	Stage, Message string
	Candidate      Release
	Percent        int
	Checked        time.Time
}

type Manager struct {
	mu                    sync.Mutex
	dir, version, product string
	key                   ed25519.PublicKey
	client                *http.Client
	state                 Status
	log                   func(string)
	prefs                 func() (bool, int)
	wake                  chan struct{}
	stop                  chan struct{}
	once                  sync.Once
	cancel                context.CancelFunc
	blocked               int64
}

func New(dir string, prefs func() (bool, int), log func(string)) *Manager {
	product := Product
	if runtime.GOOS == "darwin" {
		product = MacProduct
	}
	return managerForProduct(dir, Public(), prefs, log, Version, product)
}

func managerForProduct(dir string, key ed25519.PublicKey, prefs func() (bool, int), log func(string), version, product string) *Manager {
	m := &Manager{dir: filepath.Join(dir, "Updates"), product: product, version: version, key: key, client: githubClient(),
		log: log, prefs: prefs, wake: make(chan struct{}, 1), stop: make(chan struct{}), blocked: -1}
	os.MkdirAll(m.dir, 0700)
	if x, e := os.ReadFile(filepath.Join(m.dir, "failed")); e == nil {
		m.blocked = Order(string(x))
		m.state.Message = "上次更新未完成，已保留原版本"
	}
	if x, e := os.ReadFile(filepath.Join(m.dir, "installed")); e == nil {
		m.blocked = max(m.blocked, Order(string(x)))
	}
	if r, _, err := parseFor(m.pending(), key, product); err == nil && m.allowed(r) {
		m.state.Stage = "ready"
		m.state.Candidate = r
	}
	return m
}

func (m *Manager) pending() string { return filepath.Join(m.dir, pendingName) }
func (m *Manager) DeferInstall() error {
	s := m.State()
	if s.Stage != "ready" {
		return Invalid
	}
	return secure.Atomic(filepath.Join(m.dir, "next-start"), []byte(s.Candidate.Manifest.SHA256))
}
func (m *Manager) NextStart() bool {
	s := m.State()
	if s.Stage != "ready" {
		return false
	}
	data, err := os.ReadFile(filepath.Join(m.dir, "next-start"))
	return err == nil && string(data) == s.Candidate.Manifest.SHA256
}
func (m *Manager) allowed(r Release) bool {
	n := Order(r.Manifest.Version)
	return r.Manifest.Product == m.product && n > Order(m.version) && n > m.blocked
}
func (m *Manager) State() Status { m.mu.Lock(); defer m.mu.Unlock(); return m.state }
func (m *Manager) Wake() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}
func (m *Manager) Start() {
	go func() {
		ticker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()
		m.Wake()
		for {
			select {
			case <-m.stop:
				return
			case <-m.wake:
			case <-ticker.C:
			}
			if on, _ := m.prefs(); on {
				m.Check()
			}
		}
	}()
}
func (m *Manager) Stop() {
	m.once.Do(func() { close(m.stop) })
	m.Cancel()
}

func (m *Manager) begin(stage string) (context.Context, Release, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	select {
	case <-m.stop:
		return nil, Release{}, false
	default:
	}
	if m.cancel != nil || m.state.Stage == "ready" || stage == "download" && m.state.Stage != "available" {
		return nil, Release{}, false
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.state.Stage = stage
	m.state.Message = ""
	m.state.Percent = 0
	if stage == "checking" {
		m.state.Candidate = Release{}
	}
	return ctx, m.state.Candidate, true
}

func (m *Manager) finish(ctx context.Context, stage string, r Release, err error) {
	m.mu.Lock()
	if ctx.Err() != nil && stage != "ready" {
		err = ctx.Err()
	}
	m.cancel()
	m.cancel = nil
	msg := ""
	if err != nil {
		stage = "error"
		msg = "更新失败，保留当前版本"
		if errors.Is(err, context.Canceled) {
			msg = "已取消更新"
			stage = "idle"
		} else if errors.Is(err, Invalid) || errors.Is(err, Old) || errors.Is(err, Offline) || errors.Is(err, noRelease) {
			msg = err.Error()
		}
		r = Release{}
	} else {
		switch stage {
		case "ready":
			msg = "已通过签名校验，下次启动时可安装"
		case "available":
			msg = "发现可用更新"
		case "current":
			msg = "GitHub 上没有更新的正式版"
		}
	}
	m.state.Stage = stage
	m.state.Message = msg
	m.state.Candidate = r
	m.state.Checked = time.Now()
	m.mu.Unlock()
	if m.log != nil {
		m.log("软件更新 · " + msg)
	}
}

func (m *Manager) Cancel() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cancel != nil {
		m.cancel()
	}
}
func (m *Manager) Check() {
	ctx, _, ok := m.begin("checking")
	if !ok {
		return
	}
	go func() {
		r, err := m.latest(ctx)
		if err != nil {
			m.finish(ctx, "", Release{}, err)
			return
		}
		if !m.allowed(r) {
			if Order(r.Manifest.Version) > Order(m.version) {
				err = Old
			}
			m.finish(ctx, "current", Release{}, err)
			return
		}
		if _, policy := m.prefs(); policy == 0 {
			m.finish(ctx, "available", r, nil)
			return
		}
		m.fetch(ctx, r)
	}()
}
func (m *Manager) Download() {
	if ctx, r, ok := m.begin("download"); ok {
		go m.fetch(ctx, r)
	}
}
func (m *Manager) fetch(ctx context.Context, r Release) {
	m.mu.Lock()
	m.state.Stage = "download"
	m.state.Candidate = r
	m.mu.Unlock()
	err := m.receive(ctx, r)
	if err != nil {
		m.finish(ctx, "", Release{}, err)
		return
	}
	m.finish(ctx, "ready", r, nil)
}
func (m *Manager) receive(ctx context.Context, r Release) error {
	if !m.allowed(r) || !r.validFor(m.key, m.product) {
		return Invalid
	}
	data, err := m.get(ctx, assetURL(r), r.Manifest.Size, true)
	if err != nil {
		return err
	}
	if err = VerifyAsset(r, data, m.key, m.product); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if pending, _, err := parseFor(m.pending(), m.key, m.product); err == nil && Order(pending.Manifest.Version) >= Order(r.Manifest.Version) {
		if pending.Manifest.Version == r.Manifest.Version && pending.Manifest.SHA256 == r.Manifest.SHA256 {
			return nil
		}
		return Old
	}
	return savePackage(m.pending(), r, data)
}

func (m *Manager) Promote() error {
	if m.product != Product {
		return Invalid
	}
	r, _, err := Parse(m.pending(), m.key)
	if err != nil || r.Manifest.Version != m.version {
		return Invalid
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	b, err := readSmall(exe, MaxPayload)
	if err != nil || !matches(r, b) {
		return Invalid
	}
	return m.promoteVerified()
}
func (m *Manager) promoteVerified() error {
	if err := secure.Atomic(filepath.Join(m.dir, "installed"), []byte(m.version)); err != nil {
		return err
	}
	os.Remove(m.pending())
	os.Remove(filepath.Join(m.dir, "failed"))
	os.Remove(filepath.Join(m.dir, "next-start"))
	return nil
}
