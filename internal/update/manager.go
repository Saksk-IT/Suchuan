package update

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"suchuan/internal/lan"
	"suchuan/internal/secure"
)

type Status struct {
	Stage, Message string
	Candidate      Release
	Percent        int
	Checked        time.Time
	Shared         bool
	MacRelay       string
}
type Manager struct {
	mu       sync.Mutex
	node     *lan.Node
	dir      string
	version  string
	product  string
	key      ed25519.PublicKey
	state    Status
	provider string
	log      func(string)
	prefs    func() (bool, bool, int)
	wake     chan struct{}
	cancel   context.CancelFunc
	blocked  int64
}

func New(dir string, n *lan.Node, prefs func() (bool, bool, int), log func(string)) *Manager {
	return newManager(dir, n, Public(), prefs, log)
}
func newManager(dir string, n *lan.Node, k ed25519.PublicKey, prefs func() (bool, bool, int), log func(string)) *Manager {
	return managerForVersion(dir, n, k, prefs, log, Version)
}
func managerForVersion(dir string, n *lan.Node, k ed25519.PublicKey, prefs func() (bool, bool, int), log func(string), version string) *Manager {
	product := Product
	if runtime.GOOS == "darwin" {
		product = MacProduct
	}
	return managerForProduct(dir, n, k, prefs, log, version, product)
}
func managerForProduct(dir string, n *lan.Node, k ed25519.PublicKey, prefs func() (bool, bool, int), log func(string), version, product string) *Manager {
	m := &Manager{dir: filepath.Join(dir, "Updates"), product: product, version: version, node: n, key: k, log: log, prefs: prefs, wake: make(chan struct{}, 1), blocked: -1}
	os.MkdirAll(m.dir, 0700)
	if x, e := os.ReadFile(filepath.Join(m.dir, "failed")); e == nil {
		m.blocked = Order(string(x))
		m.state.Message = "上次更新未完成，已保留原版本"
	}
	if x, e := os.ReadFile(filepath.Join(m.dir, "installed")); e == nil {
		m.blocked = max(m.blocked, Order(string(x)))
	}
	if r, _, e := parseFor(m.pending(), k, product); e == nil && m.allowed(r) {
		m.state.Stage = "ready"
		m.state.Candidate = r
	}
	if r, _, e := parseFor(m.shared(), k, product); e == nil && r.Manifest.Version == m.version {
		m.state.Shared = true
	}
	if product == Product {
		if r, _, err := parseFor(m.relayPath(), k, MacProduct); err == nil {
			m.state.MacRelay = r.Manifest.Version
		}
	}
	return m
}
func (m *Manager) relayPath() string { return filepath.Join(m.dir, "mac-arm64.scup") }
func (m *Manager) pending() string   { return filepath.Join(m.dir, "pending.scup") }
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
func (m *Manager) shared() string { return filepath.Join(m.dir, "current.scup") }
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
		var published <-chan time.Time
		if m.product == Product {
			t := time.NewTicker(10 * time.Second)
			defer t.Stop()
			published = t.C
		}
		m.Wake()
		for {
			select {
			case <-published:
				m.loadPublished()
				continue
			case <-m.wake:
			case <-ticker.C:
			}
			time.Sleep(1500 * time.Millisecond)
			on, _, _ := m.prefs()
			if on && len(m.node.List(false)) != 0 {
				m.Check()
			}
		}
	}()
}
func (m *Manager) begin(stage string) (context.Context, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cancel != nil || m.state.Stage == "ready" {
		return nil, false
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.state.Stage = stage
	m.state.Message = ""
	m.state.Percent = 0
	return ctx, true
}
func (m *Manager) finish(stage string, r Release, provider string, e error) {
	m.mu.Lock()
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	msg := ""
	if e != nil {
		stage = "error"
		msg = "更新失败，保留当前版本"
		if errors.Is(e, context.Canceled) {
			msg = "已取消更新"
			stage = "idle"
		} else if errors.Is(e, Invalid) || errors.Is(e, Old) || errors.Is(e, Offline) {
			msg = e.Error()
		}
	} else {
		switch stage {
		case "ready":
			msg = "更新包校验通过，下次启动时可安装"
		case "available":
			msg = "发现可用更新"
		case "current":
			msg = "已连接的设备没有更高版本"
		case "relay":
			msg = "已验证 Mac 更新包 " + m.state.MacRelay + "，可供已配对的 Mac 获取"
		}
	}
	m.state.Stage = stage
	m.state.Message = msg
	m.state.Candidate = r
	m.state.Checked = time.Now()
	m.provider = provider
	m.mu.Unlock()
	m.log("软件更新 · " + msg)
}
func (m *Manager) Cancel() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cancel != nil {
		m.cancel()
	}
}
func (m *Manager) Check() {
	ctx, ok := m.begin("checking")
	if !ok {
		return
	}
	go func() {
		var best Release
		var source string
		anyReply := false
		bad := false
		for _, p := range m.node.List(false) {
			if !p.Online() {
				continue
			}
			c, e := m.node.Open(ctx, p.ID, m.request("update-info", ""))
			if e != nil {
				continue
			}
			c.SetDeadline(time.Now().Add(4 * time.Second))
			f, e := lan.Read(c, 12288)
			c.Close()
			if e != nil {
				continue
			}
			if f.Op == "none" {
				anyReply = true
				continue
			}
			var r Release
			if f.Op != "package" || json.Unmarshal(f.Data, &r) != nil {
				bad = true
				continue
			}
			// Older Windows nodes ignore Platform and reply with an EXE.
			if m.product == MacProduct && r.Manifest.Product == Product {
				anyReply = true
				continue
			}
			if !r.validFor(m.key, m.product) {
				bad = true
				continue
			}
			anyReply = true
			if m.allowed(r) && Order(r.Manifest.Version) > Order(best.Manifest.Version) {
				best = r
				source = p.ID
			}
		}
		if ctx.Err() != nil {
			m.finish("", Release{}, "", ctx.Err())
			return
		}
		if source == "" {
			var e error
			if bad {
				e = Invalid
			} else if !anyReply {
				e = Offline
			}
			m.finish("current", Release{}, "", e)
			return
		}
		_, _, policy := m.prefs()
		if policy == 0 {
			m.finish("available", best, source, nil)
			return
		}
		m.fetch(ctx, best, source)
	}()
}
func (m *Manager) Download() {
	r := m.State()
	if r.Stage != "available" {
		return
	}
	if ctx, ok := m.begin("download"); ok {
		m.mu.Lock()
		p := m.provider
		m.mu.Unlock()
		go m.fetch(ctx, r.Candidate, p)
	}
}
func (m *Manager) fetch(ctx context.Context, r Release, p string) {
	m.mu.Lock()
	m.state.Stage = "download"
	m.state.Candidate = r
	m.mu.Unlock()
	err := m.receive(ctx, r, p)
	if ctx.Err() != nil && err != nil {
		err = ctx.Err()
	}
	m.finish("ready", r, p, err)
}
func (m *Manager) receive(ctx context.Context, r Release, p string) error {
	if !m.allowed(r) || !r.validFor(m.key, m.product) {
		return Invalid
	}
	c, e := m.node.Open(ctx, p, m.request("update-get", r.Manifest.SHA256))
	if e != nil {
		return e
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	f, e := lan.Read(c, 256)
	if e != nil || f.Op != "payload" || f.Size != r.Manifest.Size {
		return Invalid
	}
	data := make([]byte, f.Size)
	for i := 0; i < len(data); {
		c.SetReadDeadline(time.Now().Add(20 * time.Second))
		n, e := c.Read(data[i:])
		i += n
		if e != nil && i < len(data) {
			return e
		}
		m.mu.Lock()
		m.state.Percent = i * 100 / len(data)
		m.mu.Unlock()
	}
	if !matches(r, data) {
		return Invalid
	}
	if m.product == MacProduct && VerifyMacArchive(data, r.Manifest.Version, m.key) != nil {
		return Invalid
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return m.saveCandidate(r, data)
}
func (m *Manager) saveCandidate(r Release, data []byte) error {
	if pending, _, err := parseFor(m.pending(), m.key, m.product); err == nil && Order(pending.Manifest.Version) >= Order(r.Manifest.Version) {
		if pending.Manifest.Version == r.Manifest.Version && pending.Manifest.SHA256 == r.Manifest.SHA256 {
			return nil
		}
		return Old
	}
	return savePackage(m.pending(), r, data)
}
func (m *Manager) Import(path string) {
	ctx, ok := m.begin("verify")
	if !ok {
		return
	}
	go func() {
		raw, e := readSmall(path, MaxPayload+8193)
		if e != nil {
			m.finish("", Release{}, "", e)
			return
		}
		r, data, e := parsePackage(raw, m.key, m.product)
		if e != nil {
			if u, err := parseUniversal(raw, m.key); err == nil {
				stage, native, err := m.importUniversal(ctx, u)
				m.finish(stage, native, "", err)
				return
			}
		}
		if e != nil && m.product == Product {
			// Relay files never enter the Windows pending/install path.
			if mac, b, err := parsePackage(raw, m.key, MacProduct); err == nil {
				e = m.storeRelay(ctx, mac, b)
				m.finish("relay", Release{}, "", e)
				return
			}
		}
		if e == nil && m.product == MacProduct {
			e = VerifyMacArchive(data, r.Manifest.Version, m.key)
		}
		if e == nil && !m.allowed(r) {
			e = Old
		}
		if e == nil {
			e = ctx.Err()
		}
		if e == nil {
			e = m.saveCandidate(r, data)
		}
		m.finish("ready", r, "", e)
	}()
}
func (m *Manager) request(op, token string) lan.Frame {
	f := lan.Frame{Op: op, Token: token}
	if m.product == MacProduct {
		f.Platform = "darwin"
	}
	return f
}
func (m *Manager) storeRelay(ctx context.Context, r Release, data []byte) error {
	if m.product != Product || !r.validFor(m.key, MacProduct) || !matches(r, data) || VerifyMacArchive(data, r.Manifest.Version, m.key) != nil {
		return Invalid
	}
	if Order(r.Manifest.Version) <= Order(m.State().MacRelay) {
		return Old
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err := savePackage(m.relayPath(), r, data); err != nil {
		return err
	}
	m.mu.Lock()
	m.state.MacRelay = r.Manifest.Version
	m.mu.Unlock()
	return nil
}
func (m *Manager) Serve(p lan.Peer, f lan.Frame, c net.Conn) {
	_, share, _ := m.prefs()
	state := m.State()
	path, product, version := m.shared(), m.product, m.version
	wantMac := f.Platform == "darwin"
	available := state.Shared && wantMac == (product == MacProduct)
	if wantMac && product == Product {
		path, product, version = m.relayPath(), MacProduct, state.MacRelay
		available = version != ""
	}
	if !share || !available {
		lan.Write(c, lan.Frame{Op: "none"})
		return
	}
	r, data, e := parseFor(path, m.key, product)
	if e != nil || r.Manifest.Version != version {
		lan.Write(c, lan.Frame{Op: "none"})
		return
	}
	if f.Op == "update-info" {
		meta, _ := json.Marshal(r)
		lan.Write(c, lan.Frame{Op: "package", Data: meta})
		return
	}
	if f.Op != "update-get" || f.Token != r.Manifest.SHA256 {
		return
	}
	if lan.Write(c, lan.Frame{Op: "payload", Size: r.Manifest.Size}) != nil {
		return
	}
	for len(data) > 0 {
		if _, ok := m.node.Peer(p.ID); !ok {
			return
		}
		if _, share, _ = m.prefs(); !share {
			return
		}
		c.SetWriteDeadline(time.Now().Add(20 * time.Second))
		n, e := c.Write(data[:min(128<<10, len(data))])
		if e != nil || n == 0 {
			return
		}
		data = data[n:]
	}
}
func (m *Manager) Promote() error {
	if m.product != Product {
		return Invalid
	}
	r, _, e := Parse(m.pending(), m.key)
	if e != nil || r.Manifest.Version != m.version {
		return Invalid
	}
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	b, e := readSmall(exe, MaxPayload)
	if e != nil || !matches(r, b) {
		return Invalid
	}
	return m.promoteVerified()
}
func (m *Manager) promoteVerified() error {
	if e := os.Rename(m.pending(), m.shared()); e != nil {
		return e
	}
	m.mu.Lock()
	m.state.Shared = true
	m.mu.Unlock()
	os.Remove(filepath.Join(m.dir, "failed"))
	os.Remove(filepath.Join(m.dir, "next-start"))
	os.Remove(filepath.Join(m.dir, "publisher-ready"))
	return secure.Atomic(filepath.Join(m.dir, "installed"), []byte(m.version))
}
