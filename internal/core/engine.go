package core

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"suchuan/internal/clip"
	"suchuan/internal/lan"
	"suchuan/internal/secure"
	"suchuan/internal/update"
)

type Preferences struct {
	Paused, Text, Images, Files, PNG, Tray, Reconnect, Notify bool
	Theme, AutoMode                                           int
	CacheMB, Days                                             int
	Check, Share                                              bool
}

func (s Preferences) valid() bool {
	return s.Theme >= 0 && s.Theme <= 2 && s.AutoMode >= 0 && s.AutoMode <= 2 && s.Days >= 1 && s.Days <= 365 && s.CacheMB >= 1 && s.CacheMB <= 1<<20
}
func (s Preferences) allow(kind string) bool {
	if s.Paused {
		return false
	}
	switch kind {
	case clip.Text:
		return s.Text
	case clip.Picture:
		return s.Images
	case clip.Files:
		return s.Files
	}
	return false
}

type Record struct {
	Key, Label, Name, Peer, Status string
	Out                            bool
	Size, Done                     int64
	At                             time.Time
}
type Note struct {
	Message string
	At      time.Time
}
type manifest struct {
	Kind    string
	Files   []clip.Entry `json:",omitempty"`
	Session string
	Order   uint64
	HTML    int `json:",omitempty"`
	Count   int `json:",omitempty"`
}
type source struct {
	data  clip.Item
	token string
	peers map[string]bool
	total int64
}
type dest struct {
	mu      sync.Mutex
	cached  map[int]string
	dir     string
	active  func() bool
	checked bool
	reuse   bool
	conn    net.Conn
	last    time.Time
	idle    *time.Timer
}
type Board interface {
	Write(clip.Item, uint32) error
	Busy() bool
	Close()
}
type Engine struct {
	Node        *lan.Node
	Board       Board
	Updates     *update.Manager
	Dir, Cache  string
	seq         func() uint32
	mu          sync.Mutex
	prefs       Preferences
	logs        []Note
	rows        []Record
	jobs        map[string]map[uint64]context.CancelFunc
	finished    map[string]*progress
	jobNum      uint64
	local       *source
	current     string
	nonce       string
	orders      map[string]uint64
	epoch       atomic.Uint64
	work        atomic.Int32
	timeMark    atomic.Int64
	activeImage string
	cacheLock   sync.Mutex
	cacheBytes  atomic.Int64
	cleanup     chan struct{}
	stopped     atomic.Bool
	inUse       map[string]int
	retired     map[string]time.Time
	activeBatch string
	offer       *clip.Item
	prepared    string
	preparing   bool
	space       func(string) (uint64, error)
	staging     atomic.Bool
}

