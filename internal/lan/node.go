// Package lan provides short, mutually authenticated TLS transactions.
// The only operation exposed to unpinned keys is interactive pairing.
package lan

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	zeroconf "github.com/libp2p/zeroconf/v2"
	"suchuan/internal/secure"
)

const Port = 47861
const Service = "_suchuan._tcp"
const Protocol = 1
const MaxHeader = 4 << 20

var ErrTrust = errors.New("设备未授权")
var ErrPair = errors.New("配对未完成，请在两端核对后重试")
var ErrAddr = errors.New("请输入局域网 IPv4 地址")
var ErrState = errors.New("请求已失效")

type Frame struct {
	Op       string
	Extended bool            `json:",omitempty"`
	Platform string          `json:",omitempty"`
	Name     string          `json:",omitempty"`
	Port     int             `json:",omitempty"`
	Ver      int             `json:",omitempty"`
	Token    string          `json:",omitempty"`
	Index    int             `json:",omitempty"`
	Size     int64           `json:",omitempty"`
	Data     json.RawMessage `json:",omitempty"`
}

func Write(w io.Writer, f Frame) error {
	b, err := json.Marshal(f)
	if err != nil || len(b) > MaxHeader {
		return ErrState
	}
	var h [4]byte
	binary.BigEndian.PutUint32(h[:], uint32(len(b)))
	if _, err = w.Write(h[:]); err != nil {
		return err
	}
	_, err = w.Write(b)
	return err
}
func Read(r io.Reader, max int) (Frame, error) {
	var f Frame
	var h [4]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return f, err
	}
	n := binary.BigEndian.Uint32(h[:])
	if n < 2 || int(n) > max {
		return f, ErrState
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return f, err
	}
	err := json.Unmarshal(b, &f)
	return f, err
}

type Peer struct {
	ID, Name, Addr string
	Platform       string `json:",omitempty"`
	Send, Receive  bool
	Extended       bool      `json:"-"`
	Seen           time.Time `json:"-"`
}

func (p Peer) Online() bool { return !p.Seen.IsZero() && time.Since(p.Seen) < 22*time.Second }

// Older v1 peers do not send a platform. Never infer it from a nickname.
func platform(id string) string {
	switch id {
	case "darwin", "windows":
		return id
	}
	return ""
}

func (p Peer) System() string {
	switch p.Platform {
	case "darwin":
		return "macOS"
	case "windows":
		return "Windows"
	}
	return ""
}

type Pairing struct {
	Peer      Peer
	Code      string
	Incoming  bool
	decide    chan bool
	Waiting   bool
	cancelled bool
}
type book struct {
	Name  string
	Peers map[string]Peer
}
type Node struct {
	ID        string
	Port      int
	Address   string
	OnPair    func()
	OnEvent   func(string)
	OnOnline  func(string)
	Handle    func(Peer, Frame, net.Conn)
	mu        sync.RWMutex
	book      book
	nearby    map[string]Peer
	ask       *Pairing
	path      string
	cert      tls.Certificate
	listener  net.Listener
	ctx       context.Context
	cancel    context.CancelFunc
	permits   chan struct{}
	pending   chan struct{}
	lockPeers map[string]time.Time
	scan      chan struct{}
}

