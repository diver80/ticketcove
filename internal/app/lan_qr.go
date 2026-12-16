package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/diver80/ticketcove/internal/lansync"
	"github.com/diver80/ticketcove/internal/source"
)

// LiveQRScannerHost bridges mygo/plugins/camera live QR scanning on mobile
// (Android CameraX + ZXing, iOS AVFoundation) into TicketCove's native UI.
type LiveQRScannerHost interface {
	Start(onCode func(text string)) error
	Widget() ui.NativeWebView
	Stop()
}

func (a *App) currentConfigSnapshot() source.Config {
	cfg := source.Config{Settings: a.settings}
	for _, it := range a.items.Peek() {
		cfg.Sources = append(cfg.Sources, it.src)
	}
	return cfg
}

// startLANQR starts a 3-minute, one-shot AES-256-GCM LAN transfer server and
// decodes its QR code PNG for display in the Settings dialog.
func (a *App) startLANQR() {
	a.stopLANQR()
	sess, err := lansync.StartSession(context.Background(), lansync.BuildBundle(a.currentConfigSnapshot()), "", 3*time.Minute)
	if err != nil {
		a.lanErr.Set(true)
		a.lanMsg.Set(err.Error())
		return
	}
	img, err := ui.DecodeImage(sess.QRPNG)
	if err != nil {
		sess.Close()
		a.lanErr.Set(true)
		a.lanMsg.Set("QR image error: " + err.Error())
		return
	}
	a.lanSession = sess
	a.lanQRImg.Set(img)
	a.lanURI.Set(sess.URI)
	a.lanErr.Set(false)
	a.lanMsg.Set("One-shot LAN transfer active (3 min, AES-256-GCM). Scan QR on another device in the same Wi-Fi.")
}

func (a *App) stopLANQR() {
	a.stopLiveQRScan()
	if a.lanSession != nil {
		a.lanSession.Close()
		a.lanSession = nil
	}
	a.lanQRImg.Set(nil)
	a.lanURI.Set("")
}

// startLiveQRScan starts the mobile live camera QR scanner when available.
func (a *App) startLiveQRScan() {
	if a.lanBusy.Peek() || a.liveQRHost == nil {
		return
	}
	a.stopLiveQRScan()
	var handled bool
	err := a.liveQRHost.Start(func(code string) {
		a.post(func() {
			if handled || !a.lanLiveScan.Peek() {
				return
			}
			uri := strings.TrimSpace(code)
			if !lansync.IsPairingLink(uri) {
				a.lanErr.Set(true)
				a.lanMsg.Set("Scanned QR code is not a TicketCove transfer code.")
				return
			}
			handled = true
			a.stopLiveQRScan()
			a.lanImportURI.Set(uri)
			a.importLANPairingURI()
		})
	})
	if err != nil {
		a.lanErr.Set(true)
		a.lanMsg.Set("Camera unavailable: " + err.Error())
		return
	}
	a.lanLiveScan.Set(true)
	a.lanErr.Set(false)
	a.lanMsg.Set("Point camera at the TicketCove QR code on your desktop…")
}

func (a *App) stopLiveQRScan() {
	a.lanLiveScan.Set(false)
	if a.liveQRHost != nil {
		a.liveQRHost.Stop()
	}
}

// importLANPairingURI fetches, decrypts and merges a LAN transfer bundle in the background.
func (a *App) importLANPairingURI() {
	uri := strings.TrimSpace(a.lanImportURI.Peek())
	if uri == "" || a.lanBusy.Peek() {
		return
	}
	curCfg := a.currentConfigSnapshot()
	a.lanBusy.Set(true)
	a.lanErr.Set(false)
	a.lanMsg.Set("Transferring encrypted config over LAN…")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		merged, count, err := lansync.ImportFromPairingURI(ctx, uri, curCfg)
		a.post(func() {
			a.lanBusy.Set(false)
			if err != nil {
				a.lanErr.Set(true)
				a.lanMsg.Set("Transfer failed: " + err.Error())
				return
			}
			a.applyImportedConfig(merged, count)
			a.lanImportURI.Set("")
			a.lanErr.Set(false)
			a.lanMsg.Set(fmt.Sprintf("Imported %d source(s) & settings via LAN QR.", count))
		})
	}()
}

