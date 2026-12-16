package lansync

import (
	"bytes"
	"context"
	"image/png"
	"testing"
	"time"

	"github.com/diver80/ticketcove/internal/source"
)

func TestStartSessionAndOneShotImport(t *testing.T) {
	senderCfg := source.Config{
		Sources: []source.Source{
			{ID: "s1", Name: "Customer A", Kind: source.KindJira, Access: source.AccessToken, BaseURL: "https://a.atlassian.net", Email: "u@a.de", APIToken: "ATATT123456", Color: "#38bdf8"},
			{ID: "s2", Name: "Customer B", Kind: source.KindServiceNow, Access: source.AccessSession, BaseURL: "https://b.service-now.com", Color: "#a78bfa"},
		},
		Settings: source.Settings{
			ThemeMode:    "preset",
			ThemePreset:  "tokyo-night",
			BranchPrefix: "feat/",
		},
	}

	sess, err := StartSession(context.Background(), BuildBundle(senderCfg), "127.0.0.1", 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()

	if !IsPairingLink(sess.URI) || PairingLinkHost(sess.URI) != "127.0.0.1" {
		t.Fatalf("unexpected pairing URI: %q", sess.URI)
	}
	if _, err := png.Decode(bytes.NewReader(sess.QRPNG)); err != nil {
		t.Fatalf("invalid QR PNG: %v", err)
	}

	// First import succeeds and transfers both sources + theme.
	merged, added, err := ImportFromPairingURI(context.Background(), sess.URI, source.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if added != 2 || len(merged.Sources) != 2 || merged.Sources[0].APIToken != "ATATT123456" {
		t.Fatalf("merged = %+v (added=%d)", merged, added)
	}
	if merged.Settings.ThemePreset != "tokyo-night" || merged.Settings.BranchPrefix != "feat/" {
		t.Errorf("settings = %+v", merged.Settings)
	}

	// Second import must fail (one-shot transfer).
	if _, _, err := ImportFromPairingURI(context.Background(), sess.URI, source.Config{}); err == nil {
		t.Error("one-shot session allowed a second transfer")
	}

	// Reject public internet URLs (SSRF guard).
	badURI := "ticketcove-pair://v1?url=https%3A%2F%2Fevil.example%2Ftransfer&t=abc&k=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	if _, _, err := ImportFromPairingURI(context.Background(), badURI, source.Config{}); err == nil {
		t.Error("public URL was accepted")
	}
}
