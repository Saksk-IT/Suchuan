package update

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func reply(data []byte) *http.Response {
	return &http.Response{StatusCode: 200, ContentLength: int64(len(data)), Body: io.NopCloser(bytes.NewReader(data))}
}

func sample(t *testing.T, win, mac []byte) (ed25519.PublicKey, Index) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	w, err := SignAsset(win, Product, "1.2.3", "Windows", key)
	if err != nil {
		t.Fatal(err)
	}
	m, err := SignAsset(mac, MacProduct, "1.2.3", "Mac", key)
	if err != nil {
		t.Fatal(err)
	}
	return pub, Index{Windows: w, Mac: m}
}

func await(t *testing.T, m *Manager, expected string) Status {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); {
		s := m.State()
		if s.Stage == expected {
			return s
		}
		if s.Stage == "error" {
			t.Fatalf("unexpected update error: %s", s.Message)
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("want %s, got %s", expected, m.State().Stage)
	return Status{}
}

func TestReleaseMetadata(t *testing.T) {
	if Order(Version) <= 0 || len(Public()) != ed25519.PublicKeySize {
		t.Fatal("invalid release version or public key")
	}
	notes, err := os.ReadFile(filepath.Join("..", "..", "docs", "releases", "v"+Version+".md"))
	if err != nil {
		t.Fatal(err)
	}
	first, _, _ := strings.Cut(string(notes), "\n")
	if size := len(strings.TrimSpace(first)); size < 1 || size > 1024 {
		t.Fatal("missing or oversized in-app release notes")
	}
}

func TestGitHubPolicyAndValidation(t *testing.T) {
	data := []byte("signed bytes")
	pub, index := sample(t, data, data)
	raw, _ := json.Marshal(index)
	for _, product := range []string{Product, MacProduct} {
		t.Run(product, func(t *testing.T) {
			m := managerForProduct(t.TempDir(), pub, func() (bool, int) { return true, 0 }, nil, "1.2.2", product)
			t.Cleanup(m.Stop)
			var hits atomic.Int32
			m.client.Transport = transport(func(req *http.Request) (*http.Response, error) {
				hits.Add(1)
				if req.Method != "GET" || req.Body != nil || req.Header.Get("Authorization") != "" {
					t.Error("unexpected request data")
				}
				if req.URL.String() == indexURL {
					return reply(raw), nil
				}
				name := WindowsAsset
				if product == MacProduct {
					name = MacAsset
				}
				if req.URL.String() != repository+"download/v1.2.3/"+name {
					t.Error("wrong asset", req.URL)
				}
				return reply(bytes.Repeat([]byte("x"), len(data))), nil
			})
			m.Start() // No paired device, no LAN listener.
			s := await(t, m, "available")
			if hits.Load() != 1 || s.Candidate.Manifest.Product != product {
				t.Fatal("wrong platform or auto-downloaded in notify mode")
			}
			m.Download()
			if await(t, m, "error").Message != Invalid.Error() || hits.Load() != 2 {
				t.Fatal("corrupt download accepted")
			}
			if _, err := os.Stat(m.pending()); !os.IsNotExist(err) {
				t.Fatal("bad download staged")
			}
		})
	}
	for _, v := range []string{"1.2.3", "2.0.0"} {
		m := managerForProduct(t.TempDir(), pub, func() (bool, int) { return true, 1 }, nil, v, Product)
		m.client.Transport = transport(func(req *http.Request) (*http.Response, error) {
			if req.URL.String() != indexURL {
				t.Error("unexpected downgrade download")
			}
			return reply(raw), nil
		})
		m.Check()
		await(t, m, "current")
		m.Stop()
	}
	invalid := index
	invalid.Windows.Manifest.Notes = "changed"
	bad, _ := json.Marshal(invalid)
	for _, body := range [][]byte{bad, []byte("invalid"), make([]byte, maxIndex+1)} {
		m := managerForProduct(t.TempDir(), pub, nil, nil, "1.2.2", Product)
		m.client.Transport = transport(func(*http.Request) (*http.Response, error) { return reply(body), nil })
		if _, err := m.latest(context.Background()); !errors.Is(err, Invalid) {
			t.Fatal("bad index", err)
		}
	}
}

func TestGitHubOfflineCancelAndRedirects(t *testing.T) {
	m := New(t.TempDir(), func() (bool, int) { return false, 0 }, nil)
	defer m.Stop()
	for _, address := range []string{"http://github.com/Saksk-IT/Suchuan/releases/download/v1/test", "https://github.com/other/repo", "https://github.com.evil.invalid", "https://127.0.0.1/test", "https://user@objects.githubusercontent.com/a", "https://objects.githubusercontent.com:8443/test"} {
		u, _ := url.Parse(address)
		if m.client.CheckRedirect(&http.Request{URL: u}, nil) == nil {
			t.Fatal(address)
		}
	}
	m.client.Transport = transport(func(req *http.Request) (*http.Response, error) {
		return nil, errors.New("offline")
	})
	m.Check()
	if await(t, m, "error").Message != Offline.Error() {
		t.Fatal("unhelpful offline status")
	}
	entered := make(chan struct{})
	m.client.Transport = transport(func(req *http.Request) (*http.Response, error) {
		close(entered)
		<-req.Context().Done()
		return nil, req.Context().Err()
	})
	m.Check()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("no request")
	}
	m.Cancel()
	await(t, m, "idle")
}