// applyImportedConfig replaces/merges items & settings from a LAN transfer.
func (a *App) applyImportedConfig(cfg source.Config, count int) {
	existingByID := map[string]*item{}
	for _, it := range a.items.Peek() {
		existingByID[it.src.ID] = it
	}
	var nextItems []*item
	var toRefresh []*item
	for i, src := range cfg.Sources {
		if src.Color == "" {
			src.Color = source.DefaultColor(i)
		}
		if prev, ok := existingByID[src.ID]; ok {
			needReattach := prev.src.BaseURL != src.BaseURL ||
				prev.src.Kind != src.Kind ||
				prev.src.Access != src.Access ||
				prev.src.Email != src.Email ||
				prev.src.APIToken != src.APIToken
			prev.src = src
			if needReattach {
				a.detach(prev, false)
				prev.web, prev.widget, prev.doer, prev.onSource = nil, nil, nil, nil
				prev.loaded = false
				if err := a.attach(prev); err != nil {
					prev.hasError.Set(true)
					prev.status.Set("Attach error: " + err.Error())
				}
			}
			nextItems = append(nextItems, prev)
			if src.Access == source.AccessToken {
				toRefresh = append(toRefresh, prev)
			}
			continue
		}
		it := newItem(src)
		if err := a.attach(it); err != nil {
			it.hasError.Set(true)
			it.status.Set("Attach error: " + err.Error())
		}
		nextItems = append(nextItems, it)
		if src.Access == source.AccessToken {
			toRefresh = append(toRefresh, it)
		}
	}
	a.settings = cfg.Settings
	a.applyTheme()
	a.sortMode.Set(sortModeToLabel(cfg.Settings.SortMode))
	a.changesHideOwn.Set(cfg.Settings.ChangesHideOwn)
	a.items.Set(nextItems)
	a.save()
	a.retainChangelog()
	a.onSettingsChanged()
	a.onTraysChanged()
	a.notice.Set(fmt.Sprintf("Transferred %d source(s) via LAN QR.", count))
	for _, it := range toRefresh {
		a.refresh(it)
	}
}

// offerPairingLink prompts for confirmation when a ticketcove-pair:// deep link opens the app.
func (a *App) offerPairingLink(raw string) {
	if !lansync.IsPairingLink(raw) {
		return
	}
	a.pairLinkURI.Set(strings.TrimSpace(raw))
	a.pairLinkOpen.Set(true)
}

func (a *App) confirmPairingLink() {
	uri := a.pairLinkURI.Peek()
	a.pairLinkOpen.Set(false)
	a.pairLinkURI.Set("")
	if uri == "" {
		return
	}
	a.lanImportURI.Set(uri)
	a.importLANPairingURI()
}

func (a *App) pairLinkDialog() {
	ui.Dialog(a.pairLinkOpen, func(ui.Element) {
		ui.Text("Transfer config from computer?").Style(heading)
		ui.Text("This link fetches your sources, Jira tokens and settings encrypted (AES-256-GCM) from a device on the same Wi-Fi. Confirm only if you started the transfer yourself.").Style(s.FontSize(12), muted)
		ui.Show(func() bool { return lansync.PairingLinkHost(a.pairLinkURI.Get()) != "" }, func() {
			ui.Text(func() string {
				return "Sender host: " + lansync.PairingLinkHost(a.pairLinkURI.Get())
			}).Style(small)
		})
		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			ui.Button("Cancel").OnClick(func() {
				a.pairLinkOpen.Set(false)
				a.pairLinkURI.Set("")
			})
			ui.PrimaryButton("Import now").OnClick(a.confirmPairingLink)
		})
	})
}

func (a *App) lanQRSettingsSection() {
	ui.Column().Style(s.Gap(8)).Children(func() {
		ui.Text("LAN QR Config Transfer (AES-256-GCM)").Style(colTitle)
		ui.Text("Transfer sources, API tokens & theme directly over your local Wi-Fi — one-shot, 3-minute expiry, no cloud.").Style(small)

		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Show(func() bool { return a.lanQRImg.Get() == nil }, func() {
				ui.Button("Show QR Code").OnClick(a.startLANQR)
			}, func() {
				ui.Button("Stop QR").OnClick(a.stopLANQR)
				ui.Button("Copy pairing link").OnClick(func() {
					a.copyText(a.lanURI.Peek())
					a.notice.Set("Copied pairing link")
				})
			})
			ui.Show(func() bool { return a.liveQRHost != nil }, func() {
				ui.Show(func() bool { return !a.lanLiveScan.Get() }, func() {
					ui.Button("Scan QR (Camera)").OnClick(a.startLiveQRScan)
				}, func() {
					ui.Button("Stop Camera").OnClick(a.stopLiveQRScan)
				})
			})
		})

		// Display generated QR image when sender session is active.
		ui.Show(func() bool { return a.lanQRImg.Get() != nil }, func() {
			ui.Row().Style(s.Padding(10), s.Radius(8), s.Background(s.Hex("#ffffff")), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Image(a.lanQRImg).Style(s.Width(180), s.Height(180))
			})
		})

		// Display live camera preview on Android/iOS when scanning.
		ui.Show(func() bool { return a.lanLiveScan.Get() && a.liveQRHost != nil }, func() {
			ui.Dynamic(func() {
				if w := a.liveQRHost.Widget(); w != nil {
					ui.WebView(w).Style(s.Width(260), s.Height(220), s.Radius(8))
				}
			})
		})

		// Paste pairing URI manually (works on Desktop & Mobile).
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.TextInput(a.lanImportURI).Placeholder("ticketcove-pair://v1?…").Style(s.Grow(1))
			ui.Button("Import").OnClick(a.importLANPairingURI)
		})

		ui.Show(func() bool { return a.lanMsg.Get() != "" }, func() {
			ui.Text(a.lanMsg).Style(s.Dynamic(func() s.Attr {
				if a.lanErr.Get() {
					return s.Of(s.FontSize(11.5), s.TextColor(s.Palette.Danger))
				}
				return s.Of(s.FontSize(11.5), muted)
			}))
		})
	})
}
