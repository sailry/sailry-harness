package live

import (
	"context"
	"encoding/hex"
	"io"
	"net/url"
	"os"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/protocol"
	"lukechampine.com/blake3"
)

type archiveDownload func(context.Context, string, io.Writer) (string, error)

type pluginArchiveReview struct {
	open, pending   bool
	cancel          context.CancelFunc
	confirm         chan uint64
	source, failure string
	row             viewmodel.Package
	current         protocol.PluginSummary
}

func archiveOrigin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func (r *Runtime) beginPluginArchive(raw string, download archiveDownload) {
	if r.packages == nil {
		return
	}
	if previous := r.packages.archiveReview; previous != nil {
		// A failed download has no package to confirm. Allow a fresh click
		// without requiring dismissal, but never swap a package under review.
		if previous.failure != "files_download_failed" || previous.pending {
			return
		}
		previous.cancel()
	}
	ctx, cancel := context.WithCancel(r.ctx)
	review := &pluginArchiveReview{open: true, cancel: cancel, confirm: make(chan uint64, 1), source: archiveOrigin(raw)}
	r.packages.archiveReview = review
	if !r.async(func() { r.stagePluginArchive(ctx, review, raw, download) }) {
		cancel()
		r.packages.archiveReview = nil
	}
}

// The worker owns the file until cancellation or upload. No Node transfer
// starts while the user is reviewing, so a long review cannot expire it.
func (r *Runtime) stagePluginArchive(ctx context.Context, review *pluginArchiveReview, raw string, download archiveDownload) {
	fail := func(key string) {
		r.enqueue(func(*ui.Context) {
			if r.packages.archiveReview == review {
				review.failure = key
				review.pending = false
			}
		})
	}
	file, err := os.CreateTemp("", "plugin-review-*.zip")
	if err != nil {
		fail("files_download_failed")
		return
	}
	defer os.Remove(file.Name())
	defer file.Close()
	hash := blake3.New(32, nil)
	final, err := download(ctx, raw, io.MultiWriter(file, hash))
	if err != nil {
		fail("files_download_failed")
		return
	}
	size, err := file.Seek(0, io.SeekCurrent)
	if err != nil || size <= 0 || size > plugins.MaxPackageBytes {
		fail("plugins_read_failed")
		return
	}
	manager := plugins.NewManager("")
	info, err := manager.InspectArchive(ctx, file, size, "")
	manager.Close()
	if err != nil || !plugins.ValidateName(info.Summary.Name) || len(info.Issues) > 0 {
		fail("plugins_read_failed")
		return
	}
	r.enqueue(func(c *ui.Context) {
		if r.packages.archiveReview != review || ctx.Err() != nil {
			return
		}
		if origin := archiveOrigin(final); origin != "" && origin != review.source {
			review.source += " → " + origin
		}
		review.row = packageView(info, c.Locale())
		for _, p := range r.snapshot().Plugins {
			if p.Name == info.Summary.Name {
				review.current = p
				break
			}
		}
		if !review.row.Installable || r.ensureDesktopPackage(info) != nil {
			review.failure = "plugins_link_incompatible"
		}
	})
	var expected uint64
	select {
	case <-ctx.Done():
		return
	case expected = <-review.confirm:
	}
	if _, err = file.Seek(0, io.SeekStart); err != nil {
		fail("plugins_read_failed")
		return
	}
	source := localAttachmentSource{reader: file, size: uint64(size), revision: hex.EncodeToString(hash.Sum(nil))}
	upload, err := r.uploadPackageSource(ctx, source)
	if err != nil {
		fail("plugins_failed")
		return
	}
	r.enqueue(func(c *ui.Context) {
		if r.packages.archiveReview != review || ctx.Err() != nil {
			r.async(func() { r.cancelAttachmentStream(upload.Stream) })
			return
		}
		cmd := protocol.Command{Kind: "install_plugin_upload", Data: protocol.CommandInstallPluginUploadPayload{Stream: upload.Stream, Source: protocol.PluginUploadSourceArchive, Name: info.Summary.Name, ExpectedRevision: expected}}
		r.packageCommand(cmd, func(_ protocol.Output, ok bool) {
			review.cancel()
			if r.packages.archiveReview == review {
				r.packages.archiveReview = nil
			}
			if ok {
				r.enqueue(func(c *ui.Context) { kit.Toast(c, kit.Done, i18n.T(c, "plugins_installed_success")) })
			}
		})
	})
}

