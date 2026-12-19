package update

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"debug/pe"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	releasePath  = "/Saksk-IT/Suchuan/releases/"
	repository   = "https://github.com" + releasePath
	indexURL     = repository + "latest/download/updates.json"
	WindowsAsset = "Suchuan-Windows-x64.exe"
	MacAsset     = "Suchuan-macOS-arm64.zip"
	maxIndex     = 32 << 10
)

// Index contains no URLs. Even a correctly signed release cannot redirect
// the client to a different repository, installer name or release channel.
type Index struct {
	Windows Release
	Mac     Release
}

func (i Index) Valid(key ed25519.PublicKey) bool {
	return i.Windows.validFor(key, Product) && i.Mac.validFor(key, MacProduct) &&
		i.Windows.Manifest.Version == i.Mac.Manifest.Version
}

func assetURL(r Release) string {
	name := WindowsAsset
	if r.Manifest.Product == MacProduct {
		name = MacAsset
	}
	return repository + "download/v" + r.Manifest.Version + "/" + name
}

func trustedURL(u *url.URL) bool {
	if u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	switch u.Host {
	case "github.com":
		return u.Path == releasePath+"latest/download/updates.json" ||
			strings.HasPrefix(u.Path, releasePath+"download/") && !strings.Contains(u.Path, "..")
	case "release-assets.githubusercontent.com", "objects.githubusercontent.com":
		return true
	}
	return false
}

func githubClient() *http.Client {
	return &http.Client{
		Timeout: 5 * time.Minute,
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) >= 5 || !trustedURL(r.URL) {
				return Invalid
			}
			return nil
		},
	}
}

var noRelease = errors.New("GitHub 暂无可用的正式版")

func (m *Manager) get(ctx context.Context, address string, limit int64, exact bool) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil || !trustedURL(req.URL) {
		return nil, Invalid
	}
	req.Header.Set("User-Agent", "Suchuan")
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := m.client.Do(req)
	if err != nil {
		if errors.Is(err, Invalid) {
			return nil, Invalid
		}
		return nil, Offline
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound && address == indexURL {
		return nil, noRelease
	}
	if resp.StatusCode != http.StatusOK {
		return nil, Offline
	}
	if resp.ContentLength > limit || exact && resp.ContentLength >= 0 && resp.ContentLength != limit {
		return nil, Invalid
	}
	reader := io.LimitReader(resp.Body, limit+1)
	var data bytes.Buffer
	chunk := make([]byte, 64<<10)
	for {
		n, err := reader.Read(chunk)
		if n > 0 {
			data.Write(chunk[:n])
			if int64(data.Len()) > limit {
				return nil, Invalid
			}
			if exact {
				m.mu.Lock()
				m.state.Percent = data.Len() * 100 / int(limit)
				m.mu.Unlock()
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, Offline
		}
	}
	if exact && int64(data.Len()) != limit {
		return nil, Invalid
	}
	return data.Bytes(), nil
}

func (m *Manager) latest(ctx context.Context) (Release, error) {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	raw, err := m.get(ctx, indexURL, maxIndex, false)
	if err != nil {
		return Release{}, err
	}
	var index Index
	if json.Unmarshal(raw, &index) != nil || !index.Valid(m.key) {
		return Release{}, Invalid
	}
	if m.product == MacProduct {
		return index.Mac, nil
	}
	return index.Windows, nil
}

// VerifyAsset is shared by the downloader and offline release verification.
func VerifyAsset(r Release, data []byte, key ed25519.PublicKey, product string) error {
	if !r.validFor(key, product) || !matches(r, data) {
		return Invalid
	}
	if product == MacProduct {
		return VerifyMacArchive(data, r.Manifest.Version, key)
	}
	exe, err := pe.NewFile(bytes.NewReader(data))
	if err != nil {
		return Invalid
	}
	defer exe.Close()
	h, ok := exe.OptionalHeader.(*pe.OptionalHeader64)
	if !ok || exe.Machine != pe.IMAGE_FILE_MACHINE_AMD64 || exe.Characteristics&pe.IMAGE_FILE_DLL != 0 || h.Subsystem != pe.IMAGE_SUBSYSTEM_WINDOWS_GUI || exe.Section(".rsrc") == nil {
		return Invalid
	}
	return nil
}