// Exercise the real signed release assets in private temp directories, without
// starting a GUI or touching the installed application. Opt in to a live GET
// after the draft is published to check GitHub's redirect and hosting behavior.
func TestReleaseAssets(t *testing.T) {
	dir := os.Getenv("SUCHUAN_RELEASE_DIR")
	if dir == "" {
		t.Skip("requires a signed local release")
	}
	read := func(name string) []byte {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	raw := read("updates.json")
	var index Index
	if json.Unmarshal(raw, &index) != nil || !index.Valid(Public()) || index.Windows.Manifest.Version != Version {
		t.Fatal("wrong index")
	}
	for _, r := range []Release{index.Windows, index.Mac} {
		t.Run(r.Manifest.Product, func(t *testing.T) {
			root := t.TempDir()
			m := managerForProduct(root, Public(), func() (bool, int) { return true, 1 }, nil, "0.0.0", r.Manifest.Product)
			defer m.Stop()
			want := read(filepath.Base(assetURL(r)))
			if os.Getenv("SUCHUAN_LIVE_UPDATE") != "1" {
				m.client.Transport = transport(func(req *http.Request) (*http.Response, error) {
					switch req.URL.String() {
					case indexURL:
						return reply(raw), nil
					case assetURL(r):
						return reply(want), nil
					default:
						return nil, errors.New("unexpected URL")
					}
				})
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			latest, err := m.latest(ctx)
			if err != nil || latest != r {
				t.Fatal("signed release index mismatch", err)
			}
			if err = m.receive(ctx, latest); err != nil {
				t.Fatal(err)
			}
			got, data, err := parseFor(m.pending(), Public(), r.Manifest.Product)
			if err != nil || got != r || !bytes.Equal(data, want) || m.State().Percent != 100 {
				t.Fatal("staged bytes differ", err)
			}
			pending := managerForProduct(root, Public(), nil, nil, "0.0.0", r.Manifest.Product)
			if pending.State().Stage != "ready" || pending.DeferInstall() != nil || !pending.NextStart() {
				t.Fatal("pending state lost")
			}
			if r.Manifest.Product == MacProduct {
				if VerifyMacArchive(data, "0.0.0", Public()) == nil {
					t.Fatal("wrong bundle version")
				}
				files, err := readBundle(data, Version, Public())
				if err != nil {
					t.Fatal(err)
				}
				dst := filepath.Join(t.TempDir(), "速传.app")
				if err = stageBundle(dst, files); err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(filepath.Join(dst, macInfo), []byte("tampered"), 0600); err != nil {
					t.Fatal(err)
				}
				if checkBundle(dst, files) == nil {
					t.Fatal("staged file modification missed")
				}
			}
		})
	}
}
