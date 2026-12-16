// Package lansync implements a one-shot, 3-minute, AES-256-GCM encrypted LAN
// QR transfer for moving TicketCove sources and settings between devices on the
// same local Wi-Fi without touching any cloud service.
package lansync

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	"github.com/diver80/ticketcove/internal/source"
)

const (
	// Scheme is the custom URL scheme embedded in TicketCove transfer QR codes.
	Scheme = "ticketcove-pair"

	maxTransferBytes = 4 << 20
)

// Bundle is the encrypted JSON payload transferred once over the local LAN.
type Bundle struct {
	Version   int             `json:"version"`
	CreatedAt string          `json:"created_at"`
	Sources   []source.Source `json:"sources,omitempty"`
	Settings  source.Settings `json:"settings"`
}

// Session represents an active, ephemeral, one-shot AES-256-GCM LAN transfer server.
type Session struct {
	URI       string
	QRPNG     []byte
	ExpiresAt time.Time

	srv    *http.Server
	cancel context.CancelFunc
	mu     sync.Mutex
	done   bool
}

// Close shuts down the ephemeral LAN transfer server immediately.
func (s *Session) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.done = true
	s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
	}
	if s.srv != nil {
		_ = s.srv.Close()
	}
}

// Completed reports whether the receiving device has fetched the encrypted bundle.
func (s *Session) Completed() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.done
}

// BuildBundle wraps cfg into a transferable Bundle.
func BuildBundle(cfg source.Config) Bundle {
	return Bundle{
		Version:   1,
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
		Sources:   append([]source.Source(nil), cfg.Sources...),
		Settings:  cfg.Settings,
	}
}

// EncryptBundle encrypts b with a freshly generated 256-bit AES-GCM key.
func EncryptBundle(b Bundle) (ciphertext, key []byte, err error) {
	plain, err := json.Marshal(b)
	if err != nil {
		return nil, nil, err
	}
	key = make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, nil, err
	}
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, nil, err
	}
	gcm, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, nil, err
	}
	return gcm.Seal(nonce, nonce, plain, nil), key, nil
}

// DecryptBundle decrypts an AES-256-GCM payload produced by EncryptBundle.
func DecryptBundle(ciphertext, key []byte) (Bundle, error) {
	if len(key) != 32 {
		return Bundle{}, fmt.Errorf("invalid transfer key")
	}
	blk, err := aes.NewCipher(key)
	if err != nil {
		return Bundle{}, err
	}
	gcm, err := cipher.NewGCM(blk)
	if err != nil {
		return Bundle{}, err
	}
	ns := gcm.NonceSize()
	if len(ciphertext) <= ns {
		return Bundle{}, fmt.Errorf("corrupted transfer payload")
	}
	plain, err := gcm.Open(nil, ciphertext[:ns], ciphertext[ns:], nil)
	if err != nil {
		return Bundle{}, fmt.Errorf("decryption failed (wrong QR code?): %w", err)
	}
	var out Bundle
	if err := json.Unmarshal(plain, &out); err != nil {
		return Bundle{}, err
	}
	return out, nil
}

func detectLANIPv4() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return "127.0.0.1"
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			v4 := ipNet.IP.To4()
			if v4 == nil {
				continue
			}
			if addr, ok := netip.AddrFromSlice(v4); ok && addr.IsPrivate() {
				return v4.String()
			}
		}
	}
	return "127.0.0.1"
}

func isPrivateOrLoopbackHost(host string) bool {
	addr, err := netip.ParseAddr(strings.TrimSpace(host))
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	return addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast()
}

// IsPairingLink reports whether raw is a TicketCove LAN transfer link.
func IsPairingLink(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && strings.EqualFold(u.Scheme, Scheme)
}

// PairingLinkHost returns the LAN IP/hostname embedded in a pairing URI.
func PairingLinkHost(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	fu, err := url.Parse(u.Query().Get("url"))
	if err != nil {
		return ""
	}
	return fu.Hostname()
}