func token() string { var b [16]byte; rand.Read(b[:]); return hex.EncodeToString(b[:]) }
func New(dir string) (*Engine, error) {
	name, _ := os.Hostname()
	node, e := lan.New(dir, name)
	if e != nil {
		return nil, e
	}
	a := &Engine{Node: node, Dir: dir, Cache: filepath.Join(dir, "Cache"), nonce: token(), orders: map[string]uint64{}, jobs: map[string]map[uint64]context.CancelFunc{}, seq: clip.Seq, space: freeSpace, cleanup: make(chan struct{}, 1), inUse: make(map[string]int), retired: make(map[string]time.Time)}
	if e = os.MkdirAll(a.Cache, 0700); e != nil {
		return nil, e
	}
	a.prefs = Preferences{Text: true, Images: true, Files: true, PNG: true, Tray: true, Reconnect: true, Notify: true, CacheMB: 1024, Days: 1, Check: true, Share: true, AutoMode: 1}
	path := filepath.Join(dir, "settings.json")
	if data, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(data, &a.prefs) != nil || !a.prefs.valid() {
			return nil, errors.New("设置文件损坏")
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	node.Handle = a.handle
	node.OnEvent = a.Log
	a.Updates = update.New(dir, node, func() (bool, bool, int) { p := a.Settings(); return p.Check, p.Share, p.AutoMode }, a.Log)
	node.OnOnline = func(_ string) { a.Updates.Wake() }
	a.touch()
	return a, nil
}
func (a *Engine) Start() error {
	board, err := clip.NewBoard(a.flags, a.Changed, a.Copied)
	if err != nil {
		return err
	}
	a.Board = board
	if err = a.Node.Listen(fmt.Sprintf("0.0.0.0:%d", lan.Port)); err != nil {
		board.Close()
		return err
	}
	a.Node.Discover(func() bool { return a.Settings().Reconnect })
	a.Log("剪贴板监听已启动，等待已配对设备连接")
	if a.Updates != nil {
		a.Updates.Start()
	}
	go a.cleanLoop()
	return nil
}
func (a *Engine) Stop() {
	a.stopped.Store(true)
	a.scheduleClean()
	a.staging.Store(true)
	a.Node.Close()
	a.Cancel("")
	if a.Board != nil {
		a.Board.Close()
	}
}
func (a *Engine) noteLocked(msg string) {
	a.logs = append([]Note{{msg, time.Now()}}, a.logs...)
	if len(a.logs) > 200 {
		a.logs = a.logs[:200]
	}
}
func (a *Engine) Log(msg string) { a.mu.Lock(); defer a.mu.Unlock(); a.noteLocked(msg) }
func (a *Engine) Snapshot() ([]Record, []Note) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]Record{}, a.rows...), append([]Note{}, a.logs...)
}
func (a *Engine) Clear(logs bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if logs {
		a.logs = nil
		return
	}
	kept := []Record{}
	for _, r := range a.rows {
		if r.Status == "传输中" || r.Status == "已发出" || waiting(r.Status) && a.currentLocked(r.Key) {
			kept = append(kept, r)
		} else {
			delete(a.finished, r.Key)
		}
	}
	a.rows = kept
}
func (a *Engine) status(r Record, status string, n int64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if (status == "可粘贴" || status == "待准备") && !a.currentLocked(r.Key) {
		status = "已替换"
	}
	for i := range a.rows {
		row := &a.rows[i]
		if row.Key == r.Key {
			if status == "已发出" || (status == "可粘贴" || status == "待准备") && row.Status != "已发出" {
				return
			}
			row.Status = status
			row.Done = n
			if status == "已传完" || status == "已中断" || status == "已取消" {
				a.noteLocked(row.Label + "传输" + status)
			}
			return
		}
	}
	r.Status = status
	r.Done = n
	r.At = time.Now()
	a.rows = append([]Record{r}, a.rows...)
	if len(a.rows) > 120 {
		delete(a.finished, a.rows[len(a.rows)-1].Key)
		a.rows = a.rows[:120]
	}
}
func (a *Engine) Settings() Preferences { a.mu.Lock(); defer a.mu.Unlock(); return a.prefs }
func (a *Engine) Set(p Preferences) error {
	if !p.valid() {
		return errors.New("设置超出范围")
	}
	raw, e := json.MarshalIndent(p, "", "  ")
	if e != nil {
		return e
	}
	a.mu.Lock()
	if e = secure.Atomic(filepath.Join(a.Dir, "settings.json"), raw); e != nil {
		a.mu.Unlock()
		return e
	}
	old := a.prefs
	a.prefs = p
	a.mu.Unlock()
	if p.Paused && !old.Paused || !p.Files && old.Files {
		a.Cancel("")
		a.Changed()
	}
	if a.Updates != nil && p.Check && !old.Check {
		a.Updates.Wake()
	}
	return nil
}
func (a *Engine) flags() clip.Flags {
	s := a.Settings()
	if a.staging.Load() || s.Paused {
		return clip.Flags{}
	}
	for _, p := range a.Node.List(false) {
		if p.Send && p.Online() {
			return clip.Flags{Text: s.Text, Picture: s.Images, Files: s.Files}
		}
	}
	return clip.Flags{}
}
func (a *Engine) touch() { a.timeMark.Store(time.Now().UnixNano()) }
func (a *Engine) Changed() {
	a.epoch.Add(1)
	a.touch()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.expireLocked()
}
func waiting(status string) bool {
	return status == "可粘贴" || status == "待准备" || status == "部分完成"
}
func (a *Engine) currentLocked(key string) bool {
	return a.current != "" && key == a.current || a.local != nil && strings.HasPrefix(key, a.local.token+"/") && a.local.peers[strings.TrimPrefix(key, a.local.token+"/")]
}
func (a *Engine) expireLocked() {
	for i, r := range a.rows {
		if a.currentLocked(r.Key) {
			delete(a.finished, r.Key)
			if waiting(r.Status) {
				a.rows[i].Status = "已替换"
			}
		}
	}
	a.retireLocked()
	a.local = nil
	a.current = ""
	a.activeImage = ""
}
func (a *Engine) Busy() bool {
	if a.work.Load() > 0 || a.Board != nil && a.Board.Busy() {
		return true
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.jobs) > 0 {
		return true
	}
	for _, r := range a.rows {
		if waiting(r.Status) && a.currentLocked(r.Key) {
			return true
		}
	}
	return false
}
func (a *Engine) Idle() bool {
	return !a.Busy() && time.Since(time.Unix(0, a.timeMark.Load())) > 30*time.Second
}
func (a *Engine) LockForUpdate() bool {
	if !a.staging.CompareAndSwap(false, true) {
		return false
	}
	if a.Busy() {
		a.staging.Store(false)
		return false
	}
	return true
}
func (a *Engine) Unlock() { a.staging.Store(false) }
func (a *Engine) allowed(id, kind string, out bool) bool {
	if a.staging.Load() || !a.Settings().allow(kind) {
		return false
	}
	p, ok := a.Node.Peer(id)
	return ok && (out && p.Send || !out && p.Receive)
}
func (a *Engine) Copied(d clip.Item, seq uint32, err error) {
	if err != nil {
		if d.Kind == clip.Files {
			msg := "无法读取文件，请检查文件名、链接、目录层数和文件数量"
			if errors.Is(err, os.ErrPermission) {
				msg = "没有文件读取权限，请在传输记录中点「选择文件发送」"
			} else if errors.Is(err, clip.ErrCount) {
				msg = err.Error()
			} else if errors.Is(err, clip.ErrSelection) {
				msg = clip.ErrSelection.Error()
			}
			a.Log(msg)
			a.status(Record{Key: token(), Name: "本机", Label: clip.Files, Out: true}, "读取失败", 0)
			return
		}
		a.Log("无法读取剪贴板，已跳过不支持的项目")
		return
	}
	if !a.Settings().allow(d.Kind) || seq != a.seq() || a.staging.Load() {
		return
	}
	peers := a.Node.List(false)
	if d.Kind == clip.Files && (clip.Check(d.Files) != nil || len(d.Local) != len(d.Files)) {
		a.Copied(clip.Item{Kind: clip.Files}, seq, clip.Invalid)
		return
	}
	src := &source{d, token(), map[string]bool{}, d.Total()}
	for _, p := range peers {
		if p.Send && p.Online() {
			src.peers[p.ID] = true
		}
	}
	if len(src.peers) == 0 {
		return
	}
	a.mu.Lock()
	if seq != a.seq() {
		a.mu.Unlock()
		return
	}
	a.expireLocked()
	order := a.epoch.Add(1)
	if d.Kind == clip.Files {
		a.local = src
	}
	a.mu.Unlock()
	m := manifest{Kind: d.Kind, Files: d.Files, Session: a.nonce, Order: order}
	offer, body, large, err := makeOffer(m, d, src.token)
	if err != nil {
		a.Log("文件清单超过 64 MB，请分批复制")
		a.status(Record{Key: src.token, Name: "本机", Label: d.Label(), Out: true, Size: src.total}, "清单过大", 0)
		return
	}
	for _, p := range peers {
		if !src.peers[p.ID] {
			continue
		}
		a.work.Add(1)
		go func() {
			defer a.work.Add(-1)
			if !a.allowed(p.ID, d.Kind, true) || seq != a.seq() {
				return
			}
			r := Record{Key: src.token + "/" + p.ID, Peer: p.ID, Name: p.Name, Label: d.Label(), Size: src.total, Out: true}
			frame, payload := offer, body
			if !p.Extended {
				if large {
					a.status(r, "需升级", 0)
					a.Log("大目录或长路径需要收发双方更新到 0.1.3 或更高版本")
					return
				}
				if len(d.HTML) > 0 {
					frame.Data, _ = json.Marshal(m)
					frame.Size = int64(len(d.Bytes))
					payload = d.Bytes
					r.Label, r.Size = clip.Text, frame.Size
				}
			}
			a.status(r, "已发出", 0)
			c, e := a.Node.Open(context.Background(), p.ID, frame)
			if e == nil {
				defer c.Close()
				if !a.allowed(p.ID, d.Kind, true) || seq != a.seq() {
					a.status(r, "已替换", 0)
					return
				}
				c.SetDeadline(time.Now().Add(45 * time.Second))
				if len(payload) > 0 {
					_, e = c.Write(payload)
				}
				if e == nil {
					f, er := lan.Read(c, 512)
					if er == nil && f.Op == "ack" {
						status := "已同步"
						if d.Kind == clip.Files && f.Token == "prepare" && !d.OnlyFolders() {
							a.status(r, "待准备", 0)
							a.Log("文件清单已送达，请在接收端点「准备文件」")
							return
						}
						if d.Kind == clip.Files && !d.OnlyFolders() {
							status = "可粘贴"
						}
						a.status(r, status, 0)
						a.Log(d.Label() + "已发送，对端剪贴板已更新")
						return
					}
					if er == nil && f.Op == "skip" {
						a.status(r, "未接收", 0)
						return
					}
				}
			}
			a.status(r, "已中断", 0)
		}()
	}
}
func (a *Engine) handle(p lan.Peer, f lan.Frame, c net.Conn) {
	a.work.Add(1)
	defer a.work.Add(-1)
	if a.staging.Load() {
		return
	}
	switch f.Op {
	case "offer", "offer-list":
		a.receive(p, f, c)
	case "pull":
		a.provide(p, f, c)
	case "update-info", "update-get":
		if a.Updates == nil {
			lan.Write(c, lan.Frame{Op: "none"})
		} else {
			a.Updates.Serve(p, f, c)
		}
	}
}
func (a *Engine) receive(p lan.Peer, f lan.Frame, c net.Conn) {
	var m manifest
	if json.Unmarshal(f.Data, &m) != nil || len(f.Token) != 32 || len(m.Session) != 32 || m.Order == 0 {
		return
	}
	if _, err := hex.DecodeString(f.Token); err != nil {
		return
	}
	if !a.allowed(p.ID, m.Kind, false) {
		if m.Kind == clip.Files {
			a.Log("文件未接收，请检查同步开关和设备接收权限")
		}
		lan.Write(c, lan.Frame{Op: "skip"})
		return
	}
	if f.Size < 0 || f.Size > clip.MaxImage || m.HTML < 0 || m.HTML > clip.MaxHTML || m.HTML != 0 && m.Kind != clip.Text || m.Count != 0 && f.Op != "offer-list" {
		return
	}
	extended := f.Op == "offer-list"
	if extended && (m.Kind != clip.Files || len(m.Files) > 0 || m.Count < 1 || m.Count > clip.MaxFiles || f.Size == 0 || f.Size > clip.MaxList) {
		return
	}
	switch m.Kind {
	case clip.Files:
		if !extended && (f.Size != 0 || clip.Check(m.Files) != nil) {
			return
		}
	case clip.Text:
		if f.Size <= int64(m.HTML) || f.Size > int64(clip.MaxText+m.HTML) || len(m.Files) > 0 {
			return
		}
	case clip.Picture:
		if f.Size == 0 || len(m.Files) > 0 {
			return
		}
	default:
		return
	}
	a.mu.Lock()
	key := p.ID + "/" + m.Session
	if a.orders[key] >= m.Order || a.staging.Load() {
		a.mu.Unlock()
		return
	}
	if len(a.orders) > 1024 {
		clear(a.orders)
	}
	a.orders[key] = m.Order
	epoch := a.epoch.Add(1)
	seq := a.seq()
	a.mu.Unlock()
	c.SetDeadline(time.Now().Add(45 * time.Second))
	if extended {
		var e error
		m.Files, e = readList(c, f.Size, m.Count)
		if e != nil || a.epoch.Load() != epoch || a.seq() != seq {
			return
		}
		f.Size = 0
	}
	d := clip.Item{Kind: m.Kind, Files: m.Files, CacheDir: a.Cache}
	if f.Size > 0 {
		d.Bytes = make([]byte, f.Size)
		if _, err := io.ReadFull(c, d.Bytes); err != nil {
			return
		}
		if a.epoch.Load() != epoch || a.seq() != seq || !a.allowed(p.ID, m.Kind, false) {
			lan.Write(c, lan.Frame{Op: "skip"})
			return
		}
		if m.HTML > 0 {
			cut := len(d.Bytes) - m.HTML
			d.HTML = clip.CleanHTML(d.Bytes[cut:])
			d.Bytes = d.Bytes[:cut:cut]
		}
		if m.Kind == clip.Text && (!utf8.Valid(d.Bytes) || strings.IndexByte(string(d.Bytes), 0) >= 0) {
			return
		}
		if m.Kind == clip.Picture {
			if !clip.ValidPNG(d.Bytes) {
				return
			}
			if a.Settings().PNG {
				path := filepath.Join(a.Cache, "图片_"+time.Now().Format("20060102_150405")+"_"+f.Token[:8]+".png")
				if a.ensureSpace(int64(len(d.Bytes))) == nil && secure.Atomic(path, d.Bytes) == nil {
					a.cacheBytes.Add(int64(len(d.Bytes)))
					d.PNGPath = path
				} else {
					a.Log("图片文件缓存失败，仍可粘贴图片")
				}
			}
		}
	}
	r := Record{Key: f.Token + "/" + p.ID, Peer: p.ID, Name: p.Name, Label: d.Label(), Size: d.Total()}
	d.Allowed = func() bool { return a.allowed(p.ID, m.Kind, false) && a.epoch.Load() == epoch }
	if m.Kind == clip.Files {
		a.attachFiles(&d, r, f.Token, p.Extended)
	}
	if !d.Allowed() {
		if d.PNGPath != "" {
			os.Remove(d.PNGPath)
		}
		lan.Write(c, lan.Frame{Op: "skip"})
		return
	}
	writeErr := a.Board.Write(d, seq)
	manual := m.Kind == clip.Files && errors.Is(writeErr, clip.ErrPrepare)
	if writeErr != nil && !manual {
		if m.Kind == clip.Files {
			a.status(r, "未接收", 0)
			a.Log("已收到文件清单，但剪贴板已变化或写入失败，请在来源设备重新复制")
		}
		if d.PNGPath != "" {
			os.Remove(d.PNGPath)
		}
		lan.Write(c, lan.Frame{Op: "skip"})
		return
	}
	a.mu.Lock()
	if a.epoch.Load() == epoch {
		a.expireLocked()
		a.activeImage = d.PNGPath
		if m.Kind == clip.Files {
			a.current = r.Key
			a.offer = &d
			a.activeBatch = d.CacheDir
		}
	}
	a.mu.Unlock()
	a.touch()
	status := "已同步"
	if m.Kind == clip.Files && !d.OnlyFolders() {
		status = "可粘贴"
		if manual {
			status = "待准备"
		}
	}
	a.status(r, status, 0)
	if manual {
		a.Log(clip.ErrPrepare.Error())
		lan.Write(c, lan.Frame{Op: "ack", Token: "prepare"})
		return
	} else {
		a.Log(d.Label() + "已接收，本机剪贴板已更新")
	}
	lan.Write(c, lan.Frame{Op: "ack"})
}
func (a *Engine) job(r Record, c net.Conn) (context.Context, func()) {
	ctx, cancel := context.WithCancel(context.Background())
	stop := context.AfterFunc(ctx, func() { c.Close() })
	a.mu.Lock()
	a.jobNum++
	id := a.jobNum
	if a.jobs[r.Key] == nil {
		a.jobs[r.Key] = map[uint64]context.CancelFunc{}
	}
	a.jobs[r.Key][id] = cancel
	a.mu.Unlock()
	a.touch()
	return ctx, func() {
		stop()
		cancel()
		a.mu.Lock()
		delete(a.jobs[r.Key], id)
		if len(a.jobs[r.Key]) == 0 {
			delete(a.jobs, r.Key)
		}
		a.mu.Unlock()
		a.touch()
	}
}