func Clean(s string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s))
	if t := []rune(s); len(t) > 24 {
		s = string(t[:24])
	}
	return s
}
func New(dir, name string) (*Node, error) {
	k, err := secure.Identity(dir)
	if err != nil {
		return nil, err
	}
	pub := k.Public().(ed25519.PublicKey)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Unix(0, 0), NotAfter: time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC), KeyUsage: x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, k)
	if err != nil {
		return nil, err
	}
	n := &Node{ID: keyID(pub), path: filepath.Join(dir, "devices.json"), cert: tls.Certificate{Certificate: [][]byte{der}, PrivateKey: k}, nearby: map[string]Peer{}, permits: make(chan struct{}, 32), pending: make(chan struct{}, 1), lockPeers: make(map[string]time.Time)}
	n.ctx, n.cancel = context.WithCancel(context.Background())
	n.scan = make(chan struct{}, 1)
	n.book = book{Clean(name), map[string]Peer{}}
	b, err := os.ReadFile(n.path)
	if err == nil {
		if json.Unmarshal(b, &n.book) != nil || n.book.Peers == nil {
			return nil, errors.New("设备记录损坏，请先备份配置")
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if n.book.Name == "" {
		n.book.Name = "我的电脑"
	}
	return n, nil
}
func keyID(pub ed25519.PublicKey) string { x := sha256.Sum256(pub); return hex.EncodeToString(x[:]) }
func remote(s tls.ConnectionState) string {
	if len(s.PeerCertificates) != 1 {
		return ""
	}
	k, ok := s.PeerCertificates[0].PublicKey.(ed25519.PublicKey)
	if !ok {
		return ""
	}
	return keyID(k)
}
func (n *Node) event(s string) {
	if n.OnEvent != nil {
		n.OnEvent(s)
	}
}
func (n *Node) Name() string { n.mu.RLock(); defer n.mu.RUnlock(); return n.book.Name }
func (n *Node) Peer(id string) (Peer, bool) {
	n.mu.RLock()
	defer n.mu.RUnlock()
	p, ok := n.book.Peers[id]
	return p, ok
}
func (n *Node) List(near bool) []Peer {
	n.mu.RLock()
	defer n.mu.RUnlock()
	src := n.book.Peers
	if near {
		src = n.nearby
	}
	out := make([]Peer, 0, len(src))
	for _, p := range src {
		if near {
			if _, ok := n.book.Peers[p.ID]; ok || time.Since(p.Seen) > 70*time.Second {
				continue
			}
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Online() != b.Online() {
			return a.Online()
		}
		if a.Name == b.Name {
			return a.ID < b.ID
		}
		return a.Name < b.Name
	})
	return out
}
func (n *Node) saveLocked() error {
	b, e := json.MarshalIndent(n.book, "", "  ")
	if e != nil {
		return e
	}
	return secure.Atomic(n.path, b)
}
func (n *Node) Rename(s string) error {
	s = Clean(s)
	if s == "" {
		return ErrState
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	old := n.book.Name
	n.book.Name = s
	if err := n.saveLocked(); err != nil {
		n.book.Name = old
		return err
	}
	if old != s {
		n.Scan()
	}
	return nil
}
func (n *Node) change(p Peer, insert, remove bool) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	old, exists := n.book.Peers[p.ID]
	if !insert && !exists {
		return ErrTrust
	}
	if insert && exists {
		p.Send = old.Send
		p.Receive = old.Receive
		p.Name = old.Name
	}
	if exists && !insert {
		p.Extended = old.Extended
	}
	if exists && (!insert || p.Platform == "") {
		p.Platform = old.Platform
	}
	if remove {
		delete(n.book.Peers, p.ID)
	} else {
		n.book.Peers[p.ID] = p
	}
	if err := n.saveLocked(); err != nil {
		if exists {
			n.book.Peers[p.ID] = old
		} else {
			delete(n.book.Peers, p.ID)
		}
		return err
	}
	return nil
}
func (n *Node) Set(p Peer) error {
	p.Name = Clean(p.Name)
	if p.Name == "" {
		return ErrState
	}
	return n.change(p, false, false)
}
func (n *Node) Remove(id string) error { return n.change(Peer{ID: id}, false, true) }
func (n *Node) seen(id, addr string, f Frame) {
	n.mu.Lock()
	p, ok := n.book.Peers[id]
	online := p.Online()
	if ok {
		system := platform(f.Platform)
		if f.Op == "ping" || f.Op == "pong" {
			p.Extended = f.Extended
		}
		changed := p.Addr != addr || system != "" && p.Platform != system
		if system != "" {
			p.Platform = system
		}
		p.Seen = time.Now()
		p.Addr = addr
		n.book.Peers[id] = p
		if changed {
			n.saveLocked()
		}
	}
	n.mu.Unlock()
	if ok && !online && n.OnOnline != nil {
		go n.OnOnline(id)
	}
}
func IPAllowed(ip net.IP) bool {
	return ip.To4() != nil && (ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast())
}
func Endpoint(addr string) (string, error) {
	addr = strings.TrimSpace(addr)
	host, ps, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
		ps = strconv.Itoa(Port)
	}
	ip := net.ParseIP(host)
	port, err := strconv.Atoi(ps)
	if !IPAllowed(ip) || err != nil || port < 1024 || port > 65535 {
		return "", ErrAddr
	}
	return net.JoinHostPort(ip.String(), strconv.Itoa(port)), nil
}
func LocalIP() string {
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		v, _, _ := net.ParseCIDR(a.String())
		if v.To4() != nil && v.IsPrivate() {
			return v.String()
		}
	}
	return "127.0.0.1"
}
func (n *Node) Listen(addr string) error {
	l, err := net.Listen("tcp4", addr)
	if err != nil {
		return err
	}
	n.Port = l.Addr().(*net.TCPAddr).Port
	n.Address = l.Addr().String()
	n.listener = l
	config := &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{n.cert}, ClientAuth: tls.RequireAnyClientCert, SessionTicketsDisabled: true}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			if !IPAllowed(c.RemoteAddr().(*net.TCPAddr).IP) {
				c.Close()
				continue
			}
			select {
			case n.permits <- struct{}{}:
				go func() { defer func() { <-n.permits }(); n.accept(tls.Server(c, config)) }()
			default:
				c.Close()
			}
		}
	}()
	return nil
}
func (n *Node) Close() {
	n.cancel()
	if n.listener != nil {
		n.listener.Close()
	}
}
func (n *Node) accept(c *tls.Conn) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(7 * time.Second))
	if err := c.HandshakeContext(n.ctx); err != nil {
		return
	}
	id := remote(c.ConnectionState())
	if id == "" || id == n.ID {
		return
	}
	_, ok := n.Peer(id)
	limit := 2048
	if ok {
		limit = MaxHeader
	}
	f, err := Read(c, limit)
	if err != nil || f.Ver != Protocol || f.Port < 1024 || f.Port > 65535 {
		return
	}
	addr := net.JoinHostPort(c.RemoteAddr().(*net.TCPAddr).IP.String(), strconv.Itoa(f.Port))
	if f.Op == "pair" {
		select {
		case n.pending <- struct{}{}:
			defer func() { <-n.pending }()
		default:
			return
		}
		n.mu.Lock()
		t := n.lockPeers[addr]
		if len(n.lockPeers) > 512 {
			clear(n.lockPeers)
		}
		n.lockPeers[addr] = time.Now()
		n.mu.Unlock()
		if time.Since(t) < 4*time.Second {
			return
		}
		if Write(c, Frame{Op: "pair", Name: n.Name(), Ver: Protocol, Platform: runtime.GOOS, Extended: true}) != nil {
			return
		}
		if err = n.negotiate(c, Peer{ID: id, Name: Clean(f.Name), Addr: addr, Platform: platform(f.Platform), Extended: f.Extended, Send: true, Receive: true}, true); err != nil {
			n.event("配对未完成")
		}
		return
	}
	p, ok := n.Peer(id)
	if !ok {
		return
	}
	n.seen(id, addr, f)
	if f.Op == "ping" {
		Write(c, Frame{Op: "pong", Ver: Protocol, Platform: runtime.GOOS, Extended: true})
		return
	}
	if n.Handle != nil {
		n.Handle(p, f, c)
	}
}
func (n *Node) dial(ctx context.Context, addr, pin string) (*tls.Conn, error) {
	addr, err := Endpoint(addr)
	if err != nil {
		return nil, err
	}
	cfg := &tls.Config{Certificates: []tls.Certificate{n.cert}, MinVersion: tls.VersionTLS13,
		// Self-issued per-user identities. TLS proves possession and VerifyConnection
		// checks the exact public key, except during an interactive SAS handshake.
		InsecureSkipVerify: true, VerifyConnection: func(s tls.ConnectionState) error {
			id := remote(s)
			if id == "" || id == n.ID || (pin != "" && pin != id) {
				return ErrTrust
			}
			return nil
		}}
	d := tls.Dialer{NetDialer: &net.Dialer{Timeout: 4 * time.Second}, Config: cfg}
	c, err := d.DialContext(ctx, "tcp4", addr)
	if err != nil {
		return nil, err
	}
	return c.(*tls.Conn), nil
}
func (n *Node) Open(ctx context.Context, id string, f Frame) (net.Conn, error) {
	p, ok := n.Peer(id)
	if !ok {
		return nil, ErrTrust
	}
	return n.openAt(ctx, id, p.Addr, f)
}
func (n *Node) openAt(ctx context.Context, id, addr string, f Frame) (net.Conn, error) {
	c, e := n.dial(ctx, addr, id)
	if e != nil {
		return nil, e
	}
	if _, ok := n.Peer(id); !ok {
		c.Close()
		return nil, ErrTrust
	}
	f.Port = n.Port
	f.Ver = Protocol
	c.SetDeadline(time.Now().Add(15 * time.Second))
	if e = Write(c, f); e != nil {
		c.Close()
		return nil, e
	}
	return c, nil
}
func (n *Node) Ping(p Peer) error {
	c, e := n.openAt(n.ctx, p.ID, p.Addr, Frame{Op: "ping", Platform: runtime.GOOS, Extended: true})
	if e != nil {
		return e
	}
	defer c.Close()
	f, e := Read(c, 128)
	if e != nil || f.Op != "pong" || f.Ver != Protocol {
		return ErrTrust
	}
	n.seen(p.ID, p.Addr, f)
	return nil
}
func (n *Node) Pair(addr, pin string) error {
	select {
	case n.pending <- struct{}{}:
		defer func() { <-n.pending }()
	default:
		return ErrPair
	}
	addr, err := Endpoint(addr)
	if err != nil {
		return err
	}
	c, e := n.dial(n.ctx, addr, pin)
	if e != nil {
		return e
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(6 * time.Second))
	if e = Write(c, Frame{Op: "pair", Name: n.Name(), Port: n.Port, Ver: Protocol, Platform: runtime.GOOS, Extended: true}); e != nil {
		return e
	}
	r, e := Read(c, 1024)
	if e != nil || r.Op != "pair" || r.Ver != Protocol {
		return ErrPair
	}
	return n.negotiate(c, Peer{ID: remote(c.ConnectionState()), Name: Clean(r.Name), Addr: addr, Platform: platform(r.Platform), Extended: r.Extended, Send: true, Receive: true}, false)
}
func (n *Node) Question() *Pairing {
	n.mu.RLock()
	defer n.mu.RUnlock()
	if n.ask == nil {
		return nil
	}
	copy := *n.ask
	return &copy
}
func (n *Node) Confirm(code string, yes bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if a := n.ask; a != nil && a.Code == code && !a.cancelled && (!a.Waiting || !yes) {
		a.Waiting = true
		a.cancelled = !yes
		a.decide <- yes
	}
}
func (n *Node) negotiate(c *tls.Conn, p Peer, incoming bool) error {
	if p.Name == "" {
		return ErrPair
	}
	st := c.ConnectionState()
	b, e := st.ExportKeyingMaterial("EXPORTER-Suchuan-Pair-v1", nil, 8)
	if e != nil {
		return e
	}
	a := &Pairing{Peer: p, Code: fmt.Sprintf("%06d", binary.BigEndian.Uint64(b)%1000000), Incoming: incoming, decide: make(chan bool, 2)}
	n.mu.Lock()
	n.ask = a
	n.mu.Unlock()
	defer func() { n.mu.Lock(); n.ask = nil; n.mu.Unlock() }()
	c.SetDeadline(time.Now().Add(100 * time.Second))
	if n.OnPair != nil {
		n.OnPair()
	}
	other := make(chan bool, 1)
	go func() { r, e := Read(c, 256); other <- e == nil && r.Op == "agree" }()
	timeout := time.NewTimer(95 * time.Second)
	defer timeout.Stop()
	var here, there bool
	for !(here && there) {
		select {
		case <-n.ctx.Done():
			return ErrPair
		case <-timeout.C:
			return ErrPair
		case yes := <-a.decide:
			if !yes {
				return ErrPair
			}
			here = true
			if Write(c, Frame{Op: "agree"}) != nil {
				return ErrPair
			}
		case yes := <-other:
			if !yes {
				return ErrPair
			}
			there = true
		}
	}
	// Both sides must still be connected after the last confirmation. This
	// lets the first user cancel while waiting for the other person.
	n.mu.Lock()
	cancelled := a.cancelled
	n.ask = nil
	n.mu.Unlock()
	if cancelled {
		return ErrPair
	}
	c.SetDeadline(time.Now().Add(5 * time.Second))
	if Write(c, Frame{Op: "pair-ok"}) != nil {
		return ErrPair
	}
	if ack, err := Read(c, 256); err != nil || ack.Op != "pair-ok" {
		return ErrPair
	}
	p.Seen = time.Now()
	if e = n.change(p, true, false); e != nil {
		return e
	}
	n.event("双方已确认配对，加密连接已建立")
	if n.OnOnline != nil {
		go n.OnOnline(p.ID)
	}
	return nil
}
func (n *Node) Scan() {
	select {
	case n.scan <- struct{}{}:
	default:
	}
}
func (n *Node) Discover(reconnect func() bool) {
	go func() {
		var srv *zeroconf.Server
		var advertised string
		defer func() {
			if srv != nil {
				srv.Shutdown()
			}
		}()
		ticks := time.NewTicker(25 * time.Second)
		defer ticks.Stop()
		for {
			if name := n.Name(); name != advertised || srv == nil {
				if srv != nil {
					srv.Shutdown()
				}
				var err error
				srv, err = zeroconf.Register("sc-"+n.ID[:12], Service, "local.", n.Port, []string{"key=" + n.ID, "name=" + name}, nil)
				if err != nil {
					srv = nil
					if advertised != name {
						n.event("附近设备广播不可用，可手动添加 IP")
					}
				}
				advertised = name
			}
			ch := make(chan *zeroconf.ServiceEntry, 16)
			ctx, cancel := context.WithCancel(n.ctx)
			if zeroconf.Browse(ctx, Service, "local.", ch, zeroconf.SelectIPTraffic(zeroconf.IPv4)) != nil {
				n.event("设备发现不可用，可手动添加 IP")
			}
		browse:
			for {
				select {
				case <-n.ctx.Done():
					cancel()
					return
				case <-n.scan:
					break browse
				case <-ticks.C:
					break browse
				case v, ok := <-ch:
					if !ok {
						ch = nil
						continue
					}
					var id, name string
					for _, txt := range v.Text {
						if strings.HasPrefix(txt, "key=") {
							id = txt[4:]
						}
						if strings.HasPrefix(txt, "name=") {
							name = Clean(txt[5:])
						}
					}
					if _, e := hex.DecodeString(id); e != nil || len(id) != 64 || id == n.ID || name == "" || v.Port != Port {
						continue
					}
					for _, ip := range v.AddrIPv4 {
						if !IPAllowed(ip) || ip.IsLoopback() {
							continue
						}
						p := Peer{ID: id, Name: name, Addr: net.JoinHostPort(ip.String(), strconv.Itoa(v.Port)), Seen: time.Now()}
						n.mu.Lock()
						if len(n.nearby) < 100 {
							n.nearby[id] = p
						}
						n.mu.Unlock()
						if old, yes := n.Peer(id); yes && reconnect() && !old.Online() {
							go n.Ping(p)
						}
						break
					}
				}
			}
			cancel()
			n.mu.Lock()
			for id, p := range n.nearby {
				if time.Since(p.Seen) > time.Minute {
					delete(n.nearby, id)
				}
			}
			n.mu.Unlock()
		}
	}()
	go func() {
		t := time.NewTicker(8 * time.Second)
		defer t.Stop()
		for {
			for _, p := range n.List(false) {
				if p.Online() || reconnect() {
					go n.Ping(p)
				}
			}
			select {
			case <-t.C:
			case <-n.ctx.Done():
				return
			}
		}
	}()
}