// StartSession starts a one-shot, AES-256-GCM encrypted LAN transfer endpoint
// and generates a scannable QR code PNG. listenHost="" binds 0.0.0.0 and
// advertises the machine's private LAN IPv4 address.
func StartSession(parent context.Context, bundle Bundle, listenHost string, ttl time.Duration) (*Session, error) {
	if ttl <= 0 {
		ttl = 3 * time.Minute
	}
	ciphertext, key, err := EncryptBundle(bundle)
	if err != nil {
		return nil, err
	}
	tokBytes := make([]byte, 16)
	if _, err := rand.Read(tokBytes); err != nil {
		return nil, err
	}
	token := base64.RawURLEncoding.EncodeToString(tokBytes)

	bindAddr := "0.0.0.0:0"
	advHost := detectLANIPv4()
	if listenHost != "" {
		bindAddr = net.JoinHostPort(listenHost, "0")
		advHost = listenHost
	}
	ln, err := net.Listen("tcp", bindAddr)
	if err != nil {
		return nil, fmt.Errorf("LAN transfer port unavailable: %w", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	fetchURL := fmt.Sprintf("http://%s/transfer", net.JoinHostPort(advHost, fmt.Sprintf("%d", port)))

	q := url.Values{}
	q.Set("url", fetchURL)
	q.Set("t", token)
	q.Set("k", base64.RawURLEncoding.EncodeToString(key))
	pairURI := Scheme + "://v1?" + q.Encode()

	qrPNG, err := qrcode.Encode(pairURI, qrcode.Medium, 256)
	if err != nil {
		_ = ln.Close()
		return nil, fmt.Errorf("could not generate QR code: %w", err)
	}

	ctx, cancel := context.WithTimeout(parent, ttl)
	sess := &Session{
		URI:       pairURI,
		QRPNG:     qrPNG,
		ExpiresAt: time.Now().Add(ttl),
		cancel:    cancel,
	}

	mux := http.NewServeMux()
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	sess.srv = srv

	mux.HandleFunc("/transfer", func(w http.ResponseWriter, r *http.Request) {
		gotTok := r.URL.Query().Get("t")
		if subtle.ConstantTimeCompare([]byte(gotTok), []byte(token)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		sess.mu.Lock()
		if sess.done {
			sess.mu.Unlock()
			http.Error(w, "already transferred", http.StatusGone)
			return
		}
		sess.done = true
		sess.mu.Unlock()

		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(ciphertext)
		go func() {
			time.Sleep(250 * time.Millisecond)
			_ = srv.Close()
			cancel()
		}()
	})

	go func() { _ = srv.Serve(ln) }()
	go func() {
		<-ctx.Done()
		_ = srv.Close()
	}()

	return sess, nil
}

// ImportFromPairingURI fetches and decrypts a LAN QR pairing URI (strictly
// private LAN or loopback hosts only) and merges its sources and settings into curCfg.
func ImportFromPairingURI(ctx context.Context, pairURI string, curCfg source.Config) (merged source.Config, added int, err error) {
	u, err := url.Parse(strings.TrimSpace(pairURI))
	if err != nil || !strings.EqualFold(u.Scheme, Scheme) {
		return curCfg, 0, fmt.Errorf("invalid TicketCove pairing link")
	}
	fetchRaw := u.Query().Get("url")
	token := u.Query().Get("t")
	keyEnc := u.Query().Get("k")
	if fetchRaw == "" || token == "" || keyEnc == "" {
		return curCfg, 0, fmt.Errorf("incomplete pairing link")
	}
	fu, err := url.Parse(fetchRaw)
	if err != nil || (fu.Scheme != "http" && fu.Scheme != "https") || !isPrivateOrLoopbackHost(fu.Hostname()) {
		return curCfg, 0, fmt.Errorf("pairing URL must point to a local network (LAN) address")
	}
	key, err := base64.RawURLEncoding.DecodeString(keyEnc)
	if err != nil || len(key) != 32 {
		return curCfg, 0, fmt.Errorf("invalid AES key in pairing link")
	}

	fq := fu.Query()
	fq.Set("t", token)
	fu.RawQuery = fq.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fu.String(), nil)
	if err != nil {
		return curCfg, 0, err
	}
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return curCfg, 0, fmt.Errorf("could not reach sender on LAN: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusGone {
		return curCfg, 0, fmt.Errorf("transfer code already used — start a new QR code on the sender")
	}
	if resp.StatusCode != http.StatusOK {
		return curCfg, 0, fmt.Errorf("sender returned HTTP %d", resp.StatusCode)
	}
	ciphertext, err := io.ReadAll(io.LimitReader(resp.Body, maxTransferBytes))
	if err != nil {
		return curCfg, 0, err
	}
	bundle, err := DecryptBundle(ciphertext, key)
	if err != nil {
		return curCfg, 0, err
	}

	merged, added = MergeConfig(curCfg, bundle)
	return merged, added, nil
}

// MergeConfig merges transferred sources and settings into cur without losing
// locally configured sources. Matching sources (same kind + base URL) are
// updated in place; new sources are appended.
func MergeConfig(cur source.Config, b Bundle) (source.Config, int) {
	out := cur
	out.Sources = append([]source.Source(nil), cur.Sources...)

	indexByKey := map[string]int{}
	keyOf := func(s source.Source) string {
		return string(s.Kind) + "|" + strings.ToLower(strings.TrimRight(s.BaseURL, "/"))
	}
	for i, s := range out.Sources {
		indexByKey[keyOf(s)] = i
	}

	transferred := 0
	for _, incoming := range b.Sources {
		valid, err := incoming.Validate()
		if err != nil {
			continue
		}
		if valid.ID == "" {
			valid.ID = source.NewID()
		}
		k := keyOf(valid)
		if idx, exists := indexByKey[k]; exists {
			valid.ID = out.Sources[idx].ID
			out.Sources[idx] = valid
		} else {
			indexByKey[k] = len(out.Sources)
			out.Sources = append(out.Sources, valid)
		}
		transferred++
	}

	// Adopt visual & workflow settings from sender when set.
	if b.Settings.ThemeMode != "" {
		out.Settings.ThemeMode = b.Settings.ThemeMode
		out.Settings.ThemePreset = b.Settings.ThemePreset
	}
	if b.Settings.BranchPrefix != "" {
		out.Settings.BranchPrefix = b.Settings.BranchPrefix
	}
	if b.Settings.SortMode != "" {
		out.Settings.SortMode = b.Settings.SortMode
	}
	if b.Settings.PollIntervalSec >= 30 {
		out.Settings.PollIntervalSec = b.Settings.PollIntervalSec
	}
	out.Settings.KeepJiraHeader = b.Settings.KeepJiraHeader
	out.Settings.ChangesHideOwn = b.Settings.ChangesHideOwn
	return out, transferred
}