// Apply revocation immediately, including outstanding offers that have not
// been pasted yet. A later permission change cannot revive an old offer.
func (a *Engine) PermissionsChanged(id string) {
	p, ok := a.Node.Peer(id)
	a.mu.Lock()
	defer a.mu.Unlock()
	if (!ok || !p.Send) && a.local != nil && a.local.peers[id] {
		src := *a.local
		src.peers = make(map[string]bool)
		for k := range a.local.peers {
			if k != id {
				src.peers[k] = true
			}
		}
		a.local = &src
	}
	if (!ok || !p.Receive) && strings.HasSuffix(a.current, "/"+id) {
		a.epoch.Add(1)
		a.current = ""
		a.retireLocked()
	}
	for i, r := range a.rows {
		if r.Peer != id || ok && (r.Out && p.Send || !r.Out && p.Receive) {
			continue
		}
		for _, stop := range a.jobs[r.Key] {
			stop()
		}
		if waiting(r.Status) {
			a.rows[i].Status = "已取消"
		}
		delete(a.finished, r.Key)
	}
}
func (a *Engine) Cancel(key string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for k, jobs := range a.jobs {
		if key == "" || k == key || strings.HasSuffix(k, "/"+key) {
			for _, stop := range jobs {
				stop()
			}
		}
	}
}
func (a *Engine) failure(ctx context.Context, r Record) {
	if ctx.Err() != nil {
		a.status(r, "已取消", 0)
	} else {
		a.status(r, "已中断", 0)
	}
}
func (a *Engine) stream(ctx context.Context, c net.Conn, r Record, w io.Writer, src io.Reader, files []clip.Entry, index int) ([]byte, error) {
	h := sha256.New()
	var done, base int64
	n := files[index].Size
	buf := make([]byte, min(n, 128<<10))
	a.mu.Lock()
	if prior := a.finished[r.Key]; prior != nil {
		base = prior.bytes
		if prior.done[index] {
			base -= n
		}
	}
	a.mu.Unlock()
	a.status(r, "传输中", base)
	for done < n {
		if ctx.Err() != nil || !a.allowed(r.Peer, clip.Files, r.Out) {
			return nil, lan.ErrTrust
		}
		if !r.Out && done > 0 && done%(64<<20) == 0 {
			if err := a.checkSpace(n - done); err != nil {
				return nil, err
			}
		}
		c.SetDeadline(time.Now().Add(30 * time.Second))
		k := min(n-done, int64(len(buf)))
		if _, e := io.ReadFull(src, buf[:k]); e != nil {
			return nil, e
		}
		if _, e := w.Write(buf[:k]); e != nil {
			return nil, e
		}
		h.Write(buf[:k])
		done += k
		a.status(r, "传输中", base+done)
	}
	return h.Sum(nil), nil
}
func (a *Engine) provideOne(p lan.Peer, f lan.Frame, c net.Conn) bool {
	a.mu.Lock()
	s := a.local
	a.mu.Unlock()
	if s == nil || !s.peers[p.ID] || s.token != f.Token || !a.allowed(p.ID, clip.Files, true) {
		return false
	}
	i := f.Index
	if i < 0 || i >= len(s.data.Files) || s.data.Files[i].Dir {
		return false
	}
	entry := s.data.Files[i]
	r := Record{Key: s.token + "/" + p.ID, Peer: p.ID, Name: p.Name, Out: true, Label: s.data.Label(), Size: s.total}
	ctx, done := a.job(r, c)
	defer done()
	path := s.data.Local[i]
	file, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			a.Log("无权读取来源文件，请检查文件访问权限后重新发送")
		} else {
			a.Log("无法打开来源文件，请确认原文件仍在并重新复制")
		}
		a.failure(ctx, r)
		return false
	}
	defer file.Close()
	same := func() bool {
		st, e := file.Stat()
		return e == nil && st.Mode().IsRegular() && st.Size() == entry.Size && st.ModTime().UnixNano() == entry.Modified
	}
	if !same() || lan.Write(c, lan.Frame{Op: "body", Size: entry.Size, Extended: f.Extended}) != nil {
		a.failure(ctx, r)
		return false
	}
	digest, err := a.stream(ctx, c, r, c, file, s.data.Files, i)
	if err == nil && same() {
		if _, err = c.Write(digest); err == nil {
			ack, e := lan.Read(c, 256)
			if e == nil && ack.Op == "stored" {
				return !a.part(r, s.data.Files, i)
			}
		}
	}
	a.failure(ctx, r)
	return false
}
func (a *Engine) download(d *dest, r Record, token string, i int, files []clip.Entry) (string, error) {
	f := files[i]
	d.mu.Lock()
	defer d.mu.Unlock()
	if path := d.cached[i]; path != "" {
		if info, err := os.Stat(path); err == nil && info.Size() == f.Size {
			return path, nil
		}
	}
	defer a.hold(d.dir)()
	if !d.active() {
		return "", lan.ErrTrust
	}
	a.work.Add(1)
	defer a.work.Add(-1)
	if e := a.allocate(d, f.Size); e != nil {
		return "", e
	}
	c, e := a.pullConnection(d, r.Peer, lan.Frame{Op: "pull", Token: token, Index: i, Extended: d.reuse})
	if e != nil {
		a.status(r, "已中断", 0)
		return "", e
	}
	defer func() {
		if d.conn != c {
			c.Close()
		}
	}()
	ctx, done := a.job(r, c)
	defer done()
	ok := false
	defer func() {
		if !ok {
			a.failure(ctx, r)
		}
	}()
	header, err := lan.Read(c, 256)
	if err != nil || header.Op != "body" || header.Size != f.Size {
		return "", lan.ErrState
	}
	file, err := os.CreateTemp(d.dir, "sc-*.partial")
	if err != nil {
		return "", err
	}
	temp := file.Name()
	defer os.Remove(temp)
	digest, e := a.stream(ctx, c, r, file, c, files, i)
	closeErr := file.Close()
	if e != nil {
		return "", e
	}
	if closeErr != nil {
		return "", lan.ErrState
	}
	var hash [32]byte
	if _, e = io.ReadFull(c, hash[:]); e != nil || string(digest) != string(hash[:]) {
		return "", lan.ErrState
	}
	path := strings.TrimSuffix(temp, ".partial") + ".cache"
	if e = os.Rename(temp, path); e != nil {
		return "", e
	}
	ok = true
	d.cached[i] = path
	a.cacheBytes.Add(f.Size)
	sendErr := lan.Write(c, lan.Frame{Op: "stored"})
	if !a.part(r, files, i) && d.reuse && header.Extended && sendErr == nil {
		d.conn = c
		d.last = time.Now()
		d.idle = time.AfterFunc(3*time.Second, func() { c.Close() })
	}
	return path, nil
}