// Untrusted package text cannot add lines or reverse the origin and ID.
func archiveLabel(value string) string {
	return strings.Join(strings.Fields(strings.Map(func(ch rune) rune {
		if unicode.IsControl(ch) || unicode.Is(unicode.Cf, ch) {
			return ' '
		}
		return ch
	}, value)), " ")
}

func (r *Runtime) pluginArchiveDialog(c *ui.Context) {
	if r.packages == nil || r.packages.archiveReview == nil {
		return
	}
	a := r.packages.archiveReview
	w, h := c.Size()
	p := theme.Of(c)
	title := i18n.T(c, "plugins_link_title")
	kit.Dialog(c.Key("install-archive"), &a.open, func() {
		kit.DialogHeader(c, title)
		kit.DialogBody(c.Key("preview")).MaxHeight(min(480, h*.58)).Gap(12).Children(func() {
			field := func(key, value string) {
				if value == "" {
					return
				}
				ui.Column(c.Key(key)).FillWidth().Gap(4).Children(func() {
					ui.Text(c, i18n.T(c, key)).FontSize(kit.RowFont).TextColor(p.MutedForeground)
					ui.Text(c, archiveLabel(value)).FillWidth().FontSize(kit.RowFont).TextColor(p.PopoverForeground)
				})
			}
			field("market_details_source", a.source)
			row := a.row
			if row.ID != "" {
				field("plugins_identifier", row.ID)
				field("plugins_version", row.Version)
				if a.current.Revision != 0 {
					field("plugins_already_installed", stringValue(a.current.Version))
				}
				field("plugins_name", row.Name)
				field("plugins_information", row.Description)
				perms := make([]string, 0, len(row.Permissions))
				for _, key := range row.Permissions {
					perms = append(perms, i18n.T(c, key))
				}
				if len(perms) == 0 {
					perms = append(perms, i18n.T(c, "market_details_permission_none"))
				}
				field("market_details_permissions", strings.Join(perms, ", "))
				field("market_details_tools", strings.Join(row.Tools, ", "))
				field("market_details_skills", strings.Join(row.Skills, ", "))
				field("market_details_mcp", strings.Join(row.MCP, ", "))
			}
			switch {
			case a.failure != "":
				ui.Text(c, i18n.T(c, a.failure)).FontSize(kit.RowFont).TextColor(p.Danger)
			case row.ID == "":
				ui.Text(c, i18n.T(c, "plugins_preparing_package")).FontSize(kit.RowFont)
			default:
				ui.Text(c, i18n.T(c, "plugins_link_trust")).FillWidth().FontSize(kit.RowFont).TextColor(p.MutedForeground)
			}
		})
		kit.DialogFooter(c, func() {
			if a.failure != "" {
				kit.Secondary(c.Key("close"), i18n.T(c, "close")).OnClick(func() { a.open = false })
				return
			}
			kit.Secondary(c.Key("cancel"), i18n.T(c, "settings_cancel")).Disabled(a.pending).OnClick(func() { a.open = false })
			if a.row.ID == "" {
				return
			}
			label := "plugins_install"
			if a.current.Revision != 0 {
				label = "plugins_settings_replace"
			}
			kit.PrimaryBusy(c.Key("confirm"), i18n.T(c, label), false, a.pending).OnClick(func() {
				if a.open && !a.pending && a.failure == "" {
					a.pending = true
					a.confirm <- a.current.Revision
				}
			})
		})
	}).Width(min(500, w-48)).Label(title)
	if !a.open {
		if a.pending {
			a.open = true
			return
		}
		a.cancel()
		r.packages.archiveReview = nil
	}
}
